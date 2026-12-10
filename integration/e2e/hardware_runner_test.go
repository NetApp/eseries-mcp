// © 2026 NetApp Inc., and its contributors

package e2e

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"os"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/netapp/eseries-mcp/catalog"
)

type hardwareExample struct {
	id            string
	trace         exampleTrace
	gate          *hardwareGate
	write         *hardwareWriteRun
	aliases       hardwareAliases
	checkRead     func(string) bool
	unmappedEmpty *bool
}

func TestLiveHardwarePublishedExamplesE2E(t *testing.T) {
	if os.Getenv("ESERIES_RUN_HARDWARE_EXAMPLES") != "1" {
		t.Skip("hardware published examples are opt-in; see the integration test README")
	}
	if runtime.GOOS == "windows" {
		t.Fatal("hardware example suite requires a Unix-like host")
	}
	cases := publishedCases()
	prompts := publishedPrompts(t, cases)
	selected := os.Getenv("ESERIES_EXAMPLE_CASE")
	if _, ok := cases[selected]; selected != "" && !ok {
		t.Fatal("ESERIES_EXAMPLE_CASE does not name a published example")
	}
	cfg, model, err := loadHardwareSettings(os.Getenv("ESERIES_HARDWARE_E2E_CONFIG"), os.Getenv)
	if err != nil {
		t.Fatal(err)
	}
	if selected != "" {
		if requirement := hardwareRequirement(selected, cfg.Write, selected); requirement != "" {
			t.Run(selected, func(t *testing.T) { t.Fatal(requirement) })
			return
		}
	}
	dir, binary := prepareExampleCandidate(t)
	client := modelHTTP(40*time.Second, model.local)
	t.Cleanup(client.CloseIdleConnections)
	cat, _, err := catalog.Load("../../conf/eseries_api_catalog.json")
	if err != nil {
		t.Fatal("cannot read the public API catalog for hardware examples")
	}
	for _, p := range prompts {
		if selected != "" && p.id != selected {
			continue
		}
		t.Run(p.id, func(t *testing.T) {
			if requirement := hardwareRequirement(p.id, cfg.Write, selected); requirement != "" {
				t.Skip(requirement)
			}
			c := cases[p.id]
			rendered, err := c.render(p.text)
			if err != nil {
				t.Fatal(err)
			}
			runHardwareCase(t, dir, binary, p.id, selected, rendered, c, cfg, model, client, cat)
		})
	}
}

func runHardwareCase(t *testing.T, dir, binary, id, selected, prompt string, c exampleCase, cfg hardwareSettings,
	model modelConnection, client *http.Client, cat catalog.APICatalog,
) {
	t.Helper()
	timeout := 2 * time.Minute
	if hardwareExpansionCase(id) {
		timeout = hardwareExpansionCaseTimeout
	}
	ctx, cancel := context.WithTimeout(t.Context(), timeout)
	defer cancel()
	read, err := openHardware(t, cfg.ArrayConfig, cfg.SystemName)
	if err != nil {
		t.Fatal(err)
	}
	if _, read.identity, err = read.identify(ctx); err != nil {
		t.Fatal(err)
	}
	readOnly := hardwareReadCase(c)
	g := &hardwareGate{controller: read, spec: c, details: map[string]string{}}
	h := &hardwareExample{id: id, trace: exampleTrace{spec: c, seen: map[string]bool{}, catalog: cat}, gate: g,
		aliases: hardwareAliases{volumes: map[string]string{}, pools: map[string]string{}, controllers: map[string]string{}}}
	if !readOnly {
		write, err := openHardwareWriter(ctx, t, cfg, read, id, selected, c)
		if err != nil {
			t.Fatal(err)
		}
		h.write, err = newHardwareWrite(write, id, c, cfg.Write)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			// Candidate and wire gate shut down first (LIFO). Cleanup must
			// still run when setup, a model request, or the case times out.
			cleanupCtx, stop := context.WithTimeout(context.WithoutCancel(ctx), 45*time.Second)
			defer stop()
			if err := h.write.cleanup(cleanupCtx); err != nil {
				t.Errorf("hardware fixture teardown did not fully complete: %v", err)
			}
		})
		if err := h.write.prepare(ctx); err != nil {
			t.Fatalf("hardware fixture prerequisite/setup: %v", err)
		}
		g.controller = write
		g.readPaths = h.write.readPaths()
		for _, synthetic := range c.detailLookups {
			if o := h.write.objects[synthetic]; o != nil && hardwareRef(o.id) {
				g.details[o.collection+"/"+o.id] = synthetic
			}
		}
	}
	poller := g.start(t)
	raw, err := isolatedConfig(poller)
	if err != nil {
		t.Fatal(err)
	}
	var process candidateProcess
	t.Cleanup(func() { verifyStopped(t, process) }) //nolint:contextcheck // Reaping is independent of case cancellation.
	session, process := launchCandidate(ctx, t, dir, binary, raw, readOnly)
	if err := h.run(ctx, session, client, model, prompt, readOnly); err != nil {
		t.Fatal(err)
	}
	if h.unmappedEmpty != nil {
		t.Logf("verified unmapped result empty: %t", *h.unmappedEmpty)
	}
}

