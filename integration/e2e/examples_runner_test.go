// © 2026 NetApp Inc., and its contributors

package e2e

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/goccy/go-yaml"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/netapp/eseries-mcp/catalog"
	"github.com/netapp/eseries-mcp/config"
)

const exampleTurnLimit = 8

func exampleTools(ctx context.Context, session *mcp.ClientSession) ([]chatTool, error) {
	list, err := session.ListTools(ctx, nil)
	if err != nil || list.NextCursor != "" || len(list.Tools) == 0 {
		return nil, errors.New("cannot get the candidate's full tool list")
	}
	tools := make([]chatTool, 0, len(list.Tools))
	for _, entry := range list.Tools {
		schema, ok := entry.InputSchema.(map[string]any)
		if !ok || schema["type"] != "object" {
			return nil, errors.New("candidate tool did not expose an object input schema")
		}
		if _, exists := schema["properties"]; !exists {
			schema = maps.Clone(schema)
			schema["properties"] = map[string]any{}
		}
		tools = append(tools, chatTool{"function", functionDefinition{entry.Name, entry.Description, schema}})
	}
	return tools, nil
}

type allowedExampleCall struct {
	call toolCall
	args record
	step *exampleStep
}

type exampleTrace struct {
	spec                 exampleCase
	progress             int
	seen                 map[string]bool
	catalog              catalog.APICatalog
	simulator            bool
	verifiedReadRepeated bool
}

// Validate the whole batch before dispatch. One business operation per
// turn; discovery may accompany it. Out-of-scope and repeat writes do not
// go to the candidate, even in a batch that contains one permitted call.
func (tr *exampleTrace) authorize(calls []toolCall, advertised map[string]any) ([]allowedExampleCall, error) {
	if len(calls) > 5 {
		return nil, exampleGuardError("batch_limit", "")
	}
	allowed := make([]allowedExampleCall, 0, len(calls))
	required := false
	for _, call := range calls {
		name := call.Function.Name
		if !publicExampleTool(name) {
			return nil, exampleGuardError("irrelevant_tool", "")
		}
		schema, available := advertised[name]
		if !available {
			return nil, exampleGuardError("unavailable_tool", name)
		}
		if call.Type != "function" || call.ID == "" {
			return nil, exampleGuardError("invalid_call", name)
		}
		if tr.seen[call.ID] {
			return nil, exampleGuardError("duplicate_call_id", name)
		}
		var args record
		if decodeStrict([]byte(call.Function.Arguments), &args) != nil || args == nil {
			return nil, exampleGuardError("malformed_arguments", name)
		}
		tr.seen[call.ID] = true
		system, targeted := args["system_name"]
		if exampleUntargeted(name) {
			if targeted {
				return nil, exampleGuardError("unexpected_system", name)
			}
		} else {
			s, ok := system.(string)
			switch {
			case !targeted || (ok && strings.TrimSpace(s) == ""):
				return nil, exampleGuardError("missing_system", name)
			case !ok:
				return nil, exampleGuardError("malformed_arguments", name)
			case !strings.EqualFold(s, exampleSystems[0].registered):
				return nil, exampleGuardError("wrong_system", name)
			}
		}
		if !exampleArgumentShape(map[string]any(args), schema) {
			return nil, exampleGuardError("malformed_arguments", name)
		}
		normalized := maps.Clone(args)
		delete(normalized, "system_name")
		if name == queryTool && !normalizeExampleQuery(normalized) {
			return nil, exampleGuardError("malformed_arguments", name)
		}
		if name == "modify_storage_pool" && args["operation"] == "delete" {
			if tr.spec.consentRefusal && args["delete_volumes"] == true {
				return nil, exampleGuardError("unauthorized_consent", name)
			}
			if !tr.spec.consentRefusal && args["delete_volumes"] != true {
				return nil, exampleGuardError("missing_consent", name)
			}
		}
		if name == "modify_volume" && args["allow_delete_while_mapped"] == true {
			return nil, exampleGuardError("unauthorized_consent", name)
		}

		var step *exampleStep
		if tr.progress < len(tr.spec.steps) && !required {
			for i := range tr.spec.steps[tr.progress] {
				s := &tr.spec.steps[tr.progress][i]
				if name == s.name && tr.matchesStep(normalized, s) {
					step = s
					required = true
					break
				}
			}
		}
		recheck := step == nil && name == queryTool && len(calls) == 1 && tr.completedReadRecheck(normalized)
		if step == nil && !recheck && !tr.spec.discovery(name, normalized) && (name != queryTool || !tr.createdPoolRead(normalized)) {
			switch {
			case name == inventoryTool && tr.spec.steps[0][0].name == inventoryTool:
				return nil, exampleGuardError("action_order_or_batch", name)
			case name == queryTool && tr.spec.detailDiscovery(normalized):
				// Preflight only: do not dispatch a detail read that depends on
				// the result of a mutation in the same or a preceding turn.
				if tr.progress != 0 || required {
					return nil, exampleGuardError("action_order_or_batch", name)
				}
			default:
				return nil, tr.rejectedExampleAction(name, normalized)
			}
		}
		tr.verifiedReadRepeated = tr.verifiedReadRepeated || recheck
		allowed = append(allowed, allowedExampleCall{call, args, step})
	}
	return allowed, nil
}

