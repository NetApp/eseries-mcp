// © 2026 NetApp Inc., and its contributors

package server

import (
	"net/http"
	"testing"
)

func TestVolumeMappingContract(t *testing.T) {
	const mappingsResp = `[{"id":"map-1","lun":1,"volumeRef":"vol-1","mapRef":"host-1","type":"all"},` +
		`{"id":"map-2","lun":2,"volumeRef":"vol-1","mapRef":"hg-1","type":"all"}]`
	runContractCases(t, []contractCase{
		{
			name: "map volume to host with storage-assigned LUN",
			tool: "create_volume_mapping",
			args: args("volume_name", "mcptest_vol", "host_name", "mcptest_host"),
			eseries: []exchange{
				systemsGET(),
				list("/volumes", volumesResp),
				list("/hosts", hostsResp),
				{method: http.MethodPost, path: sysPath + "/volume-mappings", body: `{"mappableObjectId":"vol-1","targetId":"host-1"}`,
					resp: `{"id":"map-1","lun":1}`},
			},
			wantText: "volume mapping created successfully",
		},
		{
			name: "map volume to host group with LUN 0",
			tool: "create_volume_mapping",
			args: args("volume_name", "mcptest_vol", "host_group_name", "mcptest_hg", "lun", 0),
			eseries: []exchange{
				systemsGET(),
				list("/volumes", volumesResp),
				list("/host-groups", hostGroupsResp),
				{method: http.MethodPost, path: sysPath + "/volume-mappings", body: `{"mappableObjectId":"vol-1","targetId":"hg-1","lun":0}`},
			},
			wantText: "volume mapping created successfully",
		},
		{
			name: "map surfaces E-Series error",
			tool: "create_volume_mapping",
			args: args("volume_name", "mcptest_vol", "host_name", "mcptest_host", "lun", 1),
			eseries: []exchange{
				systemsGET(),
				list("/volumes", volumesResp),
				list("/hosts", hostsResp),
				{method: http.MethodPost, path: sysPath + "/volume-mappings", body: `{"mappableObjectId":"vol-1","targetId":"host-1","lun":1}`,
					status: http.StatusUnprocessableEntity, resp: systemErr("The LUN is already in use.", "lunAlreadyUsed")},
			},
			wantText: "message: The LUN is already in use. code: lunAlreadyUsed",
			wantErr:  true,
		},
		{
			name:     "map requires a target",
			tool:     "create_volume_mapping",
			args:     args("volume_name", "mcptest_vol"),
			wantText: "one of host_name or host_group_name is required",
			wantErr:  true,
		},
		{
			name:     "map rejects both targets",
			tool:     "create_volume_mapping",
			args:     args("volume_name", "mcptest_vol", "host_name", "mcptest_host", "host_group_name", "mcptest_hg"),
			wantText: "only one of host_name or host_group_name may be set",
			wantErr:  true,
		},
		{
			name:     "map rejects LUN out of range",
			tool:     "create_volume_mapping",
			args:     args("volume_name", "mcptest_vol", "host_name", "mcptest_host", "lun", 5000),
			wantText: "invalid lun 5000",
			wantErr:  true,
		},
		{
			name: "unmap volume from host",
			tool: "delete_volume_mapping",
			args: args("volume_name", "mcptest_vol", "host_name", "mcptest_host"),
			eseries: []exchange{
				systemsGET(),
				list("/volumes", volumesResp),
				list("/hosts", hostsResp),
				list("/volume-mappings", mappingsResp),
				{method: http.MethodDelete, path: sysPath + "/volume-mappings/map-1", status: http.StatusNoContent},
			},
			wantText: "volume mapping deleted successfully\nRemoved mapping: volume \"mcptest_vol\" from host \"mcptest_host\"",
		},
		{
			name: "unmap volume from host group",
			tool: "delete_volume_mapping",
			args: args("volume_name", "mcptest_vol", "host_group_name", "mcptest_hg"),
			eseries: []exchange{
				systemsGET(),
				list("/volumes", volumesResp),
				list("/host-groups", hostGroupsResp),
				list("/volume-mappings", mappingsResp),
				{method: http.MethodDelete, path: sysPath + "/volume-mappings/map-2", status: http.StatusNoContent},
			},
			wantText: "volume mapping deleted successfully\nRemoved mapping: volume \"mcptest_vol\" from host group \"mcptest_hg\"",
		},
		{
			name: "unmap missing mapping",
			tool: "delete_volume_mapping",
			args: args("volume_name", "mcptest_vol", "host_name", "mcptest_host2"),
			eseries: []exchange{
				systemsGET(),
				list("/volumes", volumesResp),
				list("/hosts", hostsResp),
				list("/volume-mappings", mappingsResp),
			},
			wantText: "failed to find volume mapping for volume=mcptest_vol host=mcptest_host2 because it does not exist",
			wantErr:  true,
		},
		{
			name: "unmap refuses an absent mapping identifier",
			tool: "delete_volume_mapping",
			args: args("volume_name", "mcptest_vol", "host_name", "mcptest_host"),
			eseries: []exchange{
				systemsGET(), list("/volumes", volumesResp), list("/hosts", hostsResp),
				list("/volume-mappings", `[{"volumeRef":"vol-1","mapRef":"host-1"}]`),
			},
			wantText: "invalid volume mapping identifier",
			wantErr:  true,
		},
		{
			name: "unmap refuses ambiguous records",
			tool: "delete_volume_mapping",
			args: args("volume_name", "mcptest_vol", "host_name", "mcptest_host"),
			eseries: []exchange{
				systemsGET(), list("/volumes", volumesResp), list("/hosts", hostsResp),
				list("/volume-mappings", `[{"id":"map-1","volumeRef":"vol-1","mapRef":"host-1"},{"id":"map-2","volumeRef":"vol-1","mapRef":"host-1"}]`),
			},
			wantText: "2 matching records",
			wantErr:  true,
		},
	})
}
