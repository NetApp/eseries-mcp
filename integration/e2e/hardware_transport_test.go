// © 2026 NetApp Inc., and its contributors

package e2e

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/goccy/go-yaml"
	"github.com/netapp/eseries-mcp/config"
	"github.com/netapp/eseries-mcp/eseries"
)

type hardwareSettings struct {
	Backend     string         `json:"backend"`
	ArrayConfig string         `json:"array_config"`
	SystemName  string         `json:"system_name"`
	Model       modelSettings  `json:"model"`
	Write       *hardwareWrite `json:"write,omitempty"`
}

type hardwareWrite struct {
	Case          string   `json:"case"`
	UseReadPoller bool     `json:"use_read_poller,omitempty"`
	ArrayConfig   string   `json:"array_config,omitempty"`
	SystemName    string   `json:"system_name,omitempty"`
	ExpectedWWN   string   `json:"expected_wwn"`
	DriveIDs      []string `json:"drive_ids,omitempty"`
	Protocols     []string `json:"protocols,omitempty"`
	FCWWPNs       []string `json:"fc_wwpns,omitempty"`
}

func loadHardwareSettings(path string, getenv func(string) string) (hardwareSettings, modelConnection, error) {
	var cfg hardwareSettings
	raw, err := os.ReadFile(path) //nolint:gosec // Tester selects the private file.
	if err != nil {
		return cfg, modelConnection{}, errors.New("cannot read private hardware E2E settings")
	}
	defer clear(raw)
	if decodeStrict(raw, &cfg) != nil || cfg.Backend != "hardware" ||
		strings.TrimSpace(cfg.ArrayConfig) == "" || strings.TrimSpace(cfg.SystemName) == "" {
		return cfg, modelConnection{}, errors.New(`hardware settings require backend "hardware", array_config, system_name, and model`)
	}
	cfg.ArrayConfig = relativeTo(filepath.Dir(path), cfg.ArrayConfig)
	if w := cfg.Write; w != nil {
		if strings.TrimSpace(w.ArrayConfig) != "" {
			w.ArrayConfig = relativeTo(filepath.Dir(path), w.ArrayConfig)
		}
		if _, _, err := cfg.writePoller(); err != nil {
			return cfg, modelConnection{}, err
		}
	}
	model, err := validateModel(cfg.Model, getenv)
	return cfg, model, err
}

func (cfg hardwareSettings) writePoller() (string, string, error) {
	w := cfg.Write
	if w == nil || strings.TrimSpace(w.Case) == "" || strings.TrimSpace(w.ExpectedWWN) == "" {
		return "", "", errors.New("write opt-in requires case and expected_wwn")
	}
	if w.UseReadPoller {
		if w.ArrayConfig != "" || w.SystemName != "" {
			return "", "", errors.New("write.use_read_poller cannot be combined with a separate write poller")
		}
		return cfg.ArrayConfig, cfg.SystemName, nil
	}
	if strings.TrimSpace(w.ArrayConfig) == "" || strings.TrimSpace(w.SystemName) == "" ||
		w.ArrayConfig == cfg.ArrayConfig && w.SystemName == cfg.SystemName {
		return "", "", errors.New("write opt-in requires a separate poller or explicit use_read_poller")
	}
	return w.ArrayConfig, w.SystemName, nil
}

// Neither the candidate nor the model receives the actual array endpoint or
// credentials. The candidate speaks only to an in-process loopback wire gate.
type hardwareController struct {
	origin         string
	user, password string
	insecureTLS    bool
	http           *http.Client
	identity       eseries.StorageSystem
	writeEnabled   bool // Set only on the separately pinned, case-specific transport.
}

const hardwareMaxReply = 8 << 20

