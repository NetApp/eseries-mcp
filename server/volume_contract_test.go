// © 2026 NetApp Inc., and its contributors

package server

import (
	"net/http"
	"strings"
	"testing"
)

const expandedVolumeResp = `[{"id":"vol-1","label":"mcptest_vol","capacity":"2147483648"}]`

func TestVolumeContract(t *testing.T) {
	runContractCases(t, []contractCase{
		{
			name: "create volume with defaults",
			tool: "create_volume",
			args: args("pool_name", "mcptest_pool", "volume_name", "mcptest_vol", "size", "1GB"),
			eseries: []exchange{
				systemsGET(),
				list("/storage-pools", poolsResp),
				{method: http.MethodPost, path: sysPath + "/volumes",
					body: `{"poolId":"pool-1","name":"mcptest_vol","sizeUnit":"bytes","size":"1073741824","segSize":128}`,
					resp: `{"id":"vol-1","label":"mcptest_vol"}`},
			},
			wantText: "volume created successfully",
		},
		{
			name: "create volume with segment size and data assurance",
			tool: "create_volume",
			args: args("pool_name", "mcptest_pool", "volume_name", "mcptest_vol", "size", "100M", "segment_size_kb", 256, "data_assurance_enabled", true),
			eseries: []exchange{
				systemsGET(),
				list("/storage-pools", poolsResp),
				{method: http.MethodPost, path: sysPath + "/volumes",
					body: `{"poolId":"pool-1","name":"mcptest_vol","sizeUnit":"bytes","size":"104857600","segSize":256,"dataAssuranceEnabled":true}`},
			},
			wantText: "volume created successfully",
		},
		{
			name: "create volume in missing pool",
			tool: "create_volume",
			args: args("pool_name", "nope", "volume_name", "mcptest_vol", "size", "1GB"),
			eseries: []exchange{
				systemsGET(),
				list("/storage-pools", poolsResp),
			},
			wantText: "failed to get storage pool=nope because it does not exist",
			wantErr:  true,
		},
		{
			name: "create volume surfaces E-Series error",
			tool: "create_volume",
			args: args("pool_name", "mcptest_pool", "volume_name", "mcptest_vol", "size", "1TB"),
			eseries: []exchange{
				systemsGET(),
				list("/storage-pools", poolsResp),
				{method: http.MethodPost, path: sysPath + "/volumes",
					body:   `{"poolId":"pool-1","name":"mcptest_vol","sizeUnit":"bytes","size":"1099511627776","segSize":128}`,
					status: http.StatusUnprocessableEntity, resp: systemErr("Insufficient free capacity.", "insufficientCapacity")},
			},
			wantText: "message: Insufficient free capacity. code: insufficientCapacity",
			wantErr:  true,
		},
		{
			name:     "create volume with invalid size is rejected without calling E-Series",
			tool:     "create_volume",
			args:     args("pool_name", "mcptest_pool", "volume_name", "mcptest_vol", "size", "10PB"),
			wantText: "invalid size",
			wantErr:  true,
		},
		{
			name:     "create volume with unsupported segment size is rejected",
			tool:     "create_volume",
			args:     args("pool_name", "mcptest_pool", "volume_name", "mcptest_vol", "size", "1GB", "segment_size_kb", 100),
			wantText: "unsupported segment_size_kb 100",
			wantErr:  true,
		},
		{
			name:     "create volume without size is rejected",
			tool:     "create_volume",
			args:     args("pool_name", "mcptest_pool", "volume_name", "mcptest_vol"),
			wantText: `missing properties: ["size"]`,
			wantErr:  true,
		},
		{
			name: "rename and expand volume",
			tool: "modify_volume",
			args: args("volume_name", "mcptest_vol", "operation", "update", "volume_update", map[string]any{"new_volume_name": "mcptest_vol2", "size": "2GB"}),
			eseries: []exchange{
				systemsGET(),
				list("/volumes", volumesResp),
				{method: http.MethodPost, path: sysPath + "/volumes/vol-1/expand", body: `{"sizeUnit":"bytes","expansionSize":"2147483648"}`},
				list("/volumes", expandedVolumeResp),
				{method: http.MethodPost, path: sysPath + "/volumes/vol-1", body: `{"name":"mcptest_vol2"}`},
			},
			wantText: "volume updated successfully",
		},
		{
			name: "refused expansion leaves the volume unchanged",
			tool: "modify_volume",
			args: args("volume_name", "mcptest_vol", "operation", "update", "volume_update", map[string]any{"new_volume_name": "mcptest_vol2", "size": "2GB"}),
			eseries: []exchange{
				systemsGET(),
				list("/volumes", volumesResp),
				{method: http.MethodPost, path: sysPath + "/volumes/vol-1/expand", body: `{"sizeUnit":"bytes","expansionSize":"2147483648"}`,
					status: http.StatusUnprocessableEntity, resp: systemErr("The operation cannot complete because a volume initialization is in progress.", "21")},
			},
			wantText: "message: The operation cannot complete because a volume initialization is in progress. code: 21",
			wantErr:  true,
		},
		{
			name: "failed rename after expansion is reported as partial",
			tool: "modify_volume",
			args: args("volume_name", "mcptest_vol", "operation", "update", "volume_update", map[string]any{"new_volume_name": "mcptest_vol2", "size": "2GB"}),
			eseries: []exchange{
				systemsGET(),
				list("/volumes", volumesResp),
				{method: http.MethodPost, path: sysPath + "/volumes/vol-1/expand", body: `{"sizeUnit":"bytes","expansionSize":"2147483648"}`},
				list("/volumes", expandedVolumeResp),
				{method: http.MethodPost, path: sysPath + "/volumes/vol-1", body: `{"name":"mcptest_vol2"}`,
					status: http.StatusUnprocessableEntity, resp: systemErr("The label is already in use.", "duplicateLabel")},
			},
			wantText: "volume=mcptest_vol was expanded, but the rename did not complete as expected",
			wantErr:  true,
		},
		{
			name: "accepted expansion is not called complete or followed by a rename",
			tool: "modify_volume",
			args: args("volume_name", "mcptest_vol", "operation", "update", "volume_update", map[string]any{"new_volume_name": "mcptest_vol2", "size": "2GB"}),
			eseries: []exchange{
				systemsGET(),
				list("/volumes", volumesResp),
				{method: http.MethodPost, path: sysPath + "/volumes/vol-1/expand", body: `{"sizeUnit":"bytes","expansionSize":"2147483648"}`,
					status: http.StatusAccepted},
			},
			wantText: "accepted the request but completion is unconfirmed",
			wantErr:  true,
		},
		{
			name: "successful response with original capacity leaves rename pending",
			tool: "modify_volume",
			args: args("volume_name", "mcptest_vol", "operation", "update", "volume_update", map[string]any{"new_volume_name": "mcptest_vol2", "size": "2GB"}),
			eseries: []exchange{
				systemsGET(),
				list("/volumes", volumesResp),
				{method: http.MethodPost, path: sysPath + "/volumes/vol-1/expand", body: `{"sizeUnit":"bytes","expansionSize":"2147483648"}`},
				list("/volumes", volumesResp),
			},
			wantText: "requested size is unconfirmed",
			wantErr:  true,
		},
		{
			name: "shrinking a volume is rejected",
			tool: "modify_volume",
			args: args("volume_name", "mcptest_vol", "operation", "update", "volume_update", map[string]any{"size": "512MB"}),
			eseries: []exchange{
				systemsGET(),
				list("/volumes", volumesResp),
			},
			wantText: "volume=mcptest_vol can only be expanded; requested size 536870912 bytes is not larger than its current size 1073741824 bytes",
			wantErr:  true,
		},
		{
			name:     "update without fields is rejected",
			tool:     "modify_volume",
			args:     args("volume_name", "mcptest_vol", "operation", "update"),
			wantText: "at least one updatable field must be provided: new_volume_name or size",
			wantErr:  true,
		},
		{
			name: "delete volume",
			tool: "modify_volume",
			args: args("volume_name", "mcptest_vol", "operation", "delete"),
			eseries: []exchange{
				systemsGET(),
				list("/volumes", volumesResp),
				{method: http.MethodDelete, path: sysPath + "/volumes/vol-1", status: http.StatusNoContent},
			},
			wantText: "volume deleted successfully\nDeleted volume: \"mcptest_vol\"",
		},
		{
			name: "delete mapped volume is refused",
			tool: "modify_volume",
			args: args("volume_name", "mcptest_mapped", "operation", "delete"),
			eseries: []exchange{
				systemsGET(),
				list("/volumes", volumesResp),
			},
			wantText: "volume=mcptest_mapped is mapped to a host or host group",
			wantErr:  true,
		},
		{
			name: "delete mapped volume when allowed",
			tool: "modify_volume",
			args: args("volume_name", "mcptest_mapped", "operation", "delete", "allow_delete_while_mapped", true),
			eseries: []exchange{
				systemsGET(),
				list("/volumes", volumesResp),
				{method: http.MethodDelete, path: sysPath + "/volumes/vol-2", status: http.StatusNoContent},
			},
			wantText: "volume deleted successfully\nDeleted volume: \"mcptest_mapped\"",
		},
		{
			name: "delete missing volume",
			tool: "modify_volume",
			args: args("volume_name", "nope", "operation", "delete"),
			eseries: []exchange{
				systemsGET(),
				list("/volumes", volumesResp),
			},
			wantText: "failed to get volume=nope because it does not exist",
			wantErr:  true,
		},
	})
}

