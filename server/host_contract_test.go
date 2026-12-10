// © 2026 NetApp Inc., and its contributors

package server

import (
	"net/http"
	"testing"
)

func TestHostContract(t *testing.T) {
	const iqn = "iqn.2024-01.com.example:mcptest"
	runContractCases(t, []contractCase{
		{
			name: "create host with iSCSI port and host type code",
			tool: "create_host",
			args: args("host_name", "mcptest_host", "host_type", "linux", "ports", []any{map[string]any{"type": "iSCSI", "port": iqn}}),
			eseries: []exchange{
				systemsGET(),
				list("/host-types", hostTypesResp),
				{method: http.MethodPost, path: sysPath + "/hosts",
					body: `{"name":"mcptest_host","hostType":{"index":28},"ports":[{"type":"iscsi","port":"` + iqn + `","label":"mcptest_host_1"}]}`,
					resp: `{"id":"host-1","label":"mcptest_host"}`},
			},
			wantText: "host created successfully",
		},
		{
			name: "create host in host group with FC ports normalized",
			tool: "create_host",
			args: args("host_name", "mcptest_host", "host_type", "VMware ESXi", "host_group_name", "mcptest_hg",
				"ports", []any{map[string]any{"type": "fc", "port": "20:00:00:25:B5:00:00:01", "label": "hba0"}, map[string]any{"type": "fc", "port": "20000025b5000002"}}),
			eseries: []exchange{
				systemsGET(),
				list("/host-types", hostTypesResp),
				list("/host-groups", hostGroupsResp),
				{method: http.MethodPost, path: sysPath + "/hosts",
					body: `{"name":"mcptest_host","hostType":{"index":10},"groupId":"hg-1",` +
						`"ports":[{"type":"fc","port":"20000025b5000001","label":"hba0"},{"type":"fc","port":"20000025b5000002","label":"mcptest_host_2"}]}`},
			},
			wantText: "host created successfully",
		},
		{
			name: "create host without ports or host type",
			tool: "create_host",
			args: args("host_name", "mcptest_host"),
			eseries: []exchange{
				systemsGET(),
				{method: http.MethodPost, path: sysPath + "/hosts", body: `{"name":"mcptest_host"}`},
			},
			wantText: "host created successfully",
		},
		{
			name: "create host with a type not advertised by this controller",
			tool: "create_host",
			args: args("host_name", "mcptest_host", "host_type", "LnxALUA"),
			eseries: []exchange{
				systemsGET(),
				list("/host-types", hostTypesResp),
			},
			wantText: `host type "LnxALUA" not found; supported host type codes: FactoryDefault, LINUX, VmwTPGSALUA`,
			wantErr:  true,
		},
		{
			name:     "create host with invalid IQN is rejected without calling E-Series",
			tool:     "create_host",
			args:     args("host_name", "mcptest_host", "ports", []any{map[string]any{"type": "iscsi", "port": "host1"}}),
			wantText: `invalid iSCSI initiator name "host1": must start with iqn. or eui`,
			wantErr:  true,
		},
		{
			name:     "create host with invalid WWPN is rejected",
			tool:     "create_host",
			args:     args("host_name", "mcptest_host", "ports", []any{map[string]any{"type": "fc", "port": "20:00:00:25"}}),
			wantText: `invalid FC port identifier "20:00:00:25"`,
			wantErr:  true,
		},
		{
			name:     "create host with unsupported port type is rejected",
			tool:     "create_host",
			args:     args("host_name", "mcptest_host", "ports", []any{map[string]any{"type": "roce", "port": "x"}}),
			wantText: `unsupported host port type "roce"`,
			wantErr:  true,
		},
		{
			name: "create host surfaces E-Series error",
			tool: "create_host",
			args: args("host_name", "mcptest_host"),
			eseries: []exchange{
				systemsGET(),
				{method: http.MethodPost, path: sysPath + "/hosts", body: `{"name":"mcptest_host"}`,
					status: http.StatusUnprocessableEntity, resp: systemErr("The host label is already in use.", "duplicateLabel")},
			},
			wantText: "message: The host label is already in use. code: duplicateLabel",
			wantErr:  true,
		},
		{
			name: "rename host and change host type",
			tool: "modify_host",
			args: args("host_name", "mcptest_host", "operation", "update", "host_update", map[string]any{"new_host_name": "mcptest_host9", "host_type": "28"}),
			eseries: []exchange{
				systemsGET(),
				list("/host-types", hostTypesResp),
				list("/hosts", hostsResp),
				{method: http.MethodPost, path: sysPath + "/hosts/host-1", body: `{"name":"mcptest_host9","hostType":{"index":28}}`},
			},
			wantText: "host updated successfully",
		},
		{
			name: "move host into host group",
			tool: "modify_host",
			args: args("host_name", "mcptest_host", "operation", "update", "host_update", map[string]any{"host_group_name": "mcptest_hg"}),
			eseries: []exchange{
				systemsGET(),
				list("/hosts", hostsResp),
				list("/host-groups", hostGroupsResp),
				{method: http.MethodPost, path: sysPath + "/hosts/host-1", body: `{"groupId":"hg-1"}`},
			},
			wantText: "host updated successfully",
		},
		{
			name: "remove host from host group",
			tool: "modify_host",
			args: args("host_name", "mcptest_host", "operation", "update", "host_update", map[string]any{"remove_from_host_group": true}),
			eseries: []exchange{
				systemsGET(),
				list("/hosts", hostsResp),
				{method: http.MethodPost, path: sysPath + "/hosts/host-1", body: `{"groupId":"0000000000000000000000000000000000000000"}`},
			},
			wantText: "host updated successfully",
		},
		{
			name:     "host group and remove_from_host_group conflict",
			tool:     "modify_host",
			args:     args("host_name", "mcptest_host", "operation", "update", "host_update", map[string]any{"host_group_name": "mcptest_hg", "remove_from_host_group": true}),
			wantText: "only one of host_group_name or remove_from_host_group may be set",
			wantErr:  true,
		},
		{
			name: "delete host",
			tool: "modify_host",
			args: args("host_name", "mcptest_host", "operation", "delete"),
			eseries: []exchange{
				systemsGET(),
				list("/hosts", hostsResp),
				{method: http.MethodDelete, path: sysPath + "/hosts/host-1", status: http.StatusNoContent},
			},
			wantText: "host deleted successfully",
		},
		{
			name: "delete missing host",
			tool: "modify_host",
			args: args("host_name", "nope", "operation", "delete"),
			eseries: []exchange{
				systemsGET(),
				list("/hosts", hostsResp),
			},
			wantText: "failed to get host=nope because it does not exist",
			wantErr:  true,
		},
		{
			name: "add host port labels it after existing ports",
			tool: "add_host_port",
			args: args("host_name", "mcptest_host", "ports", []any{map[string]any{"type": "nvmeof", "port": "nqn.2014-08.org.nvmexpress:uuid:1234"}}),
			eseries: []exchange{
				systemsGET(),
				list("/hosts", hostsResp),
				{method: http.MethodPost, path: sysPath + "/hosts/host-1",
					body: `{"ports":[{"type":"nvmeof","port":"nqn.2014-08.org.nvmexpress:uuid:1234","label":"mcptest_host_2"}]}`},
			},
			wantText: "host port added successfully",
		},
		{
			name:     "add host port requires ports",
			tool:     "add_host_port",
			args:     args("host_name", "mcptest_host"),
			wantText: `missing properties: ["ports"]`,
			wantErr:  true,
		},
		{
			name: "remove host port by identifier",
			tool: "remove_host_port",
			args: args("host_name", "mcptest_host", "ports", []any{"IQN.2024-01.com.example:mcptest"}),
			eseries: []exchange{
				systemsGET(),
				list("/hosts", hostsResp),
				{method: http.MethodPost, path: sysPath + "/hosts/host-1", body: `{"portsToRemove":["port-1"]}`},
			},
			wantText: "host port removed successfully",
		},
		{
			name: "remove missing host port",
			tool: "remove_host_port",
			args: args("host_name", "mcptest_host", "ports", []any{"iqn.2024-01.com.example:other"}),
			eseries: []exchange{
				systemsGET(),
				list("/hosts", hostsResp),
			},
			wantText: "failed to get host port=iqn.2024-01.com.example:other on host=mcptest_host because it does not exist",
			wantErr:  true,
		},
	})
}