func openHardware(t *testing.T, arrayConfig, systemName string) (*hardwareController, error) {
	t.Helper()
	p, err := selectArray(settings{ArrayConfig: arrayConfig, SystemName: systemName})
	if err != nil {
		return nil, err
	}
	if p.CredentialsFile != "" {
		raw, err := os.ReadFile(p.CredentialsFile) //nolint:gosec // Only the selected poller's credentials file.
		if err != nil {
			return nil, errors.New("cannot read the selected hardware credentials")
		}
		defer clear(raw)
		var credentials config.ESeries
		if yaml.Unmarshal(raw, &credentials) != nil || credentials.Pollers[systemName] == nil {
			return nil, errors.New("hardware credentials file must contain the selected poller")
		}
		entry := credentials.Pollers[systemName]
		if entry.Username != "" {
			p.Username = entry.Username
		}
		p.Password = entry.Password
	}
	u, err := url.Parse("https://" + p.HostPort())
	if err != nil || u.Hostname() == "" || u.User != nil || u.Path != "" || u.RawQuery != "" ||
		u.ForceQuery || u.Fragment != "" || p.Username == "" || p.Password == "" {
		return nil, errors.New("invalid hardware controller address or credentials")
	}
	transport := &http.Transport{
		DialContext:         (&net.Dialer{Timeout: 5 * time.Second}).DialContext,
		TLSHandshakeTimeout: 5 * time.Second,
		TLSClientConfig: &tls.Config{
			MinVersion:         tls.VersionTLS12,
			InsecureSkipVerify: p.InsecureTLS(), //nolint:gosec // Explicit private SANtricity poller setting.
		},
	}
	t.Cleanup(transport.CloseIdleConnections)
	return &hardwareController{origin: u.String(), user: p.Username, password: p.Password, insecureTLS: p.InsecureTLS(),
		http: &http.Client{Transport: transport, Timeout: 12 * time.Second, CheckRedirect: noRedirect}}, nil
}

func openHardwareWriter(ctx context.Context, t *testing.T, cfg hardwareSettings, read *hardwareController,
	id, selected string, spec exampleCase,
) (*hardwareController, error) {
	t.Helper()
	if hardwareReadCase(spec) {
		return nil, errors.New("read example cannot obtain a write transport")
	}
	if requirement := hardwareRequirement(id, cfg.Write, selected); requirement != "" {
		return nil, errors.New(requirement)
	}
	path, system, err := cfg.writePoller()
	if err != nil {
		return nil, err
	}
	w := cfg.Write
	if read.identity.WWN != w.ExpectedWWN || !hardwareRef(read.identity.ID) || read.identity.Name == "" {
		return nil, errors.New("read credentials did not identify the privately pinned test array")
	}
	writer, err := openHardware(t, path, system)
	if err != nil {
		return nil, err
	}
	if writer.origin != read.origin || writer.insecureTLS != read.insecureTLS {
		return nil, errors.New("write transport must use the same controller and TLS settings")
	}
	if w.UseReadPoller && (writer.user != read.user || writer.password != read.password) {
		return nil, errors.New("the explicitly reused poller credentials changed during setup")
	}
	if !w.UseReadPoller && sameName(writer.user, read.user) {
		return nil, errors.New("the same account requires explicit write.use_read_poller")
	}
	if _, writer.identity, err = writer.identify(ctx); err != nil {
		return nil, err
	}
	if writer.identity.WWN != w.ExpectedWWN || writer.identity.ID != read.identity.ID || writer.identity.Name != read.identity.Name {
		return nil, errors.New("write credentials did not identify the privately pinned test array")
	}
	writer.writeEnabled = true
	return writer, nil
}

func hardwareRef(s string) bool {
	return s != "" && s != "." && s != ".." && s != eseries.NullRef && url.PathEscape(s) == s && !strings.ContainsAny(s, ":\\%")
}

func (a *hardwareController) request(ctx context.Context, method, path, query string, body []byte) ([]byte, int, error) {
	if method != http.MethodGet && (!a.writeEnabled || method != http.MethodPost && method != http.MethodDelete) {
		return nil, 0, errors.New("hardware transport denied a non-GET request outside a pinned write case")
	}
	if path != exampleRoot {
		path = exampleRoot + "/" + a.identity.ID + path
	}
	endpoint := a.origin + path
	if query != "" {
		endpoint += "?" + query
	}
	req, err := http.NewRequestWithContext(ctx, method, endpoint, bytes.NewReader(body)) //nolint:gosec // Fixed tester-selected controller; resource and query are independently allowlisted.
	if err != nil {
		return nil, 0, errors.New("cannot prepare the SANtricity request")
	}
	req.SetBasicAuth(a.user, a.password)
	req.Header.Set("Accept", "application/json")
	if len(body) != 0 {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := a.http.Do(req) //nolint:gosec // The transport cannot follow redirects or use ambient proxies.
	if err != nil {
		return nil, 0, errors.New("SANtricity request failed or timed out")
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, hardwareMaxReply+1))
	if err != nil || len(raw) > hardwareMaxReply {
		return nil, resp.StatusCode, errors.New("SANtricity response could not be read within the size limit")
	}
	return raw, resp.StatusCode, nil
}

