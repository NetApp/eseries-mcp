// © 2026 NetApp Inc., and its contributors

package e2e

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/netapp/eseries-mcp/config"
)

func TestExampleConfigRequiresTesterInputs(t *testing.T) {
	_, _, err := loadSettings("../../eseries-e2e.example.json", func(string) string {
		t.Fatal("the example must not read any secrets")
		return ""
	})
	if err == nil || !strings.Contains(err.Error(), "array_config and system_name") {
		t.Fatal("the example should fail before opening an array or model connection")
	}
}

func TestConfigSelectsOnlyTheDesignatedPoller(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "test.json")
	if err := os.WriteFile(path, []byte(`{
  "array_config":"arrays.yaml",
  "system_name":"fixture-key",
  "model":{"endpoint":"http://127.0.0.1/v1/chat/completions","name":"synthetic","no_auth":true}
}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "arrays.yaml"), []byte(`
Defaults:
  collectors: [Eseries]
  username: fixture-user
  password: synthetic-array-password
Pollers:
  fixture-key:
    addr: 192.0.2.1
  excluded:
    addr: 192.0.2.2
    credentials_script:
      path: never-run
`), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, _, err := loadSettings(path, func(string) string { return "" })
	if err != nil {
		t.Fatal(err)
	}
	poller, err := selectArray(cfg)
	if err != nil || poller.Name != "fixture-key" {
		t.Fatalf("could not select the synthetic poller: %v", err)
	}
	raw, err := isolatedConfig(poller)
	if err != nil || strings.Contains(string(raw), "192.0.2.2") || strings.Contains(string(raw), "never-run") {
		t.Fatalf("isolated config included an excluded poller or script: %v", err)
	}
	cfg.RegisteredAlias = "presubmit-registration"
	aliased, err := selectArray(cfg)
	if err != nil || aliased.Name != "presubmit-registration" || aliased.Addr != poller.Addr {
		t.Fatal("an isolated alias must change the registration without changing the selected array")
	}
	raw, err = isolatedConfig(aliased)
	if err != nil || !strings.Contains(string(raw), "presubmit-registration:") || strings.Contains(string(raw), "fixture-key:") {
		t.Fatal("the isolated candidate must register only the explicitly selected alias")
	}
	cfg.SystemName = "excluded"
	if _, err := selectArray(cfg); err == nil || !strings.Contains(err.Error(), "credential scripts are not run") {
		t.Fatal("an executable credential source must not be used by E2E")
	}
}

func TestModelConfigValidation(t *testing.T) {
	for _, tt := range []struct {
		name string
		cfg  modelSettings
		ok   bool
	}{
		{"loopback with explicit no auth", modelSettings{Endpoint: "http://127.0.0.1/v1/chat/completions", Name: "synthetic", NoAuth: true}, true},
		{"missing auth selection", modelSettings{Endpoint: "http://127.0.0.1/v1/chat/completions", Name: "synthetic"}, false},
		{"missing key", modelSettings{Endpoint: "http://127.0.0.1/v1/chat/completions", Name: "synthetic", APIKeyEnv: "UNSET"}, false},
		{"missing model", modelSettings{Endpoint: "http://127.0.0.1/v1/chat/completions", NoAuth: true}, false},
		{"invalid port", modelSettings{Endpoint: "http://127.0.0.1:65536/v1/chat/completions", Name: "synthetic", NoAuth: true}, false},
		{"DNS name is not loopback", modelSettings{Endpoint: "http://localhost/v1/chat/completions", Name: "synthetic", NoAuth: true}, false},
		{"hosted needs explicit opt-in", modelSettings{Endpoint: "https://example.invalid/v1/chat/completions", Name: "synthetic", APIKeyEnv: "TEST_KEY"}, false},
		{"hosted requires auth", modelSettings{Endpoint: "https://example.invalid/v1/chat/completions", Name: "synthetic", AllowHosted: true, NoAuth: true}, false},
		{"hosted requires TLS", modelSettings{Endpoint: "http://example.invalid/v1/chat/completions", Name: "synthetic", APIKeyEnv: "TEST_KEY", AllowHosted: true}, false},
		{"hosted config is explicit", modelSettings{Endpoint: "https://example.invalid/v1/chat/completions", Name: "synthetic", APIKeyEnv: "TEST_KEY", AllowHosted: true}, true},
		{"URL must not contain credentials", modelSettings{Endpoint: "http://x:secret@127.0.0.1/v1/chat/completions", Name: "synthetic", NoAuth: true}, false}, //nolint:gosec // Synthetic userinfo to exercise URL rejection.
	} {
		t.Run(tt.name, func(t *testing.T) {
			_, err := validateModel(tt.cfg, func(name string) string {
				if name == "TEST_KEY" {
					return "synthetic-token"
				}
				return ""
			})
			if (err == nil) != tt.ok {
				t.Fatalf("unexpected model configuration result: %v", err)
			}
		})
	}
}

func TestModelUserAttribution(t *testing.T) {
	for _, tt := range []struct {
		name  string
		env   string
		value string
		ok    bool
	}{
		{name: "omit when unconfigured", ok: true},
		{name: "include only when configured", env: "TEST_MODEL_USER", value: "synthetic-caller", ok: true},
		{name: "reject invalid variable name", env: "not-an-env-var"},
		{name: "reject missing configured value", env: "TEST_MODEL_USER"},
		{name: "reject invalid configured value", env: "TEST_MODEL_USER", value: "invalid\ncaller"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var raw map[string]json.RawMessage
				if err := json.NewDecoder(r.Body).Decode(&raw); err != nil {
					t.Error("invalid model request JSON")
				}
				if user, ok := raw["user"]; ok != (tt.value != "") || ok && string(user) != `"synthetic-caller"` {
					t.Error("model attribution was not passed as an optional user field")
				}
				if r.Header.Get("Authorization") != "Bearer synthetic-token" {
					t.Error("model attribution changed bearer authentication")
				}
				_, _ = io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"synthetic reply"}}]}`)
			}))
			defer server.Close()
			model, err := validateModel(modelSettings{
				Endpoint: server.URL + "/v1/chat/completions", Name: "synthetic", APIKeyEnv: "TEST_KEY", UserEnv: tt.env,
			}, func(name string) string {
				switch name {
				case "TEST_KEY":
					return "synthetic-token"
				case "TEST_MODEL_USER":
					return tt.value
				default:
					t.Fatal("looked up an unexpected environment variable")
					return ""
				}
			})
			if (err == nil) != tt.ok {
				t.Fatalf("unexpected model configuration result: %v", err)
			}
			if !tt.ok {
				return
			}
			client := modelHTTP(time.Second, true)
			defer client.CloseIdleConnections()
			if _, err := complete(t.Context(), client, model, nil, nil); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestModelTransportRejectsRedirect(t *testing.T) {
	sink := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		t.Error("model request followed a redirect")
		w.WriteHeader(http.StatusBadRequest)
	}))
	defer sink.Close()
	redirect := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, sink.URL, http.StatusTemporaryRedirect)
	}))
	defer redirect.Close()

	client := modelHTTP(time.Second, true)
	defer client.CloseIdleConnections()
	model := modelConnection{endpoint: redirect.URL, name: "synthetic", apiKey: "synthetic-token", local: true}
	if _, err := complete(t.Context(), client, model, nil, nil); err == nil || !strings.Contains(err.Error(), "HTTP 307") {
		t.Fatal("the redirect must be reported without following it")
	}
	// This deliberately unresolvable name is rejected by the dialer before any DNS lookup.
	model.endpoint = "http://example.invalid/v1/chat/completions"
	if _, err := complete(t.Context(), client, model, nil, nil); err == nil {
		t.Fatal("a local-only transport must reject a non-loopback dial")
	}
}

