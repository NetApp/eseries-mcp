// © 2026 NetApp Inc., and its contributors

package rest

import (
	"context"
	"fmt"
	"net/http"
	"net/url"

	"github.com/netapp/eseries-mcp/eseries"
)

// mappingTarget resolves the host or host group a volume is mapped to. Exactly one of
// hostName and hostGroupName is set; the caller validates that.
func (c *Client) mappingTarget(ctx context.Context, hostName, hostGroupName string) (string, string, error) {
	if hostName != "" {
		h, err := c.getHost(ctx, hostName)
		if err != nil {
			return "", "", err
		}
		return h.ID, "host=" + hostName, validateReference("host", h.ID)
	}
	g, err := c.getHostGroup(ctx, hostGroupName)
	if err != nil {
		return "", "", err
	}
	return g.ID, "host group=" + hostGroupName, validateReference("host group", g.ID)
}

func (c *Client) CreateVolumeMapping(ctx context.Context, volumeName, hostName, hostGroupName string, lun *int) error {
	vol, err := c.getVolume(ctx, volumeName)
	if err != nil {
		return err
	}
	targetID, _, err := c.mappingTarget(ctx, hostName, hostGroupName)
	if err != nil {
		return err
	}
	mapping := eseries.VolumeMappingCreate{MappableObjectID: vol.ID, TargetID: targetID, LUN: lun}
	return c.send(ctx, http.MethodPost, "/volume-mappings", nil, mapping, nil)
}

func (c *Client) DeleteVolumeMapping(ctx context.Context, volumeName, hostName, hostGroupName string) error {
	vol, err := c.getVolume(ctx, volumeName)
	if err != nil {
		return err
	}
	targetID, target, err := c.mappingTarget(ctx, hostName, hostGroupName)
	if err != nil {
		return err
	}

	var mappings []eseries.LUNMapping
	if err := c.getJSON(ctx, "/volume-mappings", &mappings); err != nil {
		return err
	}
	var matches []eseries.LUNMapping
	for _, m := range mappings {
		if m.VolumeRef == vol.ID && m.MapRef == targetID {
			matches = append(matches, m)
		}
	}
	if len(matches) == 0 {
		return fmt.Errorf("failed to find volume mapping for volume=%s %s because it does not exist", volumeName, target)
	}
	if len(matches) != 1 {
		return fmt.Errorf("failed to find volume mapping for volume=%s %s because there are %d matching records", volumeName, target, len(matches))
	}

	if err := validateReference("volume mapping", matches[0].ID); err != nil {
		return err
	}
	return c.send(ctx, http.MethodDelete, "/volume-mappings/"+url.PathEscape(matches[0].ID), nil, nil, nil)
}
