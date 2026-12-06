package rest

import (
	"context"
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

func (c *Client) DeleteStoragePool(ctx context.Context, name string, deleteVolumes bool) error {
	sp, err := c.getStoragePool(ctx, name)
	if err != nil {
		return err
	}
	params := url.Values{}
	params.Set("delete-volumes", strconv.FormatBool(deleteVolumes))
	return c.send(ctx, http.MethodDelete, "/storage-pools/"+url.PathEscape(sp.ID), params, nil, nil)
}
