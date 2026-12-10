// © 2026 NetApp Inc., and its contributors

package catalog

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"sort"
	"strings"
	"time"
)

type FilterInfo struct {
	Type string `json:"type,omitempty"`
	Desc string `json:"desc,omitempty"`
}

type FieldInfo struct {
	Desc string `json:"desc,omitempty"`
}

// PathParamInfo describes a path parameter (e.g. {volume-id}) in an endpoint template.
type PathParamInfo struct {
	Desc string `json:"desc,omitempty"`
}

type APIEndpoint struct {
	Summary    string                   `json:"summary"`
	Tags       []string                 `json:"tags"`
	PathParams map[string]PathParamInfo `json:"path_params,omitempty"`
	Filters    map[string]FilterInfo    `json:"filters,omitempty"`
	Fields     map[string]FieldInfo     `json:"fields,omitempty"`
}

// ExcludedPathPrefixes lists E-Series REST path prefixes, relative to the storage system, that
// are left out of the generated catalog: they return files or diagnostic dumps rather than
// JSON objects an LLM can use.
var ExcludedPathPrefixes = []string{
	"/support-data",
	"/files",
}

type APICatalog map[string]APIEndpoint

type File struct {
	APIVersion  string     `json:"api_version"`
	GeneratedAt string     `json:"generated_at"`
	Endpoints   APICatalog `json:"endpoints"`
}

// Load returns the catalog endpoints and the Web Services API version the catalog was generated from.
func Load(path string) (APICatalog, string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, "", fmt.Errorf("read catalog %s: %w", path, err)
	}
	var cf File
	if err := json.Unmarshal(data, &cf); err != nil {
		return nil, "", fmt.Errorf("parse catalog %s: %w", path, err)
	}
	return cf.Endpoints, cf.APIVersion, nil
}

func Save(cat APICatalog, apiVersion string, path string) error {
	if err := os.MkdirAll(dirOf(path), 0750); err != nil {
		return err
	}
	cf := File{
		APIVersion:  apiVersion,
		GeneratedAt: time.Now().UTC().Format(time.RFC3339),
		Endpoints:   cat,
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(cf); err != nil {
		return err
	}
	return os.WriteFile(path, buf.Bytes(), 0600)
}

type SearchResult struct {
	Path     string      `json:"path"`
	Endpoint APIEndpoint `json:"endpoint"`
}

// Search returns endpoints whose path, summary or tag contains query. If none do, it falls back to
// the closest paths by word match and reports exact=false.
func (c APICatalog) Search(query string) ([]SearchResult, bool) {
	lower := strings.ToLower(query)
	seen := make(map[string]bool)
	var results []SearchResult
	for path, ep := range c {
		if seen[path] {
			continue
		}
		matched := strings.Contains(strings.ToLower(path), lower) ||
			strings.Contains(strings.ToLower(ep.Summary), lower)
		if !matched {
			for _, tag := range ep.Tags {
				if strings.Contains(strings.ToLower(tag), lower) {
					matched = true
					break
				}
			}
		}
		if matched {
			seen[path] = true
			results = append(results, SearchResult{Path: path, Endpoint: ep})
		}
	}
	if len(results) == 0 {
		for _, p := range c.SuggestPaths(query, 10) {
			results = append(results, SearchResult{Path: p, Endpoint: c[p]})
		}
		return results, false
	}
	sort.Slice(results, func(i, j int) bool { return results[i].Path < results[j].Path })
	return results, true
}

// SuggestPaths returns up to limit catalog paths that share the most words with path.
func (c APICatalog) SuggestPaths(path string, limit int) []string {
	want := pathWords(path)
	type hit struct {
		path  string
		score int
		words int
	}
	var hits []hit
	for p := range c {
		have := pathWords(p)
		score := 0
		for _, w := range want {
			if slices.ContainsFunc(have, func(h string) bool { return wordsMatch(w, h) }) {
				score++
			}
		}
		if score > 0 {
			hits = append(hits, hit{p, score, len(have)})
		}
	}
	sort.Slice(hits, func(i, j int) bool {
		if hits[i].score != hits[j].score {
			return hits[i].score > hits[j].score
		}
		if hits[i].words != hits[j].words {
			return hits[i].words < hits[j].words
		}
		return hits[i].path < hits[j].path
	})
	out := make([]string, 0, min(limit, len(hits)))
	for _, h := range hits[:min(limit, len(hits))] {
		out = append(out, h.path)
	}
	return out
}

// wordAliases maps common storage terms to the words used in E-Series REST paths, so a search
// for "lun" finds volumes.
var wordAliases = map[string]string{
	"lun":         "volumes",
	"luns":        "volumes",
	"aggr":        "pools",
	"aggrs":       "pools",
	"aggregate":   "pools",
	"aggregates":  "pools",
	"volumegroup": "pools",
	"ddp":         "pools",
	"igroup":      "hosts",
	"igroups":     "hosts",
	"initiator":   "ports",
	"initiators":  "ports",
	"cluster":     "groups",
	"clusters":    "groups",
}

// pathWords splits a REST path or search query into lowercase words, skipping {placeholders}
// and mapping common storage terms (see wordAliases) to their E-Series REST equivalents.
func pathWords(path string) []string {
	var words []string
	for seg := range strings.FieldsFuncSeq(strings.ToLower(path), func(r rune) bool { return r == '/' || r == ' ' }) {
		if strings.HasPrefix(seg, "{") {
			continue
		}
		for w := range strings.FieldsFuncSeq(seg, func(r rune) bool { return r == '-' || r == '_' }) {
			if alias, ok := wordAliases[w]; ok {
				w = alias
			}
			words = append(words, w)
		}
	}
	return words
}

// wordsMatch treats singular and plural forms as the same word. Short words must match exactly.
func wordsMatch(a, b string) bool {
	if a == b {
		return true
	}
	if len(a) < 4 || len(b) < 4 {
		return false
	}
	return strings.HasPrefix(a, b) || strings.HasPrefix(b, a)
}

func (c APICatalog) ListAll() []SearchResult {
	results := make([]SearchResult, 0, len(c))
	for path, ep := range c {
		results = append(results, SearchResult{Path: path, Endpoint: ep})
	}
	sort.Slice(results, func(i, j int) bool { return results[i].Path < results[j].Path })
	return results
}

func dirOf(path string) string {
	before, _, found := strings.CutLast(path, "/")
	if !found {
		return "."
	}
	return before
}
