// © 2026 NetApp Inc., and its contributors

package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/netapp/eseries-mcp/assert"
	"github.com/netapp/eseries-mcp/catalog"
	"github.com/netapp/eseries-mcp/eseries"
	"github.com/netapp/eseries-mcp/tool"
)

var volumesCatalog = catalog.APICatalog{
	"/volumes": {
		Summary: "Gets the list of volumes on the storage system",
		Fields: map[string]catalog.FieldInfo{
			"label":    {Desc: "The user-assigned label"},
			"capacity": {},
			"id":       {},
		},
	},
	"/volumes/{volume-id}": {
		PathParams: map[string]catalog.PathParamInfo{"volume-id": {Desc: "The volume id"}},
		Fields:     map[string]catalog.FieldInfo{"label": {}},
	},
	"/mel-events": {
		Filters: map[string]catalog.FilterInfo{"count": {Type: "integer", Desc: "Number of events"}, "critical": {Type: "boolean"}},
	},
}

func TestDescribeESeriesEndpoint(t *testing.T) {
	a := &App{catalog: volumesCatalog}

	res, _, err := a.DescribeESeriesEndpoint(t.Context(), nil, tool.DescribeEndpointParams{Path: "/volumes"})
	assert.Nil(t, err)
	text := res.Content[0].(*mcp.TextContent).Text
	assert.Contains(t, text, "/volumes — Gets the list of volumes on the storage system\n")
	assert.Contains(t, text, "Fields (top-level fields of each returned object, usable in fields and match):\n  capacity\n  id\n  label — The user-assigned label\n")

	res, _, err = a.DescribeESeriesEndpoint(t.Context(), nil, tool.DescribeEndpointParams{Path: "/devmgr/v2/storage-systems/1/volumes/{volume-id}"})
	assert.Nil(t, err)
	text = res.Content[0].(*mcp.TextContent).Text
	assert.Contains(t, text, "Path parameters required, supply via path_params in eseries_get:\n  volume-id — The volume id\n")

	res, _, err = a.DescribeESeriesEndpoint(t.Context(), nil, tool.DescribeEndpointParams{Path: "/mel-events"})
	assert.Nil(t, err)
	text = res.Content[0].(*mcp.TextContent).Text
	assert.Contains(t, text, "Query parameters, supply via filters in eseries_get:\n  count(integer) — Number of events\n  critical(boolean)\n")
}

func TestNormalizePath(t *testing.T) {
	tests := []struct {
		in        string
		wantPath  string
		wantQuery string
	}{
		{"/volumes/", "/volumes", ""},
		{"/devmgr/v2/storage-systems/1/volumes", "/volumes", ""},
		{"/storage-systems/{system-id}/hosts/{host-id}", "/hosts/{host-id}", ""},
		{"/devmgr/v2/storage-systems/1", "/", ""},
		{"/storage-systems/1/", "/", ""},
		{"/", "/", ""},
		{"/mel-events?count=5&critical=true", "/mel-events", "count=5&critical=true"},
	}
	for _, tt := range tests {
		path, query := normalizePath(tt.in)
		assert.Equal(t, path, tt.wantPath)
		assert.Equal(t, query, tt.wantQuery)
	}

	p := tool.ESeriesGetParams{Filters: map[string]string{"critical": "false"}}
	assert.Nil(t, applyPathQuery(&p, "fields=label&critical=true&count=5&max_records=2"))
	assert.Equal(t, p.Fields, "label")
	assert.Equal(t, p.MaxRecords, 2)
	assert.Equal(t, p.Filters, map[string]string{"critical": "false", "count": "5"})
}

func TestWithPathSuggestions(t *testing.T) {
	a := &App{catalog: volumesCatalog}
	notFound := eseries.SystemError{StatusCode: http.StatusNotFound, Message: "Not Found"}
	tests := []struct {
		name    string
		err     error
		suggest bool
	}{
		{"unknown path", fmt.Errorf("get failed: %w", notFound), true},
		{"object not found", eseries.SystemError{StatusCode: http.StatusNotFound, Retcode: "noSuchVolume"}, false},
		{"other status", eseries.SystemError{StatusCode: http.StatusInternalServerError}, false},
		{"not a system error", errors.New("timeout"), false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := a.withPathSuggestions(tt.err, "/volume")
			if tt.suggest {
				assert.Contains(t, got.Error(), "Did you mean: /volumes")
				assert.ErrorIs(t, got, notFound)
			} else {
				assert.Equal(t, got, tt.err)
			}
		})
	}
}

func TestUnknownFields(t *testing.T) {
	a := &App{catalog: volumesCatalog}
	tests := []struct {
		name   string
		path   string
		fields string
		want   []string
	}{
		{"known fields", "/volumes", "label, capacity", nil},
		{"unknown fields", "/volumes", "label,name,size", []string{"name", "size"}},
		{"wildcard skipped", "/volumes", "*", nil},
		{"path not in catalog", "/hosts", "bogus", nil},
		{"path without fields", "/mel-events", "bogus", nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, a.unknownFields(tt.path, tt.fields), tt.want)
		})
	}
}

func TestShapeResponse(t *testing.T) {
	raw := json.RawMessage(`[{"label":"a","capacity":"10","mapped":true},{"label":"b","capacity":"20","mapped":false},{"label":"c","capacity":"30","mapped":true}]`)
	tests := []struct {
		name   string
		fields string
		match  map[string]string
		max    int
		want   string
	}{
		{"unchanged", "", nil, 0, string(raw)},
		{"fields", "label", nil, 0, `[{"label":"a"},{"label":"b"},{"label":"c"}]`},
		{"match bool", "label", map[string]string{"mapped": "true"}, 0, `[{"label":"a"},{"label":"c"}]`},
		{"match string", "", map[string]string{"label": "b"}, 0, `[{"capacity":"20","label":"b","mapped":false}]`},
		{"max records", "label", nil, 2, `[{"label":"a"},{"label":"b"}]`},
		{"no matches", "label", map[string]string{"label": "zzz"}, 0, `[]`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := shapeResponse(raw, tt.fields, tt.match, tt.max)
			assert.Nil(t, err)
			assert.Equal(t, string(got), tt.want)
		})
	}

	got, err := shapeResponse(json.RawMessage(`{"label":"a","id":"1"}`), "id", nil, 0)
	assert.Nil(t, err)
	assert.Equal(t, string(got), `{"id":"1"}`)
}
