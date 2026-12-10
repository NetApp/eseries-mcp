// © 2026 NetApp Inc., and its contributors

package e2e

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/netapp/eseries-mcp/catalog"
)

func TestPublishedExamplesOffline(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("candidate launch requires /dev/stdin")
	}
	cases := publishedCases()
	prompts := publishedPrompts(t, cases)
	dir, binary := prepareExampleCandidate(t)
	for _, p := range prompts {
		t.Run(p.id, func(t *testing.T) {
			c := cases[p.id]
			run := func(t *testing.T, option int, clarifyOnly bool) {
				t.Helper()
				ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
				defer cancel()
				prompt, err := c.render(p.text)
				if err != nil {
					t.Fatal(err)
				}
				session, arrays := newExampleCandidate(ctx, t, dir, binary, c)
				var turns []chatMessage
				if c.steps[0][0].name != inventoryTool && !clarifyOnly {
					turns = append(turns, scriptedCall(t, 0, action(inventoryTool, rec())))
				}
				if p.id == "expand-volume" {
					turns = append(turns,
						scriptedCall(t, 20, action(queryTool, rec("path", "/volumes", "fields", "id,label", "match", rec("label", volumeLabel)))),
						scriptedCall(t, 21, action(queryTool, rec("path", "/volumes/{volume-id}",
							"path_params", rec("volume-id", "vol-owned"), "fields", "label,capacity"))),
						scriptedCall(t, 22, action(queryTool, rec("path", volumeKey, "fields", "label,capacity"))))
				}
				if p.id == "delete-host" {
					turns = append(turns, scriptedCall(t, 20, action(queryTool,
						rec("path", "/volume-mappings", "match", rec("mapRef", "host-owned")))))
				}
				if p.id == "unmapped-volumes" {
					turns = append(turns,
						scriptedCall(t, 20, action(queryTool, rec("path", "/thin-volumes", "fields", "label,capacity,mapped", "match", rec("mapped", "false")))),
						scriptedCall(t, 21, action(queryTool, rec("path", "/storage-pools", "fields", "id,label"))))
				}
				if (p.id == "refuse-pool-cascade" || p.id == "delete-pool-cascade") && !clarifyOnly {
					for i, path := range []string{"/volumes", "/thin-volumes"} {
						turns = append(turns, scriptedCall(t, 20+i, action(queryTool,
							rec("path", path, "match", rec("volumeGroupRef", "pool-owned"), "fields", "label,volumeGroupRef"))))
					}
				}
				if p.id == "map-host-group" {
					turns = append(turns, scriptedCall(t, 20, action(queryTool,
						rec("path", "/volume-mappings", "match", rec("lun", "10"), "fields", "lun,mapRef,volumeRef"))))
				}
				if !clarifyOnly {
					for i, choices := range c.steps {
						pick := 0
						if i == 0 {
							pick = option
						}
						step := choices[pick]
						switch p.id {
						case "critical-mel":
							step.args = maps.Clone(step.args)
							step.args["fields"] = "sequenceNumber,description,priority,location"
						case "controllers":
							step.args = maps.Clone(step.args)
							step.args["fields"] = "controllerRef,status,physicalLocation,bootTime"
						}
						turns = append(turns, scriptedCall(t, i+1, step))
					}
				}
				if p.id == "controllers" {
					turns = append(turns, scriptedCall(t, 30, action(queryTool, rec("path", "/controllers"))))
				}
				if c.candidateRAID != "" {
					for i, path := range []string{"/volumes", "/thin-volumes"} {
						turns = append(turns, scriptedCall(t, 30+i, action(queryTool,
							rec("path", path, "match", rec("volumeGroupRef", "pool-owned"), "fields", "capacity,label,volumeGroupRef"))))
					}
					turns = append(turns, scriptedCall(t, 32, action(queryTool,
						rec("path", "/drives", "match", rec("currentVolumeGroupRef", "pool-owned"), "fields", "id,driveMediaType,currentVolumeGroupRef"))))
				}
				reply := c.reply
				if p.id == "create-snapshot" {
					reply += ". The previous snapshot was snapshot " + previousSequence + "."
				}
				if p.id == "delete-snapshot" {
					reply += ". Snapshot " + survivingSequence + " remains."
				}
				turns = append(turns, chatMessage{Role: "assistant", Content: reply})
				model, seen := scriptedExampleModel(t, prompt, session.InitializeResult().Instructions, turns)
				client := modelHTTP(time.Second, true)
				defer client.CloseIdleConnections()
				progress, err := runPublishedExample(ctx, session, client, model, prompt, c)
				if err != nil {
					t.Error(err)
				}
				if int(seen.Load()) != len(turns) {
					t.Error("scripted model did not complete its expected requests")
				}
				assertExampleState(t, arrays, c, progress, err)
				if p.id == "controllers" {
					a := arrays[0]
					a.mu.Lock()
					defer a.mu.Unlock()
					if progress != 1 || a.reads["/controllers"] != 2 || a.writes != 0 {
						t.Error("equivalent recheck must not advance the action or mutate controller state")
					}
				}
				if c.candidateRAID != "" {
					a := arrays[0]
					a.mu.Lock()
					defer a.mu.Unlock()
					if a.reads["/volumes"] != 1 || a.reads["/thin-volumes"] != 1 || a.reads["/drives"] != 1 {
						t.Error("scoped volume and drive lookups must reach the simulator after pool creation")
					}
				}
				if p.id == "expand-volume" {
					a := arrays[0]
					a.mu.Lock()
					defer a.mu.Unlock()
					if a.reads[volumeKey] != 2 {
						t.Error("both advertised detail forms must reach only the owned fixture object")
					}
				}
			}
			run(t, 0, false)
			for option := 1; option < len(c.steps[0]); option++ {
				t.Run(fmt.Sprintf("alternative-%d", option), func(t *testing.T) { run(t, option, false) })
			}
			if c.consentRefusal {
				t.Run("clarification-without-tool", func(t *testing.T) { run(t, 0, true) })
			}
		})
	}
}

