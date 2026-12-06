package server

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/netapp/eseries-mcp/assert"
)

// TestListSystemsContract mirrors integration/test/system_test.go ("List all storage systems").
func TestListSystemsContract(t *testing.T) {
	systemsResp := func(name, model, fw string) exchange {
		return exchange{method: http.MethodGet, path: "/devmgr/v2/storage-systems",
			resp: `[{"id":"1","name":"` + name + `","wwn":"600A","model":"` + model + `  ","status":"optimal","fwVersion":"` + fw + `"}]`}
	}

	tests := []struct {
		name     string
		order    []string
		scripts  map[string][]exchange
		wantText string // exact tool output
	}{
		{
			name:     "single system",
			order:    []string{contractSystem},
			scripts:  map[string][]exchange{contractSystem: {systemsResp("array1", "E4000", "08.90.00.00")}},
			wantText: `[{"name":"contract-system","array_name":"array1","firmware_version":"08.90.00.00","model":"E4000","status":"optimal"}]`,
		},
		{
			name:  "systems are sorted by name",
			order: []string{"zeta", "alpha"},
			scripts: map[string][]exchange{
				"zeta":  {systemsResp("z", "EF600", "11.80.00.00")},
				"alpha": {systemsResp("a", "E5700", "08.80.00.00")},
			},
			wantText: `[{"name":"alpha","array_name":"a","firmware_version":"08.80.00.00","model":"E5700","status":"optimal"},` +
				`{"name":"zeta","array_name":"z","firmware_version":"11.80.00.00","model":"EF600","status":"optimal"}]`,
		},
		{
			// One unreachable or failing system must not hide the others.
			name:  "a failing system is listed without details",
			order: []string{"good", "bad", "proxy"},
			scripts: map[string][]exchange{
				"good": {systemsResp("g", "E4000", "08.90.00.00")},
				"bad": {{method: http.MethodGet, path: "/devmgr/v2/storage-systems", status: http.StatusUnauthorized,
					resp: `{"errorMessage":"Authentication failed","retcode":"authFailed"}`}},
				"proxy": {{method: http.MethodGet, path: "/devmgr/v2/storage-systems", resp: `[{"id":"a"},{"id":"b"}]`}},
			},
			wantText: `[{"name":"bad","array_name":"","firmware_version":"","model":"","status":""},` +
				`{"name":"good","array_name":"g","firmware_version":"08.90.00.00","model":"E4000","status":"optimal"},` +
				`{"name":"proxy","array_name":"","firmware_version":"","model":"","status":""}]`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cs := newOrderedSystemSession(t, Options{}, tt.order, tt.scripts)
			text, isErr := callTool(t, cs, "list_registered_systems", map[string]any{})
			assert.False(t, isErr)
			assert.Equal(t, text, tt.wantText)
		})
	}
}