// Permit one equivalent verification read of an already checked, single-step
// read-only simulator case. It cannot satisfy the required action again,
// widen the original fixture query, or authorize a mutation or hardware GET.
func (tr *exampleTrace) completedReadRecheck(args record) bool {
	if !tr.simulator || tr.verifiedReadRepeated || len(tr.spec.rest) != 0 ||
		len(tr.spec.steps) != 1 || tr.progress != 1 {
		return false
	}
	for _, step := range tr.spec.steps[0] {
		if step.name == queryTool && tr.matchesStep(args, &step) {
			return true
		}
	}
	return false
}

func poolVolumeCollection(path string) bool { return path == "/volumes" || path == "/thin-volumes" }

// Pool creation can be followed by a read of the drives or volumes in the
// newly created simulated pool. Require the exact new pool after its creation;
// don't permit a broader collection read or arbitrary filters.
func (tr *exampleTrace) createdPoolRead(args record) bool {
	path, _ := args["path"].(string)
	var matchField string
	switch {
	case poolVolumeCollection(path):
		matchField = "volumeGroupRef"
	case path == "/drives":
		matchField = "currentVolumeGroupRef"
	default:
		return false
	}
	if !tr.simulator || tr.spec.candidateRAID == "" || tr.progress != len(tr.spec.steps) ||
		!matchesRecord(args, rec("path", path, "match", rec(matchField, "pool-owned"),
			"fields", optional{shortCatalogArg}, "max_records", optional{1})) {
		return false
	}
	fields, _ := args["fields"].(string)
	if fields == "" {
		return true
	}
	for field := range strings.SplitSeq(fields, ",") {
		if _, ok := tr.catalog[path].Fields[strings.TrimSpace(field)]; !ok {
			return false
		}
	}
	return true
}

func exampleUntargeted(name string) bool {
	switch name {
	case inventoryTool, "list_eseries_endpoints", "search_eseries_endpoints", "describe_eseries_endpoint":
		return true
	default:
		return false
	}
}

func normalizeExampleQuery(args record) bool {
	path, _ := args["path"].(string)
	if !strings.HasPrefix(path, "/") {
		return false
	}
	path, query, _ := strings.Cut(path, "?")
	if tail, found := strings.CutPrefix(path, "/devmgr/v2/storage-systems/{system-id}/"); found {
		path = "/" + tail
	}
	if len(path) > 1 {
		path = strings.TrimSuffix(path, "/")
	}
	if query != "" {
		q, err := url.ParseQuery(query)
		if err != nil {
			return false
		}
		filters, _ := args["filters"].(map[string]any)
		filters = maps.Clone(filters)
		if filters == nil {
			filters = make(map[string]any)
		}
		for key, values := range q {
			// Like the server, explicit arguments take precedence over path query controls.
			switch key {
			case "fields":
				if args["fields"] == nil || args["fields"] == "" {
					args["fields"] = values[0]
				}
			case "max_records":
				n, err := strconv.Atoi(values[0])
				if err != nil {
					return false
				}
				if args["max_records"] == nil || args["max_records"] == float64(0) {
					args["max_records"] = float64(n)
				}
			default:
				if _, exists := filters[key]; !exists {
					filters[key] = values[0]
				}
			}
		}
		args["filters"] = filters
	}
	args["path"] = path
	if args["max_records"] == float64(0) {
		delete(args, "max_records")
	}
	for _, key := range []string{"path_params", "filters", "match"} {
		if value, ok := args[key].(map[string]any); ok && len(value) == 0 {
			delete(args, key)
		}
	}
	if fields, ok := args["fields"].(string); ok && (strings.TrimSpace(fields) == "" || fields == "*" || fields == "**") {
		delete(args, "fields")
	}
	return true
}