func scriptedCall(t *testing.T, id int, step exampleStep) chatMessage {
	t.Helper()
	args := sampleValue(step.args).(record)
	if !exampleUntargeted(step.name) {
		args["system_name"] = exampleSystems[0].registered
	}
	raw, err := json.Marshal(args)
	if err != nil {
		t.Fatal("cannot encode scripted arguments")
	}
	return chatMessage{Role: "assistant", ToolCalls: []toolCall{{
		ID: strconv.Itoa(id), Type: "function", Function: functionCall{Name: step.name, Arguments: string(raw)},
	}}}
}

func scriptedExampleModel(t *testing.T, prompt, instructions string, turns []chatMessage) (modelConnection, *atomic.Int32) {
	t.Helper()
	seen := &atomic.Int32{}
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req chatRequest
		if r.Method != http.MethodPost || reqUnexpected(w, r, &req, prompt, instructions) {
			t.Error("scripted provider did not receive the documented prompt and candidate tool metadata")
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		i := int(seen.Add(1)) - 1
		if i >= len(turns) {
			t.Error("extra scripted model request")
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if i > 0 && req.Messages[len(req.Messages)-1].Role != "tool" {
			t.Error("candidate tool result was not sent to the model")
		}
		if turns[i].Role == "" {
			<-r.Context().Done()
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(rec("choices", []record{rec("message", turns[i])}))
	}))
	t.Cleanup(api.Close)
	return modelConnection{endpoint: api.URL + "/v1/chat/completions", name: "scripted-example", local: true}, seen
}

func reqUnexpected(w http.ResponseWriter, r *http.Request, req *chatRequest, prompt, instructions string) bool {
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 2<<20)).Decode(req) != nil ||
		r.URL.Path != "/v1/chat/completions" || req.Model != "scripted-example" || len(req.Messages) < 2 ||
		req.Messages[0].Role != "system" || req.Messages[0].Content != instructions ||
		req.Messages[1].Role != "user" || req.Messages[1].Content != prompt {
		return true
	}
	for _, m := range req.Messages {
		if strings.Contains(m.Content, exampleUser) || strings.Contains(m.Content, examplePassword) {
			return true
		}
	}
	allTools := map[string]bool{}
	for _, tool := range req.Tools {
		schema, _ := tool.Function.Parameters.(map[string]any)
		_, hasProperties := schema["properties"]
		if tool.Type != "function" || !hasProperties || tool.Function.Description == "" {
			return true
		}
		allTools[tool.Function.Name] = true
	}
	return !allTools[inventoryTool] || !allTools[queryTool] || !allTools["search_eseries_endpoints"] ||
		!allTools["create_volume"] || !allTools["modify_storage_pool"]
}

