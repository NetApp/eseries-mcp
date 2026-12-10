// © 2026 NetApp Inc., and its contributors

package server

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/netapp/eseries-mcp/config"
	"github.com/netapp/eseries-mcp/eseries"
)

// Contract tests drive tools through a real MCP client session against a scripted fake
// SANtricity Web Services API. They verify the REST requests each tool sends and how it handles
// the storage system's responses, without a storage system or an LLM.

const (
	contractSystem   = "contract-system"
	contractUser     = "admin"
	contractPassword = "contract-secret"

	// sysPath is the path prefix of every system-scoped request; the fake system's id is 1.
	sysPath = "/devmgr/v2/storage-systems/1"
)

// systemsGET is the storage system discovery request the first tool call on a session sends.
func systemsGET() exchange {
	return exchange{method: http.MethodGet, path: "/devmgr/v2/storage-systems",
		resp: `[{"id":"1","name":"array1","wwn":"600A098000F63714000000005E79C17C","model":"E4000","status":"optimal","fwVersion":"08.90.00.00"}]`}
}

// exchange is one expected E-Series request and the response the fake returns for it.
type exchange struct {
	method     string
	path       string // path with optional query, e.g. "/devmgr/v2/storage-systems/1/storage-pools/04?delete-volumes=false"
	body       string // expected request JSON, compared semantically; empty means no body. See matchJSON for placeholders.
	status     int    // response status, defaults to 200
	resp       string // response JSON
	bearer     string // expected access token; empty means basic auth with contractUser and contractPassword
	disconnect bool   // simulate losing the response after receiving the request
}

// fakeESeries serves a fixed script of exchanges in order and fails the test on any deviation.
type fakeESeries struct {
	t        *testing.T
	system   string
	captures *captures
	mu       sync.Mutex
	script   []exchange
	next     int
}

// captures holds placeholder values bound by request bodies. It is shared by every fake in a
// session so a value sent to one storage system can be required on another.
type captures struct {
	mu     sync.Mutex
	values map[string]any
}

// bind records value for name on first use and reports whether it matches on later uses.
func (c *captures) bind(name string, value any) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if prev, ok := c.values[name]; ok {
		return reflect.DeepEqual(prev, value)
	}
	c.values[name] = value
	return true
}

func (f *fakeESeries) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()

	got := r.Method + " " + r.URL.RequestURI()
	body, err := io.ReadAll(r.Body)
	if err != nil {
		f.t.Errorf("reading body of %s: %v", got, err)
	}

	if f.next >= len(f.script) {
		f.t.Errorf("%s: unexpected E-Series request after script ended: %s %s", f.system, got, body)
		f.writeError(w, http.StatusInternalServerError, "unexpected request")
		return
	}
	want := f.script[f.next]
	f.next++

	if mismatch := want.mismatch(r, body, f.captures); mismatch != "" {
		f.t.Errorf("%s: E-Series request #%d: %s\n  got:  %s %s\n  want: %s %s %s", f.system, f.next, mismatch, got, body, want.method, want.path, want.body)
		f.writeError(w, http.StatusBadRequest, "contract mismatch")
		return
	}

	if want.disconnect {
		conn, _, err := http.NewResponseController(w).Hijack()
		if err != nil {
			f.t.Errorf("simulate disconnect: %v", err)
			return
		}
		_ = conn.Close()
		return
	}
	w.Header().Set("Content-Type", "application/json")
	status := want.status
	if status == 0 {
		status = http.StatusOK
	}
	w.WriteHeader(status)
	_, _ = io.WriteString(w, want.resp)
}

func (e exchange) mismatch(r *http.Request, body []byte, caps *captures) string {
	if e.bearer != "" {
		if r.Header.Get("Authorization") != "Bearer "+e.bearer {
			return "missing or wrong bearer token"
		}
	} else if user, pass, ok := r.BasicAuth(); !ok || user != contractUser || pass != contractPassword {
		return "missing or wrong basic auth"
	}
	if !strings.HasPrefix(r.UserAgent(), "eseries-mcp/") {
		return "unexpected User-Agent " + r.UserAgent()
	}
	if r.Method != e.method {
		return "method differs"
	}
	wantURL, err := url.Parse(e.path)
	if err != nil {
		return "bad path in script: " + err.Error()
	}
	if r.URL.Path != wantURL.Path {
		return "path differs"
	}
	if !reflect.DeepEqual(r.URL.Query(), wantURL.Query()) {
		return "query differs"
	}
	if e.body == "" {
		if len(body) != 0 {
			return "unexpected request body"
		}
		return ""
	}
	var got, want any
	if err := json.Unmarshal(body, &got); err != nil {
		return "request body is not JSON"
	}
	if err := json.Unmarshal([]byte(e.body), &want); err != nil {
		return "bad body in script: " + err.Error()
	}
	if !matchJSON(want, got, caps) {
		return "body differs"
	}
	return ""
}

func (f *fakeESeries) assertDone() {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, e := range f.script[f.next:] {
		f.t.Errorf("%s: E-Series never received expected request: %s %s %s", f.system, e.method, e.path, e.body)
	}
}

