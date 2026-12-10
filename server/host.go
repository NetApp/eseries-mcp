// © 2026 NetApp Inc., and its contributors

package server

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/netapp/eseries-mcp/eseries"
	"github.com/netapp/eseries-mcp/tool"
)

func (a *App) CreateHost(ctx context.Context, _ *mcp.CallToolRequest, parameters tool.HostCreate) (*mcp.CallToolResult, any, error) {
	if !a.locks.TryLock(parameters.System) {
		return errorResult(lockBusy(parameters.System)), nil, nil
	}
	defer a.locks.Unlock(parameters.System)

	hostCreate, err := newCreateHost(parameters)
	if err != nil {
		return nil, nil, err
	}

	client, err := a.getClient(ctx, parameters.System)
	if err != nil {
		return errorResult(err), nil, err
	}

	if parameters.HostType != "" {
		index, err := client.ResolveHostType(ctx, parameters.HostType)
		if err != nil {
			return errorResult(err), nil, err
		}
		hostCreate.HostType = &eseries.HostTypeByIndex{Index: index}
	}

	if err := client.CreateHost(ctx, hostCreate, parameters.HostGroup); err != nil {
		return errorResult(err), nil, err
	}

	return &mcp.CallToolResult{
		Content: []mcp.Content{
			&mcp.TextContent{Text: "host created successfully"},
		},
	}, nil, nil
}

func (a *App) ModifyHost(ctx context.Context, _ *mcp.CallToolRequest, parameters tool.HostModify) (*mcp.CallToolResult, any, error) {
	if !a.locks.TryLock(parameters.System) {
		return errorResult(lockBusy(parameters.System)), nil, nil
	}
	defer a.locks.Unlock(parameters.System)

	if err := requireName("host", parameters.Name); err != nil {
		return nil, nil, err
	}

	switch parameters.Operation {
	case "update":
		update, err := newUpdateHost(parameters.HostUpdate)
		if err != nil {
			return nil, nil, err
		}
		client, err := a.getClient(ctx, parameters.System)
		if err != nil {
			return errorResult(err), nil, err
		}
		if parameters.HostUpdate.HostType != "" {
			index, err := client.ResolveHostType(ctx, parameters.HostUpdate.HostType)
			if err != nil {
				return errorResult(err), nil, err
			}
			update.HostType = &eseries.HostTypeByIndex{Index: index}
		}
		err = client.UpdateHost(ctx, parameters.Name, update, parameters.HostUpdate.HostGroup, parameters.HostUpdate.RemoveFromHostGroup)
		if err != nil {
			return errorResult(err), nil, err
		}
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: "host updated successfully"}}}, nil, nil
	case "delete":
		client, err := a.getClient(ctx, parameters.System)
		if err != nil {
			return errorResult(err), nil, err
		}
		if err := client.DeleteHost(ctx, parameters.Name); err != nil {
			return errorResult(err), nil, err
		}
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: "host deleted successfully"}}}, nil, nil
	default:
		return errorResult(unsupportedOperation(parameters.Operation)), nil, nil
	}
}

func (a *App) AddHostPort(ctx context.Context, _ *mcp.CallToolRequest, parameters tool.HostPortChange) (*mcp.CallToolResult, any, error) {
	if !a.locks.TryLock(parameters.System) {
		return errorResult(lockBusy(parameters.System)), nil, nil
	}
	defer a.locks.Unlock(parameters.System)

	if err := requireName("host", parameters.Host); err != nil {
		return nil, nil, err
	}
	if len(parameters.Ports) == 0 {
		return nil, nil, errors.New("at least one host port is required")
	}
	ports, err := newHostPorts(parameters.Ports)
	if err != nil {
		return nil, nil, err
	}

	client, err := a.getClient(ctx, parameters.System)
	if err != nil {
		return errorResult(err), nil, err
	}

	if err := client.AddHostPorts(ctx, parameters.Host, ports); err != nil {
		return errorResult(err), nil, err
	}

	return &mcp.CallToolResult{
		Content: []mcp.Content{
			&mcp.TextContent{Text: "host port added successfully"},
		},
	}, nil, nil
}