func (a *hardwareController) identify(ctx context.Context) ([]byte, eseries.StorageSystem, error) {
	var rows []eseries.StorageSystem
	raw, status, err := a.request(ctx, http.MethodGet, exampleRoot, "", nil)
	if err != nil {
		return nil, eseries.StorageSystem{}, err
	}
	if status != http.StatusOK {
		return nil, eseries.StorageSystem{}, fmt.Errorf("SANtricity inventory returned HTTP %d", status)
	}
	if json.Unmarshal(raw, &rows) != nil || len(rows) != 1 || !hardwareRef(rows[0].ID) || rows[0].Name == "" {
		return nil, eseries.StorageSystem{}, errors.New("expected exactly one identifiable embedded SANtricity system")
	}
	return raw, rows[0], nil
}

func (a *hardwareController) pinnedInventory(ctx context.Context) ([]byte, error) {
	raw, identity, err := a.identify(ctx)
	if err != nil {
		return nil, err
	}
	if identity.ID != a.identity.ID || identity.WWN != a.identity.WWN || identity.Name != a.identity.Name {
		return nil, errors.New("SANtricity identity changed during the case")
	}
	return raw, nil
}

func (a *hardwareController) get(ctx context.Context, path, query string) ([]byte, error) {
	raw, status, err := a.request(ctx, http.MethodGet, path, query, nil)
	if err != nil {
		return nil, err
	}
	if status != http.StatusOK {
		return nil, fmt.Errorf("required SANtricity GET returned HTTP %d", status)
	}
	return raw, nil
}

type hardwareGate struct {
	controller *hardwareController
	spec       exampleCase
	readPaths  []string
	details    map[string]string
	mu         sync.Mutex
	rejected   bool
	reason     error
	active     func(context.Context, exampleMutation) ([]byte, int, error)
}

func (g *hardwareGate) start(t *testing.T) *config.Poller {
	t.Helper()
	api := httptest.NewUnstartedServer(http.HandlerFunc(g.serve))
	api.Config.ErrorLog = log.New(io.Discard, "", 0)
	api.StartTLS()
	t.Cleanup(api.Close)
	return &config.Poller{Name: exampleSystems[0].registered, Addr: api.Listener.Addr().String(),
		Username: exampleUser, Password: examplePassword, UseInsecureTLS: new(true),
		Collectors: config.Collectors{"Eseries"}}
}

func (g *hardwareGate) serve(w http.ResponseWriter, r *http.Request) {
	g.mu.Lock()
	defer g.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	deny := func() {
		g.rejected = true
		http.Error(w, `{"errorMessage":"hardware wire request denied"}`, http.StatusForbidden)
	}
	user, pass, ok := r.BasicAuth()
	if !ok || user != exampleUser || pass != examplePassword {
		deny()
		return
	}
	var response []byte
	var err error
	status := http.StatusOK
	path := r.URL.EscapedPath()
	if r.Method == http.MethodGet && path == exampleRoot && r.URL.RawQuery == "" {
		response, err = g.controller.pinnedInventory(r.Context())
	} else {
		resource, found := strings.CutPrefix(path, exampleRoot+"/"+g.controller.identity.ID)
		q, queryErr := url.ParseQuery(r.URL.RawQuery)
		if !found || !strings.HasPrefix(resource, "/") || queryErr != nil {
			deny()
			return
		}
		switch {
		case r.Method == http.MethodGet:
			_, detail := g.details[resource]
			if !detail && !g.spec.restReadAllowed(resource) && !slices.Contains(g.readPaths, resource) ||
				resource == "/mel-events" && q.Encode() != melQuery.Encode() ||
				resource != "/mel-events" && len(q) != 0 {
				deny()
				return
			}
			response, err = g.controller.get(r.Context(), resource, q.Encode())
		case g.active != nil && (r.Method == http.MethodPost || r.Method == http.MethodDelete):
			body := readExampleBody(w, r)
			if body == nil {
				deny()
				return
			}
			response, status, err = g.active(r.Context(), exampleMutation{r.Method, resource, q.Encode(), body})
		default:
			deny()
			return
		}
	}
	if err != nil {
		g.reason = err
		deny()
		return
	}
	w.WriteHeader(status)
	_, _ = w.Write(response) //nolint:gosec // JSON to the authenticated loopback candidate only, never rendered or relayed to the model.
}