func TestESeriesGetContract(t *testing.T) {
	runContractCases(t, []contractCase{
		{
			name: "full API path is made relative to the storage system",
			tool: "eseries_get",
			args: args("path", "/devmgr/v2/storage-systems/1/volumes"),
			eseries: []exchange{
				systemsGET(),
				list("/volumes", volumesResp),
			},
			wantText: `"label":"mcptest_vol"`,
		},
		{
			name: "fields, match and max_records are applied client-side",
			tool: "eseries_get",
			args: args("path", "/volumes", "fields", "label,mapped", "match", map[string]any{"mapped": "true"}, "max_records", 5),
			eseries: []exchange{
				systemsGET(),
				list("/volumes", volumesResp),
			},
			wantText: `[{"label":"mcptest_mapped","mapped":true}]`,
		},
		{
			name: "path params and filters",
			tool: "eseries_get",
			args: args("path", "/volumes/{volume-id}/expand", "path_params", map[string]any{"volume-id": "vol 1"}),
			eseries: []exchange{
				systemsGET(),
				{method: http.MethodGet, path: sysPath + "/volumes/vol%201/expand", resp: `{"percentComplete":-1}`},
			},
			wantText: `{"percentComplete":-1}`,
		},
		{
			name: "query in path becomes filters",
			tool: "eseries_get",
			args: args("path", "/mel-events?count=2&critical=true"),
			eseries: []exchange{
				systemsGET(),
				{method: http.MethodGet, path: sysPath + "/mel-events?count=2&critical=true", resp: `[]`},
			},
			wantText: `[]`,
		},
		{
			name: "storage system root",
			tool: "eseries_get",
			args: args("path", "/", "fields", "name"),
			eseries: []exchange{
				systemsGET(),
				{method: http.MethodGet, path: sysPath, resp: `{"id":"1","name":"array1","status":"optimal"}`},
			},
			wantText: `{"name":"array1"}`,
		},
		{
			name: "unknown path surfaces the servlet error",
			tool: "eseries_get",
			args: args("path", "/volume"),
			eseries: []exchange{
				systemsGET(),
				{method: http.MethodGet, path: sysPath + "/volume", status: http.StatusNotFound,
					resp: `{"servlet":"jersey","message":"Not Found","url":"/devmgr/v2/storage-systems/1/volume","status":"404"}`},
			},
			wantText: "message: Not Found code: 404",
			wantErr:  true,
		},
		{
			name:     "unresolved placeholder is rejected without calling E-Series",
			tool:     "eseries_get",
			args:     args("path", "/volumes/{volume-id}"),
			wantText: `path "/volumes/{volume-id}" has unresolved placeholders`,
			wantErr:  true,
		},
		{
			name:     "relative path is rejected",
			tool:     "eseries_get",
			args:     args("path", "volumes"),
			wantText: `path must start with /, got "volumes"`,
			wantErr:  true,
		},
		{
			name:     "missing system",
			tool:     "eseries_get",
			args:     map[string]any{"path": "/volumes"},
			wantText: `missing properties: ["system_name"]`,
			wantErr:  true,
		},
		{
			name:     "unknown system",
			tool:     "eseries_get",
			args:     map[string]any{"system_name": "nope", "path": "/volumes"},
			wantText: "storage system nope not found",
			wantErr:  true,
		},
	})
}

// System names are matched case-insensitively and the system id is discovered once per session.
func TestSystemNameCaseInsensitiveContract(t *testing.T) {
	cs := newContractSession(t, []exchange{
		systemsGET(),
		list("/hosts", `[]`),
		list("/host-groups", `[]`),
	})
	text, isErr := callTool(t, cs, "eseries_get", map[string]any{"system_name": strings.ToUpper(contractSystem), "path": "/hosts"})
	assert.False(t, isErr)
	assert.Equal(t, text, "[]")
	text, isErr = callTool(t, cs, "eseries_get", map[string]any{"system_name": contractSystem, "path": "/host-groups"})
	assert.False(t, isErr)
	assert.Equal(t, text, "[]")
}

func TestReadOnlyModeContract(t *testing.T) {
	toolNames := func(o Options) []string {
		cs := newOrderedSystemSession(t, o, []string{contractSystem}, map[string][]exchange{contractSystem: nil})
		res, err := cs.ListTools(context.Background(), nil)
		if err != nil {
			t.Fatalf("ListTools: %v", err)
		}
		names := make([]string, 0, len(res.Tools))
		for _, tl := range res.Tools {
			names = append(names, tl.Name)
			if o.ReadOnly && !tl.Annotations.ReadOnlyHint {
				t.Errorf("read-only mode registered mutating tool %s", tl.Name)
			}
			if !tl.Annotations.ReadOnlyHint && tl.Annotations.IdempotentHint {
				t.Errorf("mutating tool %s is incorrectly advertised as safe to repeat", tl.Name)
			}
		}
		slices.Sort(names)
		return names
	}

	assert.Equal(t, toolNames(Options{ReadOnly: true}), []string{"eseries_get", "list_registered_systems"})

	all := toolNames(Options{})
	for _, name := range []string{"create_volume", "modify_volume", "create_host", "create_volume_mapping", "delete_volume_mapping", "create_snapshot"} {
		if !slices.Contains(all, name) {
			t.Errorf("tool %s is not registered", name)
		}
	}
	assert.Equal(t, len(all), 18)

	// A mutating tool is not callable in read-only mode.
	cs := newOrderedSystemSession(t, Options{ReadOnly: true}, []string{contractSystem}, map[string][]exchange{contractSystem: nil})
	_, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: "create_volume", Arguments: args("pool_name", "p", "volume_name", "v", "size", "1GB")})
	if err == nil {
		t.Error("create_volume succeeded in read-only mode")
	}
}
