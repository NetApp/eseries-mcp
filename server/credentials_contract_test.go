// © 2026 NetApp Inc., and its contributors

package server

import (
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/netapp/eseries-mcp/assert"
	"github.com/netapp/eseries-mcp/config"
)

// credentialsScript writes a credentials_script that prints output, after replacing $n with the
// number of times the script has run, and returns its path and a func that reports that number.
func credentialsScript(t *testing.T, output string, exitCode int) (string, func() int) {
	t.Helper()
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("bash not available, skipping credentials script test")
	}
	dir := t.TempDir()
	counter := filepath.Join(dir, "count")
	script := filepath.Join(dir, "credentials.sh")
	content := `#!/bin/bash
n=$(( $(cat "` + counter + `" 2>/dev/null || echo 0) + 1 ))
echo $n > "` + counter + `"
echo "` + output + `"
exit ` + strconv.Itoa(exitCode) + `
`
	//nolint:gosec // G306: the script must be executable
	if err := os.WriteFile(script, []byte(content), 0700); err != nil {
		t.Fatalf("writing credentials script: %v", err)
	}
	runs := func() int {
		b, err := os.ReadFile(counter)
		if err != nil {
			return 0
		}
		n, err := strconv.Atoi(strings.TrimSpace(string(b)))
		if err != nil {
			t.Fatalf("reading credentials script run count: %v", err)
		}
		return n
	}
	return script, runs
}

func withScript(path, schedule string) func(*config.Poller) {
	return func(p *config.Poller) {
		p.Password = ""
		p.CredentialsScript = config.CredentialsScript{Path: path, Schedule: schedule}
	}
}

// TestCredentialsScriptContract checks that an authToken returned by a credentials_script is sent
// as an access token in the Authorization header and refreshed according to the script's schedule.
func TestCredentialsScriptContract(t *testing.T) {
	discovery := func(token string) exchange {
		e := systemsGET()
		e.bearer = token
		return e
	}
	volumes := func(token string) exchange {
		return exchange{method: http.MethodGet, path: sysPath + "/volumes", resp: `[]`, bearer: token}
	}
	get := args("path", "/volumes")

	t.Run("token is cached for the schedule", func(t *testing.T) {
		script, runs := credentialsScript(t, "authToken: token-$n", 0)
		cs := newPollerSession(t, withScript(script, "1h"), []exchange{
			discovery("token-1"), volumes("token-1"), volumes("token-1"),
		})
		for range 2 {
			text, isErr := callTool(t, cs, "eseries_get", get)
			assert.Equal(t, isErr, false)
			assert.Equal(t, text, "[]")
		}
		assert.Equal(t, runs(), 1)
	})

	t.Run("schedule always runs the script for every request", func(t *testing.T) {
		script, runs := credentialsScript(t, "authToken: token-$n", 0)
		cs := newPollerSession(t, withScript(script, "always"), []exchange{
			discovery("token-1"), volumes("token-2"), volumes("token-3"),
		})
		for range 2 {
			_, isErr := callTool(t, cs, "eseries_get", get)
			assert.Equal(t, isErr, false)
		}
		assert.Equal(t, runs(), 3)
	})

	t.Run("a rejected token is reported", func(t *testing.T) {
		script, _ := credentialsScript(t, "authToken: expired", 0)
		e := discovery("expired")
		e.status = http.StatusUnauthorized
		e.resp = ""
		cs := newPollerSession(t, withScript(script, "1h"), []exchange{e})
		text, isErr := callTool(t, cs, "eseries_get", get)
		assert.Equal(t, isErr, true)
		if !strings.Contains(text, "401") {
			t.Errorf("tool output %q does not mention status 401", text)
		}
	})

	t.Run("401 refreshes only for the next request without replaying a write", func(t *testing.T) {
		script, runs := credentialsScript(t, "authToken: token-$n", 0)
		pools := list("/storage-pools", poolsResp)
		pools.bearer = "token-1"
		cs := newPollerSession(t, withScript(script, "1h"), []exchange{
			discovery("token-1"), pools,
			{method: http.MethodPost, path: sysPath + "/volumes", bearer: "token-1",
				body:   `{"poolId":"pool-1","name":"mcptest_vol","sizeUnit":"bytes","size":"1073741824","segSize":128}`,
				status: http.StatusUnauthorized},
			volumes("token-2"),
		})
		_, isErr := callTool(t, cs, "create_volume", args("pool_name", "mcptest_pool", "volume_name", "mcptest_vol", "size", "1GB"))
		assert.Equal(t, isErr, true)
		assert.Equal(t, runs(), 1)
		_, isErr = callTool(t, cs, "eseries_get", get)
		assert.Equal(t, isErr, false)
		assert.Equal(t, runs(), 2)
	})

	t.Run("a failing script sends no request", func(t *testing.T) {
		script, runs := credentialsScript(t, "no credentials", 1)
		cs := newPollerSession(t, withScript(script, "1h"), nil)
		_, isErr := callTool(t, cs, "eseries_get", get)
		assert.Equal(t, isErr, true)
		assert.Equal(t, runs(), 1)
	})

	t.Run("a password from the script uses basic auth", func(t *testing.T) {
		script, _ := credentialsScript(t, "password: "+contractPassword, 0)
		cs := newPollerSession(t, withScript(script, "1h"), []exchange{systemsGET(), volumes("")})
		_, isErr := callTool(t, cs, "eseries_get", get)
		assert.Equal(t, isErr, false)
	})
}
