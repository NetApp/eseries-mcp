// © 2026 NetApp Inc., and its contributors

package server

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/netapp/eseries-mcp/eseries"
	"github.com/netapp/eseries-mcp/rest"
	"github.com/netapp/eseries-mcp/tool"
)

// raidLevels maps the RAID level names accepted by the tools to the API's raidLevel values.
var raidLevels = map[string]string{
	"raid0":        "raid0",
	"raid1":        "raid1",
	"raid10":       "raid1",
	"raid5":        "raid5",
	"raid6":        "raid6",
	"ddp":          "raidDiskPool",
	"diskpool":     "raidDiskPool",
	"raiddiskpool": "raidDiskPool",
}

func (a *App) CreateStoragePool(ctx context.Context, _ *mcp.CallToolRequest, parameters tool.StoragePoolCreate) (*mcp.CallToolResult, any, error) {
	if !a.locks.TryLock(parameters.System) {
		return errorResult(lockBusy(parameters.System)), nil, nil
	}
	defer a.locks.Unlock(parameters.System)

	poolCreate, err := newCreateStoragePool(parameters)
	if err != nil {
		return nil, nil, err
	}

	client, err := a.getClient(ctx, parameters.System)
	if err != nil {
		return errorResult(err), nil, err
	}

	if len(poolCreate.DiskDriveIDs) == 0 {
		poolCreate.DiskDriveIDs, err = pickDrives(ctx, client, poolCreate.RaidLevel, parameters.DriveCount, parameters.MediaType)
		if err != nil {
			return errorResult(err), nil, err
		}
	}

	if err := client.CreateStoragePool(ctx, poolCreate); err != nil {
		return errorResult(err), nil, err
	}

	return &mcp.CallToolResult{
		Content: []mcp.Content{
			&mcp.TextContent{Text: "storage pool created successfully"},
		},
	}, nil, nil
}

func (a *App) ModifyStoragePool(ctx context.Context, _ *mcp.CallToolRequest, parameters tool.StoragePoolModify) (*mcp.CallToolResult, any, error) {
	if !a.locks.TryLock(parameters.System) {
		return errorResult(lockBusy(parameters.System)), nil, nil
	}
	defer a.locks.Unlock(parameters.System)

	if err := requireName("storage pool", parameters.Name); err != nil {
		return nil, nil, err
	}

	switch parameters.Operation {
	case "update":
		update, err := newUpdateStoragePool(parameters.StoragePoolUpdate)
		if err != nil {
			return nil, nil, err
		}
		client, err := a.getClient(ctx, parameters.System)
		if err != nil {
			return errorResult(err), nil, err
		}
		if err := client.UpdateStoragePool(ctx, parameters.Name, update); err != nil {
			return errorResult(err), nil, err
		}
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: "storage pool updated successfully"}}}, nil, nil
	case "delete":
		client, err := a.getClient(ctx, parameters.System)
		if err != nil {
			return errorResult(err), nil, err
		}
		if err := client.DeleteStoragePool(ctx, parameters.Name, parameters.DeleteVolumes); err != nil {
			return errorResult(err), nil, err
		}
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: "storage pool deleted successfully"}}}, nil, nil
	default:
		return errorResult(unsupportedOperation(parameters.Operation)), nil, nil
	}
}

// newCreateStoragePool validates the customer provided arguments and converts them into
// the corresponding E-Series object ready to use via the REST API
func newCreateStoragePool(in tool.StoragePoolCreate) (eseries.StoragePoolCreate, error) {
	out := eseries.StoragePoolCreate{}
	if err := requireName("storage pool", in.Name); err != nil {
		return out, err
	}
	if in.RaidLevel == "" {
		return out, errors.New("RAID level is required")
	}
	level, ok := raidLevels[strings.ToLower(in.RaidLevel)]
	if !ok {
		return out, fmt.Errorf("unsupported raid_level %q; supported values: raid0, raid1, raid5, raid6, ddp", in.RaidLevel)
	}
	switch {
	case len(in.DriveIDs) > 0 && in.DriveCount > 0:
		return out, errors.New("only one of drive_ids or drive_count may be set")
	case len(in.DriveIDs) == 0 && in.DriveCount <= 0:
		return out, errors.New("one of drive_ids or drive_count is required")
	}
	if in.MediaType != "" {
		if len(in.DriveIDs) > 0 {
			return out, errors.New("drive_media_type can only be used with drive_count")
		}
		if m := strings.ToLower(in.MediaType); m != "hdd" && m != "ssd" {
			return out, fmt.Errorf("unsupported drive_media_type %q; supported values: hdd, ssd", in.MediaType)
		}
	}

	out.Name = in.Name
	out.RaidLevel = level
	out.DiskDriveIDs = in.DriveIDs
	return out, nil
}

func newUpdateStoragePool(in tool.StoragePoolUpdate) (eseries.StoragePoolUpdate, error) {
	out := eseries.StoragePoolUpdate{}
	if in.NewName == "" {
		return out, errors.New("at least one updatable field must be provided: new_pool_name")
	}
	if err := validateName(in.NewName); err != nil {
		return out, err
	}
	out.Name = in.NewName
	return out, nil
}

// pickDrives returns the drives of the first candidate the storage system offers for a pool of
// count drives at the given RAID level.
func pickDrives(ctx context.Context, client *rest.Client, raidLevel string, count int, mediaType string) ([]string, error) {
	req := eseries.StoragePoolCandidateRequest{RaidLevels: []string{raidLevel}}
	if mediaType != "" {
		req.DriveMediaTypes = []string{strings.ToLower(mediaType)}
	}
	candidates, err := client.StoragePoolCandidates(ctx, req)
	if err != nil {
		return nil, fmt.Errorf("failed to get storage pool candidates: %w", err)
	}
	var counts []int
	for _, c := range candidates {
		if c.DriveCount == count && len(c.DriveIDs) == count {
			return c.DriveIDs, nil
		}
		if !slices.Contains(counts, c.DriveCount) {
			counts = append(counts, c.DriveCount)
		}
	}
	if len(counts) == 0 {
		return nil, fmt.Errorf("no unassigned drives can form a %s storage pool", raidLevel)
	}
	slices.Sort(counts)
	available := make([]string, 0, len(counts))
	for _, c := range counts {
		available = append(available, strconv.Itoa(c))
	}
	return nil, fmt.Errorf("no %s storage pool candidate with %d drives; possible drive counts: %s", raidLevel, count, strings.Join(available, ", "))
}
