// © 2026 NetApp Inc., and its contributors

package server

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/netapp/eseries-mcp/eseries"
	"github.com/netapp/eseries-mcp/tool"
)

func (a *App) CreateSnapshotGroup(ctx context.Context, _ *mcp.CallToolRequest, parameters tool.SnapshotGroupCreate) (*mcp.CallToolResult, any, error) {
	if !a.locks.TryLock(parameters.System) {
		return errorResult(lockBusy(parameters.System)), nil, nil
	}
	defer a.locks.Unlock(parameters.System)

	groupCreate, err := newCreateSnapshotGroup(parameters)
	if err != nil {
		return nil, nil, err
	}

	client, err := a.getClient(ctx, parameters.System)
	if err != nil {
		return errorResult(err), nil, err
	}

	if err := client.CreateSnapshotGroup(ctx, parameters.Volume, parameters.RepositoryPool, groupCreate); err != nil {
		return errorResult(err), nil, err
	}

	return &mcp.CallToolResult{
		Content: []mcp.Content{
			&mcp.TextContent{Text: "snapshot group created successfully"},
		},
	}, nil, nil
}

func (a *App) ModifySnapshotGroup(ctx context.Context, _ *mcp.CallToolRequest, parameters tool.SnapshotGroupModify) (*mcp.CallToolResult, any, error) {
	if !a.locks.TryLock(parameters.System) {
		return errorResult(lockBusy(parameters.System)), nil, nil
	}
	defer a.locks.Unlock(parameters.System)

	if err := requireName("snapshot group", parameters.Name); err != nil {
		return nil, nil, err
	}

	switch parameters.Operation {
	case "update":
		update, err := newUpdateSnapshotGroup(parameters.SnapshotGroupUpdate)
		if err != nil {
			return nil, nil, err
		}
		client, err := a.getClient(ctx, parameters.System)
		if err != nil {
			return errorResult(err), nil, err
		}
		if err := client.UpdateSnapshotGroup(ctx, parameters.Name, update); err != nil {
			return errorResult(err), nil, err
		}
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: "snapshot group updated successfully"}}}, nil, nil
	case "delete":
		client, err := a.getClient(ctx, parameters.System)
		if err != nil {
			return errorResult(err), nil, err
		}
		if err := client.DeleteSnapshotGroup(ctx, parameters.Name); err != nil {
			return errorResult(err), nil, err
		}
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: "snapshot group deleted successfully"}}}, nil, nil
	default:
		return errorResult(unsupportedOperation(parameters.Operation)), nil, nil
	}
}

func (a *App) CreateSnapshot(ctx context.Context, _ *mcp.CallToolRequest, parameters tool.SnapshotCreate) (*mcp.CallToolResult, any, error) {
	if !a.locks.TryLock(parameters.System) {
		return errorResult(lockBusy(parameters.System)), nil, nil
	}
	defer a.locks.Unlock(parameters.System)

	if err := requireName("snapshot group", parameters.SnapshotGroup); err != nil {
		return nil, nil, err
	}

	client, err := a.getClient(ctx, parameters.System)
	if err != nil {
		return errorResult(err), nil, err
	}

	snap, err := client.CreateSnapshot(ctx, parameters.SnapshotGroup)
	if err != nil {
		return errorResult(err), nil, err
	}

	text := "snapshot created successfully"
	if snap.PitSequenceNumber != "" {
		text += " with sequence number " + snap.PitSequenceNumber
	}
	return &mcp.CallToolResult{
		Content: []mcp.Content{
			&mcp.TextContent{Text: text},
		},
	}, nil, nil
}