func TestVolumeRetryFinishesRenameWithoutReplayingExpansion(t *testing.T) {
	input := args("volume_name", "mcptest_vol", "operation", "update", "volume_update", map[string]any{"new_volume_name": "mcptest_vol2", "size": "2GB"})
	for _, tt := range []struct {
		name, want string
		initial    []exchange
	}{
		{
			name: "rename rejected after confirmed expansion",
			want: "was expanded",
			initial: []exchange{
				{method: http.MethodPost, path: sysPath + "/volumes/vol-1/expand", body: `{"sizeUnit":"bytes","expansionSize":"2147483648"}`},
				list("/volumes", expandedVolumeResp),
				{method: http.MethodPost, path: sysPath + "/volumes/vol-1", body: `{"name":"mcptest_vol2"}`,
					status: http.StatusUnprocessableEntity, resp: systemErr("The label is already in use.", "duplicateLabel")},
			},
		},
		{
			name: "expansion response lost",
			want: "outcome is unknown",
			initial: []exchange{
				{method: http.MethodPost, path: sysPath + "/volumes/vol-1/expand", body: `{"sizeUnit":"bytes","expansionSize":"2147483648"}`,
					disconnect: true},
			},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			steps := append([]exchange{systemsGET(), list("/volumes", volumesResp)}, tt.initial...)
			steps = append(steps, list("/volumes", expandedVolumeResp),
				exchange{method: http.MethodPost, path: sysPath + "/volumes/vol-1", body: `{"name":"mcptest_vol2"}`})
			cs := newContractSession(t, steps)
			if text, isErr := callTool(t, cs, "modify_volume", input); !isErr || !strings.Contains(text, tt.want) {
				t.Fatalf("first call = %q, error=%t; want failure containing %q", text, isErr, tt.want)
			}
			if text, isErr := callTool(t, cs, "modify_volume", input); isErr || text != "volume updated successfully" {
				t.Fatalf("retry = %q, error=%t; want successful rename", text, isErr)
			}
		})
	}
}
