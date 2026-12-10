// © 2026 NetApp Inc., and its contributors

package server

import (
	"context"
	"errors"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/netapp/eseries-mcp/tool"
)

func (a *App) CreateHostGroup(ctx context.Context, _ *mcp.CallToolRequest, parameters tool.HostGroupCreate) (*mcp.CallToolResult, any, error) {
	if !a.locks.TryLock(parameters.System) {
		return errorResult(lockBusy(parameters.System)), nil, nil
	}
	defer a.locks.Unlock(parameters.System)

	if err := requireName("host group", parameters.Name); err != nil {
		return nil, nil, err
	}
	if err := validateNames(parameters.Hosts); err != nil {
		return nil, nil, err
	}

	client, err := a.getClient(ctx, parameters.System)
	if err != nil {
		return errorResult(err), nil, err
	}

	if err := client.CreateHostGroup(ctx, parameters.Name, parameters.Hosts); err != nil {
		return errorResult(err), nil, err
	}

	return &mcp.CallToolResult{
		Content: []mcp.Content{
			&mcp.TextContent{Text: "host group created successfully"},
		},
	}, nil, nil
}

func (a *App) ModifyHostGroup(ctx context.Context, _ *mcp.CallToolRequest, parameters tool.HostGroupModify) (*mcp.CallToolResult, any, error) {
	if !a.locks.TryLock(parameters.System) {
		return errorResult(lockBusy(parameters.System)), nil, nil
	}
	defer a.locks.Unlock(parameters.System)

	if err := requireName("host group", parameters.Name); err != nil {
		return nil, nil, err
	}

	switch parameters.Operation {
	case "update":
		in := parameters.HostGroupUpdate
		if in.NewName == "" && len(in.AddHosts) == 0 {
			return nil, nil, errors.New("at least one updatable field must be provided: new_host_group_name or add_host_names")
		}
		if in.NewName != "" {
			if err := validateName(in.NewName); err != nil {
				return nil, nil, err
			}
		}
		if err := validateNames(in.AddHosts); err != nil {
			return nil, nil, err
		}
		client, err := a.getClient(ctx, parameters.System)
		if err != nil {
			return errorResult(err), nil, err
		}
		if err := client.UpdateHostGroup(ctx, parameters.Name, in.NewName, in.AddHosts); err != nil {
			return errorResult(err), nil, err
		}
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: "host group updated successfully"}}}, nil, nil
	case "delete":
		client, err := a.getClient(ctx, parameters.System)
		if err != nil {
			return errorResult(err), nil, err
		}
		if err := client.DeleteHostGroup(ctx, parameters.Name); err != nil {
			return errorResult(err), nil, err
		}
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: "host group deleted successfully"}}}, nil, nil
	default:
		return errorResult(unsupportedOperation(parameters.Operation)), nil, nil
	}
}

func validateNames(names []string) error {
	for _, n := range names {
		if err := requireName("host", n); err != nil {
			return err
		}
	}
	return nil
}