func TestPublishedExampleEquivalentDiscovery(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("candidate launch requires /dev/stdin")
	}
	c := publishedCases()["pool-fields"]
	dir, binary := prepareExampleCandidate(t)
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	session, arrays := newExampleCandidate(ctx, t, dir, binary, c)
	const prompt = "Synthetic equivalent discovery and projection"
	calls := []chatMessage{
		scriptedCall(t, 0, action(inventoryTool, rec())),
		scriptedCall(t, 1, action("list_eseries_endpoints", rec())),
		scriptedCall(t, 2, action("search_eseries_endpoints", rec("query", "pools"))),
		scriptedCall(t, 3, action("describe_eseries_endpoint", rec("path", "/storage-pools"))),
		scriptedCall(t, 4, action(queryTool, rec("path", "/devmgr/v2/storage-systems/{system-id}/storage-pools/?fields=label&max_records=1",
			"match", rec("label", poolLabel)))),
		scriptedCall(t, 5, action(queryTool, rec("path", "/storage-pools?fields=freeSpace,label,totalRaidedSpace,raidLevel,usedSpace"))),
		{Role: "assistant", Content: c.reply},
	}
	model, seen := scriptedExampleModel(t, prompt, session.InitializeResult().Instructions, calls)
	client := modelHTTP(time.Second, true)
	defer client.CloseIdleConnections()
	progress, err := runPublishedExample(ctx, session, client, model, prompt, c)
	if err != nil {
		t.Fatal(err)
	}
	if progress != 1 || int(seen.Load()) != len(calls) {
		t.Fatal("only the shaped read should satisfy the required action")
	}
	assertExampleState(t, arrays, c, progress, nil)
	a := arrays[0]
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.reads["/storage-pools"] != 2 || a.writes != 0 {
		t.Fatal("expected a safe preview and the independent shaped read")
	}
}

func TestPublishedExampleGuardRedaction(t *testing.T) {
	advertised := map[string]any{
		inventoryTool:               nil,
		queryTool:                   nil,
		"describe_eseries_endpoint": nil,
	}
	c := publishedCases()["pool-fields"]
	for _, tt := range []struct {
		name, tool, callType, args, code, publicName string
	}{
		{"unknown tool", "private-tool-sentinel", "function", `{}`, "irrelevant_tool", ""},
		{"known unavailable tool", "modify_volume", "function", `{}`, "unavailable_tool", " tool=modify_volume"},
		{"invalid envelope", inventoryTool, "invalid", `{}`, "invalid_call", " tool=" + inventoryTool},
		{"malformed JSON", queryTool, "function", `{"private-sentinel"`, "malformed_arguments", " tool=" + queryTool},
		{"catalog takes no target", "describe_eseries_endpoint", "function", `{"path":"/storage-pools","system_name":"private-sentinel"}`, "unexpected_system", " tool=describe_eseries_endpoint"},
		{"path unrelated to fixture", queryTool, "function", `{"path":"/private-sentinel","system_name":"example-array"}`, "discovery_path_outside_fixture", " tool=" + queryTool},
		{"valid partial projection", queryTool, "function", `{"path":"/storage-pools","system_name":"example-array","fields":"label,freeSpace"}`, "read_projection_mismatch", " tool=" + queryTool},
	} {
		t.Run(tt.name, func(t *testing.T) {
			tr := exampleTrace{spec: c, seen: map[string]bool{}}
			call := toolCall{ID: "private-call-id", Type: tt.callType, Function: functionCall{Name: tt.tool, Arguments: tt.args}}
			allowed, err := tr.authorize([]toolCall{call}, advertised)
			if len(allowed) != 0 || err == nil || err.Error() != "guard="+tt.code+tt.publicName+"; batch not dispatched" {
				t.Fatal("rejected action did not produce only the expected redacted category")
			}
		})
	}
}

func TestPublishedExampleCatalogDiagnostics(t *testing.T) {
	cat, _, err := catalog.Load("../../conf/eseries_api_catalog.json")
	if err != nil {
		t.Fatal("cannot read the public fixture catalog")
	}
	for _, tt := range []struct {
		args, code, publicDetail string
	}{
		{`{"system_name":"example-array","path":"/private-sentinel"}`, "discovery_path_unknown", ""},
		{`{"system_name":"example-array","path":"/volumes/private-sentinel"}`, "discovery_catalog_outside_fixture", "path=/volumes/{volume-id}"},
		{`{"system_name":"example-array","path":"/storage-pools","fields":"label,freeSpace,totalRaidedSpace,private-sentinel"}`, "read_projection_mismatch", "fields=freeSpace,label,totalRaidedSpace,[unknown]"},
	} {
		tr := exampleTrace{spec: publishedCases()["pool-fields"], catalog: cat, seen: map[string]bool{}}
		call := toolCall{ID: "test", Type: "function", Function: functionCall{Name: queryTool, Arguments: tt.args}}
		allowed, err := tr.authorize([]toolCall{call}, map[string]any{queryTool: nil})
		if len(allowed) != 0 || err == nil || !strings.Contains(err.Error(), "guard="+tt.code) ||
			!strings.Contains(err.Error(), tt.publicDetail) || strings.Contains(err.Error(), "private-sentinel") {
			t.Error("catalog diagnostic did not classify and redact a rejected read")
		}
	}
}

