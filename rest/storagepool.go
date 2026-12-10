// © 2026 NetApp Inc., and its contributors

package rest

import (
	"context"
	"fmt"
	"net/http"
	"net/url"

	"github.com/netapp/eseries-mcp/eseries"
)

func (c *Client) getStoragePool(ctx context.Context, name string) (eseries.StoragePool, error) {
	pool, err := lookup(ctx, c, "/storage-pools", func(p eseries.StoragePool) string { return p.Label }, "storage pool", name)
	if err != nil {
		return pool, err
	}
	return pool, validateReference("storage pool", pool.ID)
}

func (c *Client) CreateStoragePool(ctx context.Context, pool eseries.StoragePoolCreate) error {
	return c.send(ctx, http.MethodPost, "/storage-pools", nil, pool, nil)
}

// StoragePoolCandidates asks the storage system which unassigned drives can form a pool.
// It does not change the storage system.
func (c *Client) StoragePoolCandidates(ctx context.Context, req eseries.StoragePoolCandidateRequest) ([]eseries.StoragePoolCandidate, error) {
	var candidates []eseries.StoragePoolCandidate
	if err := c.send(ctx, http.MethodPost, "/storage-pools/candidates", nil, req, &candidates); err != nil {
		return nil, err
	}
	return candidates, nil
}

func (c *Client) UpdateStoragePool(ctx context.Context, name string, pool eseries.StoragePoolUpdate) error {
	sp, err := c.getStoragePool(ctx, name)
	if err != nil {
		return err
	}
	return c.send(ctx, http.MethodPost, "/storage-pools/"+url.PathEscape(sp.ID), nil, pool, nil)
}

// DeleteStoragePool requires cascade consent even if a pool appears empty.
// The controller can cascade with delete-volumes=false, and a client-side
// inventory check cannot prevent another actor from adding a volume.
func (c *Client) DeleteStoragePool(ctx context.Context, name string, deleteVolumes bool) error {
	sp, err := c.getStoragePool(ctx, name)
	if err != nil {
		return err
	}
	if !deleteVolumes {
		n, err := c.poolVolumeCount(ctx, sp.ID)
		if err != nil {
			return err
		}
		if n > 0 {
			return fmt.Errorf("storage pool=%s has %d volumes (including thin volumes); delete_volumes=true is required to consent to a cascading delete", name, n)
		}
		return fmt.Errorf("storage pool=%s appears empty, but delete_volumes=true is required: the controller can cascade and another client can add volumes before deletion", name)
	}
	params := url.Values{}
	params.Set("delete-volumes", "true")
	return c.send(ctx, http.MethodDelete, "/storage-pools/"+url.PathEscape(sp.ID), params, nil, nil)
}

func (c *Client) poolVolumeCount(ctx context.Context, poolID string) (int, error) {
	n := 0
	for _, resource := range []string{"/volumes", "/thin-volumes"} {
		var vols []struct {
			VolumeGroupRef string `json:"volumeGroupRef"`
		}
		if err := c.getJSON(ctx, resource, &vols); err != nil {
			return 0, err
		}
		for _, v := range vols {
			if v.VolumeGroupRef == poolID {
				n++
			}
		}
	}
	return n, nil
}