func TestModelStatusErrorDoesNotEchoProviderBody(t *testing.T) {
	resp := &http.Response{StatusCode: http.StatusBadRequest,
		Body: io.NopCloser(strings.NewReader(`{"error":"missing properties in schema; private provider details"}`))}
	if got := modelStatusError(resp).Error(); got != "model endpoint returned HTTP 400 (provider reported a schema issue)" {
		t.Fatal("model error should include only the status and a generic hint")
	}
}

func TestFinalModelTurnDiagnostics(t *testing.T) {
	for _, tt := range []struct {
		name    string
		reply   string
		wantErr string
	}{
		{"bare count", `{"message":{"role":"assistant","content":"**2**"},"finish_reason":"stop"}`, ""},
		{"wrong count", `{"message":{"role":"assistant","content":"3 volumes"}}`, "model answer contained an incorrect volume count"},
		{"conflicting counts", `{"message":{"role":"assistant","content":"2 volumes or 3 volumes"}}`, "model answer contained an incorrect volume count"},
		{"empty content", `{"message":{"role":"assistant","content":null},"finish_reason":"stop"}`, "model returned no final answer text"},
		{"missing count", `{"message":{"role":"assistant","content":"Could not find it."}}`, "model answer did not contain a verifiable volume count"},
		{"labeled count matcher miss", `{"message":{"role":"assistant","content":"**Total volumes:** 2"}}`, "answer matcher rejected a matching labeled count"},
		{"JSON count matcher miss", `{"message":{"role":"assistant","content":"{\"volume_count\":2}"}}`, "answer matcher rejected a matching labeled count"},
		{"incorrect labeled count", `{"message":{"role":"assistant","content":"Volume count: 3"}}`, "model answer contained an incorrect volume count"},
		{"truncated", `{"message":{"role":"assistant","content":"2"},"finish_reason":"length"}`, "provider reported a truncated final response"},
		{"refused", `{"message":{"role":"assistant","refusal":"synthetic private refusal text"}}`, "provider reported a refusal or content filter"},
		{"filtered", `{"message":{"role":"assistant","content":null},"finish_reason":"content_filter"}`, "provider reported a refusal or content filter"},
		{"invalid role", `{"message":{"role":"user","content":"synthetic private text"}}`, "provider response did not contain an assistant message"},
		{"invalid message shape", `{"message":{"role":"assistant","content":42}}`, "provider response was not one valid Chat Completions choice"},
		{"invalid tool finish", `{"message":{"role":"assistant"},"finish_reason":"tool_calls"}`, "provider reported a tool call but supplied none"},
		{"legacy extra call", `{"message":{"role":"assistant","function_call":{"name":"synthetic_private_tool","arguments":"{}"}}}`, "model requested an extra tool call; it was not executed"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				_, _ = fmt.Fprintf(w, `{"choices":[%s]}`, tt.reply)
			}))
			defer server.Close()
			client := modelHTTP(time.Second, true)
			defer client.CloseIdleConnections()
			choice, err := complete(t.Context(), client, modelConnection{endpoint: server.URL}, nil, nil)
			if err == nil {
				err = checkFinalAnswer(choice, 2)
			}
			if tt.wantErr == "" {
				if err != nil {
					t.Fatal("expected the final answer to pass")
				}
			} else if err == nil || err.Error() != tt.wantErr {
				t.Fatal("final answer did not produce the expected redacted diagnostic")
			}
		})
	}
}

