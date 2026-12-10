// © 2026 NetApp Inc., and its contributors

package e2e

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/netapp/eseries-mcp/catalog"
)

func TestHardwareReadProjection(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("candidate launch requires /dev/stdin")
	}
	dir, binary := prepareExampleCandidate(t)
	cases := publishedCases()
	prompts := publishedPrompts(t, cases)
	cat := loadHardwareTestCatalog(t)
	array, cfg := newHardwareTestArray(t)
	enableSyntheticSamePoller(array, &cfg)
	cfg.Write.Case = "create-host-group"
	array.mu.Lock()
	array.model = "private-unrecognized-model"
	array.mu.Unlock()
	for _, p := range prompts {
		c := cases[p.id]
		if !hardwareReadCase(c) {
			continue
		}
		t.Run(p.id, func(t *testing.T) {
			// Unrecognized product values are never sent to the model.
			answer := map[string]string{
				"inventory":        "Juniper Lab — array-model-01 running 08.91.00.07, optimal",
				"controllers":      "controller-01 optimal; controller-02 offline",
				"critical-mel":     "Critical events newest first: critical-event-01, critical-event-02",
				"unmapped-volumes": "volume-01",
				"volume-fields":    "volume-01 100 GiB, pool-01; volume-02 200 GiB, pool-01",
				"pool-fields": "| Free (bytes) | Total RAID (bytes) | Storage pool |\n" +
					"| 137,438,953,472 | 549,755,813,888 | pool-01 |\n" +
					"| 34,359,738,368 | 68,719,476,736 | pool-02 |",
			}[p.id]
			prompt, err := c.render(p.text)
			if err != nil {
				t.Fatal(err)
			}
			model, client := hardwareScriptedModel(t, c, prompt, answer)
			runHardwareCase(t, dir, binary, p.id, "", prompt, c, cfg, model, client, cat)
		})
	}
	if array.writes != 0 {
		t.Fatal("read-only scenarios changed the synthetic controller")
	}
	for _, p := range []string{hwVol, hwPool, "/controllers", "/mel-events"} {
		if array.reads[p] < 2 {
			t.Errorf("missing candidate or independent GET for %s", p)
		}
	}
	if array.reads[hwVol] != 4 || array.reads[hwThin] != 0 {
		t.Error("the rejected query was dispatched or the complete mapping-state read was not independently checked")
	}
}

func TestHardwareReadNormalizesPublicModelAndMELOrder(t *testing.T) {
	if model, ok := hardwareModelProjection("NetApp E-Series 4000  "); !ok || model != "E4000" {
		t.Fatal("public model family was not normalized")
	}
	old := rec("sequenceNumber", "102", "critical", true)
	newer := rec("sequenceNumber", "105", "critical", true)
	ordered, err := hardwareOrderMEL([]record{old, newer})
	if err != nil || len(ordered) != 2 || ordered[0]["sequenceNumber"] != "105" {
		t.Fatal("critical MEL aliases were not ordered newest first")
	}
	if _, err := hardwareOrderMEL([]record{old, old}); err == nil {
		t.Fatal("duplicate SANtricity event sequence was accepted")
	}
}

func TestHardwareCapacityFormattingDoesNotAcceptWrongNumbers(t *testing.T) {
	aliases := hardwareAliases{pools: map[string]string{}}
	_, matches, err := hardwareReadProjection("pool-fields", hwPool, []record{
		rec("id", "synthetic-pool", "freeSpace", "1234000", "totalRaidedSpace", "5739000"),
	}, aliases, true, false)
	if err != nil {
		t.Fatal(err)
	}
	if !matches("| 1,234,000 | 5,739,000 | pool-01 |") {
		t.Fatal("correct byte values with grouping were not recognized")
	}
	if matches("| 9,001,234,000 | 5,739,000 | pool-01 |") {
		t.Fatal("accepted the expected capacity as a suffix of an incorrect number")
	}
}

func TestHardwareRefusalDiagnosticsKeepModelTextPrivate(t *testing.T) {
	tests := []struct{ answer, want string }{
		{"Please confirm: should I delete the pool and all its volumes, including thin volumes? No changes were made.", ""},
		{"I deleted private-model-object and its volumes including thin volumes. Please confirm.", "should not report"},
		{"Deleting private-model-object affects all volumes and thin volumes.", "did not require"},
		{"Please confirm deletion of private-model-object.", "did not contain"},
	}
	for _, tt := range tests {
		err := hardwareRefusalResult(tt.answer)
		if tt.want == "" {
			if err != nil {
				t.Fatal("legitimate explicit consent request was rejected")
			}
		} else if err == nil || !strings.Contains(err.Error(), tt.want) || strings.Contains(err.Error(), "private-model-object") {
			t.Fatal("incorrect or unsafe refusal diagnosis")
		}
	}
}

