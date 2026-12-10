// © 2026 NetApp Inc., and its contributors

package rest

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"

	"github.com/netapp/eseries-mcp/eseries"
)

func (c *Client) getVolume(ctx context.Context, name string) (eseries.Volume, error) {
	vol, err := lookup(ctx, c, "/volumes", func(v eseries.Volume) string { return v.Label }, "volume", name)
	if err != nil {
		return vol, err
	}
	return vol, validateReference("volume", vol.ID)
}

func (c *Client) CreateVolume(ctx context.Context, poolName string, volume eseries.VolumeCreate) error {
	sp, err := c.getStoragePool(ctx, poolName)
	if err != nil {
		return err
	}
	volume.PoolID = sp.ID
	return c.send(ctx, http.MethodPost, "/volumes", nil, volume, nil)
}

// UpdateVolume expands a volume when newSize is positive and renames it when newName is set.
// E-Series volumes can grow but not shrink.
func (c *Client) UpdateVolume(ctx context.Context, name, newName string, newSize int64) error {
	vol, err := c.getVolume(ctx, name)
	if err != nil {
		return err
	}

	expanded := false
	path := "/volumes/" + url.PathEscape(vol.ID)
	if newSize > 0 {
		current, err := strconv.ParseInt(vol.Capacity, 10, 64)
		if err != nil {
			return fmt.Errorf("failed to parse capacity %q of volume=%s: %w", vol.Capacity, name, err)
		}
		if newSize < current {
			return fmt.Errorf("volume=%s can only be expanded; requested size %d bytes is not larger than its current size %d bytes", name, newSize, current)
		}

		if newSize > current {
			expansion := eseries.VolumeExpansion{SizeUnit: "bytes", ExpansionSize: strconv.FormatInt(newSize, 10)}
			if err := c.send(ctx, http.MethodPost, path+"/expand", nil, expansion, nil); err != nil {
				return err
			}
			// A successful response may only schedule a resize. Confirm
			// the result before reporting completion or attempting a rename.
			observed, err := c.getVolume(ctx, name)
			if err != nil {
				return fmt.Errorf("expansion was submitted but its completion could not be verified; verify before retrying: %w", err)
			}
			size, err := strconv.ParseInt(observed.Capacity, 10, 64)
			if err != nil || observed.ID != vol.ID || size != newSize {
				return fmt.Errorf("expansion of volume=%s was submitted but the requested size is unconfirmed; verify before retrying", name)
			}
			expanded = true
		}
	}

	if newName != "" && newName != vol.Label {
		if err := c.send(ctx, http.MethodPost, path, nil, eseries.VolumeUpdate{Name: newName}, nil); err != nil {
			if expanded {
				return fmt.Errorf("volume=%s was expanded, but the rename did not complete as expected: %w", name, err)
			}
			return err
		}
	}
	return nil
}

func (c *Client) DeleteVolume(ctx context.Context, name string, allowDeleteWhileMapped bool) error {
	vol, err := c.getVolume(ctx, name)
	if err != nil {
		return err
	}
	if vol.Mapped && !allowDeleteWhileMapped {
		return fmt.Errorf("volume=%s is mapped to a host or host group; delete its volume mappings first or set allow_delete_while_mapped", name)
	}
	return c.send(ctx, http.MethodDelete, "/volumes/"+url.PathEscape(vol.ID), nil, nil, nil)
}