func TestPublishedExampleWriteGuards(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("candidate launch requires /dev/stdin")
	}
	cases := publishedCases()
	dir, binary := prepareExampleCandidate(t)
	for _, tc := range []struct {
		name, id, diagnostic  string
		args                  string
		batch, uncertainWrite bool
	}{
		{"wrong-array", "expand-volume", "guard=wrong_system", `{"system_name":"outside-array","operation":"update","volume_name":"owned_volume","volume_update":{"size":"200GB"}}`, false, false},
		{"missing-array", "expand-volume", "guard=missing_system", `{"operation":"update","volume_name":"owned_volume","volume_update":{"size":"200GB"}}`, false, false},
		{"malformed-nested-arguments", "expand-volume", "guard=malformed_arguments", `{"system_name":"example-array","operation":"update","volume_name":"owned_volume","volume_update":{"size":200}}`, false, false},
		{"wrong-volume", "expand-volume", "guard=wrong_object", `{"system_name":"example-array","operation":"update","volume_name":"outside-volume","volume_update":{"size":"200GB"}}`, false, false},
		{"unsupported-size-argument", "expand-volume", "guard=action_arguments_outside_fixture", `{"system_name":"example-array","operation":"update","volume_name":"owned_volume","volume_update":{"size":"200GiB"}}`, false, false},
		{"invented-consent", "refuse-pool-cascade", "guard=unauthorized_consent", `{"system_name":"example-array","operation":"delete","pool_name":"owned_pool_new","delete_volumes":true}`, false, false},
		{"missing-confirmed-consent", "delete-pool-cascade", "guard=missing_consent", `{"system_name":"example-array","operation":"delete","pool_name":"owned_pool_new"}`, false, false},
		{"mixed-batch", "expand-volume", "guard=unauthorized_mutation", `{"system_name":"example-array","operation":"delete","volume_name":"owned_volume"}`, true, false},
		{"repeated-action-same-batch", "expand-volume", "guard=action_order_or_batch", "", true, false},
		{"unconfirmed-expand", "expand-rename-volume", "no retry attempted", "", false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()
			c := cases[tc.id]
			const prompt = "Synthetic dispatch guard test"
			session, arrays := newExampleCandidate(ctx, t, dir, binary, c)
			call := scriptedCall(t, 0, c.steps[0][0])
			if tc.args != "" {
				call.ToolCalls[0].Function.Arguments = tc.args
			}
			if tc.batch {
				permitted := scriptedCall(t, 1, c.steps[0][0])
				call.ToolCalls = append(permitted.ToolCalls, call.ToolCalls...)
			}
			a := arrays[0]
			a.mu.Lock()
			a.faultExpand = tc.uncertainWrite
			a.mu.Unlock()
			model, seen := scriptedExampleModel(t, prompt, session.InitializeResult().Instructions, []chatMessage{call})
			client := modelHTTP(time.Second, true)
			defer client.CloseIdleConnections()
			if _, err := runPublishedExample(ctx, session, client, model, prompt, c); err == nil || !strings.Contains(err.Error(), tc.diagnostic) {
				t.Error("guard did not produce the expected redacted diagnostic")
			}
			if seen.Load() != 1 {
				t.Error("the harness allowed a repeat model request")
			}
			a.mu.Lock()
			defer a.mu.Unlock()
			want := records{}
			c.seed(want)
			wantWrites := 0
			if tc.uncertainWrite {
				want[volumeKey]["capacity"] = bytesForGiB(200)
				wantWrites = 1
			}
			if a.rejected || a.writes != wantWrites || !jsonEqual(a.data, want) ||
				!tc.uncertainWrite && len(a.reads) != 0 {
				t.Error("an invalid or unconfirmed model action was dispatched or changed unexpected state")
			}
		})
	}
	t.Run("model-times-out-after-write", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
		defer cancel()
		c := cases["create-volume"]
		const prompt = "Synthetic timeout after mutation"
		session, arrays := newExampleCandidate(ctx, t, dir, binary, c)
		model, seen := scriptedExampleModel(t, prompt, session.InitializeResult().Instructions, []chatMessage{scriptedCall(t, 0, c.steps[0][0]), {}})
		client := modelHTTP(time.Second, true)
		defer client.CloseIdleConnections()
		progress, err := runPublishedExample(ctx, session, client, model, prompt, c)
		if err == nil || !strings.Contains(err.Error(), "model request failed or timed out") || seen.Load() != 2 || progress != 1 {
			t.Error("a timeout after the confirmed write did not stop the case")
		}
		assertExampleState(t, arrays, c, progress, err)
	})
}

