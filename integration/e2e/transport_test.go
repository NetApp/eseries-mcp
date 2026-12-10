// © 2026 NetApp Inc., and its contributors

package e2e

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/netapp/eseries-mcp/config"
	"github.com/netapp/eseries-mcp/rest"
)

func noRedirect(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }

func modelHTTP(timeout time.Duration, loopbackOnly bool) *http.Client {
	dialer := &net.Dialer{Timeout: 5 * time.Second}
	transport := &http.Transport{
		// In particular, do not use proxy configuration from the environment.
		TLSHandshakeTimeout: 5 * time.Second,
		DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
			if loopbackOnly {
				host, _, err := net.SplitHostPort(address)
				ip, _ := netip.ParseAddr(host)
				if err != nil || !ip.IsLoopback() {
					return nil, errors.New("connection is not to a literal loopback address")
				}
			}
			return dialer.DialContext(ctx, network, address)
		},
	}
	return &http.Client{Transport: transport, Timeout: timeout, CheckRedirect: noRedirect}
}

func preflight(ctx context.Context, poller *config.Poller) (fixture, error) {
	transport := &http.Transport{TLSClientConfig: &tls.Config{
		MinVersion:         tls.VersionTLS12,
		InsecureSkipVerify: poller.InsecureTLS(), //nolint:gosec // Same explicit test array setting as the MCP server.
	}}
	defer transport.CloseIdleConnections()
	httpClient := &http.Client{Transport: transport, Timeout: 15 * time.Second, CheckRedirect: noRedirect}
	array := rest.NewWithClient(poller, httpClient)
	info, err := array.GetSystemInfo(ctx)
	if err != nil || info.Name == "" {
		return fixture{}, errors.New("cannot identify the selected array through SANtricity")
	}
	if sameName(poller.Name, info.Name) {
		return fixture{}, errors.New("the registered name must differ from the array display name by more than case; set a distinct registered_alias in the private E2E configuration")
	}
	raw, err := array.GenericGet(ctx, "/volumes", nil)
	if err != nil {
		return fixture{}, errors.New("cannot read the selected array's volume collection through SANtricity")
	}
	count, err := volumeCount(raw)
	if err != nil {
		return fixture{}, errors.New("SANtricity did not return a volume collection")
	}
	return fixture{registered: poller.Name, display: info.Name, count: count}, nil
}

func volumeCount(raw []byte) (int, error) {
	var records []json.RawMessage
	if err := json.Unmarshal(raw, &records); err != nil || records == nil {
		return 0, errors.New("expected a JSON volume array")
	}
	return len(records), nil
}

func candidateBinary(ctx context.Context, t *testing.T, root, configured string) string {
	t.Helper()
	if configured != "" {
		path, err := filepath.Abs(configured)
		if err != nil {
			t.Fatal("cannot resolve the configured candidate binary")
		}
		if info, err := os.Stat(path); err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0o111 == 0 {
			t.Fatal("the configured candidate binary must be an executable file")
		}
		return path
	}
	path := filepath.Join(t.TempDir(), "eseries-mcp")
	cmd := exec.CommandContext(ctx, "go", "build", "-mod=readonly", "-o", path, ".")
	cmd.Dir = root
	cmd.Env = append(os.Environ(), "GOPROXY=off")
	if err := cmd.Run(); err != nil {
		t.Fatal("cannot build the local MCP candidate; ensure the Go toolchain and dependencies are cached or set server_binary")
	}
	return path
}

type candidateProcess struct {
	addr string
	done <-chan struct{}
}

func connectCandidate(ctx context.Context, t *testing.T, root, binary string, poller *config.Poller) (*mcp.ClientSession, candidateProcess) {
	t.Helper()
	raw, err := isolatedConfig(poller)
	if err != nil {
		t.Fatal(err)
	}
	return launchCandidate(ctx, t, root, binary, raw, true)
}

func launchCandidate(ctx context.Context, t *testing.T, dir, binary string, raw []byte, readOnly bool) (*mcp.ClientSession, candidateProcess) {
	t.Helper()
	// Reserve an ephemeral port to select a private address. The launched CLI
	// has no stdio transport or listener handoff, so it must bind the port.
	listener, err := (&net.ListenConfig{}).Listen(ctx, "tcp4", "127.0.0.1:0")
	if err != nil {
		clear(raw)
		t.Fatal("cannot select a loopback port for the candidate")
	}
	addr := listener.Addr().String()
	port := strconv.Itoa(listener.Addr().(*net.TCPAddr).Port)
	_ = listener.Close()

	flags := []string{"--config", "/dev/stdin", "start", "--host", "127.0.0.1", "--port", port, "--json-response"}
	if readOnly {
		flags = append(flags, "--read-only")
	}
	cmd := exec.CommandContext(ctx, binary, flags...)
	cmd.Dir = dir
	cmd.Env = []string{} // Do not pass the model key or logging options into the candidate.
	cmd.Stdin = bytes.NewReader(raw)
	// Discard stdout and stderr. The server may log array diagnostics.
	cmd.WaitDelay = time.Second
	if err := cmd.Start(); err != nil {
		clear(raw)
		t.Fatal("cannot start the local MCP candidate")
	}
	done := make(chan struct{})
	go func() {
		_ = cmd.Wait()
		// Wait also joins the goroutine forwarding the config to stdin.
		clear(raw)
		close(done)
	}()
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		select {
		case <-done:
		case <-time.After(3 * time.Second):
			t.Error("timed out reaping the local MCP candidate")
		}
	})

	httpClient := modelHTTP(10*time.Second, true)
	t.Cleanup(httpClient.CloseIdleConnections)
	endpoint := "http://" + addr
	readyCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if err := waitHealthy(readyCtx, done, httpClient, endpoint); err != nil {
		t.Fatal(err)
	}
	sdkClient := mcp.NewClient(&mcp.Implementation{Name: "eseries-e2e", Version: "1"}, nil)
	session, err := sdkClient.Connect(ctx, &mcp.StreamableClientTransport{
		Endpoint: endpoint, HTTPClient: httpClient, DisableStandaloneSSE: true, MaxRetries: -1,
	}, nil)
	if err != nil {
		t.Fatal("cannot initialize MCP with the local candidate")
	}
	t.Cleanup(func() { _ = session.Close() })
	if session.InitializeResult().ServerInfo.Name != "eseries-mcp" {
		t.Fatal("the loopback endpoint did not identify itself as the E-Series candidate")
	}
	select {
	case <-done:
		t.Fatal("the local MCP candidate exited during startup")
	default:
	}
	return session, candidateProcess{addr: addr, done: done}
}

func waitHealthy(ctx context.Context, done <-chan struct{}, client *http.Client, endpoint string) error {
	tick := time.NewTicker(50 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-done:
			return errors.New("the local MCP candidate exited before it became ready")
		case <-ctx.Done():
			return errors.New("timed out waiting for the local MCP candidate")
		case <-tick.C:
			req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint+"/health", http.NoBody)
			if err != nil {
				return errors.New("cannot create the candidate health check")
			}
			resp, err := client.Do(req)
			if err == nil {
				body, readErr := io.ReadAll(io.LimitReader(resp.Body, 3))
				_ = resp.Body.Close()
				if readErr == nil && resp.StatusCode == http.StatusOK && string(body) == "OK" {
					return nil
				}
			}
		}
	}
}
