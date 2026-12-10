// © 2026 NetApp Inc., and its contributors

package server

import (
	"net/http"
	"testing"
)

func TestStoragePoolContract(t *testing.T) {
	runContractCases(t, []contractCase{
		{
			name: "create volume group with explicit drives",
			tool: "create_storage_pool",
			args: args("pool_name", "mcptest_pool", "raid_level", "RAID1", "drive_ids", []any{"d1", "d2"}),
			eseries: []exchange{
				systemsGET(),
				{method: http.MethodPost, path: sysPath + "/storage-pools", body: `{"name":"mcptest_pool","raidLevel":"raid1","diskDriveIds":["d1","d2"]}`,
					resp: `{"id":"pool-1","label":"mcptest_pool"}`},
			},
			wantText: "storage pool created successfully",
		},
		{
			name: "create disk pool picks drives from candidates",
			tool: "create_storage_pool",
			args: args("pool_name", "mcptest_ddp", "raid_level", "ddp", "drive_count", 11, "drive_media_type", "SSD"),
			eseries: []exchange{
				systemsGET(),
				{method: http.MethodPost, path: sysPath + "/storage-pools/candidates", body: `{"raidLevels":["raidDiskPool"],"driveMediaTypes":["ssd"]}`,
					resp: `[{"raidLevel":"raidDiskPool","driveCount":12,"driveIds":["a","b","c","d","e","f","g","h","i","j","k","l"]},` +
						`{"raidLevel":"raidDiskPool","driveCount":11,"driveIds":["a","b","c","d","e","f","g","h","i","j","k"]}]`},
				{method: http.MethodPost, path: sysPath + "/storage-pools",
					body: `{"name":"mcptest_ddp","raidLevel":"raidDiskPool","diskDriveIds":["a","b","c","d","e","f","g","h","i","j","k"]}`},
			},
			wantText: "storage pool created successfully",
		},
		{
			name: "create reports possible drive counts",
			tool: "create_storage_pool",
			args: args("pool_name", "mcptest_pool", "raid_level", "raid5", "drive_count", 2),
			eseries: []exchange{
				systemsGET(),
				{method: http.MethodPost, path: sysPath + "/storage-pools/candidates", body: `{"raidLevels":["raid5"]}`,
					resp: `[{"raidLevel":"raid5","driveCount":4,"driveIds":["a","b","c","d"]},{"raidLevel":"raid5","driveCount":3,"driveIds":["a","b","c"]}]`},
			},
			wantText: "no raid5 storage pool candidate with 2 drives; possible drive counts: 3, 4",
			wantErr:  true,
		},
		{
			name: "create with no unassigned drives",
			tool: "create_storage_pool",
			args: args("pool_name", "mcptest_pool", "raid_level", "raid6", "drive_count", 5),
			eseries: []exchange{
				systemsGET(),
				{method: http.MethodPost, path: sysPath + "/storage-pools/candidates", body: `{"raidLevels":["raid6"]}`, resp: `[]`},
			},
			wantText: "no unassigned drives can form a raid6 storage pool",
			wantErr:  true,
		},
		{
			name: "create surfaces E-Series error",
			tool: "create_storage_pool",
			args: args("pool_name", "mcptest_pool", "raid_level", "raid1", "drive_ids", []any{"d1", "d2"}),
			eseries: []exchange{
				systemsGET(),
				{method: http.MethodPost, path: sysPath + "/storage-pools", body: `{"name":"mcptest_pool","raidLevel":"raid1","diskDriveIds":["d1","d2"]}`,
					status: http.StatusUnprocessableEntity, resp: systemErr("The drives are not available.", "driveNotUnassigned")},
			},
			wantText: "message: The drives are not available. code: driveNotUnassigned",
			wantErr:  true,
		},
		{
			name:     "create with unsupported raid level is rejected without calling E-Series",
			tool:     "create_storage_pool",
			args:     args("pool_name", "mcptest_pool", "raid_level", "raid50", "drive_count", 4),
			wantText: `unsupported raid_level "raid50"`,
			wantErr:  true,
		},
		{
			name:     "create with both drive_ids and drive_count is rejected",
			tool:     "create_storage_pool",
			args:     args("pool_name", "mcptest_pool", "raid_level", "raid1", "drive_ids", []any{"d1"}, "drive_count", 2),
			wantText: "only one of drive_ids or drive_count may be set",
			wantErr:  true,
		},
		{
			name:     "create with invalid name is rejected",
			tool:     "create_storage_pool",
			args:     args("pool_name", "bad name", "raid_level", "raid1", "drive_count", 2),
			wantText: "bad name contains an invalid character or is too long",
			wantErr:  true,
		},
		{
			name: "rename storage pool",
			tool: "modify_storage_pool",
			args: args("pool_name", "mcptest_pool", "operation", "update", "pool_update", map[string]any{"new_pool_name": "mcptest_pool2"}),
			eseries: []exchange{
				systemsGET(),
				list("/storage-pools", poolsResp),
				{method: http.MethodPost, path: sysPath + "/storage-pools/pool-1", body: `{"name":"mcptest_pool2"}`},
			},
			wantText: "storage pool updated successfully",
		},
		{
			name:     "update without fields is rejected",
			tool:     "modify_storage_pool",
			args:     args("pool_name", "mcptest_pool", "operation", "update"),
			wantText: "at least one updatable field must be provided: new_pool_name",
			wantErr:  true,
		},
		{
			name: "delete empty storage pool without cascade consent is refused",
			tool: "modify_storage_pool",
			args: args("pool_name", "mcptest_pool", "operation", "delete"),
			eseries: []exchange{
				systemsGET(),
				list("/storage-pools", poolsResp),
				list("/volumes", `[{"id":"v9","label":"other","volumeGroupRef":"pool-2"}]`),
				list("/thin-volumes", `[]`),
			},
			wantText: "appears empty, but delete_volumes=true is required",
			wantErr:  true,
		},
		{
			// The storage system deletes a pool's volumes even with delete-volumes=false.
			name: "delete storage pool with volumes is refused",
			tool: "modify_storage_pool",
			args: args("pool_name", "mcptest_pool", "operation", "delete"),
			eseries: []exchange{
				systemsGET(),
				list("/storage-pools", poolsResp),
				list("/volumes", `[{"id":"vol-1","label":"mcptest_vol","volumeGroupRef":"pool-1"}]`),
				list("/thin-volumes", `[{"id":"tv-1","label":"mcptest_thin","volumeGroupRef":"pool-1"}]`),
			},
			wantText: "storage pool=mcptest_pool has 2 volumes (including thin volumes)",
			wantErr:  true,
		},
		{
			name: "thin-only pool also requires cascade consent",
			tool: "modify_storage_pool",
			args: args("pool_name", "mcptest_pool", "operation", "delete"),
			eseries: []exchange{
				systemsGET(),
				list("/storage-pools", poolsResp),
				list("/volumes", `[]`),
				list("/thin-volumes", `[{"id":"tv-1","label":"mcptest_thin","volumeGroupRef":"pool-1"}]`),
			},
			wantText: "storage pool=mcptest_pool has 1 volumes (including thin volumes)",
			wantErr:  true,
		},
		{
			name: "delete storage pool with its volumes",
			tool: "modify_storage_pool",
			args: args("pool_name", "mcptest_pool", "operation", "delete", "delete_volumes", true),
			eseries: []exchange{
				systemsGET(),
				list("/storage-pools", poolsResp),
				{method: http.MethodDelete, path: sysPath + "/storage-pools/pool-1?delete-volumes=true", status: http.StatusNoContent},
			},
			wantText: "storage pool deleted successfully",
		},
		{
			name: "delete missing storage pool",
			tool: "modify_storage_pool",
			args: args("pool_name", "nope", "operation", "delete"),
			eseries: []exchange{
				systemsGET(),
				list("/storage-pools", poolsResp),
			},
			wantText: "failed to get storage pool=nope because it does not exist",
			wantErr:  true,
		},
		{
			name: "duplicate storage pool labels are ambiguous",
			tool: "modify_storage_pool",
			args: args("pool_name", "dup", "operation", "delete"),
			eseries: []exchange{
				systemsGET(),
				list("/storage-pools", `[{"id":"a","label":"dup"},{"id":"b","label":"dup"}]`),
			},
			wantText: "failed to get storage pool=dup because there are 2 matching records",
			wantErr:  true,
		},
		{
			name:     "unsupported operation",
			tool:     "modify_storage_pool",
			args:     args("pool_name", "mcptest_pool", "operation", "expand"),
			wantText: `unsupported operation "expand"; supported values: update, delete`,
			wantErr:  true,
		},
	})
}