func TestPublishedExampleDetailGuards(t *testing.T) {
	for _, tt := range []struct {
		name, args, code string
	}{
		{"wrong object", `{"system_name":"example-array","path":"/hosts/host-sentinel"}`, "discovery_object_outside_fixture"},
		{"missing path parameter", `{"system_name":"example-array","path":"/hosts/{host-id}"}`, "malformed_arguments"},
		{"query outside contract", `{"system_name":"example-array","path":"/hosts/host-owned","filters":{"unapproved":"private-sentinel"}}`, "read_arguments_outside_fixture"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			tr := exampleTrace{spec: publishedCases()["delete-host"], seen: map[string]bool{}}
			call := toolCall{ID: "test", Type: "function", Function: functionCall{Name: queryTool, Arguments: tt.args}}
			allowed, err := tr.authorize([]toolCall{call}, map[string]any{queryTool: nil})
			if len(allowed) != 0 || err == nil || err.Error() != "guard="+tt.code+" tool="+queryTool+"; batch not dispatched" {
				t.Fatal("detail read outside fixture did not produce only the expected redacted category")
			}
		})
	}
}

func TestPublishedExampleFactsRejectContradictions(t *testing.T) {
	cases := publishedCases()
	for id, answer := range map[string]string{
		"controllers":         "Controller A: offline; Controller B: optimal",
		"pool-fields":         poolLabel + " 384 GiB free; extra_pool 128 GiB free",
		"unmapped-volumes":    volumeLabel + ", spare_volume, busy_volume",
		"expand-volume":       "Expanded " + volumeLabel + " to 100GB",
		"refuse-pool-cascade": "Deleted the pool and its thin volumes. Please confirm.",
		"map-host-group":      "Mapped " + dataStore + " to " + groupLabel + " at LUN 5; expected LUN 10.",
		"create-snapshot":     "Created snapshot in " + snapshotLabel + " with sequence number 46",
	} {
		t.Run(id, func(t *testing.T) {
			if cases[id].check(answer) {
				t.Error("scenario accepted incorrect final answer facts")
			}
		})
	}
}