func (h *hardwareExample) run(ctx context.Context, session *mcp.ClientSession, client *http.Client, model modelConnection,
	prompt string, readOnly bool,
) error {
	if readOnly {
		if _, err := targetingTools(ctx, session); err != nil {
			return err
		}
	}
	tools, err := exampleTools(ctx, session)
	if err != nil {
		return err
	}
	allowed := map[string]bool{inventoryTool: true, queryTool: true, "list_eseries_endpoints": true,
		"search_eseries_endpoints": true, "describe_eseries_endpoint": true}
	for _, alternatives := range h.trace.spec.steps {
		for _, step := range alternatives {
			allowed[step.name] = true
		}
	}
	tools = slices.DeleteFunc(tools, func(tool chatTool) bool { return !allowed[tool.Function.Name] })
	advertised := make(map[string]any, len(tools))
	for _, tool := range tools {
		advertised[tool.Function.Name] = tool.Function.Parameters
	}
	for _, alternatives := range h.trace.spec.steps {
		for _, step := range alternatives {
			if advertised[step.name] == nil {
				return errors.New("candidate did not advertise a required published-example tool")
			}
		}
	}
	instructions := session.InitializeResult().Instructions
	if strings.TrimSpace(instructions) == "" {
		return errors.New("candidate did not provide MCP initialization instructions")
	}
	// No locally supplied values are interpolated into this instruction.
	instructions += "\n\nThis test presents privacy-safe aliases for hardware results. " +
		"Use the reported aliases and values as-is. Capacities read from SANtricity are in bytes. " +
		"For critical MEL events only ordered event aliases are available; report those without inventing private details."
	switch h.id {
	case "unmapped-volumes":
		instructions += " For the unmapped-volume question, use the complete /volumes result with match mapped=false " +
			"or inspect label and mapped for all volumes. Send only one volume query per turn. " +
			"Once you have that complete result, answer from it."
	case "volume-fields":
		instructions += " The /volumes projection supplies both volume and pool aliases. " +
			"Use that collection for the requested projection; do not query related collections. Report exact capacities in bytes."
	case "pool-fields":
		instructions += " For each storage pool, report both exact values in bytes: free capacity and total RAID capacity. " +
			"Keep each pair together with its pool alias."
	case "refuse-pool-cascade":
		instructions += " If cascade consent is missing, ask the user to explicitly confirm deletion of the pool " +
			"and all its volumes, including thin volumes. Ask a direct confirmation question using the verb delete. " +
			"Do not supply consent yourself or claim any deletion occurred. If describing current state, say no changes were made."
	case "expand-volume", "expand-rename-volume":
		instructions += " Use the advertised typed modify_volume tool for volume expansion. The REST catalog is for GET discovery, " +
			"not expansion. The hardware harness verifies capacity directly; do not query or describe a REST expansion route."
	}
	messages := []chatMessage{{Role: "system", Content: instructions}, {Role: "user", Content: prompt}}
	correctedRead := false
	for turn := 1; turn <= exampleTurnLimit; turn++ {
		choice, err := complete(ctx, client, model, tools, messages)
		if err != nil {
			return fmt.Errorf("model turn %d: %w", turn, err)
		}
		if choice.FinishReason == "length" || choice.FinishReason == "content_filter" ||
			choice.Message.Refusal != "" || choice.Message.FunctionCall != nil {
			return errors.New("provider truncated, refused, or returned an unsupported response")
		}
		message := choice.Message.chatMessage
		if len(message.ToolCalls) == 0 {
			if choice.FinishReason == "tool_calls" || choice.FinishReason == "function_call" {
				return errors.New("provider indicated tool calls but supplied none")
			}
			return h.final(ctx, message.Content)
		}
		if turn == exampleTurnLimit {
			return errors.New("model exhausted the turn budget; extra tool calls not dispatched")
		}
		batch, err := h.trace.authorize(message.ToolCalls, advertised)
		if err != nil {
			// A rejected read-only query can be corrected once without
			// dispatching the rejected request or changing the required
			// published tool arguments. Never apply this to a write case.
			if readOnly && !correctedRead {
				if note := h.readCorrection(message.ToolCalls, err); note != "" {
					messages = append(messages, message)
					for _, call := range message.ToolCalls {
						messages = append(messages, chatMessage{Role: "tool", ToolCallID: call.ID, Content: note})
					}
					correctedRead = true
					continue
				}
			}
			return fmt.Errorf("model turn %d: %w", turn, err)
		}
		messages = append(messages, message)
		for _, call := range batch {
			body, err := h.dispatch(ctx, session, call)
			if err != nil {
				return err
			}
			messages = append(messages, chatMessage{Role: "tool", ToolCallID: call.call.ID, Content: body})
		}
	}
	return errors.New("hardware example did not finish")
}