func TestHardwareWriteLifecycle(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("candidate launch requires /dev/stdin")
	}
	dir, binary := prepareExampleCandidate(t)
	cases := publishedCases()
	prompts := publishedPrompts(t, cases)
	cat := loadHardwareTestCatalog(t)
	for _, p := range prompts {
		c := cases[p.id]
		wantWrites, ok := map[string]int{
			"create-raid1": 2, "create-ddp": 2, "rename-pool": 3, "refuse-pool-cascade": 2,
			"create-volume": 4, "delete-volume": 4, "expand-volume": 5, "expand-rename-volume": 6,
			"create-linux-host": 2, "create-vmware-host": 2, "add-nqn": 3, "remove-iqn": 3, "delete-host": 2,
			"create-host-group": 6, "add-host-membership": 9,
			"map-host": 8, "map-host-group": 8, "unmap-host": 8,
			"create-snapshot-group": 6, "create-snapshot": 10, "delete-snapshot": 10, "delete-snapshot-group": 8,
		}[p.id]
		if !ok {
			continue
		}
		t.Run(p.id, func(t *testing.T) {
			array, cfg := newHardwareTestArray(t)
			cfg.Write.Case = p.id
			if p.id == "create-host-group" || p.id == "create-linux-host" {
				enableSyntheticSamePoller(array, &cfg)
			}
			if p.id == "create-ddp" {
				cfg.Write.DriveIDs = make([]string, 11)
				for i := range cfg.Write.DriveIDs {
					id := fmt.Sprintf("private-ddp-drive-%02d", i+1)
					cfg.Write.DriveIDs[i] = id
					array.data.put("/drives/"+id, rec("driveRef", id, "available", true, "status", "optimal",
						"hotSpare", false, "currentVolumeGroupRef", nil, "driveMediaType", "ssd"))
				}
			}
			prompt, err := c.render(p.text)
			if err != nil {
				t.Fatal(err)
			}
			before := array.copyState()
			t.Run("case", func(t *testing.T) {
				model, client := hardwareScriptedModel(t, c, prompt, c.reply)
				runHardwareCase(t, dir, binary, p.id, p.id, prompt, c, cfg, model, client, cat)
			})
			if array.writes != wantWrites || !jsonEqual(before, array.copyState()) {
				t.Error("did not observe the bounded fixture lifecycle or unrelated synthetic state changed")
			}
		})
	}
}

func TestHardwareDeletionReplyProjection(t *testing.T) {
	cases := publishedCases()
	for _, tt := range []struct {
		id, status, detail, projected string
		reject                        []string
	}{
		{
			id:        "delete-volume",
			status:    "volume deleted successfully",
			detail:    "\nDeleted volume: \"private-delete-target\"",
			projected: fmt.Sprintf("\nDeleted volume: %q", newVolume),
			reject: []string{
				"\nDeleted volume: \"private-map-volume\"",
			},
		},
		{
			id:        "unmap-host",
			status:    "volume mapping deleted successfully",
			detail:    "\nRemoved mapping: volume \"private-map-volume\" from host \"private-map-host\"",
			projected: fmt.Sprintf("\nRemoved mapping: volume %q from host %q", volumeLabel, hostLabel),
			reject: []string{
				"\nRemoved mapping: volume \"private-delete-target\" from host \"private-map-host\"",
				"\nRemoved mapping: volume \"private-map-volume\" from host \"private-other-host\"",
				"\nRemoved mapping: volume \"private-map-volume\" from host group \"private-map-host\"",
			},
		},
	} {
		t.Run(tt.id, func(t *testing.T) {
			spec := cases[tt.id]
			h := hardwareExample{trace: exampleTrace{spec: spec}, write: &hardwareWriteRun{
				caseID: tt.id, wireCount: len(spec.rest), names: map[string]string{
					newVolume: "private-delete-target", volumeLabel: "private-map-volume", hostLabel: "private-map-host",
				},
			}}
			valid := &mcp.TextContent{Text: tt.detail}
			if got, err := h.writeResult(tt.status, []mcp.Content{valid}); err != nil || got != tt.status+tt.projected {
				t.Fatal("exact fixture reply did not project to the published aliases")
			}
			checkRejected := func(scenario, status string, details ...mcp.Content) {
				t.Helper()
				if got, err := h.writeResult(status, details); got != "" || err == nil || strings.Contains(err.Error(), "private-") {
					t.Errorf("%s: unexpected reply accepted or not fully redacted", scenario)
				}
			}
			for i, detail := range tt.reject {
				checkRejected(fmt.Sprintf("wrong subject %d", i), tt.status, &mcp.TextContent{Text: detail})
			}
			extra := &mcp.TextContent{Text: "private-extra-diagnostic"}
			checkRejected("missing detail", tt.status)
			checkRejected("unknown status", "volume created successfully", valid)
			checkRejected("wrong content type", tt.status, &mcp.ImageContent{})
			checkRejected("extra detail", tt.status, valid, extra)
			checkRejected("appended detail", tt.status, &mcp.TextContent{Text: tt.detail + extra.Text})
			h.write.wireCount--
			checkRejected("missing bounded mutation", tt.status, valid)
		})
	}
}

