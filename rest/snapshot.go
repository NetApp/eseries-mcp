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

func (c *Client) getSnapshotGroup(ctx context.Context, name string) (eseries.SnapshotGroup, error) {
	group, err := lookup(ctx, c, "/snapshot-groups", func(g eseries.SnapshotGroup) string { return g.Label }, "snapshot group", name)
	if err != nil {
		return group, err
	}
	return group, validateReference("snapshot group", group.ID)
}

// CreateSnapshotGroup creates a snapshot group for volumeName. When repositoryPoolName is set the
// repository volume is allocated from that storage pool, otherwise the storage system picks one.
func (c *Client) CreateSnapshotGroup(ctx context.Context, volumeName, repositoryPoolName string, group eseries.SnapshotGroupCreate) error {
	vol, err := c.getVolume(ctx, volumeName)
	if err != nil {
		return err
	}
	group.BaseMappableObjectID = vol.ID
	if repositoryPoolName != "" {
		sp, err := c.getStoragePool(ctx, repositoryPoolName)
		if err != nil {
			return err
		}
		group.StoragePoolID = sp.ID
	}
	return c.send(ctx, http.MethodPost, "/snapshot-groups", nil, group, nil)
}

func (c *Client) UpdateSnapshotGroup(ctx context.Context, name string, group eseries.SnapshotGroupUpdate) error {
	g, err := c.getSnapshotGroup(ctx, name)
	if err != nil {
		return err
	}
	return c.send(ctx, http.MethodPost, "/snapshot-groups/"+url.PathEscape(g.ID), nil, group, nil)
}

func (c *Client) DeleteSnapshotGroup(ctx context.Context, name string) error {
	g, err := c.getSnapshotGroup(ctx, name)
	if err != nil {
		return err
	}
	return c.send(ctx, http.MethodDelete, "/snapshot-groups/"+url.PathEscape(g.ID), nil, nil, nil)
}

func (c *Client) CreateSnapshot(ctx context.Context, groupName string) (eseries.Snapshot, error) {
	var snap eseries.Snapshot
	g, err := c.getSnapshotGroup(ctx, groupName)
	if err != nil {
		return snap, err
	}
	err = c.send(ctx, http.MethodPost, "/snapshot-images", nil, eseries.SnapshotCreate{GroupID: g.ID}, &snap)
	return snap, err
}

func (c *Client) DeleteSnapshot(ctx context.Context, groupName, sequenceNumber string) error {
	g, err := c.getSnapshotGroup(ctx, groupName)
	if err != nil {
		return err
	}
	var snaps []eseries.Snapshot
	if err := c.getJSON(ctx, "/snapshot-images", &snaps); err != nil {
		return err
	}
	var matches []eseries.Snapshot
	for _, s := range snaps {
		seq, err := strconv.ParseUint(s.PitSequenceNumber, 10, 64)
		if err == nil && s.PitGroupRef == g.ID && strconv.FormatUint(seq, 10) == sequenceNumber {
			matches = append(matches, s)
		}
	}
	if len(matches) == 0 {
		return fmt.Errorf("failed to get snapshot with sequence number=%s in snapshot group=%s because it does not exist", sequenceNumber, groupName)
	}
	if len(matches) != 1 {
		return fmt.Errorf("failed to get snapshot with sequence number=%s in snapshot group=%s because there are %d matching records", sequenceNumber, groupName, len(matches))
	}
	if err := validateReference("snapshot image", matches[0].ID); err != nil {
		return err
	}
	return c.send(ctx, http.MethodDelete, "/snapshot-images/"+url.PathEscape(matches[0].ID), nil, nil, nil)
}