func TestHostGroupContract(t *testing.T) {
	runContractCases(t, []contractCase{
		{
			name: "create empty host group",
			tool: "create_host_group",
			args: args("host_group_name", "mcptest_hg"),
			eseries: []exchange{
				systemsGET(),
				{method: http.MethodPost, path: sysPath + "/host-groups", body: `{"name":"mcptest_hg"}`, resp: `{"id":"hg-1","label":"mcptest_hg"}`},
			},
			wantText: "host group created successfully",
		},
		{
			name: "create host group with hosts",
			tool: "create_host_group",
			args: args("host_group_name", "mcptest_hg", "host_names", []any{"mcptest_host", "mcptest_host2"}),
			eseries: []exchange{
				systemsGET(),
				list("/hosts", hostsResp),
				{method: http.MethodPost, path: sysPath + "/host-groups", body: `{"name":"mcptest_hg","hosts":["host-1","host-2"]}`},
			},
			wantText: "host group created successfully",
		},
		{
			name: "create host group with missing host",
			tool: "create_host_group",
			args: args("host_group_name", "mcptest_hg", "host_names", []any{"nope"}),
			eseries: []exchange{
				systemsGET(),
				list("/hosts", hostsResp),
			},
			wantText: "failed to get host=nope because it does not exist",
			wantErr:  true,
		},
		{
			name: "rename host group and add hosts",
			tool: "modify_host_group",
			args: args("host_group_name", "mcptest_hg", "operation", "update", "host_group_update", map[string]any{"new_host_group_name": "mcptest_hg2", "add_host_names": []any{"mcptest_host"}}),
			eseries: []exchange{
				systemsGET(),
				list("/host-groups", hostGroupsResp),
				list("/hosts", hostsResp),
				{method: http.MethodPost, path: sysPath + "/host-groups/hg-1", body: `{"name":"mcptest_hg2","hosts":["host-1"]}`},
			},
			wantText: "host group updated successfully",
		},
		{
			name:     "update without fields is rejected",
			tool:     "modify_host_group",
			args:     args("host_group_name", "mcptest_hg", "operation", "update"),
			wantText: "at least one updatable field must be provided: new_host_group_name or add_host_names",
			wantErr:  true,
		},
		{
			name: "delete host group",
			tool: "modify_host_group",
			args: args("host_group_name", "mcptest_hg", "operation", "delete"),
			eseries: []exchange{
				systemsGET(),
				list("/host-groups", hostGroupsResp),
				{method: http.MethodDelete, path: sysPath + "/host-groups/hg-1", status: http.StatusNoContent},
			},
			wantText: "host group deleted successfully",
		},
	})
}