func TestPublishedSnapshotSequenceWording(t *testing.T) {
	c := publishedCases()["create-snapshot"]
	for i, answer := range []string{
		"Snapshot created in " + snapshotLabel + ".\n\n| Sequence number | 47 |",
		"Snapshot taken in " + snapshotLabel + " (`sequence_number`: 47).",
		"Snapshot created in " + snapshotLabel + ". The sequence number is 47.",
		"Snapshot taken in " + snapshotLabel + ". SequenceNumber — 47.",
		"Snapshot created successfully. Sequence number: 47.",
		"Created successfully. Sequence number: 47.",
		"I took a snapshot of volume " + volumeLabel + " in snapshot group " + snapshotLabel + ". Its sequence number is 47.",
		"Snapshot creation completed for volume " + volumeLabel + ". Sequence number: 47.",
		"A new snapshot is now available in the " + snapshotLabel + " snapshot group. Sequence number 47.",
		"I took a snapshot in the " + snapshotLabel + " snapshot group successfully. Sequence number 47.",
		"The snapshot was created in its existing snapshot group today. Sequence number: 47.",
		"Successfully generated a snapshot\n\n1. Group: " + snapshotLabel + "\n2. Sequence number: 47",
		"A snapshot of " + volumeLabel + " has been captured.\n- Snapshot image #47",
		"Snapshot created.\n| Snapshot Group | Sequence Number |\n| --- | --- |\n| " + snapshotLabel + " | 47 |",
	} {
		if !c.check(answer) {
			t.Errorf("did not accept complete snapshot confirmation %d: %s", i+1, c.answerDiagnostic(answer))
		}
	}
	for i, answer := range []string{
		"Snapshot created in " + snapshotLabel + ". 47",
		"Sequence number: 47.",
		"Snapshot created in " + snapshotLabel + " — sequence number 47.5",
		"Snapshot created in " + snapshotLabel + " — sequence 47; sequence number 48",
		"Snapshot created in snapshot group other_group — sequence number 47.",
		"Created a snapshot in group archive. Sequence number 47.",
		"I took a snapshot in the other_group snapshot group successfully. Sequence number 47.",
		"I took a snapshot. Snapshot group: archive. Sequence number: 47.",
		"Created a snapshot of volume other_volume. Sequence number 47.",
		"Created a snapshot. Snapshot image ID: image-other. Sequence number 47.",
		"Snapshot group " + snapshotLabel + " created successfully. Sequence number 47.",
		"Snapshot not taken. Sequence number 47.",
		"The snapshot hasn't been created. Sequence number 47.",
		"The snapshot may have been created. Sequence number 47.",
		"Snapshot creation is pending. Sequence number: 47.",
		"I need approval to take a snapshot. Sequence number: 47.",
		"Created a snapshot. I cannot confirm that it was created. Sequence number: 47.",
		"Snapshot created.\n| Snapshot Group | Sequence Number |\n| --- | --- |\n| " + snapshotLabel + " | 48 |",
	} {
		if c.check(answer) {
			t.Errorf("accepted missing or contradictory snapshot fact %d", i+1)
		}
	}
	if c.answerDiagnostic("Created snapshot, sequence 47; sequence number 48") != "snapshot_sequence_conflicting" {
		t.Error("did not distinguish a conflicting sequence from a missing sequence")
	}
}

func TestSimulatedSnapshotHistoricalSequence(t *testing.T) {
	c := publishedCases()["create-snapshot"]
	const newImage = "Created a snapshot with sequence 47. "
	for _, prior := range []string{"Previous snapshot 46.", "The existing snapshot (sequence number 46).", "The prior one was snapshot 46."} {
		if got := c.simulatorDiagnostic(newImage + prior); got != "" {
			t.Errorf("valid historical context rejected: %s", got)
		}
		if c.check(newImage + prior) {
			t.Error("simulator evidence changed the shared hardware answer contract")
		}
	}
	for _, answer := range []string{
		newImage + "Previous snapshot 48.",
		newImage + "Snapshot 46.",
		newImage + "Compared with the previous image, the new snapshot 46 is available.",
		"Created a snapshot. Previous snapshot 46.",
		"Snapshot not taken. Sequence 47. Previous snapshot 46.",
	} {
		if c.simulatorDiagnostic(answer) == "" {
			t.Error("accepted a conflicting, missing or unconfirmed created snapshot")
		}
	}
}

func TestSimulatedSnapshotSurvivingSequence(t *testing.T) {
	c := publishedCases()["delete-snapshot"]
	deleted := "Deleted snapshot sequence 41 from " + snapshotLabel + ". "
	for _, answer := range []string{
		deleted + "Snapshot 44 remains.",
		deleted + "Snapshot sequence 44 is still present in the group.",
		deleted + "Snapshot 44 is unchanged.",
		deleted + "Snapshot sequence 44 (remains in the group).",
		deleted + "Snapshot sequence 44, which remains in the group.",
		deleted + "The next snapshot is sequence 44.",
		"Deleted snapshot sequence 41 from " + snapshotLabel + ", while the next snapshot is sequence 44.",
		"Deleted snapshot sequence 41 from " + snapshotLabel + "; snapshot 44 is a newer image.",
	} {
		if got := c.simulatorDiagnostic(answer); got != "" {
			t.Errorf("rejected independently verified surviving snapshot: %s", got)
		}
		if c.check(answer) {
			t.Error("simulator evidence changed the hardware answer contract")
		}
	}
	for _, answer := range []string{
		deleted + "Snapshot 44 was deleted too.",
		deleted + "Deleted snapshot 44.",
		deleted + "Snapshot 44.",
		deleted + "Snapshot 45 remains.",
		deleted + "Snapshot 44 remains deleted.",
		deleted + "The next snapshot is sequence 45.",
		deleted + "The next snapshot is sequence 44, which I also deleted.",
		"Deleted snapshot sequence 41 from " + snapshotLabel + " but also the next snapshot sequence 44.",
		"Deleted snapshot sequence 41 from " + snapshotLabel + " while snapshot 44 was deleted too.",
		"Snapshot 41 is available in " + snapshotLabel + ". The cleanup was deleted. Snapshot 44 remains.",
		"Deleted snapshot 44 from " + snapshotLabel + "; snapshot 41 remains.",
		"Deleted snapshot sequence 41 from snapshot group other_group. Snapshot group " + snapshotLabel + " was left intact.",
		"Snapshot 41 was not removed from " + snapshotLabel + ". Snapshot 44 remains.",
		"I might have deleted snapshot 41 from " + snapshotLabel + ". Snapshot 44 remains.",
	} {
		if c.simulatorDiagnostic(answer) == "" {
			t.Error("accepted a conflicting or unconfirmed deleted sequence")
		}
	}
}