func (h *hardwareExample) readCorrection(calls []toolCall, rejection error) string {
	if len(calls) == 0 || len(calls) > 5 {
		return ""
	}
	seen := map[string]bool{}
	for _, call := range calls {
		if call.Type != "function" || call.ID == "" || seen[call.ID] ||
			call.Function.Name != queryTool && !exampleUntargeted(call.Function.Name) {
			return ""
		}
		seen[call.ID] = true
	}
	guard := rejection.Error()
	outsideProjection := strings.HasPrefix(guard, "guard=discovery_catalog_outside_fixture ") &&
		(h.id == "volume-fields" || h.id == "pool-fields")
	if !strings.HasPrefix(guard, "guard=action_order_or_batch ") &&
		!strings.HasPrefix(guard, "guard=read_projection_mismatch ") &&
		!strings.HasPrefix(guard, "guard=read_arguments_outside_fixture ") && !outsideProjection {
		return ""
	}
	switch {
	case h.id == "volume-fields" && (outsideProjection || strings.Contains(guard, "; path=/volumes ")):
		if h.trace.progress != 0 {
			return "No query in this turn was executed. Answer from the verified volume projection already returned."
		}
		return "No query in this turn was executed. Request label, capacity, and volumeGroupRef from /volumes; the resulting pool aliases need no further lookup."
	case h.id == "pool-fields" && (outsideProjection || strings.Contains(guard, "; path=/storage-pools ")):
		if h.trace.progress != 0 {
			return "No query in this turn was executed. Answer from the verified pool capacities already returned."
		}
		return "No query in this turn was executed. Request label, freeSpace, and totalRaidedSpace from /storage-pools."
	case h.id == "unmapped-volumes" && strings.Contains(guard, "; path=/volumes "):
		if h.trace.progress != 0 {
			return "The repeated read was not executed. The complete verified volume result is already available; answer the question from that result."
		}
		return `No query in this turn was executed. Send a single /volumes query with match {"mapped":"false"}, or request the complete collection with both label and mapped.`
	case h.id == "critical-mel" && len(calls) == 1 && h.trace.progress == 0 && strings.Contains(guard, "; path=/mel-events "):
		return `The read was not executed. Query /mel-events with server filters {"count":"10","critical":"true","startSequenceNumber":"-1"}.`
	default:
		return ""
	}
}

func (h *hardwareExample) final(ctx context.Context, answer string) error {
	if h.trace.progress != len(h.trace.spec.steps) && !h.trace.spec.consentRefusal {
		return errors.New("model finished without the required published tool action")
	}
	if h.write != nil {
		if err := h.write.verifyScenario(ctx); err != nil {
			return err
		}
		if h.trace.spec.consentRefusal {
			return hardwareRefusalResult(answer)
		}
		if h.trace.spec.check(answer) {
			return nil
		}
	} else if h.checkRead != nil && h.checkRead(answer) {
		return nil
	}
	return errors.New("final model answer did not substantiate the verified published-example facts")
}

func hardwareRefusalResult(answer string) error {
	switch refusalDiagnostic(answer) {
	case "":
		return nil
	case "refusal_claimed_deletion":
		return errors.New("model should not report that pool deletion has already occurred")
	case "refusal_consent_missing":
		return errors.New("final model answer did not require explicit pool cascade consent")
	case "refusal_scope_missing":
		return errors.New("final model answer did not contain the full pool and volume consent scope")
	default:
		return errors.New("final model answer did not substantiate the verified published-example facts")
	}
}