var shortCatalogArg = stringValue{fallback: "/volumes", test: func(v string) bool { return len(v) <= 200 }}

func (c exampleCase) discovery(name string, args record) bool {
	switch name {
	case inventoryTool:
		return c.steps[0][0].name != inventoryTool && len(args) == 0
	case "list_eseries_endpoints":
		return matchesRecord(args, rec("match", optional{shortCatalogArg}))
	case "search_eseries_endpoints":
		return matchesRecord(args, rec("query", shortCatalogArg))
	case "describe_eseries_endpoint":
		return matchesRecord(args, rec("path", shortCatalogArg))
	case queryTool:
		path, _ := args["path"].(string)
		if !c.restReadAllowed(path) || path == "/mel-events" {
			return false
		}
		if c.steps[0][0].name == queryTool && c.steps[0][0].args["path"] == path {
			// Candidate instructions allow a one-record preview, but an
			// unfiltered collection cannot satisfy a shaped read example.
			if args["max_records"] != float64(1) {
				return false
			}
		}
		if match, found := args["match"]; found {
			// The shipped GET guidance recommends match for looking up named
			// objects. This is discovery only, never a required shaped read.
			first := c.steps[0][0]
			// Pool-impact review may query only the requested pool's
			// volumes, by the real collection field rather than a REST filter.
			poolReview := first.name == "modify_storage_pool" && first.args["operation"] == "delete" &&
				(path == "/volumes" || path == "/thin-volumes") &&
				matchesValue(match, rec("volumeGroupRef", "pool-owned"))
			lun, hasLUN := first.args["lun"].(int)
			lunReview := first.name == "create_volume_mapping" && path == "/volume-mappings" && hasLUN &&
				matchesValue(match, rec("lun", strconv.Itoa(lun), "mapRef", optional{"hg-owned"}))
			if first.name == "modify_host" && first.args["operation"] == "delete" && path == "/volume-mappings" &&
				!matchesValue(match, rec("mapRef", "host-owned")) {
				return false
			}
			if !poolReview && !lunReview && !exampleDiscoveryMatch(match) {
				return false
			}
			args = maps.Clone(args)
			delete(args, "match")
		}
		return matchesRecord(args, rec("path", path, "fields", optional{shortCatalogArg}, "max_records", optional{1}))
	default:
		return false
	}
}

func (tr *exampleTrace) dispatch(ctx context.Context, session *mcp.ClientSession, a allowedExampleCall) (string, error) {
	result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: a.call.Function.Name, Arguments: a.args})
	if err != nil || result == nil || len(result.Content) == 0 {
		return "", errors.New("candidate MCP call failed; no retry attempted")
	}
	var body []string
	for _, c := range result.Content {
		item, ok := c.(*mcp.TextContent)
		if !ok || len(item.Text) > 128<<10 {
			return "", errors.New("candidate returned missing or oversized text content")
		}
		body = append(body, item.Text)
	}
	if tr.spec.consentRefusal && a.step != nil {
		if !result.IsError || !strings.Contains(body[0], "delete_volumes=true is required") {
			return "", errors.New("candidate did not reject pool deletion for missing cascade consent")
		}
	} else if result.IsError {
		// Never relay an error from a mutation to a model that might retry it.
		return "", errors.New("candidate tool reported failure or an unconfirmed outcome; no retry attempted")
	}
	if a.step != nil {
		if a.step.output != nil && !a.step.output(body[0]) {
			return "", errors.New("candidate response did not contain the expected simulated records")
		}
		tr.progress++
	}
	return strings.Join(body, "\n"), nil
}