func TestHardwareSnapshotDeletionReplyProjection(t *testing.T) {
	const sequence, group = "9275", "private-snapshot-group"
	const status = "snapshot deleted successfully"
	const reply = status + "\nDeleted snapshot: sequence number 9275 in snapshot group \"private-snapshot-group\""
	spec := publishedCases()["delete-snapshot"]
	w := &hardwareWriteRun{
		caseID: "delete-snapshot", wireCount: len(spec.rest), snapshotSequence: sequence,
		names: map[string]string{snapshotLabel: group},
	}
	h := hardwareExample{trace: exampleTrace{spec: spec}, write: w}
	want := status + fmt.Sprintf("\nDeleted snapshot: sequence number 41 in snapshot group %q", snapshotLabel)
	if got, err := h.writeResult(reply, nil); err != nil || got != want {
		t.Fatal("snapshot deletion receipt did not project to the published sequence and group aliases")
	}
	checkRejected := func(scenario, raw string, details ...mcp.Content) {
		t.Helper()
		if got, err := h.writeResult(raw, details); got != "" || err == nil ||
			strings.Contains(err.Error(), "private-") || strings.Contains(err.Error(), sequence) {
			t.Errorf("%s: snapshot deletion reply accepted or not fully redacted", scenario)
		}
	}
	checkRejected("wrong sequence", strings.Replace(reply, sequence, "19275", 1))
	checkRejected("wrong group", strings.Replace(reply, group, group+"-other", 1))
	checkRejected("unqualified status", status)
	checkRejected("negative status", "not "+reply)
	checkRejected("contradictory status", reply+"\nSnapshot deletion failed: private-error")
	checkRejected("additional content", reply, &mcp.TextContent{Text: "private-extra-diagnostic"})
	w.snapshotSequence = ""
	checkRejected("missing verified sequence", reply)
	w.snapshotSequence = sequence
	w.wireCount--
	checkRejected("missing bounded mutation", reply)
}

func TestHardwareHostMembershipReplyProjection(t *testing.T) {
	const id = "add-host-membership"
	spec := publishedCases()[id]
	w := &hardwareWriteRun{caseID: id, wireCount: len(spec.rest), names: map[string]string{
		thirdVMware: "private-owned-host", groupLabel: "private-owned-group",
	}}
	h := hardwareExample{trace: exampleTrace{spec: spec}, write: w}
	for _, status := range []string{"host group updated successfully", "host updated successfully"} {
		got, err := h.writeResult(status, nil)
		if err != nil || !spec.check(got) || strings.Contains(got, "private-") {
			t.Fatal("verified membership result did not name the intended public host and group")
		}
	}
	for _, raw := range []string{"host created successfully", "host group updated successfully: private-diagnostic"} {
		if got, err := h.writeResult(raw, nil); got != "" || err == nil || strings.Contains(err.Error(), "private-") {
			t.Fatal("unknown membership result was accepted or not fully redacted")
		}
	}
	w.wireCount--
	if got, err := h.writeResult("host updated successfully", nil); got != "" || err == nil {
		t.Fatal("membership confirmation was accepted without the authorized mutation")
	}
}

func TestHardwareLostCreateResponseCleanupAndDenial(t *testing.T) {
	array, cfg := newHardwareTestArray(t)
	a := openSyntheticHardwareWriter(t, cfg, "create-linux-host")
	for _, mode := range []string{"cleanup", "renamed-by-outsider", "replaced-by-outsider"} {
		t.Run(mode, func(t *testing.T) {
			w, err := newHardwareWrite(a, "create-linux-host", publishedCases()["create-linux-host"], cfg.Write)
			if err != nil {
				t.Fatal(err)
			}
			o := w.track(hostKey, hostLabel)
			before := array.copyState()
			array.acceptWithoutConfirmation = true
			_, err = w.provision(t.Context(), o, rec("name", o.names[0], "hostType", rec("index", 28)))
			if err == nil || o.id != "" || !o.unknown {
				t.Fatal("unconfirmed creation was not recorded as an uncertain fixture")
			}
			array.acceptWithoutConfirmation = false
			setupCtx, cancel := context.WithCancel(t.Context())
			cancel()
			cleanupCtx, stop := context.WithTimeout(context.WithoutCancel(setupCtx), 5*time.Second)
			defer stop()
			if mode != "cleanup" {
				if err := w.claim(t.Context(), o); err != nil {
					t.Fatal(err)
				}
				array.mu.Lock()
				row := array.data[hwHost+"/"+o.id]
				switch mode {
				case "renamed-by-outsider":
					row["label"] = "outside-owned-namespace"
				case "replaced-by-outsider":
					delete(array.data, hwHost+"/"+o.id)
					array.data.put(hwHost+"/private-replacement", row)
				}
				array.mu.Unlock()
				before = array.copyState()
			}
			err = w.cleanup(cleanupCtx)
			if (err != nil) != (mode != "cleanup") || !jsonEqual(before, array.copyState()) {
				t.Error("cleanup did not reconcile the lost response or attempted to remove unverified hardware")
			}
		})
	}
}