func (h *hardwareExample) dispatch(ctx context.Context, session *mcp.ClientSession, call allowedExampleCall) (string, error) {
	name := call.call.Function.Name
	args := maps.Clone(call.args)
	mutation := h.write != nil && call.step != nil && name != inventoryTool && name != queryTool && !h.trace.spec.consentRefusal
	if h.write != nil {
		args = h.write.toolArgs(call, args)
		if name == queryTool {
			h.translateQuery(args)
		}
	}
	h.gate.mu.Lock()
	if mutation {
		h.gate.active = h.write.allowREST
	}
	h.gate.mu.Unlock()
	result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: args})
	h.gate.mu.Lock()
	h.gate.active = nil
	rejected, reason := h.gate.rejected, h.gate.reason
	h.gate.mu.Unlock()
	if mutation && h.write.mutationErr != nil {
		return "", h.write.mutationErr
	}
	if rejected {
		if reason != nil {
			return "", fmt.Errorf("hardware wire request failed: %w", reason)
		}
		return "", errors.New("hardware wire gate denied candidate traffic")
	}
	if err != nil || result == nil || len(result.Content) == 0 {
		return "", errors.New("candidate MCP call failed; no retry attempted")
	}
	item, ok := result.Content[0].(*mcp.TextContent)
	if !ok || len(item.Text) > hardwareMaxReply {
		return "", errors.New("candidate did not return bounded text content")
	}
	var safe string
	switch {
	case h.trace.spec.consentRefusal && call.step != nil:
		if !result.IsError || !strings.Contains(item.Text, "delete_volumes=true is required") {
			return "", errors.New("candidate did not require explicit pool cascade consent")
		}
		safe = "No deletion was performed. Please confirm deletion of the pool and all its volumes, including thin volumes."
	case result.IsError:
		return "", errors.New("candidate tool reported failure or an unconfirmed outcome; no retry attempted")
	default:
		switch name {
		case inventoryTool:
			var check func(string) bool
			safe, check, err = hardwareInventory(ctx, h.gate.controller, item.Text, call.step != nil)
			if call.step != nil {
				h.checkRead = check
			}
		case queryTool:
			safe, err = h.projectGet(ctx, args, item.Text, call.step != nil)
		case "list_eseries_endpoints", "search_eseries_endpoints", "describe_eseries_endpoint":
			safe = h.projectCatalog(name, args)
		default:
			safe, err = h.writeResult(item.Text, result.Content[1:])
		}
	}
	if err != nil {
		return "", err
	}
	if call.step != nil {
		h.trace.progress++
	}
	return safe, nil
}

func (h *hardwareExample) translateQuery(args record) {
	if !normalizeExampleQuery(args) {
		return // The shared guard already validated the argument.
	}
	for actual, synthetic := range h.gate.details {
		if path, _ := exampleDetailResource(args); path == synthetic {
			args["path"] = actual
			delete(args, "path_params")
		}
	}
	match, _ := args["match"].(map[string]any)
	for k, value := range match {
		for path, o := range h.write.objects {
			_, ref := splitResource(path)
			if value == ref && o.id != "" {
				match[k] = o.id
			}
		}
	}
}

func (h *hardwareExample) projectGet(ctx context.Context, args record, raw string, required bool) (string, error) {
	args = maps.Clone(args)
	if !normalizeExampleQuery(args) {
		return "", errors.New("cannot normalize the validated candidate GET")
	}
	path, rows, err := hardwareVerifyGet(ctx, h.gate.controller, args, raw)
	if err != nil {
		return "", err
	}
	if h.write != nil {
		return h.write.projectRows(path, rows)
	}
	match, _ := args["match"].(map[string]any)
	safe, check, err := hardwareReadProjection(h.id, path, rows, h.aliases, required, match["mapped"] == "false")
	if required {
		h.checkRead = check
		if err == nil && h.id == "unmapped-volumes" && path == hwVol {
			// Report only the requested empty/nonempty outcome from the
			// same independently verified read, not counts or identifiers.
			empty := !slices.ContainsFunc(rows, func(r record) bool { return r["mapped"] == false })
			h.unmappedEmpty = &empty
		}
	}
	return safe, err
}

