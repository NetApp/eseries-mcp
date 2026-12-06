package rest

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"

	"github.com/netapp/eseries-mcp/eseries"
)

func (c *Client) getStoragePool(ctx context.Context, name string) (eseries.StoragePool, error) {
	return lookup(ctx, c, "/storage-pools", func(p eseries.StoragePool) string { return p.Label }, "storage pool", name)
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

// DeleteStoragePool deletes a storage pool. The storage system deletes the pool's volumes with
// it even when delete-volumes is false, so unless deleteVolumes is set the pool must be empty.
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
			return fmt.Errorf("storage pool=%s has %d volumes; delete them first or set delete_volumes", name, n)
		}
	}
	params := url.Values{}
	params.Set("delete-volumes", strconv.FormatBool(deleteVolumes))
	return c.send(ctx, http.MethodDelete, "/storage-pools/"+url.PathEscape(sp.ID), params, nil, nil)
}

// poolVolumeCount returns the number of volumes and thin volumes in the storage pool with the given id.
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