func (a *App) DeleteSnapshot(ctx context.Context, _ *mcp.CallToolRequest, parameters tool.SnapshotDelete) (*mcp.CallToolResult, any, error) {
	if !a.locks.TryLock(parameters.System) {
		return errorResult(lockBusy(parameters.System)), nil, nil
	}
	defer a.locks.Unlock(parameters.System)

	if err := requireName("snapshot group", parameters.SnapshotGroup); err != nil {
		return nil, nil, err
	}
	if parameters.SequenceNumber == "" {
		return nil, nil, errors.New("snapshot sequence number is required")
	}
	sequence, err := strconv.ParseUint(parameters.SequenceNumber, 10, 64)
	if err != nil {
		return nil, nil, fmt.Errorf("invalid sequence_number %q: must be a non-negative integer", parameters.SequenceNumber)
	}

	client, err := a.getClient(ctx, parameters.System)
	if err != nil {
		return errorResult(err), nil, err
	}

	sequenceNumber := strconv.FormatUint(sequence, 10)
	if err := client.DeleteSnapshot(ctx, parameters.SnapshotGroup, sequenceNumber); err != nil {
		return errorResult(err), nil, err
	}

	return &mcp.CallToolResult{
		Content: []mcp.Content{
			&mcp.TextContent{Text: fmt.Sprintf("snapshot deleted successfully\nDeleted snapshot: sequence number %s in snapshot group %q", sequenceNumber, parameters.SnapshotGroup)},
		},
	}, nil, nil
}

func validateFullPolicy(policy string) (string, error) {
	if policy == "" {
		return "", nil
	}
	switch p := strings.ToLower(policy); p {
	case "purgepit", "failbasewrites":
		return p, nil
	}
	return "", fmt.Errorf("unsupported full_policy %q; supported values: purgepit, failbasewrites", policy)
}

func validatePercent(name string, v *int) error {
	if v != nil && (*v < 0 || *v > 100) {
		return fmt.Errorf("invalid %s %d: must be between 0 and 100", name, *v)
	}
	return nil
}

// newCreateSnapshotGroup validates the customer provided arguments and converts them into
// the corresponding E-Series object ready to use via the REST API
func newCreateSnapshotGroup(in tool.SnapshotGroupCreate) (eseries.SnapshotGroupCreate, error) {
	out := eseries.SnapshotGroupCreate{}
	if err := requireName("snapshot group", in.Name); err != nil {
		return out, err
	}
	if err := requireName("volume", in.Volume); err != nil {
		return out, err
	}
	if in.RepositoryPool != "" {
		if err := validateName(in.RepositoryPool); err != nil {
			return out, err
		}
	}
	if in.RepositoryPercentage != nil && (*in.RepositoryPercentage <= 0 || *in.RepositoryPercentage > 100) {
		return out, fmt.Errorf("invalid repository_percentage %v: must be greater than 0 and at most 100", *in.RepositoryPercentage)
	}
	if err := validatePercent("warning_threshold", in.WarningThreshold); err != nil {
		return out, err
	}
	if in.AutoDeleteLimit != nil && *in.AutoDeleteLimit < 0 {
		return out, fmt.Errorf("invalid auto_delete_limit %d: must not be negative", *in.AutoDeleteLimit)
	}
	policy, err := validateFullPolicy(in.FullPolicy)
	if err != nil {
		return out, err
	}

	out.Name = in.Name
	out.RepositoryPercentage = in.RepositoryPercentage
	out.WarningThreshold = in.WarningThreshold
	out.AutoDeleteLimit = in.AutoDeleteLimit
	out.FullPolicy = policy
	return out, nil
}

func newUpdateSnapshotGroup(in tool.SnapshotGroupUpdate) (eseries.SnapshotGroupUpdate, error) {
	out := eseries.SnapshotGroupUpdate{}
	if in.NewName == "" && in.WarningThreshold == nil && in.AutoDeleteLimit == nil && in.FullPolicy == "" {
		return out, errors.New("at least one updatable field must be provided: new_snapshot_group_name, warning_threshold, auto_delete_limit or full_policy")
	}
	if in.NewName != "" {
		if err := validateName(in.NewName); err != nil {
			return out, err
		}
	}
	if err := validatePercent("warning_threshold", in.WarningThreshold); err != nil {
		return out, err
	}
	if in.AutoDeleteLimit != nil && *in.AutoDeleteLimit < 0 {
		return out, fmt.Errorf("invalid auto_delete_limit %d: must not be negative", *in.AutoDeleteLimit)
	}
	policy, err := validateFullPolicy(in.FullPolicy)
	if err != nil {
		return out, err
	}
	out.Name = in.NewName
	out.WarningThreshold = in.WarningThreshold
	out.AutoDeleteLimit = in.AutoDeleteLimit
	out.FullPolicy = policy
	return out, nil
}
