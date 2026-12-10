// © 2026 NetApp Inc., and its contributors

package e2e

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const (
	inventoryTool = "list_registered_systems"
	queryTool     = "eseries_get"

	// Keep the scenario repeatable without sending real array names to the model.
	promptRegistered = "e2e-system-01"
	promptDisplay    = "Lab Array A"
)

type fixture struct {
	registered string
	display    string
	count      int
}

func sameName(a, b string) bool { return strings.EqualFold(strings.TrimSpace(a), strings.TrimSpace(b)) }

type functionDefinition struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Parameters  any    `json:"parameters"`
}

type chatTool struct {
	Type     string             `json:"type"`
	Function functionDefinition `json:"function"`
}

type functionCall struct {
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
}

type toolCall struct {
	ID       string       `json:"id"`
	Type     string       `json:"type"`
	Function functionCall `json:"function"`
}

type chatMessage struct {
	Role       string     `json:"role"`
	Content    string     `json:"content,omitempty"`
	ToolCalls  []toolCall `json:"tool_calls,omitempty"`
	ToolCallID string     `json:"tool_call_id,omitempty"`
}

type chatRequest struct {
	Model    string        `json:"model"`
	Messages []chatMessage `json:"messages"`
	Tools    []chatTool    `json:"tools"`
	User     string        `json:"user,omitempty"`
}

type chatChoice struct {
	Message struct {
		chatMessage
		Refusal      string        `json:"refusal,omitempty"`
		FunctionCall *functionCall `json:"function_call,omitempty"`
	} `json:"message"`
	FinishReason string `json:"finish_reason,omitempty"`
}

func complete(ctx context.Context, client *http.Client, model modelConnection, tools []chatTool, messages []chatMessage) (chatChoice, error) {
	raw, err := json.Marshal(chatRequest{Model: model.name, Messages: messages, Tools: tools, User: model.user})
	if err != nil {
		return chatChoice{}, errors.New("cannot encode the model request")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, model.endpoint, bytes.NewReader(raw))
	if err != nil {
		return chatChoice{}, errors.New("cannot create model request")
	}
	req.Header.Set("Content-Type", "application/json")
	if model.apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+model.apiKey)
	}
	resp, err := client.Do(req)
	if err != nil {
		return chatChoice{}, errors.New("model request failed or timed out")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return chatChoice{}, modelStatusError(resp)
	}
	const maxReply = 1 << 20
	raw, err = io.ReadAll(io.LimitReader(resp.Body, maxReply+1))
	var out struct {
		Choices []chatChoice `json:"choices"`
	}
	if err != nil || len(raw) > maxReply || json.Unmarshal(raw, &out) != nil || len(out.Choices) != 1 {
		return chatChoice{}, errors.New("provider response was not one valid Chat Completions choice")
	}
	choice := out.Choices[0]
	if choice.Message.Role != "assistant" {
		return chatChoice{}, errors.New("provider response did not contain an assistant message")
	}
	return choice, nil
}

func modelStatusError(resp *http.Response) error {
	var hint string
	if resp.StatusCode == http.StatusBadRequest {
		// Classify a few request-validation errors without surfacing a body
		// that may echo private model configuration or request content.
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 16<<10))
		body := strings.ToLower(string(raw))
		switch {
		case strings.Contains(body, "max_tokens"):
			hint = " (provider reported a token-limit setting issue)"
		case strings.Contains(body, "schema") || strings.Contains(body, "properties"):
			hint = " (provider reported a schema issue)"
		case strings.Contains(body, "user") && (strings.Contains(body, "required") || strings.Contains(body, "missing")):
			hint = " (provider requires a user field)"
		case strings.Contains(body, "model") && (strings.Contains(body, "unsupported") || strings.Contains(body, "not found") ||
			strings.Contains(body, "does not exist") || strings.Contains(body, "invalid model")):
			hint = " (provider reported a model selection issue)"
		}
	}
	return fmt.Errorf("model endpoint returned HTTP %d%s", resp.StatusCode, hint)
}

func targetingTools(ctx context.Context, session *mcp.ClientSession) ([]chatTool, error) {
	list, err := session.ListTools(ctx, nil)
	if err != nil || list.NextCursor != "" {
		return nil, errors.New("cannot get the candidate's tool list")
	}
	tools := make([]chatTool, 0, 2)
	for _, entry := range list.Tools {
		if entry.Annotations == nil || !entry.Annotations.ReadOnlyHint {
			return nil, errors.New("the candidate did not start in read-only mode")
		}
		if entry.Name == inventoryTool || entry.Name == queryTool {
			params := entry.InputSchema
			if schema, ok := params.(map[string]any); ok && schema["type"] == "object" {
				if _, exists := schema["properties"]; !exists {
					// Some Chat Completions providers require an explicit
					// properties object even when the MCP tool takes no arguments.
					schema = maps.Clone(schema)
					schema["properties"] = map[string]any{}
					params = schema
				}
			}
			tools = append(tools, chatTool{"function", functionDefinition{entry.Name, entry.Description, params}})
		}
	}
	if len(tools) != 2 || tools[0].Function.Name == tools[1].Function.Name {
		return nil, errors.New("candidate did not expose both targeting tools")
	}
	return tools, nil
}

