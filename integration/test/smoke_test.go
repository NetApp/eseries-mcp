// © 2026 NetApp Inc., and its contributors

package integration

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/netapp/eseries-mcp/config"
	"github.com/netapp/eseries-mcp/rest"
)

type smokePlan struct {
	system, endpoint, bearer, version string
	poller                            *config.Poller
}

var livePlan *smokePlan

func TestMain(m *testing.M) {
	if os.Getenv("CHECK_TOOLS") == "1" {
		plan, err := prepareSmoke(os.Getenv)
		if err != nil {
			slog.Error("integration preflight failed", slog.String("reason", err.Error()))
			os.Exit(1)
		}
		livePlan = &plan
	}
	os.Exit(m.Run())
}

func prepareSmoke(env func(string) string) (smokePlan, error) {
	name := strings.TrimSpace(env("ESERIES_TEST_SYSTEM"))
	if name == "" {
		return smokePlan{}, errors.New("ESERIES_TEST_SYSTEM must name a poller on a dedicated test system")
	}
	path := cmp.Or(env("ESERIES_TEST_CONFIG"), "eseries.yaml")
	cfg, err := config.ReadConfig(path)
	if err != nil {
		// Parser diagnostics may include YAML content.
		return smokePlan{}, errors.New("cannot read the integration config; check ESERIES_TEST_CONFIG and its YAML")
	}
	poller := cfg.Pollers[name]
	if poller == nil {
		return smokePlan{}, errors.New("ESERIES_TEST_SYSTEM does not name a usable E-Series poller in the integration config")
	}
	if poller.CredentialsScript.Path == "" && poller.CredentialsFile == "" &&
		(poller.Username == "" || poller.Password == "") {
		return smokePlan{}, errors.New("test poller needs inline credentials, credentials_file, or credentials_script")
	}
	endpoint := cmp.Or(env("MCP_URL"), "http://127.0.0.1:8083")
	u, err := url.Parse(endpoint)
	if err != nil || u.Hostname() == "" || u.User != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return smokePlan{}, errors.New("MCP_URL must be an HTTP(S) URL without embedded credentials")
	}
	return smokePlan{system: name, endpoint: endpoint, bearer: env("ESERIES_TEST_MCP_BEARER"),
		version: env("ESERIES_TEST_MCP_VERSION"), poller: poller}, nil
}

type bearerTransport struct {
	token string
}

func (b bearerTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	authenticated := req.Clone(req.Context())
	authenticated.Header.Set("Authorization", "Bearer "+b.token)
	return http.DefaultTransport.RoundTrip(authenticated)
}

func connectMCP(ctx context.Context, plan *smokePlan) (*mcp.ClientSession, error) {
	client := mcp.NewClient(&mcp.Implementation{Name: "eseries-smoke", Version: "1"}, nil)
	httpClient := &http.Client{Timeout: 45 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}}
	if plan.bearer != "" {
		httpClient.Transport = bearerTransport{token: plan.bearer}
	}
	return client.Connect(ctx, &mcp.StreamableClientTransport{Endpoint: plan.endpoint, HTTPClient: httpClient}, nil)
}

func countHosts(ctx context.Context, api *rest.Client, name string) (int, error) {
	raw, err := api.GenericGet(ctx, "/hosts", nil)
	if err != nil {
		return 0, err
	}
	var hosts []struct {
		Label string `json:"label"`
	}
	if err := json.Unmarshal(raw, &hosts); err != nil {
		return 0, err
	}
	count := 0
	for _, host := range hosts {
		if host.Label == name {
			count++
		}
	}
	return count, nil
}

func callTool(ctx context.Context, session *mcp.ClientSession, tool string, args map[string]any) (*mcp.CallToolResult, error) {
	result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: tool, Arguments: args})
	if err == nil && result.IsError {
		// The integration test need not log arbitrary MCP response content.
		err = fmt.Errorf("tool %s reported an error", tool)
	}
	return result, err
}

func TestSystem(t *testing.T) {
	if livePlan == nil {
		t.Skip("set CHECK_TOOLS=1 and configure a dedicated E-Series test system")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Minute)
	defer cancel()
	session, err := connectMCP(ctx, livePlan)
	if err != nil {
		t.Fatal("cannot connect to the configured MCP server")
	}
	t.Cleanup(func() { _ = session.Close() })
	if livePlan.version != "" && session.InitializeResult().ServerInfo.Version != livePlan.version {
		t.Fatal("MCP server did not report the expected artifact version")
	}

	api := rest.New(livePlan.poller)
	remote, err := api.GetSystemInfo(ctx)
	if err != nil || remote.ID == "" || remote.WWN == "" {
		t.Fatal("cannot discover the configured test system using its configured credentials")
	}
	api.SetSystemID(remote.ID)
	result, err := callTool(ctx, session, "list_registered_systems", nil)
	if err != nil || len(result.Content) == 0 {
		t.Fatal("could not list the registered systems")
	}
	text, ok := result.Content[0].(*mcp.TextContent)
	var systems []struct {
		Name string `json:"name"`
	}
	if !ok || json.Unmarshal([]byte(text.Text), &systems) != nil {
		t.Fatal("registered systems response was not a system list")
	}
	found := false
	for _, system := range systems {
		found = found || system.Name == livePlan.system
	}
	if !found {
		t.Fatal("configured test system is not registered by the MCP server")
	}
	result, err = callTool(ctx, session, "eseries_get", map[string]any{"system_name": livePlan.system, "path": "/"})
	if err != nil || len(result.Content) == 0 {
		t.Fatal("could not check the MCP server's test system identity")
	}
	text, ok = result.Content[0].(*mcp.TextContent)
	var identity struct {
		WWN string `json:"wwn"`
	}
	if !ok || json.Unmarshal([]byte(text.Text), &identity) != nil || !strings.EqualFold(identity.WWN, remote.WWN) {
		t.Fatal("MCP and the direct verifier did not identify the same test system; no writes attempted")
	}

	host := "mcptest_" + strings.ToLower(rand.Text()[:16])
	if n, err := countHosts(ctx, api, host); err != nil || n != 0 {
		t.Fatal("cannot establish that the generated test host name is unused")
	}
	deleteArgs := map[string]any{"system_name": livePlan.system, "host_name": host, "operation": "delete"}
	t.Cleanup(func() {
		// The test context is canceled by testing before cleanup. Use a short
		// separate context, and never delete a pre-existing or ambiguous object.
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		switch n, err := countHosts(ctx, api, host); {
		case err != nil || n > 1:
			t.Error("cannot safely clean up the generated test host")
		case n == 1:
			if _, err := callTool(ctx, session, "modify_host", deleteArgs); err != nil {
				t.Error("could not clean up the generated test host")
			} else if n, err := countHosts(ctx, api, host); err != nil || n != 0 {
				t.Error("could not verify cleanup of the generated test host")
			}
		}
	})
	createArgs := map[string]any{"system_name": livePlan.system, "host_name": host,
		"ports": []map[string]string{{"type": "iscsi", "port": "iqn.2024-01.com.example:" + host}}}
	if _, err := callTool(ctx, session, "create_host", createArgs); err != nil {
		t.Fatal("test host creation failed")
	}
	if n, err := countHosts(ctx, api, host); err != nil || n != 1 {
		t.Fatal("could not confirm creation of exactly one test host")
	}
	if _, err := callTool(ctx, session, "modify_host", deleteArgs); err != nil {
		t.Fatal("test host deletion failed")
	}
	if n, err := countHosts(ctx, api, host); err != nil || n != 0 {
		t.Fatal("could not confirm deletion of the test host")
	}
}