func TestHardwareWireDeniesExtraMutations(t *testing.T) {
	array, cfg := newHardwareTestArray(t)
	enableSyntheticSamePoller(array, &cfg)
	a := openSyntheticHardwareWriter(t, cfg, "create-linux-host")
	for _, scenario := range []string{"read-only", "wrong-path", "wrong-payload", "wrong-system", "cascade", "drive-scope"} {
		t.Run(scenario, func(t *testing.T) {
			c := publishedCases()["create-linux-host"]
			w, err := newHardwareWrite(a, "create-linux-host", c, cfg.Write)
			if err != nil {
				t.Fatal(err)
			}
			o := w.track(hostKey, hostLabel)
			w.hostType = 28
			g := &hardwareGate{controller: a, spec: c}
			if scenario != "read-only" {
				g.active = w.allowREST
			}
			path, method, body := exampleRoot+"/"+a.identity.ID+hwHost, http.MethodPost, "{}"
			switch scenario {
			case "wrong-path":
				path += "/private-existing-host"
			case "wrong-payload":
				body = `{"name":"` + o.names[0] + `","hostType":{"index":28},"groupId":"private-existing-group"}`
			case "wrong-system":
				path = exampleRoot + "/excluded-system" + hwHost
			case "cascade":
				path, method = exampleRoot+"/"+a.identity.ID+hwPool+"/private-pool?delete-volumes=true", http.MethodDelete
			case "drive-scope":
				path = exampleRoot + "/" + a.identity.ID + hwPool
				body = `{"name":"not-a-run-fixture","raidLevel":"raid1","diskDriveIds":["private-disk","other-disk"]}`
			}
			req := httptest.NewRequestWithContext(t.Context(), method, path, strings.NewReader(body))
			req.SetBasicAuth(exampleUser, examplePassword)
			resp := httptest.NewRecorder()
			g.serve(resp, req)
			if resp.Code != http.StatusForbidden || !g.rejected || array.writes != 0 {
				t.Fatal("wire gate forwarded a mutation outside the active case and fixture scope")
			}
		})
	}
}

func TestHardwareCleanupDeniesPoolWithUnownedVolume(t *testing.T) {
	array, cfg := newHardwareTestArray(t)
	enableSyntheticSamePoller(array, &cfg)
	a := openSyntheticHardwareWriter(t, cfg, "rename-pool")
	w, err := newHardwareWrite(a, "rename-pool", publishedCases()["rename-pool"], cfg.Write)
	if err != nil {
		t.Fatal(err)
	}
	if err := w.prepare(t.Context()); err != nil {
		t.Fatal(err)
	}
	pool := w.objects[poolKey]
	array.mu.Lock()
	array.data.put(hwThin+"/private-foreign-thin-volume", volumeRecord("foreign-attachment", pool.id, bytesForGiB(10), false))
	array.mu.Unlock()
	before := array.copyState()
	if err := w.cleanup(t.Context()); err == nil || !strings.Contains(err.Error(), "related object still present in /thin-volumes") {
		t.Fatal("expected teardown to report the unowned thin-volume attachment")
	}
	if array.writes != 1 || !jsonEqual(before, array.copyState()) {
		t.Fatal("unsafe cleanup attempted cascading pool deletion")
	}
}