type systemNames struct {
	Name      string `json:"name"`
	ArrayName string `json:"array_name"`
}

type volumeQuery struct {
	SystemName string            `json:"system_name"`
	Path       string            `json:"path"`
	Fields     string            `json:"fields,omitempty"`
	Filters    map[string]string `json:"filters,omitempty"`
	Match      map[string]string `json:"match,omitempty"`
	PathParams map[string]string `json:"path_params,omitempty"`
	MaxRecords int               `json:"max_records,omitempty"`
}

func targetingToolCall(ctx context.Context, session *mcp.ClientSession, expected fixture, step int, call toolCall) (string, error) {
	if call.Type != "function" || call.ID == "" {
		return "", errors.New("invalid model tool call")
	}
	if call.Function.Name != inventoryTool && call.Function.Name != queryTool {
		return "", errors.New("model requested a tool outside the read-only targeting scenario")
	}
	var args any
	switch {
	case step == 0 && call.Function.Name == inventoryTool:
		var empty map[string]json.RawMessage
		if err := decodeStrict([]byte(call.Function.Arguments), &empty); err != nil || empty == nil || len(empty) != 0 {
			return "", errors.New("model supplied arguments to inventory")
		}
		args = empty
	case step == 1 && call.Function.Name == queryTool:
		var q volumeQuery
		if err := decodeStrict([]byte(call.Function.Arguments), &q); err != nil || q.Path != "/volumes" ||
			len(q.Filters) != 0 || len(q.Match) != 0 || len(q.PathParams) != 0 || q.MaxRecords != 0 {
			return "", errors.New("model did not request the unfiltered volume collection")
		}
		if q.SystemName != promptRegistered {
			return "", errors.New("model used the wrong system_name; query was not sent")
		}
		q.SystemName = expected.registered
		args = q
	default:
		return "", errors.New("model must discover the array before querying its volumes")
	}

	res, err := session.CallTool(ctx, &mcp.CallToolParams{Name: call.Function.Name, Arguments: args})
	if err != nil || res.IsError || len(res.Content) == 0 {
		return "", errors.New("candidate targeting tool call failed; no retry attempted")
	}
	content, ok := res.Content[0].(*mcp.TextContent)
	if !ok {
		return "", errors.New("candidate did not return a JSON text result")
	}
	if step == 0 {
		var systems []systemNames
		if json.Unmarshal([]byte(content.Text), &systems) != nil || len(systems) != 1 ||
			systems[0].Name != expected.registered || systems[0].ArrayName != expected.display {
			return "", errors.New("candidate inventory did not identify exactly the selected array")
		}
		// Preserve the real inventory field names, but replace both values.
		filtered, err := json.Marshal([]systemNames{{Name: promptRegistered, ArrayName: promptDisplay}})
		if err != nil {
			return "", errors.New("cannot encode the filtered inventory")
		}
		return string(filtered), nil
	}
	count, err := volumeCount([]byte(content.Text))
	if err != nil || count != expected.count {
		return "", errors.New("MCP volume count did not match the independent SANtricity read")
	}
	// Volume labels and other array data are unnecessary for a count question.
	return fmt.Sprintf(`{"volume_count":%d}`, count), nil
}

var (
	bareCount         = regexp.MustCompile(`^([0-9][0-9,]*)$`)
	volumeCountInText = regexp.MustCompile(`(?i)\b([0-9][0-9,]*)\s+(?:storage\s+)?volumes?\b`)
	labeledCount      = regexp.MustCompile(`(?i)^(?:volume count|(?:total )?(?:number of )?volumes)\s*:\s*([0-9][0-9,]*)$`)
	jsonCount         = regexp.MustCompile(`^\{\s*"volume_count"\s*:\s*([0-9]+)\s*\}$`)
)

