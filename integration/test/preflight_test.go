// © 2026 NetApp Inc., and its contributors

package integration

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/netapp/eseries-mcp/config"
	"github.com/netapp/eseries-mcp/rest"
)

func TestPrepareSmoke(t *testing.T) {
	cfg := filepath.Join(t.TempDir(), "mock.yaml")
	err := os.WriteFile(cfg, []byte(`
Defaults:
  collectors: [Eseries]
  credentials_script:
    path: /not-executed-during-preflight
Pollers:
  test-system:
    addr: 192.0.2.1
`), 0o600)
	if err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		name, system, config, endpoint, wantErr string
	}{
		{name: "missing opt-in target", wantErr: "ESERIES_TEST_SYSTEM"},
		{name: "missing config", system: "test-system", config: cfg + ".missing", wantErr: "cannot read"},
		{name: "unknown target", system: "unknown", config: cfg, wantErr: "usable E-Series poller"},
		{name: "invalid URL", system: "test-system", config: cfg, endpoint: "file:///test", wantErr: "MCP_URL"},
		{name: "configured", system: "test-system", config: cfg},
	} {
		t.Run(tt.name, func(t *testing.T) {
			env := map[string]string{"ESERIES_TEST_SYSTEM": tt.system, "ESERIES_TEST_CONFIG": tt.config, "MCP_URL": tt.endpoint}
			plan, err := prepareSmoke(func(name string) string { return env[name] })
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("prepareSmoke error = %v, want %q", err, tt.wantErr)
				}
			} else if err != nil || plan.poller.CredentialsScript.Path == "" {
				t.Fatalf("prepareSmoke did not accept the configured script: %v", err)
			}
		})
	}
}

func TestVerifierUsesDiscoveredID(t *testing.T) {
	fake := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user, pass, ok := r.BasicAuth()
		if !ok || user != "mock-user" || pass != "mock-password" {
			t.Error("verifier did not use configured Basic auth")
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/devmgr/v2/storage-systems":
			_, _ = fmt.Fprint(w, `[{"id":"discovered-array"}]`)
		case "/devmgr/v2/storage-systems/discovered-array/hosts":
			_, _ = fmt.Fprint(w, `[{"label":"unrelated"},{"label":"mcptest_mock"}]`)
		default:
			t.Errorf("unexpected verifier path: %s", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer fake.Close()

	poller := &config.Poller{Addr: fake.Listener.Addr().String(), Username: "mock-user", Password: "mock-password"}
	client := rest.NewWithClient(poller, fake.Client())
	if _, err := client.GetSystemInfo(t.Context()); err != nil {
		t.Fatal(err)
	}
	if count, err := countHosts(t.Context(), client, "mcptest_mock"); err != nil || count != 1 {
		t.Fatalf("countHosts = %d, %v; want 1, nil", count, err)
	}
}