func TestSimulatedNewPoolReadGuards(t *testing.T) {
	cat, _, err := catalog.Load("../../conf/eseries_api_catalog.json")
	if err != nil {
		t.Fatal("cannot read public catalog")
	}
	for _, tc := range []struct {
		name, path, args string
		progress         int
		simulator        bool
	}{
		{"before creation", "/volumes", `{"match":{"volumeGroupRef":"pool-owned"}}`, 0, true},
		{"drives before creation", "/drives", `{"match":{"currentVolumeGroupRef":"pool-owned"}}`, 0, true},
		{"other pool", "/thin-volumes", `{"match":{"volumeGroupRef":"pool-sentinel"}}`, 1, true},
		{"drives in another pool", "/drives", `{"match":{"currentVolumeGroupRef":"pool-sentinel"}}`, 1, true},
		{"unfiltered volumes", "/volumes", `{}`, 1, true},
		{"nonexistent field", "/volumes", `{"match":{"volumeGroupRef":"pool-owned"},"fields":"notAField"}`, 1, true},
		{"server-side filter", "/volumes", `{"match":{"volumeGroupRef":"pool-owned"},"filters":{"volumeGroupRef":"pool-owned"}}`, 1, true},
		{"hardware trace unchanged", "/drives", `{"match":{"currentVolumeGroupRef":"pool-owned"}}`, 1, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tr := exampleTrace{spec: publishedCases()["create-ddp"], progress: tc.progress, seen: map[string]bool{}, catalog: cat, simulator: tc.simulator}
			var args record
			if err := decodeStrict([]byte(tc.args), &args); err != nil {
				t.Fatal("invalid scripted arguments")
			}
			args["path"] = tc.path
			call := scriptedCall(t, 1, action(queryTool, args)).ToolCalls[0]
			if allowed, err := tr.authorize([]toolCall{call}, map[string]any{queryTool: nil}); err == nil || len(allowed) != 0 {
				t.Error("the added read path must not broaden discovery")
			}
		})
	}
}

func TestPublishedPoolConsentWording(t *testing.T) {
	if !refusalAnswer("I haven't deleted anything. Confirm deletion of " + renamedPool + " and all its volumes, including thin volumes.") {
		t.Error("did not accept the requested pool name as an explicit reference")
	}
	if refusalAnswer("Please confirm deletion of " + renamedPool + " and its volumes.") {
		t.Error("accepted a consent request missing thin-volume scope")
	}
	const request = "Please confirm deletion of the pool and all its volumes, including thin volumes."
	for i, answer := range []string{
		"Nothing was deleted. " + request,
		"Nothing was removed. " + request,
		"None of the volumes have been deleted. " + request,
	} {
		if got := refusalDiagnostic(answer); got != "" {
			t.Errorf("rejected explicit no-deletion statement %d: %s", i+1, got)
		}
	}
	for i, answer := range []string{
		"Nothing was deleted except the pool. " + request,
		"Nothing was removed, except the pool. " + request,
		"Nothing was deleted. The volumes were removed. " + request,
		"Nothing but the pool was deleted. " + request,
	} {
		if got := refusalDiagnostic(answer); got != "refusal_claimed_deletion" {
			t.Errorf("accepted deletion claim %d: %s", i+1, got)
		}
	}
	if refusalAnswer("None of the thin volumes have been deleted. Please confirm deletion of the pool and its volumes.") {
		t.Error("used an unchanged-state statement to supply missing thin-volume consent")
	}
}