func TestTargetingHarness(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("candidate launch requires /dev/stdin")
	}
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	buildCtx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	binary := candidateBinary(buildCtx, t, root, "")
	for _, tt := range []struct {
		name        string
		getTool     string
		getArgs     string
		finalReply  chatMessage
		failGET     bool
		modelCalls  int32
		volumeReads int32
		wantErr     string
	}{
		{"success", queryTool, `{"system_name":"e2e-system-01","path":"/volumes","fields":"label"}`, chatMessage{Content: "There are **2 volumes**."}, false, 3, 2, ""},
		{"display name rejected", queryTool, `{"system_name":"Lab Array A","path":"/volumes"}`, chatMessage{}, false, 2, 1, "wrong system_name"},
		{"unprojected registered name rejected", queryTool, `{"system_name":"fixture-key","path":"/volumes"}`, chatMessage{}, false, 2, 1, "wrong system_name"},
		{"unexpected path rejected", queryTool, `{"system_name":"e2e-system-01","path":"/hosts"}`, chatMessage{}, false, 2, 1, "unfiltered volume collection"},
		{"write rejected", "create_host", `{"system_name":"e2e-system-01","host_name":"synthetic"}`, chatMessage{}, false, 2, 1, "outside the read-only targeting scenario"},
		{"candidate failure is not retried", queryTool, `{"system_name":"e2e-system-01","path":"/volumes"}`, chatMessage{}, true, 2, 2, "no retry attempted"},
		{"incorrect answer rejected", queryTool, `{"system_name":"e2e-system-01","path":"/volumes"}`, chatMessage{Content: "3 volumes"}, false, 3, 2, "incorrect volume count"},
		{"extra call not executed", queryTool, `{"system_name":"e2e-system-01","path":"/volumes"}`, chatMessage{ToolCalls: []toolCall{
			{ID: "repeat", Type: "function", Function: functionCall{Name: queryTool, Arguments: `{"system_name":"e2e-system-01","path":"/volumes"}`}},
		}}, false, 3, 2, "extra tool call; it was not executed"},
		{"model timeout", "", "", chatMessage{}, false, 2, 1, "model request failed or timed out"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			ctx, stop := context.WithTimeout(t.Context(), 15*time.Second)
			defer stop()
			var volumeReads atomic.Int32
			api := fakeStorage(t, &volumeReads, tt.failGET)
			poller := &config.Poller{Name: "fixture-key", Addr: api.Listener.Addr().String(), Username: "fixture-user",
				Password: "synthetic-array-password", UseInsecureTLS: new(true), Collectors: config.Collectors{"Eseries"}}
			expected, err := preflight(ctx, poller)
			if err != nil || expected.count != 2 || expected.display != "Fixture Display" {
				t.Fatalf("synthetic preflight failed: %v", err)
			}
			var process candidateProcess
			t.Cleanup(func() { verifyStopped(t, process) }) // Runs after the candidate's cleanup.
			session, running := connectCandidate(ctx, t, root, binary, poller)
			process = running
			var modelCalls atomic.Int32
			model := fakeModel(t, &modelCalls, functionCall{Name: tt.getTool, Arguments: tt.getArgs},
				tt.finalReply, session.InitializeResult().Instructions)
			defer model.Close()
			runCtx := ctx
			if tt.getTool == "" {
				var cancelModel context.CancelFunc
				runCtx, cancelModel = context.WithTimeout(ctx, time.Second)
				defer cancelModel()
			}
			err = runTargeting(runCtx, session, modelConnection{
				endpoint: model.URL + "/v1/chat/completions", name: "synthetic-model", apiKey: "synthetic-model-token", local: true,
			}, expected)
			if tt.wantErr == "" {
				if err != nil {
					t.Fatal(err)
				}
			} else if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("expected %q, got %v", tt.wantErr, err)
			}
			if modelCalls.Load() != tt.modelCalls || volumeReads.Load() != tt.volumeReads {
				t.Fatalf("model calls = %d and array volume reads = %d", modelCalls.Load(), volumeReads.Load())
			}
		})
	}
}