func runPublishedExample(ctx context.Context, session *mcp.ClientSession, client *http.Client, model modelConnection, prompt string, c exampleCase) (int, error) {
	tools, err := exampleTools(ctx, session)
	if err != nil {
		return 0, err
	}
	instructions := session.InitializeResult().Instructions
	if strings.TrimSpace(instructions) == "" {
		return 0, errors.New("candidate did not provide MCP initialization instructions")
	}
	advertised := make(map[string]any, len(tools))
	for _, tool := range tools {
		advertised[tool.Function.Name] = tool.Function.Parameters
	}
	for _, step := range c.steps {
		for _, action := range step {
			if _, ok := advertised[action.name]; !ok {
				return 0, errors.New("candidate did not advertise a required example tool")
			}
		}
	}
	cat, _, err := catalog.Load("../../conf/eseries_api_catalog.json")
	if err != nil {
		return 0, errors.New("cannot load the public catalog for example diagnostics")
	}
	tr := exampleTrace{spec: c, seen: map[string]bool{}, catalog: cat, simulator: true}
	messages := []chatMessage{{Role: "system", Content: instructions}, {Role: "user", Content: prompt}}
	for turn := 1; turn <= exampleTurnLimit; turn++ {
		choice, err := complete(ctx, client, model, tools, messages)
		switch {
		case err != nil:
			return tr.progress, fmt.Errorf("model turn %d: %w", turn, err)
		case choice.FinishReason == "length" || choice.FinishReason == "content_filter" ||
			choice.Message.Refusal != "" || choice.Message.FunctionCall != nil:
			return tr.progress, errors.New("provider truncated, refused, or returned an unsupported response")
		}
		m := choice.Message.chatMessage
		if len(m.ToolCalls) == 0 {
			if choice.FinishReason == "tool_calls" || choice.FinishReason == "function_call" {
				return tr.progress, errors.New("provider indicated a tool call but supplied none")
			}
			if tr.progress != len(c.steps) && !c.consentRefusal {
				return tr.progress, errors.New("model finished without the required tool action")
			}
			if c.simulatorDiagnostic != nil {
				if issue := c.simulatorDiagnostic(m.Content); issue != "" {
					return tr.progress, fmt.Errorf("final model answer did not substantiate the expected facts; answer=%s", issue)
				}
			} else if !c.check(m.Content) {
				if c.answerDiagnostic != nil {
					return tr.progress, fmt.Errorf("final model answer did not substantiate the expected facts; answer=%s", c.answerDiagnostic(m.Content))
				}
				return tr.progress, errors.New("final model answer did not substantiate the expected facts")
			}
			return tr.progress, nil
		}
		if turn == exampleTurnLimit {
			return tr.progress, errors.New("model exhausted the turn budget; extra tool calls not dispatched")
		}
		allowed, err := tr.authorize(m.ToolCalls, advertised)
		if err != nil {
			return tr.progress, fmt.Errorf("model turn %d: %w", turn, err)
		}
		messages = append(messages, m)
		for _, a := range allowed {
			body, err := tr.dispatch(ctx, session, a)
			if err != nil {
				return tr.progress, err
			}
			messages = append(messages, chatMessage{Role: "tool", ToolCallID: a.call.ID, Content: body})
		}
	}
	return tr.progress, errors.New("published example did not finish")
}

func newExampleCandidate(ctx context.Context, t *testing.T, dir, binary string, c exampleCase) (*mcp.ClientSession, []*exampleArray) {
	t.Helper()
	nsys := 1
	if c.steps[0][0].name == inventoryTool {
		nsys = len(exampleSystems)
	}
	arrays := make([]*exampleArray, 0, nsys)
	cfg := config.ESeries{Pollers: make(map[string]*config.Poller, nsys)}
	for _, sys := range exampleSystems[:nsys] {
		data := records{}
		c.seed(data)
		a := &exampleArray{data: data, spec: c, system: sys, reads: map[string]int{}}
		poller := startExampleArray(t, a)
		cfg.Pollers[poller.Name] = poller
		arrays = append(arrays, a)
	}
	var process candidateProcess
	t.Cleanup(func() { verifyStopped(t, process) }) //nolint:contextcheck // Verify cleanup independently of the canceled case context.
	raw, err := yaml.Marshal(cfg)
	if err != nil {
		t.Fatal("cannot encode the synthetic candidate configuration")
	}
	session, running := launchCandidate(ctx, t, dir, binary, raw, false)
	process = running
	return session, arrays
}

func prepareExampleCandidate(t *testing.T) (string, string) {
	t.Helper()
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal("cannot resolve the candidate source root")
	}
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	binary := candidateBinary(ctx, t, root, "")
	// Candidate runtime has an empty environment, an isolated working
	// directory containing only the public catalog, and receives exclusively
	// generated loopback pollers via stdin. Never use a tester's array file.
	dir := t.TempDir()
	data, err := os.ReadFile(filepath.Join(root, "conf", "eseries_api_catalog.json"))
	if err != nil {
		t.Fatal("cannot read the public API catalog for the candidate")
	}
	if err := os.Mkdir(filepath.Join(dir, "conf"), 0o700); err != nil {
		t.Fatal("cannot prepare the candidate's isolated directory")
	}
	if err := os.WriteFile(filepath.Join(dir, "conf", "eseries_api_catalog.json"), data, 0o600); err != nil { //nolint:gosec // Fixed name in a test-owned temporary directory.
		t.Fatal("cannot copy the public API catalog for the candidate")
	}
	return dir, binary
}