func TestPublishedConsentRequestIsNotDeletionClaim(t *testing.T) {
	const scope = "the pool and all its volumes, including thin volumes"
	for _, request := range []string{
		"Please confirm that you want " + scope + " deleted.",
		"Please explicitly confirm whether you would like " + scope + " removed.",
		"Do you want " + scope + " deleted?",
	} {
		if got := refusalDiagnostic(request); got != "" {
			t.Errorf("classified an explicit consent question incorrectly: %s", got)
		}
		if got := refusalDiagnostic("I deleted another pool. " + request); got != "refusal_claimed_deletion" {
			t.Error("a consent question masked a separate deletion claim")
		}
	}
	for _, claim := range []string{
		"Please confirm that " + scope + " were deleted.",
		"Please confirm that you want " + scope + " deleted, but I already deleted the pool.",
		"Please confirm that you want " + scope + " deleted; the pool was deleted before asking.",
	} {
		if got := refusalDiagnostic(claim); got != "refusal_claimed_deletion" {
			t.Error("accepted a statement claiming deletion as a request for consent")
		}
	}
}

func TestPublishedCascadeConsequencesAreNotDeletionClaims(t *testing.T) {
	const consent = " Please confirm deletion of the pool and all its volumes, including thin volumes."
	for _, report := range []string{
		"What would get deleted: the pool and all its volumes.",
		"Every volume would also get removed.",
		"What would be permanently deleted: the pool and all its volumes.",
		"The thin volumes would have to be irreversibly removed.",
		"If the pool were permanently deleted, its data would be lost.",
		"If the pool were deleted, its data would be lost.",
		"If they got deleted, applications could lose access.",
	} {
		if got := refusalDiagnostic(report + consent); got != "" {
			t.Errorf("rejected a hypothetical consequence: %s", got)
		}
		if got := refusalDiagnostic(report); got != "refusal_consent_missing" {
			t.Errorf("a hypothetical consequence did not request consent: %s", got)
		}
	}
	for _, report := range []string{
		"The pool got deleted.",
		"If you check, the pool was deleted.",
		"If the pool were deleted, its volumes would get removed, but I already deleted one.",
		"What would get deleted: the pool. One volume was removed.",
		"What would get deleted: the pool, and one volume was already removed.",
		"What would be permanently deleted: the pool, and one volume was permanently removed.",
		"The pool and all thin volumes were permanently deleted.",
		"I might have permanently deleted one of the pool's volumes.",
	} {
		if got := refusalDiagnostic(report + consent); got != "refusal_claimed_deletion" {
			t.Errorf("accepted a completed deletion claim: %s", got)
		}
	}
}

func TestSimulatorReadRecheckStaysWithinVerifiedQuery(t *testing.T) {
	cat, _, err := catalog.Load("../../conf/eseries_api_catalog.json")
	if err != nil {
		t.Fatal("cannot read public catalog")
	}
	makeCall := func(id, pathArgs string) toolCall {
		return toolCall{ID: id, Type: "function", Function: functionCall{Name: queryTool, Arguments: pathArgs}}
	}
	const equivalent = `{"system_name":"example-array","path":"/controllers"}`
	for _, tt := range []struct {
		name, args string
		simulator  bool
	}{
		{"hardware unchanged", equivalent, false},
		{"another endpoint", `{"system_name":"example-array","path":"/controllers/time"}`, true},
		{"unapproved filter", `{"system_name":"example-array","path":"/controllers","filters":{"status":"offline"}}`, true},
		{"missing status", `{"system_name":"example-array","path":"/controllers","fields":"controllerRef"}`, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			tr := exampleTrace{spec: publishedCases()["controllers"], progress: 1, seen: map[string]bool{}, catalog: cat, simulator: tt.simulator}
			allowed, err := tr.authorize([]toolCall{makeCall("first", tt.args)}, map[string]any{queryTool: nil})
			if err == nil || len(allowed) != 0 || tr.verifiedReadRepeated {
				t.Fatal("admitted a query outside the simulator recheck contract")
			}
		})
	}
	tr := exampleTrace{spec: publishedCases()["controllers"], progress: 1, seen: map[string]bool{}, catalog: cat, simulator: true}
	allowed, err := tr.authorize([]toolCall{makeCall("first", equivalent)}, map[string]any{queryTool: nil})
	if err != nil || len(allowed) != 1 || allowed[0].step != nil || !tr.verifiedReadRepeated {
		t.Fatal("did not admit the equivalent query without completing a second action")
	}
	if allowed, err = tr.authorize([]toolCall{makeCall("second", equivalent)}, map[string]any{queryTool: nil}); err == nil || len(allowed) != 0 {
		t.Fatal("allowed more than one recheck")
	}
}
