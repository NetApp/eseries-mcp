// © 2026 NetApp Inc., and its contributors

package server

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/netapp/eseries-mcp/eseries"
	"github.com/netapp/eseries-mcp/tool"
)

const defaultSegmentSizeKB = 128

var segmentSizesKB = []int{8, 16, 32, 64, 128, 256, 512}

func (a *App) CreateVolume(ctx context.Context, _ *mcp.CallToolRequest, parameters tool.VolumeCreate) (*mcp.CallToolResult, any, error) {
	if !a.locks.TryLock(parameters.System) {
		return errorResult(lockBusy(parameters.System)), nil, nil
	}
	defer a.locks.Unlock(parameters.System)

	volumeCreate, err := newCreateVolume(parameters)
	if err != nil {
		return nil, nil, err
	}

	client, err := a.getClient(ctx, parameters.System)
	if err != nil {
		return errorResult(err), nil, err
	}

	if err := client.CreateVolume(ctx, parameters.Pool, volumeCreate); err != nil {
		return errorResult(err), nil, err
	}

	return &mcp.CallToolResult{
		Content: []mcp.Content{
			&mcp.TextContent{Text: "volume created successfully"},
		},
	}, nil, nil
}

func (a *App) ModifyVolume(ctx context.Context, _ *mcp.CallToolRequest, parameters tool.VolumeModify) (*mcp.CallToolResult, any, error) {
	if !a.locks.TryLock(parameters.System) {
		return errorResult(lockBusy(parameters.System)), nil, nil
	}
	defer a.locks.Unlock(parameters.System)

	if err := requireName("volume", parameters.Name); err != nil {
		return nil, nil, err
	}

	switch parameters.Operation {
	case "update":
		newName, newSize, err := newUpdateVolume(parameters.VolumeUpdate)
		if err != nil {
			return nil, nil, err
		}
		client, err := a.getClient(ctx, parameters.System)
		if err != nil {
			return errorResult(err), nil, err
		}
		if err := client.UpdateVolume(ctx, parameters.Name, newName, newSize); err != nil {
			return errorResult(err), nil, err
		}
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: "volume updated successfully"}}}, nil, nil
	case "delete":
		client, err := a.getClient(ctx, parameters.System)
		if err != nil {
			return errorResult(err), nil, err
		}
		if err := client.DeleteVolume(ctx, parameters.Name, parameters.AllowDeleteWhileMapped); err != nil {
			return errorResult(err), nil, err
		}
		return &mcp.CallToolResult{Content: []mcp.Content{
			&mcp.TextContent{Text: "volume deleted successfully"},
			&mcp.TextContent{Text: fmt.Sprintf("\nDeleted volume: %q", parameters.Name)},
		}}, nil, nil
	default:
		return errorResult(unsupportedOperation(parameters.Operation)), nil, nil
	}
}

// newCreateVolume validates the customer provided arguments and converts them into
// the corresponding E-Series object ready to use via the REST API
func newCreateVolume(in tool.VolumeCreate) (eseries.VolumeCreate, error) {
	out := eseries.VolumeCreate{}
	if err := requireName("storage pool", in.Pool); err != nil {
		return out, err
	}
	if err := requireName("volume", in.Name); err != nil {
		return out, err
	}
	if in.Size == "" {
		return out, errors.New("volume size is required")
	}
	size, err := parseSize(in.Size)
	if err != nil {
		return out, fmt.Errorf("invalid size: %w", err)
	}
	if size <= 0 {
		return out, fmt.Errorf("invalid size: %s must be greater than zero", in.Size)
	}

	segSize := in.SegmentSizeKB
	if segSize == 0 {
		segSize = defaultSegmentSizeKB
	}
	if !slices.Contains(segmentSizesKB, segSize) {
		return out, fmt.Errorf("unsupported segment_size_kb %d; supported values: 8, 16, 32, 64, 128, 256, 512", segSize)
	}

	out.Name = in.Name
	out.SizeUnit = "bytes"
	out.Size = strconv.FormatInt(size, 10)
	out.SegSize = segSize
	out.DataAssuranceEnabled = in.DataAssurance
	return out, nil
}

// newUpdateVolume validates the update arguments and returns the new name and the new size in
// bytes (zero when unchanged).
func newUpdateVolume(in tool.VolumeUpdate) (string, int64, error) {
	if in.NewName == "" && in.Size == "" {
		return "", 0, errors.New("at least one updatable field must be provided: new_volume_name or size")
	}
	if in.NewName != "" {
		if err := validateName(in.NewName); err != nil {
			return "", 0, err
		}
	}
	var size int64
	if in.Size != "" {
		var err error
		size, err = parseSize(in.Size)
		if err != nil {
			return "", 0, fmt.Errorf("invalid size: %w", err)
		}
		if size <= 0 {
			return "", 0, fmt.Errorf("invalid size: %s must be greater than zero", in.Size)
		}
	}
	return in.NewName, size, nil
}