func (a *App) RemoveHostPort(ctx context.Context, _ *mcp.CallToolRequest, parameters tool.HostPortRemove) (*mcp.CallToolResult, any, error) {
	if !a.locks.TryLock(parameters.System) {
		return errorResult(lockBusy(parameters.System)), nil, nil
	}
	defer a.locks.Unlock(parameters.System)

	if err := requireName("host", parameters.Host); err != nil {
		return nil, nil, err
	}
	if len(parameters.Ports) == 0 {
		return nil, nil, errors.New("at least one host port is required")
	}

	client, err := a.getClient(ctx, parameters.System)
	if err != nil {
		return errorResult(err), nil, err
	}

	if err := client.RemoveHostPorts(ctx, parameters.Host, parameters.Ports); err != nil {
		return errorResult(err), nil, err
	}

	return &mcp.CallToolResult{
		Content: []mcp.Content{
			&mcp.TextContent{Text: "host port removed successfully"},
		},
	}, nil, nil
}

// newCreateHost validates the customer provided arguments and converts them into
// the corresponding E-Series object ready to use via the REST API. The host type is
// resolved separately because it needs the storage system's host type list.
func newCreateHost(in tool.HostCreate) (eseries.HostCreate, error) {
	out := eseries.HostCreate{}
	if err := requireName("host", in.Name); err != nil {
		return out, err
	}
	if in.HostGroup != "" {
		if err := validateName(in.HostGroup); err != nil {
			return out, err
		}
	}
	ports, err := newHostPorts(in.Ports)
	if err != nil {
		return out, err
	}
	eseries.DefaultPortLabels(in.Name, ports, 1)

	out.Name = in.Name
	out.Ports = ports
	return out, nil
}

func newUpdateHost(in tool.HostUpdate) (eseries.HostUpdate, error) {
	out := eseries.HostUpdate{}
	if in.NewName == "" && in.HostType == "" && in.HostGroup == "" && !in.RemoveFromHostGroup {
		return out, errors.New("at least one updatable field must be provided: new_host_name, host_type, host_group_name or remove_from_host_group")
	}
	if in.HostGroup != "" && in.RemoveFromHostGroup {
		return out, errors.New("only one of host_group_name or remove_from_host_group may be set")
	}
	if in.NewName != "" {
		if err := validateName(in.NewName); err != nil {
			return out, err
		}
		out.Name = in.NewName
	}
	if in.HostGroup != "" {
		if err := validateName(in.HostGroup); err != nil {
			return out, err
		}
	}
	return out, nil
}

// newHostPorts validates host port types and identifiers. FC and SAS identifiers are sent as
// lowercase hex without separators.
func newHostPorts(in []tool.HostPort) ([]eseries.HostPortCreate, error) {
	if len(in) == 0 {
		return nil, nil
	}
	out := make([]eseries.HostPortCreate, 0, len(in))
	for _, p := range in {
		portType := strings.ToLower(strings.TrimSpace(p.Type))
		id := strings.TrimSpace(p.Port)
		if id == "" {
			return nil, errors.New("host port identifier is required")
		}
		if p.Label != "" {
			if err := validateName(p.Label); err != nil {
				return nil, err
			}
		}
		switch portType {
		case "iscsi":
			lower := strings.ToLower(id)
			if !strings.HasPrefix(lower, "iqn.") && !strings.HasPrefix(lower, "eui.") {
				return nil, fmt.Errorf("invalid iSCSI initiator name %q: must start with iqn. or eui", id)
			}
		case "nvmeof":
			if !strings.HasPrefix(strings.ToLower(id), "nqn.") {
				return nil, fmt.Errorf("invalid NVMe host NQN %q: must start with nqn", id)
			}
		case "fc", "sas":
			id = eseries.NormalizePortID(id)
			if b, err := hex.DecodeString(id); err != nil || len(b) != 8 {
				return nil, fmt.Errorf("invalid %s port identifier %q: must be 16 hexadecimal digits, optionally separated by colons", strings.ToUpper(portType), p.Port)
			}
		case "ib":
		default:
			return nil, fmt.Errorf("unsupported host port type %q; supported values: iscsi, fc, nvmeof, ib, sas", p.Type)
		}
		out = append(out, eseries.HostPortCreate{Type: portType, Port: id, Label: p.Label})
	}
	return out, nil
}
