// © 2026 NetApp Inc., and its contributors

package server

import (
	"net/http"
	"testing"
)

func TestSnapshotGroupContract(t *testing.T) {
	runContractCases(t, []contractCase{
		{
			name: "create snapshot group with defaults",
			tool: "create_snapshot_group",
			args: args("snapshot_group_name", "mcptest_sg", "volume_name", "mcptest_vol"),
			eseries: []exchange{
				systemsGET(),
				list("/volumes", volumesResp),
				{method: http.MethodPost, path: sysPath + "/snapshot-groups", body: `{"baseMappableObjectId":"vol-1","name":"mcptest_sg"}`,
					resp: `{"id":"sg-1","label":"mcptest_sg"}`},
			},
			wantText: "snapshot group created successfully",
		},
		{
			name: "create snapshot group with repository and policy",
			tool: "create_snapshot_group",
			args: args("snapshot_group_name", "mcptest_sg", "volume_name", "mcptest_vol", "repository_pool_name", "mcptest_pool",
				"repository_percentage", 20, "warning_threshold", 75, "auto_delete_limit", 8, "full_policy", "failbasewrites"),
			eseries: []exchange{
				systemsGET(),
				list("/volumes", volumesResp),
				list("/storage-pools", poolsResp),
				{method: http.MethodPost, path: sysPath + "/snapshot-groups",
					body: `{"baseMappableObjectId":"vol-1","name":"mcptest_sg","repositoryPercentage":20,"warningThreshold":75,"autoDeleteLimit":8,"fullPolicy":"failbasewrites","storagePoolId":"pool-1"}`},
			},
			wantText: "snapshot group created successfully",
		},
		{
			name:     "create snapshot group with unsupported full policy is rejected",
			tool:     "create_snapshot_group",
			args:     args("snapshot_group_name", "mcptest_sg", "volume_name", "mcptest_vol", "full_policy", "wrap"),
			wantText: `unsupported full_policy "wrap"; supported values: purgepit, failbasewrites`,
			wantErr:  true,
		},
		{
			name:     "create snapshot group with out of range threshold is rejected",
			tool:     "create_snapshot_group",
			args:     args("snapshot_group_name", "mcptest_sg", "volume_name", "mcptest_vol", "warning_threshold", 150),
			wantText: "invalid warning_threshold 150: must be between 0 and 100",
			wantErr:  true,
		},
		{
			name: "update snapshot group",
			tool: "modify_snapshot_group",
			args: args("snapshot_group_name", "mcptest_sg", "operation", "update",
				"snapshot_group_update", map[string]any{"new_snapshot_group_name": "mcptest_sg2", "auto_delete_limit": 4, "full_policy": "PurgePit"}),
			eseries: []exchange{
				systemsGET(),
				list("/snapshot-groups", snapGroupsResp),
				{method: http.MethodPost, path: sysPath + "/snapshot-groups/sg-1", body: `{"name":"mcptest_sg2","autoDeleteLimit":4,"fullPolicy":"purgepit"}`},
			},
			wantText: "snapshot group updated successfully",
		},
		{
			name:     "update without fields is rejected",
			tool:     "modify_snapshot_group",
			args:     args("snapshot_group_name", "mcptest_sg", "operation", "update"),
			wantText: "at least one updatable field must be provided",
			wantErr:  true,
		},
		{
			name: "delete snapshot group",
			tool: "modify_snapshot_group",
			args: args("snapshot_group_name", "mcptest_sg", "operation", "delete"),
			eseries: []exchange{
				systemsGET(),
				list("/snapshot-groups", snapGroupsResp),
				{method: http.MethodDelete, path: sysPath + "/snapshot-groups/sg-1", status: http.StatusNoContent},
			},
			wantText: "snapshot group deleted successfully",
		},
	})
}

