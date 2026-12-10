// © 2026 NetApp Inc., and its contributors

package e2e

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/netapp/eseries-mcp/config"
	"github.com/netapp/eseries-mcp/rest"
)

// These are local-only checks. Do not send these MCP results to the model.
func verifyLabReads(ctx context.Context, t *testing.T, session *mcp.ClientSession, poller *config.Poller) {
	t.Helper()
	if _, err := targetingTools(ctx, session); err != nil {
		t.Fatal(err)
	}
	transport := &http.Transport{TLSClientConfig: &tls.Config{
		MinVersion:         tls.VersionTLS12,
		InsecureSkipVerify: poller.InsecureTLS(), //nolint:gosec // Honor only the selected tester configuration.
	}}
	defer transport.CloseIdleConnections()
	array := rest.NewWithClient(poller, &http.Client{Transport: transport, Timeout: 15 * time.Second, CheckRedirect: noRedirect})
	for _, probe := range []struct {
		id, path, fields string
		filters          url.Values
	}{
		{"pools", "/storage-pools", "label,freeSpace,totalRaidedSpace", nil},
		{"volumes", "/volumes", "label,capacity,volumeGroupRef,mapped", nil},
		{"unmapped", "/volumes", "label,mapped", nil},
		{"mel", "/mel-events", "sequenceNumber,description,critical,timeStamp", melQuery},
	} {
		raw, err := array.GenericGet(ctx, probe.path, probe.filters)
		want, ok := labProjectedRows(raw, probe.fields, probe.id == "unmapped")
		if err != nil || want == nil {
			t.Errorf("%s: lab probe direct GET did not return a collection", probe.id)
			continue
		}
		if !ok {
			t.Errorf("%s: lab probe did not find the projected fields in nonempty live records", probe.id)
			continue
		}
		args := rec("system_name", poller.Name, "path", probe.path, "fields", probe.fields)
		if probe.id == "unmapped" {
			args["match"] = rec("mapped", "false")
		}
		if probe.filters != nil {
			filters := make(map[string]string, len(probe.filters))
			for key := range probe.filters {
				filters[key] = probe.filters.Get(key)
			}
			args["filters"] = filters
		}
		result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: queryTool, Arguments: args})
		if err != nil || result == nil || result.IsError || len(result.Content) == 0 {
			t.Errorf("%s: lab probe MCP GET did not return a collection", probe.id)
			continue
		}
		content, ok := result.Content[0].(*mcp.TextContent)
		if !ok {
			t.Errorf("%s: lab probe MCP GET did not return a collection", probe.id)
			continue
		}
		var got []record
		if json.Unmarshal([]byte(content.Text), &got) != nil || got == nil {
			t.Errorf("%s: lab probe MCP GET did not return a collection", probe.id)
			continue
		}
		if probe.id == "mel" && (len(want) > 10 || len(got) > 10 ||
			slices.ContainsFunc(want, func(row record) bool { return row["critical"] != true }) ||
			slices.ContainsFunc(got, func(row record) bool { return row["critical"] != true })) {
			t.Error("lab=mel_controller_window")
			continue
		}
		if !sameLabRows(want, got) {
			if probe.id == "mel" {
				again, err := array.GenericGet(ctx, probe.path, probe.filters)
				if now, ok := labProjectedRows(again, probe.fields, false); err == nil && ok && !sameLabRows(want, now) {
					t.Log("lab=mel_changed")
					continue // The live event log changed between the two independent calls.
				}
			}
			t.Errorf("%s: lab probe did not match the independent read", probe.id)
			continue
		}
		if len(want) == 0 {
			t.Log("lab=" + probe.id + "_empty")
		} else {
			t.Log("lab=" + probe.id + "_match")
		}
	}
}

func labProjectedRows(raw []byte, fields string, unmapped bool) ([]record, bool) {
	var rows []record
	if json.Unmarshal(raw, &rows) != nil || rows == nil {
		return nil, false
	}
	projected := make([]record, 0, len(rows))
	for _, source := range rows {
		if unmapped {
			switch source["mapped"] {
			case false, "false":
			case true, "true":
				continue
			default:
				return projected, false
			}
		}
		row := make(record)
		for key := range strings.SplitSeq(fields, ",") {
			if value, ok := source[key]; ok {
				row[key] = value
			} else {
				return projected, false
			}
		}
		projected = append(projected, row)
	}
	return projected, true
}

func sameLabRows(a, b []record) bool {
	if len(a) != len(b) {
		return false
	}
	rowBytes := func(rows []record) ([]string, bool) {
		out := make([]string, 0, len(rows))
		for _, row := range rows {
			raw, err := json.Marshal(row)
			if err != nil {
				return nil, false
			}
			out = append(out, string(raw))
		}
		slices.Sort(out)
		return out, true
	}
	x, okX := rowBytes(a)
	y, okY := rowBytes(b)
	return okX && okY && slices.Equal(x, y)
}