// matchJSON compares decoded JSON values. In want, the string "{{*}}" matches any value and
// "{{name}}" matches any value but binds it, so every other "{{name}}" in the session must be equal.
func matchJSON(want, got any, caps *captures) bool {
	switch w := want.(type) {
	case string:
		if name, ok := strings.CutPrefix(w, "{{"); ok {
			if name, ok = strings.CutSuffix(name, "}}"); ok {
				return name == "*" || caps.bind(name, got)
			}
		}
		return w == got
	case map[string]any:
		g, ok := got.(map[string]any)
		if !ok || len(g) != len(w) {
			return false
		}
		for k, wv := range w {
			gv, ok := g[k]
			if !ok || !matchJSON(wv, gv, caps) {
				return false
			}
		}
		return true
	case []any:
		g, ok := got.([]any)
		if !ok || len(g) != len(w) {
			return false
		}
		for i := range w {
			if !matchJSON(w[i], g[i], caps) {
				return false
			}
		}
		return true
	default:
		return reflect.DeepEqual(want, got)
	}
}

func (f *fakeESeries) writeError(w http.ResponseWriter, status int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	err := json.NewEncoder(w).Encode(eseries.SystemError{ErrorMessage: msg, Retcode: "contractError"})
	if err != nil {
		f.t.Errorf("writing E-Series error response: %v", err)
	}
}

// newContractSession starts an App wired to a fake E-Series system that expects script, and
// returns an MCP client session connected to it in memory.
func newContractSession(t *testing.T, script []exchange) *mcp.ClientSession {
	t.Helper()
	return newMultiSystemSession(t, map[string][]exchange{contractSystem: script})
}

// newMultiSystemSession is newContractSession with one fake E-Series system per name. Each fake
// checks the order of its own requests; ordering across systems is not checked.
func newMultiSystemSession(t *testing.T, scripts map[string][]exchange) *mcp.ClientSession {
	t.Helper()
	return newOrderedSystemSession(t, Options{}, slices.Sorted(maps.Keys(scripts)), scripts)
}

// newOrderedSystemSession is newMultiSystemSession with explicit options and config-file order
// for the systems, for tools that iterate pollers in that order.
func newOrderedSystemSession(t *testing.T, o Options, order []string, scripts map[string][]exchange) *mcp.ClientSession {
	t.Helper()
	return newConfiguredSession(t, o, order, scripts, nil)
}

// newPollerSession is newContractSession with a poller changed by configure, e.g. to authenticate
// with a credentials_script.
func newPollerSession(t *testing.T, configure func(*config.Poller), script []exchange) *mcp.ClientSession {
	t.Helper()
	return newConfiguredSession(t, Options{}, []string{contractSystem}, map[string][]exchange{contractSystem: script}, configure)
}

func newConfiguredSession(t *testing.T, o Options, order []string, scripts map[string][]exchange, configure func(*config.Poller)) *mcp.ClientSession {
	t.Helper()

	caps := &captures{values: make(map[string]any)}
	pool := x509.NewCertPool()
	pollers := make(map[string]*config.Poller, len(scripts))
	for system, script := range scripts {
		fake := &fakeESeries{t: t, system: system, captures: caps, script: script}
		ts := httptest.NewTLSServer(fake)
		t.Cleanup(ts.Close)
		t.Cleanup(fake.assertDone)
		pool.AddCert(ts.Certificate())
		pollers[system] = &config.Poller{Name: system, Addr: ts.Listener.Addr().String(), Username: contractUser, Password: contractPassword}
		if configure != nil {
			configure(pollers[system])
		}
	}

	// The App shares one HTTP client across storage systems, so it must trust every fake's certificate.
	httpClient := &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12}}}
	t.Cleanup(httpClient.CloseIdleConnections)

	o.TestHTTPClient = httpClient
	app, err := NewApp(&config.ESeries{Pollers: pollers, PollersOrdered: order}, o, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatalf("NewApp: %v", err)
	}

	ctx := context.Background()
	serverTransport, clientTransport := mcp.NewInMemoryTransports()
	ss, err := app.createMCPServer().Connect(ctx, serverTransport, nil)
	if err != nil {
		t.Fatalf("server connect: %v", err)
	}
	t.Cleanup(func() { _ = ss.Close() })

	client := mcp.NewClient(&mcp.Implementation{Name: "contract-test", Version: "test"}, nil)
	cs, err := client.Connect(ctx, clientTransport, nil)
	if err != nil {
		t.Fatalf("client connect: %v", err)
	}
	t.Cleanup(func() { _ = cs.Close() })

	return cs
}

// callTool invokes a tool and returns its text output and whether it reported a tool error.
func callTool(t *testing.T, cs *mcp.ClientSession, name string, args map[string]any) (string, bool) {
	t.Helper()
	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		t.Fatalf("CallTool %s: %v", name, err)
	}
	var text strings.Builder
	for _, c := range res.Content {
		if tc, ok := c.(*mcp.TextContent); ok {
			text.WriteString(tc.Text)
		}
	}
	return text.String(), res.IsError
}