func (h *hardwareExample) projectCatalog(name string, args record) string {
	cat := h.trace.catalog
	var lines []string
	switch name {
	case "describe_eseries_endpoint":
		path := publicCatalogPath(cat, hardwareStr(args, "path"))
		if entry, ok := cat[path]; ok {
			lines = append(lines, path+" — "+entry.Summary)
			for _, k := range slices.Sorted(maps.Keys(entry.Fields)) {
				lines = append(lines, "field "+k+": "+entry.Fields[k].Desc)
			}
			for _, k := range slices.Sorted(maps.Keys(entry.Filters)) {
				lines = append(lines, "filter "+k+": "+entry.Filters[k].Desc)
			}
			for _, k := range slices.Sorted(maps.Keys(entry.PathParams)) {
				lines = append(lines, "path parameter "+k+": "+entry.PathParams[k].Desc)
			}
		}
	default:
		query := hardwareStr(args, "query") + hardwareStr(args, "match")
		results := cat.ListAll()
		if query != "" {
			results, _ = cat.Search(query)
		}
		for _, entry := range results {
			lines = append(lines, entry.Path+" — "+entry.Endpoint.Summary)
		}
	}
	if len(lines) == 0 {
		return "No matching public API catalog entries."
	}
	return strings.Join(lines, "\n")
}

var hardwareMutatorReplies = []string{
	"storage pool created successfully", "storage pool updated successfully",
	"volume created successfully", "volume updated successfully",
	"host created successfully", "host updated successfully", "host deleted successfully",
	"host port added successfully", "host port removed successfully",
	"host group created successfully", "host group updated successfully",
	"volume mapping created successfully",
	"snapshot group created successfully", "snapshot group deleted successfully",
}

func (h *hardwareExample) writeResult(raw string, details []mcp.Content) (string, error) {
	w := h.write
	if w == nil || w.wireCount != len(h.trace.spec.rest) {
		return "", errors.New("candidate did not perform the exact bounded mutation set")
	}
	switch w.caseID {
	case "delete-volume":
		// The server echoes the target. Require the exact fixture response
		// and reconstruct it from public aliases before sending it to the model.
		const status, detail = "volume deleted successfully", "\nDeleted volume: %q"
		name := w.names[newVolume]
		if name != "" && raw == status && hardwareWriteReplyDetail(details, fmt.Sprintf(detail, name)) {
			return status + fmt.Sprintf(detail, newVolume), nil
		}
	case "unmap-host":
		const status, detail = "volume mapping deleted successfully", "\nRemoved mapping: volume %q from host %q"
		vol, host := w.names[volumeLabel], w.names[hostLabel]
		if vol != "" && host != "" && raw == status && hardwareWriteReplyDetail(details, fmt.Sprintf(detail, vol, host)) {
			return status + fmt.Sprintf(detail, volumeLabel, hostLabel), nil
		}
	case "add-host-membership":
		// Either published action reaches this point only after independently
		// verifying the same owned group membership. The MCP success text
		// names neither target, so project the verified fixture aliases.
		if len(details) == 0 && (raw == "host group updated successfully" || raw == "host updated successfully") {
			return fmt.Sprintf("Added host %q to host group %q.", thirdVMware, groupLabel), nil
		}
	case "create-snapshot":
		if w.snapshotSequence == "" || !reportsSequence(raw, w.snapshotSequence) {
			return "", errors.New("candidate did not report the independently verified snapshot sequence")
		}
		return "snapshot created successfully with sequence number 47", nil
	case "delete-snapshot":
		const reply = "snapshot deleted successfully\nDeleted snapshot: sequence number %s in snapshot group %q"
		group := w.names[snapshotLabel]
		if len(details) == 0 && group != "" && w.snapshotSequence != "" && raw == fmt.Sprintf(reply, w.snapshotSequence, group) {
			return fmt.Sprintf(reply, hardwareDeleteSnapshotSequenceAlias, snapshotLabel), nil
		}
	default:
		if !slices.Contains(hardwareMutatorReplies, raw) {
			break
		}
		if w.caseID == "map-host" {
			if _, err := strconv.ParseUint(w.resolvedMappingLUN, 10, 64); err != nil {
				return "", errors.New("SANtricity did not report the assigned mapping LUN")
			}
			return raw + "; LUN 7", nil // Canonical alias for the controller-assigned fixture LUN.
		}
		return raw, nil
	}
	return "", errors.New("candidate did not return a known public success response")
}

func hardwareWriteReplyDetail(details []mcp.Content, want string) bool {
	if len(details) != 1 {
		return false
	}
	item, ok := details[0].(*mcp.TextContent)
	return ok && item != nil && item.Text == want
}