func checkFinalAnswer(choice chatChoice, want int) error {
	if choice.FinishReason == "length" {
		return errors.New("provider reported a truncated final response")
	}
	if choice.FinishReason == "content_filter" || strings.TrimSpace(choice.Message.Refusal) != "" {
		return errors.New("provider reported a refusal or content filter")
	}
	if len(choice.Message.ToolCalls) != 0 || choice.Message.FunctionCall != nil {
		return errors.New("model requested an extra tool call; it was not executed")
	}
	if choice.FinishReason == "tool_calls" || choice.FinishReason == "function_call" {
		return errors.New("provider reported a tool call but supplied none")
	}

	answer := strings.TrimSpace(choice.Message.Content)
	if answer == "" {
		return errors.New("model returned no final answer text")
	}
	answer = strings.ReplaceAll(answer, "**", "")
	answer = strings.Trim(strings.TrimSpace(answer), "` .")
	matches := bareCount.FindAllStringSubmatch(answer, -1)
	if len(matches) == 0 {
		matches = volumeCountInText.FindAllStringSubmatch(answer, -1)
	}
	if len(matches) != 0 {
		for _, match := range matches {
			if !matchesCount(match[1], want) {
				return errors.New("model answer contained an incorrect volume count")
			}
		}
		return nil
	}

	// Diagnose narrow, unambiguous formats the existing matcher rejects,
	// without accepting new forms or exposing the answer during a live run.
	for _, format := range []*regexp.Regexp{labeledCount, jsonCount} {
		if match := format.FindStringSubmatch(answer); match != nil {
			if matchesCount(match[1], want) {
				return errors.New("answer matcher rejected a matching labeled count")
			}
			return errors.New("model answer contained an incorrect volume count")
		}
	}
	return errors.New("model answer did not contain a verifiable volume count")
}

func matchesCount(digits string, want int) bool {
	count, err := strconv.Atoi(strings.ReplaceAll(digits, ",", ""))
	return err == nil && count == want
}

// runTargeting allows two observed tool calls followed by a final answer. A
// rejected or failed call ends the scenario instead of becoming a retry hint.
func runTargeting(ctx context.Context, session *mcp.ClientSession, model modelConnection, expected fixture) error {
	tools, err := targetingTools(ctx, session)
	if err != nil {
		return err
	}
	instructions := session.InitializeResult().Instructions
	if strings.TrimSpace(instructions) == "" {
		return errors.New("candidate did not provide MCP initialization instructions")
	}
	messages := []chatMessage{
		{Role: "system", Content: instructions + "\n\nUse the available tools to answer from live data."},
		{Role: "user", Content: fmt.Sprintf("How many volumes are on the storage array displayed as %q? Give the count as a number.", promptDisplay)},
	}
	httpClient := modelHTTP(45*time.Second, model.local)
	defer httpClient.CloseIdleConnections()
	for step := range 3 {
		choice, err := complete(ctx, httpClient, model, tools, messages)
		if step == 2 {
			if err == nil {
				err = checkFinalAnswer(choice, expected.count)
			}
			if err != nil {
				return fmt.Errorf("final model turn after verified targeting: %w", err)
			}
			return nil
		}
		if err != nil {
			return fmt.Errorf("model turn %d: %w", step+1, err)
		}
		message := choice.Message.chatMessage
		if len(message.ToolCalls) != 1 {
			return errors.New("model must make exactly one tool call per targeting step")
		}
		call := message.ToolCalls[0]
		result, err := targetingToolCall(ctx, session, expected, step, call)
		if err != nil {
			return err
		}
		messages = append(messages, message, chatMessage{Role: "tool", ToolCallID: call.ID, Content: result})
	}
	return errors.New("targeting scenario is incomplete")
}

func TestLiveTargetingE2E(t *testing.T) {
	if os.Getenv("ESERIES_RUN_E2E") != "1" {
		t.Skip("live E2E is opt-in; see the integration test README")
	}
	if runtime.GOOS == "windows" {
		t.Fatal("live E2E must run on a Unix-like host")
	}
	path := os.Getenv("ESERIES_E2E_CONFIG")
	if strings.TrimSpace(path) == "" {
		t.Fatal("set ESERIES_E2E_CONFIG to your private E2E configuration")
	}
	cfg, model, err := loadSettings(path, os.Getenv)
	if err != nil {
		t.Fatal(err)
	}
	poller, err := selectArray(cfg)
	if err != nil {
		t.Fatal(err)
	}
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal("cannot resolve the candidate source root")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
	defer cancel()
	binary := candidateBinary(ctx, t, root, cfg.ServerBinary)
	expected, err := preflight(ctx, poller)
	if err != nil {
		t.Fatal(err)
	}
	t.Log("verified live SANtricity inventory and volume count independently")
	var process candidateProcess
	t.Cleanup(func() { verifyStopped(t, process) })
	session, running := connectCandidate(ctx, t, root, binary, poller)
	process = running
	t.Log("initialized the local read-only MCP candidate")
	t.Run("read-contracts", func(t *testing.T) {
		verifyLabReads(ctx, t, session, poller)
	})
	t.Run("targeting", func(t *testing.T) {
		if err := runTargeting(ctx, session, model, expected); err != nil {
			t.Fatal(err)
		}
		t.Log("verified live trace: inventory -> read-only volume query with the registered name -> answer matched the independent volume count")
	})
}