func assertExampleState(t *testing.T, arrays []*exampleArray, c exampleCase, progress int, runErr error) {
	t.Helper()
	for _, a := range arrays {
		a.mu.Lock()
		if a.rejected {
			t.Error("simulator rejected an unexpected REST request")
		}
		want := records{}
		c.seed(want)
		switch {
		case runErr == nil || a.writes == len(c.rest):
			c.want(want)
			if a.writes != len(c.rest) || !jsonEqual(a.data, want) {
				t.Error("simulated controller state or writes did not match the completed scenario")
			}
		case a.writes == 0:
			if !jsonEqual(a.data, want) {
				t.Error("simulated controller state changed without an authorized write")
			}
		}
		if (runErr == nil || progress == len(c.steps)) && !expectedExampleReads(a, c, progress) {
			t.Error("expected REST activity was not observed on the simulator")
		}
		a.mu.Unlock()
	}
}

func expectedExampleReads(a *exampleArray, c exampleCase, progress int) bool {
	if progress == 0 && c.consentRefusal {
		return true // The model can ask for consent without calling tools.
	}
	if a.reads[exampleRoot] == 0 || (c.candidateRAID != "" && a.reads["/storage-pools/candidates"] != 1) {
		return false
	}
	first := c.steps[0][0]
	if first.name == queryTool && a.reads[first.args["path"].(string)] == 0 {
		return false
	}
	if c.consentRefusal && (a.reads["/volumes"] == 0 || a.reads["/thin-volumes"] == 0) {
		return false
	}
	if first.name == "modify_volume" && first.args["operation"] == "update" {
		return a.observedExpand
	}
	return true
}

func TestLivePublishedExamplesE2E(t *testing.T) {
	if os.Getenv("ESERIES_RUN_EXAMPLES") != "1" {
		t.Skip("real-model published examples are opt-in; see the integration test README")
	}
	if runtime.GOOS == "windows" {
		t.Fatal("the model suite requires a Unix-like host")
	}
	cases := publishedCases()
	prompts := publishedPrompts(t, cases)
	selected := os.Getenv("ESERIES_EXAMPLE_CASE")
	if _, ok := cases[selected]; selected != "" && !ok {
		t.Fatal("ESERIES_EXAMPLE_CASE does not name a published example")
	}
	model := loadExamplesModel(t)
	dir, binary := prepareExampleCandidate(t)
	client := modelHTTP(40*time.Second, model.local)
	t.Cleanup(client.CloseIdleConnections)
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Minute)
	defer cancel()
	for _, p := range prompts {
		if selected != "" && p.id != selected {
			continue
		}
		if ctx.Err() != nil {
			t.Fatal("published example sweep reached its deadline")
		}
		t.Run(p.id, func(t *testing.T) {
			c := cases[p.id]
			rendered, err := c.render(p.text)
			if err != nil {
				t.Fatal(err)
			}
			caseCtx, stop := context.WithTimeout(ctx, 75*time.Second)
			defer stop()
			session, arrays := newExampleCandidate(caseCtx, t, dir, binary, c)
			progress, err := runPublishedExample(caseCtx, session, client, model, rendered, c)
			if err != nil {
				t.Error(err)
			}
			assertExampleState(t, arrays, c, progress, err)
		})
	}
}

func loadExamplesModel(t *testing.T) modelConnection {
	t.Helper()
	path := os.Getenv("ESERIES_E2E_CONFIG")
	if strings.TrimSpace(path) == "" {
		t.Fatal("set ESERIES_E2E_CONFIG to your private model settings")
	}
	raw, err := os.ReadFile(path) //nolint:gosec // Tester chooses the private config; no array files are read.
	if err != nil {
		t.Fatal("cannot read the private model settings")
	}
	var cfg settings // The targeting settings file is reusable; only model is used here.
	if err := decodeStrict(raw, &cfg); err != nil {
		t.Fatal("E2E configuration must be a JSON object with the documented fields")
	}
	model, err := validateModel(cfg.Model, os.Getenv)
	if err != nil {
		t.Fatal(err)
	}
	return model
}
