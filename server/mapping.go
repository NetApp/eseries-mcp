// © 2026 NetApp Inc., and its contributors

package server

import (
	"context"
	"fmt"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/netapp/eseries-mcp/tool"
)

// maxLUN is the highest LUN number E-Series accepts for a volume mapping.
const maxLUN = 4095

func (a *App) CreateVolumeMapping(ctx context.Context, _ *mcp.CallToolRequest, parameters tool.VolumeMappingCreate) (*mcp.CallToolResult, any, error) {
	if !a.locks.TryLock(parameters.System) {
		return errorResult(lockBusy(parameters.System)), nil, nil
	}
	defer a.locks.Unlock(parameters.System)

	if err := validateVolumeMapping(parameters.Volume, parameters.Host, parameters.HostGroup); err != nil {
		return nil, nil, err
	}
	if parameters.LUN != nil && (*parameters.LUN < 0 || *parameters.LUN > maxLUN) {
		return nil, nil, fmt.Errorf("invalid lun %d: must be between 0 and %d", *parameters.LUN, maxLUN)
	}

	client, err := a.getClient(ctx, parameters.System)
	if err != nil {
		return errorResult(err), nil, err
	}

	err = client.CreateVolumeMapping(ctx, parameters.Volume, parameters.Host, parameters.HostGroup, parameters.LUN)
	if err != nil {
		return errorResult(err), nil, err
	}

	return &mcp.CallToolResult{
		Content: []mcp.Content{
			&mcp.TextContent{Text: "volume mapping created successfully"},
		},
	}, nil, nil
}

func (a *App) DeleteVolumeMapping(ctx context.Context, _ *mcp.CallToolRequest, parameters tool.VolumeMapping) (*mcp.CallToolResult, any, error) {
	if !a.locks.TryLock(parameters.System) {
		return errorResult(lockBusy(parameters.System)), nil, nil
	}
	defer a.locks.Unlock(parameters.System)

	if err := validateVolumeMapping(parameters.Volume, parameters.Host, parameters.HostGroup); err != nil {
		return nil, nil, err
	}

	client, err := a.getClient(ctx, parameters.System)
	if err != nil {
		return errorResult(err), nil, err
	}

	err = client.DeleteVolumeMapping(ctx, parameters.Volume, parameters.Host, parameters.HostGroup)
	if err != nil {
		return errorResult(err), nil, err
	}

	targetKind, target := "host", parameters.Host
	if parameters.HostGroup != "" {
		targetKind, target = "host group", parameters.HostGroup
	}
	return &mcp.CallToolResult{
		Content: []mcp.Content{
			&mcp.TextContent{Text: "volume mapping deleted successfully"},
			&mcp.TextContent{Text: fmt.Sprintf("\nRemoved mapping: volume %q from %s %q", parameters.Volume, targetKind, target)},
		},
	}, nil, nil
}

func validateVolumeMapping(volume, host, hostGroup string) error {
	if err := requireName("volume", volume); err != nil {
		return err
	}
	if err := validateMappingTarget(host, hostGroup); err != nil {
		return err
	}
	if host != "" {
		return validateName(host)
	}
	return validateName(hostGroup)
}
