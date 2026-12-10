// © 2026 NetApp Inc., and its contributors

package server

import (
	"net/http"
	"strings"
	"testing"

	"github.com/netapp/eseries-mcp/assert"
)

// contractCase is one tool call against a scripted fake E-Series system.
type contractCase struct {
	name     string
	tool     string
	args     map[string]any
	eseries  []exchange
	wantText string // substring of the tool output
	wantErr  bool
}

func runContractCases(t *testing.T, tests []contractCase) {
	t.Helper()
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cs := newContractSession(t, tt.eseries)
			text, isErr := callTool(t, cs, tt.tool, tt.args)
			assert.Equal(t, isErr, tt.wantErr)
			if !strings.Contains(text, tt.wantText) {
				t.Errorf("tool output %q does not contain %q", text, tt.wantText)
			}
		})
	}
}

// args returns tool arguments for the contract system with the given name/value pairs.
func args(kv ...any) map[string]any {
	m := map[string]any{"system_name": contractSystem}
	for i := 0; i+1 < len(kv); i += 2 {
		m[kv[i].(string)] = kv[i+1]
	}
	return m
}

// list is a GET of a system-scoped collection that returns resp.
func list(resource, resp string) exchange {
	return exchange{method: http.MethodGet, path: sysPath + resource, resp: resp}
}

const (
	poolsResp   = `[{"id":"pool-1","label":"mcptest_pool","raidLevel":"raid1"},{"id":"pool-2","label":"existing_pool","raidLevel":"raid6"}]`
	volumesResp = `[{"id":"vol-1","label":"mcptest_vol","capacity":"1073741824","mapped":false},` +
		`{"id":"vol-2","label":"mcptest_mapped","capacity":"1073741824","mapped":true}]`
	hostsResp = `[{"id":"host-1","label":"mcptest_host","clusterRef":"0000000000000000000000000000000000000000","hostTypeIndex":28,` +
		`"hostSidePorts":[{"id":"port-1","type":"iscsi","address":"iqn.2024-01.com.example:mcptest","label":"mcptest_host_1"}]},` +
		`{"id":"host-2","label":"mcptest_host2","hostSidePorts":[]}]`
	hostGroupsResp = `[{"id":"hg-1","label":"mcptest_hg"}]`
	hostTypesResp  = `[{"index":0,"code":"FactoryDefault","name":"Factory Default"},{"index":28,"code":"LINUX","name":"Linux DM-MP (Kernel 3.10 or later)"},` +
		`{"index":10,"code":"VmwTPGSALUA","name":"VMware ESXi"}]`
	snapGroupsResp = `[{"id":"sg-1","label":"mcptest_sg","baseVolume":"vol-1"}]`
)

// systemErr is a SANtricity Web Services error response body.
func systemErr(msg, retcode string) string {
	return `{"errorMessage":"` + msg + `","developerMessage":null,"localizedMessage":"` + msg + `","retcode":"` + retcode + `","codeType":"symbol"}`
}