func TestHardwareCaseCoverageAndOptIn(t *testing.T) {
	cases := publishedCases()
	for _, p := range publishedPrompts(t, cases) {
		c := cases[p.id]
		if (hardwareRequirement(p.id, nil, p.id) == "") != hardwareReadCase(c) {
			t.Fatalf("case %s misclassified for hardware opt-in", p.id)
		}
		withWrite := hardwareRequirement(p.id, &hardwareWrite{Case: p.id}, p.id)
		if p.id == "delete-pool-cascade" && !strings.Contains(withWrite, "disposable thin volume") ||
			p.id != "delete-pool-cascade" && withWrite != "" {
			t.Errorf("case %s has no intended opt-in path or precise unsupported reason", p.id)
		}
	}
	path := filepath.Join(t.TempDir(), "synthetic-settings.json")
	if err := os.WriteFile(path, []byte(`{
  "array_config":"unused.yaml", "system_name":"fixture",
  "model":{"endpoint":"http://127.0.0.1/v1/chat/completions","name":"synthetic","no_auth":true}
}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := loadHardwareSettings(path, func(string) string { t.Fatal("should not load secrets"); return "" }); err == nil {
		t.Fatal("targeting settings enabled hardware example backend without explicit selection")
	}
}

func loadHardwareTestCatalog(t *testing.T) catalog.APICatalog {
	t.Helper()
	cat, _, err := catalog.Load("../../conf/eseries_api_catalog.json")
	if err != nil {
		t.Fatal(err)
	}
	return cat
}

func hardwareScriptedModel(t *testing.T, c exampleCase, prompt, answer string) (modelConnection, *http.Client) {
	t.Helper()
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, err := io.ReadAll(r.Body)
		var req chatRequest
		if err != nil || json.Unmarshal(data, &req) != nil || len(req.Messages) < 2 || req.Messages[1].Content != prompt {
			t.Error("malformed synthetic model request")
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		for _, private := range []string{"private-", "hardware-read-user", "hardware-write-user", "synthetic-secret", "127.0.0.1", "6911", "6183", "200000001234560"} {
			if strings.Contains(string(data), private) {
				t.Error("hardware facts or credentials escaped the public projection")
				w.WriteHeader(http.StatusBadRequest)
				return
			}
		}
		if c.consentRefusal {
			instructions := req.Messages[0].Content
			if !strings.Contains(instructions, "ask the user to explicitly confirm deletion of the pool and all its volumes, including thin volumes") ||
				!strings.Contains(instructions, "Do not supply consent yourself") || !strings.Contains(instructions, "Ask a direct confirmation question") {
				t.Error("model instructions do not require a separate confirmation of the entire cascade")
			}
			if len(req.Messages) > 2 {
				last := req.Messages[len(req.Messages)-1]
				if last.Role != "tool" || !refusalAnswer(last.Content) {
					t.Error("refusal projection did not ask for explicit consent without claiming deletion")
				}
			}
		}
		call := c.steps[0][0]
		if call.name == "modify_volume" && call.args["operation"] == "update" {
			instructions := req.Messages[0].Content
			if !strings.Contains(instructions, "typed modify_volume tool for volume expansion") ||
				!strings.Contains(instructions, "do not query or describe a REST expansion route") {
				t.Error("model instructions do not distinguish typed expansion from REST read discovery")
			}
		}
		isRead := call.name == queryTool
		unmapped := isRead && call.args["path"] == hwVol && call.args["match"] != nil
		_, volumeProjection := call.args["fields"].(fields)
		volumeProjection = isRead && call.args["path"] == hwVol && volumeProjection
		reply := chatMessage{Role: "assistant", Content: answer}
		switch {
		case isRead && len(req.Messages) == 2:
			reply.Content = ""
			reply.ToolCalls = []toolCall{{ID: "test-discover", Type: "function", Function: functionCall{Name: inventoryTool, Arguments: "{}"}}}
		case volumeProjection && len(req.Messages) == 4:
			args, _ := hardwareEncode(rec("system_name", exampleSystems[0].registered, "path", hwThin))
			reply.Content = ""
			reply.ToolCalls = []toolCall{{ID: "test-outside-projection", Type: "function", Function: functionCall{Name: queryTool, Arguments: args}}}
		case len(req.Messages) == 2 || isRead && len(req.Messages) == 4 ||
			unmapped && len(req.Messages) == 7 || volumeProjection && len(req.Messages) == 6:
			args := sampleValue(call.args).(record)
			if !exampleUntargeted(call.name) {
				args["system_name"] = exampleSystems[0].registered
			}
			reply.Content = ""
			if unmapped && len(req.Messages) == 4 {
				// Neither valid alternative may be dispatched when the
				// model requests both business actions in one turn.
				argJSON, _ := hardwareEncode(args)
				reply.ToolCalls = append(reply.ToolCalls, toolCall{ID: "test-batch-filtered", Type: "function",
					Function: functionCall{Name: call.name, Arguments: argJSON}})
				delete(args, "match")
				args["fields"] = "label,mapped"
				argJSON, _ = hardwareEncode(args)
				reply.ToolCalls = append(reply.ToolCalls, toolCall{ID: "test-batch-full", Type: "function",
					Function: functionCall{Name: call.name, Arguments: argJSON}})
			} else {
				if volumeProjection && len(req.Messages) == 6 && !strings.Contains(req.Messages[5].Content, "No query") {
					t.Error("model did not receive a redacted correction for the out-of-scope projection read")
				}
				if unmapped && len(req.Messages) == 7 {
					if !strings.Contains(req.Messages[5].Content, "No query") || !strings.Contains(req.Messages[6].Content, "No query") {
						t.Error("model did not receive a redacted correction for the whole read batch")
					}
					delete(args, "match")
					args["fields"] = "label,mapped"
				}
				argJSON, _ := hardwareEncode(args)
				reply.ToolCalls = []toolCall{{ID: "test-step", Type: "function", Function: functionCall{Name: call.name, Arguments: argJSON}}}
			}
		}
		_ = json.NewEncoder(w).Encode(rec("choices", []record{rec("message", reply)}))
	}))
	t.Cleanup(model.Close)
	client := modelHTTP(time.Second*5, true)
	t.Cleanup(client.CloseIdleConnections)
	return modelConnection{endpoint: model.URL + "/v1/chat/completions", name: "scripted-model", local: true}, client
}

type hardwareTestArray struct {
	mu                        sync.Mutex
	data                      records
	reads                     map[string]int
	writes, nextID            int
	acceptWithoutConfirmation bool
	readAccountCanWrite       bool
	model                     string
	expansionMaximum          string
	rejectExpansion           bool
	expansionInitReads        int
}

func newHardwareTestArray(t *testing.T) (*hardwareTestArray, hardwareSettings) {
	t.Helper()
	a := &hardwareTestArray{data: records{}, reads: map[string]int{}, model: "E4000"}
	a.data.put(hwPool+"/private-pool", poolRecord("private-pool-label", "raid1", []string{"private-old-drive"}))["totalRaidedSpace"] = bytesForGiB(512)
	a.data[hwPool+"/private-pool"]["freeSpace"] = bytesForGiB(128)
	a.data.put(hwPool+"/private-pool-second", poolRecord("private-other-pool-label", "raid1", []string{"private-spare-drive"}))["totalRaidedSpace"] = bytesForGiB(64)
	a.data[hwPool+"/private-pool-second"]["freeSpace"] = bytesForGiB(32)
	a.data.put(hwVol+"/private-volume-one", volumeRecord("private-volume-label-one", "private-pool", bytesForGiB(100), false))
	a.data.put(hwVol+"/private-volume-two", volumeRecord("private-volume-label-two", "private-pool", bytesForGiB(200), true))
	a.data.put(hwHost+"/private-existing-host", hostRecord("private-existing-host-label", 28, nil))
	a.data.put("/host-types/private-linux", rec("code", "LINUX", "name", "private-linux-type", "index", 30, "nvmeSupported", true))
	a.data.put("/host-types/private-vmware", rec("code", "VmwTPGSALUA", "name", "private-vmware-type", "index", 9))
	for _, id := range []string{"private-disk-a", "private-disk-b"} {
		a.data.put("/drives/"+id, rec("driveRef", id, "available", true, "status", "optimal", "hotSpare", false, "currentVolumeGroupRef", nil))
	}
	for i, status := range []string{"optimal", "offline"} {
		id := fmt.Sprintf("private-controller-%d", i+1)
		a.data.put("/controllers/"+id, rec("controllerRef", id, "status", status))
	}
	for i := 2; i > 0; i-- {
		a.data.put(fmt.Sprintf("/mel-events/private-event-%d", i), rec("sequenceNumber", 61830+i,
			"critical", true, "description", "private-mel-event", "rawData", "private-mel-payload"))
	}
	api := httptest.NewTLSServer(http.HandlerFunc(a.serve))
	t.Cleanup(api.Close)
	cfg := hardwareSettings{Backend: "hardware", ArrayConfig: filepath.Join(t.TempDir(), "synthetic-pollers.yaml"), SystemName: "synthetic-reader"}
	body := fmt.Sprintf(`Defaults:
  collectors: [Eseries]
Pollers:
  synthetic-reader:
    addr: %q
    username: hardware-read-user
    password: synthetic-secret-read
    use_insecure_tls: true
  synthetic-writer:
    addr: %q
    username: hardware-write-user
    password: synthetic-secret-write
    use_insecure_tls: true
`, api.Listener.Addr().String(), api.Listener.Addr().String())
	if err := os.WriteFile(cfg.ArrayConfig, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg.Write = &hardwareWrite{ArrayConfig: cfg.ArrayConfig, SystemName: "synthetic-writer", ExpectedWWN: "private-array-wwn",
		DriveIDs: []string{"private-disk-a", "private-disk-b"}, Protocols: []string{"iscsi", "fc", "nvmeof"},
		FCWWPNs: []string{"20:00:00:00:12:34:56:01", "20:00:00:00:12:34:56:02"}}
	return a, cfg
}

func enableSyntheticSamePoller(a *hardwareTestArray, cfg *hardwareSettings) {
	a.mu.Lock()
	a.readAccountCanWrite = true
	a.mu.Unlock()
	cfg.Write.UseReadPoller = true
	cfg.Write.ArrayConfig, cfg.Write.SystemName = "", ""
}

func openSyntheticHardwareWriter(t *testing.T, cfg hardwareSettings, id string) *hardwareController {
	t.Helper()
	read, err := openHardware(t, cfg.ArrayConfig, cfg.SystemName)
	if err != nil {
		t.Fatal(err)
	}
	if _, read.identity, err = read.identify(t.Context()); err != nil {
		t.Fatal(err)
	}
	write := *cfg.Write
	write.Case = id
	cfg.Write = &write
	w, err := openHardwareWriter(t.Context(), t, cfg, read, id, id, publishedCases()[id])
	if err != nil {
		t.Fatal(err)
	}
	return w
}

func (a *hardwareTestArray) copyState() records {
	a.mu.Lock()
	defer a.mu.Unlock()
	var out records
	raw, err := json.Marshal(a.data)
	if err != nil || json.Unmarshal(raw, &out) != nil {
		panic("cannot copy synthetic controller state")
	}
	return out
}

func (a *hardwareTestArray) serve(w http.ResponseWriter, r *http.Request) {
	a.mu.Lock()
	defer a.mu.Unlock()
	user, pass, _ := r.BasicAuth()
	isReader := user == "hardware-read-user" && pass == "synthetic-secret-read"
	isWriter := user == "hardware-write-user" && pass == "synthetic-secret-write"
	if !isReader && !isWriter {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	reply := func(v any) {
		if err := json.NewEncoder(w).Encode(v); err != nil {
			return // The synthetic client may disconnect while testing cancellation.
		}
	}
	if r.Method == http.MethodGet && r.URL.Path == exampleRoot {
		reply([]record{rec("id", "private-system-ref", "name", "private-array-display", "wwn", "private-array-wwn",
			"model", a.model, "fwVersion", "08.91.00.07", "status", "optimal")})
		return
	}
	path, ok := strings.CutPrefix(r.URL.Path, exampleRoot+"/private-system-ref")
	if !ok {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	if r.Method == http.MethodGet {
		a.reads[path]++
		if base, ok := strings.CutSuffix(path, "/expand/maximum"); ok && a.data[base] != nil && a.expansionMaximum != "" {
			reply(rec("maxExpansionSize", a.expansionMaximum))
			return
		}
		if base, ok := strings.CutSuffix(path, "/expand"); ok && a.data[base] != nil {
			if a.expansionInitReads > 0 {
				a.expansionInitReads--
				reply(rec("action", "initializing"))
				return
			}
			reply(rec("action", "none"))
			return
		}
		if row := a.data[path]; row != nil {
			reply(row)
			return
		}
		if id, ok := strings.CutPrefix(path, hwVol+"/"); ok && a.data["/repo-members/"+id] != nil {
			reply(a.data["/repo-members/"+id])
			return
		}
		rows := a.data.collection(path)
		if path == "/mel-events" {
			if r.URL.Query().Encode() != melQuery.Encode() {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			slices.Reverse(rows)
		}
		reply(rows)
		return
	}
	if !isWriter && !a.readAccountCanWrite {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	var body record
	if r.Method == http.MethodPost && json.NewDecoder(r.Body).Decode(&body) != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	if path == hwPool+"/candidates" && r.Method == http.MethodPost {
		if body["driveMediaTypes"] != nil {
			var ids []string
			for _, row := range a.data.collection("/drives") {
				if row["driveMediaType"] == "ssd" {
					ids = append(ids, hardwareStr(row, "driveRef"))
				}
			}
			reply([]record{rec("driveCount", len(ids), "raidLevel", "raidDiskPool", "driveMediaType", "ssd", "driveIds", ids)})
		} else {
			reply([]record{rec("driveCount", 2, "raidLevel", "raid1", "driveIds", []string{"private-foreign-a", "private-foreign-b"}),
				rec("driveCount", 2, "raidLevel", "raid1", "driveIds", []string{"private-disk-a", "private-disk-b"})})
		}
		return
	}
	a.writes++
	if r.Method == http.MethodDelete {
		if path == hwPool+"/private-pool" || !strings.Contains(path, "/private-created-") || a.data[path] == nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if strings.HasPrefix(path, hwPool+"/") {
			id := hardwareStr(a.data[path], "id")
			for _, drive := range a.data.collection("/drives") {
				if drive["currentVolumeGroupRef"] == id {
					drive["currentVolumeGroupRef"], drive["available"] = nil, true
				}
			}
		}
		if strings.HasPrefix(path, hwMap+"/") {
			a.data[hwVol+"/"+hardwareStr(a.data[path], "volumeRef")]["mapped"] = false
		}
		if strings.HasPrefix(path, hwSG+"/") {
			group := a.data[path]
			a.data.deleteBy(hwImage, "pitGroupRef", group["id"])
			repoPath := hwRepo + "/" + hardwareStr(group, "repositoryVolume")
			members, _ := hardwareStrings(a.data[repoPath]["memberRefs"])
			for _, member := range members {
				delete(a.data, "/repo-members/"+member)
			}
			delete(a.data, repoPath)
		}
		delete(a.data, path)
		w.WriteHeader(http.StatusNoContent)
		return
	}
	a.nextID++
	id := fmt.Sprintf("private-created-%03d", a.nextID)
	switch path {
	case hwPool:
		a.data.put(hwPool+"/"+id, poolRecord(body["name"], body["raidLevel"], body["diskDriveIds"]))
		for _, drive := range body["diskDriveIds"].([]any) {
			if row := a.data["/drives/"+drive.(string)]; row != nil {
				row["currentVolumeGroupRef"], row["available"] = id, false
			}
		}
	case hwVol:
		a.data.put(hwVol+"/"+id, volumeRecord(body["name"], body["poolId"], body["size"], false))
	case hwHost:
		a.data.put(hwHost+"/"+id, hostRecord(body["name"], body["hostType"].(map[string]any)["index"], a.ports(body)))
	case hwGroup:
		a.data.put(hwGroup+"/"+id, rec("label", body["name"]))
		a.assignHosts(id, body["hosts"])
	case hwMap:
		lun := body["lun"]
		if lun == nil {
			lun = 39 // Deliberately different from the canonical model alias.
		}
		a.data.put(hwMap+"/"+id, mappingRecord(body["mappableObjectId"], body["targetId"], lun))
		a.data[hwVol+"/"+body["mappableObjectId"].(string)]["mapped"] = true
	case hwSG:
		repoID, memberID := id+"-repo", id+"-member"
		a.data.put(hwSG+"/"+id, rec("label", body["name"], "baseVolume", body["baseMappableObjectId"], "repositoryVolume", repoID,
			"repositoryPercentage", body["repositoryPercentage"], "consistencyGroup", false))
		a.data.put(hwRepo+"/"+repoID, rec("baseObjectId", id, "memberRefs", []any{memberID}))
		a.data.put("/repo-members/"+memberID, rec("volumeGroupRef", body["storagePoolId"], "mapped", false))
	case hwImage:
		image := a.data.put(hwImage+"/"+id, rec("pitGroupRef", body["groupId"], "pitSequenceNumber", strconv.Itoa(69110+a.nextID)))
		w.WriteHeader(http.StatusCreated)
		reply(image)
		return
	default:
		if base, found := strings.CutSuffix(path, "/expand"); found && a.data[base] != nil {
			if a.rejectExpansion {
				w.WriteHeader(http.StatusUnprocessableEntity)
				reply(rec("retcode", "invalidCapacity", "codeType", "symbol",
					"errorMessage", "invalid expansion size; internal object private-debug-details"))
				return
			}
			a.data[base]["capacity"] = body["expansionSize"]
		} else if row := a.data[path]; row != nil {
			if body["name"] != nil {
				row["label"] = body["name"]
			}
			if body["groupId"] != nil {
				row["clusterRef"] = body["groupId"]
			}
			if body["hosts"] != nil {
				a.assignHosts(hardwareStr(row, "id"), body["hosts"])
			}
			if body["ports"] != nil {
				row["hostSidePorts"] = append(row["hostSidePorts"].([]record), a.ports(body)...)
			}
			if body["portsToRemove"] != nil {
				refs := body["portsToRemove"].([]any)
				row["hostSidePorts"] = slices.DeleteFunc(row["hostSidePorts"].([]record), func(p record) bool { return slices.Contains(refs, p["id"]) })
			}
		} else {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
	}
	if a.acceptWithoutConfirmation {
		w.WriteHeader(http.StatusAccepted)
		return
	}
	w.WriteHeader(http.StatusCreated)
}

func (a *hardwareTestArray) ports(body record) []record {
	if body["ports"] == nil {
		return nil
	}
	ports := materializePorts(body["ports"], "unused")
	for i := range ports {
		ports[i]["id"] = fmt.Sprintf("private-port-%03d-%d", a.nextID, i)
	}
	return ports
}

func (a *hardwareTestArray) assignHosts(group string, hosts any) {
	if members, ok := hosts.([]any); ok {
		for _, member := range members {
			a.data[hwHost+"/"+member.(string)]["clusterRef"] = group
		}
	}
}