func TestSnapshotContract(t *testing.T) {
	const imagesResp = `[{"id":"pit-1","pitGroupRef":"sg-1","pitSequenceNumber":"1"},{"id":"pit-2","pitGroupRef":"sg-1","pitSequenceNumber":"2"},` +
		`{"id":"pit-3","pitGroupRef":"sg-other","pitSequenceNumber":"1"}]`
	runContractCases(t, []contractCase{
		{
			name: "create snapshot reports its sequence number",
			tool: "create_snapshot",
			args: args("snapshot_group_name", "mcptest_sg"),
			eseries: []exchange{
				systemsGET(),
				list("/snapshot-groups", snapGroupsResp),
				{method: http.MethodPost, path: sysPath + "/snapshot-images", body: `{"groupId":"sg-1"}`,
					resp: `{"id":"pit-3","pitGroupRef":"sg-1","pitSequenceNumber":"3"}`},
			},
			wantText: "snapshot created successfully with sequence number 3",
		},
		{
			name: "create snapshot in missing group",
			tool: "create_snapshot",
			args: args("snapshot_group_name", "nope"),
			eseries: []exchange{
				systemsGET(),
				list("/snapshot-groups", snapGroupsResp),
			},
			wantText: "failed to get snapshot group=nope because it does not exist",
			wantErr:  true,
		},
		{
			name: "delete snapshot by sequence number",
			tool: "delete_snapshot",
			args: args("snapshot_group_name", "mcptest_sg", "sequence_number", "02"),
			eseries: []exchange{
				systemsGET(),
				list("/snapshot-groups", snapGroupsResp),
				list("/snapshot-images", imagesResp),
				{method: http.MethodDelete, path: sysPath + "/snapshot-images/pit-2", status: http.StatusNoContent},
			},
			wantText: "snapshot deleted successfully\nDeleted snapshot: sequence number 2 in snapshot group \"mcptest_sg\"",
		},
		{
			name: "controller deletion failure does not issue a receipt",
			tool: "delete_snapshot",
			args: args("snapshot_group_name", "mcptest_sg", "sequence_number", "2"),
			eseries: []exchange{
				systemsGET(),
				list("/snapshot-groups", snapGroupsResp),
				list("/snapshot-images", imagesResp),
				{method: http.MethodDelete, path: sysPath + "/snapshot-images/pit-2", status: http.StatusConflict,
					resp: systemErr("Cannot delete the requested snapshot.", "operationNotAllowed")},
			},
			wantText: "Cannot delete the requested snapshot.",
			wantErr:  true,
		},
		{
			name: "delete missing snapshot",
			tool: "delete_snapshot",
			args: args("snapshot_group_name", "mcptest_sg", "sequence_number", "9"),
			eseries: []exchange{
				systemsGET(),
				list("/snapshot-groups", snapGroupsResp),
				list("/snapshot-images", imagesResp),
			},
			wantText: "failed to get snapshot with sequence number=9 in snapshot group=mcptest_sg because it does not exist",
			wantErr:  true,
		},
		{
			name: "delete refuses a missing image identifier",
			tool: "delete_snapshot",
			args: args("snapshot_group_name", "mcptest_sg", "sequence_number", "2"),
			eseries: []exchange{
				systemsGET(), list("/snapshot-groups", snapGroupsResp),
				list("/snapshot-images", `[{"pitGroupRef":"sg-1","pitSequenceNumber":"2"}]`),
			},
			wantText: "invalid snapshot image identifier",
			wantErr:  true,
		},
		{
			name: "delete refuses a duplicate normalized sequence in the same group",
			tool: "delete_snapshot",
			args: args("snapshot_group_name", "mcptest_sg", "sequence_number", "2"),
			eseries: []exchange{
				systemsGET(), list("/snapshot-groups", snapGroupsResp),
				list("/snapshot-images", `[{"id":"pit-1","pitGroupRef":"sg-1","pitSequenceNumber":"02"},{"id":"pit-2","pitGroupRef":"sg-1","pitSequenceNumber":"2"}]`),
			},
			wantText: "2 matching records",
			wantErr:  true,
		},
		{
			name:     "delete snapshot with invalid sequence number is rejected",
			tool:     "delete_snapshot",
			args:     args("snapshot_group_name", "mcptest_sg", "sequence_number", "latest"),
			wantText: `invalid sequence_number "latest": must be a non-negative integer`,
			wantErr:  true,
		},
	})
}
