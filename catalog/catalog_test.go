// © 2026 NetApp Inc., and its contributors

package catalog

import (
	"testing"

	"github.com/netapp/eseries-mcp/assert"
)

func TestSuggestPaths(t *testing.T) {
	cat := APICatalog{
		"/hosts":                      {},
		"/host-groups":                {},
		"/unassociated-host-ports":    {},
		"/volumes":                    {},
		"/volumes/{volume-id}/expand": {},
	}
	tests := []struct {
		name string
		path string
		want []string
	}{
		{"missing segment", "/host/ports", []string{"/unassociated-host-ports", "/hosts", "/host-groups"}},
		{"singular matches plural", "/volume", []string{"/volumes", "/volumes/{volume-id}/expand"}},
		{"ties prefer fewer path words", "/volumes/expand", []string{"/volumes/{volume-id}/expand", "/volumes"}},
		{"no match", "/foo/bar", []string{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, cat.SuggestPaths(tt.path, 5), tt.want)
		})
	}
}

func TestSearchWordFallback(t *testing.T) {
	cat := APICatalog{
		"/host-groups":                         {},
		"/storage-pools":                       {},
		"/volumes":                             {},
		"/volumes/{volume-id}/expand":          {},
		"/snapshot-groups":                     {},
		"/snapshot-groups/{snapshot-group-id}": {},
	}
	tests := []struct {
		query string
		want  string
		exact bool
	}{
		{"volumes", "/volumes", true},
		{"expand volume", "/volumes/{volume-id}/expand", false},
		{"list luns", "/volumes", false},
		{"aggregates", "/storage-pools", false},
		{"host clusters", "/host-groups", false},
		{"xyz", "", false},
	}
	for _, tt := range tests {
		t.Run(tt.query, func(t *testing.T) {
			rs, exact := cat.Search(tt.query)
			first := ""
			if len(rs) > 0 {
				first = rs[0].Path
			}
			assert.Equal(t, first, tt.want)
			assert.Equal(t, exact, tt.exact)
		})
	}
}

func TestPathWordsAliases(t *testing.T) {
	assert.Equal(t, pathWords("list all LUNs on aggregate"), []string{"list", "all", "volumes", "on", "pools"})
	assert.Equal(t, pathWords("/hosts/{host-id}/path-status"), []string{"hosts", "path", "status"})
}