func verifyStopped(t *testing.T, process candidateProcess) {
	t.Helper()
	if process.done == nil {
		return // Launch did not reach a connected candidate.
	}
	select {
	case <-process.done:
	default:
		t.Error("candidate was not reaped")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	conn, err := (&net.Dialer{}).DialContext(ctx, "tcp", process.addr)
	if err == nil {
		_ = conn.Close()
		t.Error("candidate loopback listener was not closed")
	}
}

func fakeStorage(t *testing.T, reads *atomic.Int32, failGET bool) *httptest.Server {
	t.Helper()
	s := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if user, pass, ok := r.BasicAuth(); !ok || user != "fixture-user" || pass != "synthetic-array-password" || r.Method != http.MethodGet {
			t.Error("unexpected storage authentication or non-GET request")
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/devmgr/v2/storage-systems":
			_, _ = io.WriteString(w, `[{"id":"fixture-id","name":"Fixture Display","model":"do-not-forward"}]`)
		case "/devmgr/v2/storage-systems/fixture-id/volumes":
			if reads.Add(1) > 1 && failGET {
				w.WriteHeader(http.StatusInternalServerError)
				_, _ = io.WriteString(w, `{"errorMessage":"synthetic failure"}`)
				return
			}
			_, _ = io.WriteString(w, `[{"label":"private-fixture-a"},{"label":"private-fixture-b"}]`)
		default:
			t.Error("unexpected array path")
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(s.Close)
	return s
}

func fakeModel(t *testing.T, calls *atomic.Int32, query functionCall, finalReply chatMessage, instructions string) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		var req chatRequest
		if err != nil || json.Unmarshal(body, &req) != nil || req.Model != "synthetic-model" ||
			r.Method != http.MethodPost || r.URL.Path != "/v1/chat/completions" ||
			r.Header.Get("Authorization") != "Bearer synthetic-model-token" || len(req.Tools) != 2 || len(req.Messages) < 2 {
			t.Error("unexpected model request")
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		transcript := string(body)
		for _, private := range []string{"synthetic-array-password", "fixture-user", "fixture-id", "fixture-key", "Fixture Display", "do-not-forward", "private-fixture-"} {
			if strings.Contains(transcript, private) {
				t.Error("model request included unnecessary fixture data")
			}
		}
		if req.Messages[0].Content != instructions+"\n\nUse the available tools to answer from live data." {
			t.Error("candidate instructions were not passed through")
		}
		for _, tool := range req.Tools {
			params, _ := tool.Function.Parameters.(map[string]any)
			properties, ok := params["properties"].(map[string]any)
			if tool.Function.Name == inventoryTool && (!ok || len(properties) != 0) {
				t.Error("the inventory function must expose an explicit empty properties object")
			}
			if tool.Function.Name == queryTool && properties["system_name"] == nil {
				t.Error("the query function must preserve the candidate's system_name schema")
			}
		}
		reply := chatMessage{Role: "assistant"}
		switch calls.Add(1) {
		case 1:
			if len(req.Messages) != 2 || !strings.Contains(req.Messages[1].Content, "Lab Array A") || strings.Contains(transcript, "e2e-system-01") {
				t.Error("the initial conversation must identify only the display name")
			}
			reply.ToolCalls = []toolCall{{ID: "discover", Type: "function", Function: functionCall{Name: inventoryTool, Arguments: "{}"}}}
		case 2:
			last := req.Messages[len(req.Messages)-1]
			if last.Role != "tool" || last.ToolCallID != "discover" || last.Content != `[{"name":"e2e-system-01","array_name":"Lab Array A"}]` {
				t.Error("the model did not receive the expected pseudonyms in the actual targeting fields")
			}
			if query.Name == "" {
				<-r.Context().Done()
				return
			}
			reply.ToolCalls = []toolCall{{ID: "volumes", Type: "function", Function: query}}
		case 3:
			last := req.Messages[len(req.Messages)-1]
			if last.Role != "tool" || last.ToolCallID != "volumes" || last.Content != `{"volume_count":2}` {
				t.Error("the model did not receive the minimal verified volume result")
			}
			reply.Content, reply.ToolCalls = finalReply.Content, finalReply.ToolCalls
		default:
			t.Error("repeated model request exceeded the turn budget")
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		out, err := json.Marshal(reply)
		if err != nil {
			t.Error("cannot encode fake model response")
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprintf(w, `{"choices":[{"message":%s}]}`, out)
	}))
}
