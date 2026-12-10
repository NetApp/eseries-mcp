// © 2026 NetApp Inc., and its contributors

package rest

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"sync"
	"time"

	"github.com/goccy/go-yaml"
	"github.com/netapp/eseries-mcp/config"
	"golang.org/x/sync/singleflight"
)

// credentialsCache holds cached credentials and their expiration info
type credentialsCache struct {
	credentials credentials
	cachedAt    time.Time
	mu          sync.RWMutex
	refresh     singleflight.Group
}

// CredentialsCache holds the credentials a credentials_script returned for one poller, in memory
// only. See Client.UseCredentialsCache.
type CredentialsCache struct {
	credentialsCache
}

// scriptResponse represents the expected YAML output from the credentials script
type scriptResponse struct {
	Password  string `yaml:"password"`
	Username  string `yaml:"username,omitempty"`
	AuthToken string `yaml:"authToken,omitempty"`
}

// executeCredentialsScript executes the credentials script and returns the parsed response
func executeCredentialsScript(ctx context.Context, poller *config.Poller) (*scriptResponse, error) {
	if poller.CredentialsScript.Path == "" {
		return nil, errors.New("credentials_script path is not configured")
	}

	// Parse timeout (default 10s)
	timeout := 10 * time.Second
	if poller.CredentialsScript.Timeout != "" {
		var err error
		timeout, err = time.ParseDuration(poller.CredentialsScript.Timeout)
		if err != nil {
			return nil, fmt.Errorf("invalid credentials_script timeout '%s': %w", poller.CredentialsScript.Timeout, err)
		}
	}

	execCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	// Build command arguments: script $addr [$username]
	args := []string{poller.Addr}
	if poller.Username != "" {
		args = append(args, poller.Username)
	}

	//nolint:gosec // G204: Script path and args are from trusted config file
	cmd := exec.CommandContext(execCtx, poller.CredentialsScript.Path, args...)

	// Script output can contain credentials. Do not return or log either stream.
	var stdout bytes.Buffer
	cmd.Stdout = &stdout

	// Execute the script
	err := cmd.Run()
	if err != nil {
		if errors.Is(execCtx.Err(), context.DeadlineExceeded) {
			return nil, fmt.Errorf("credentials_script timed out after %v", timeout)
		}
		return nil, fmt.Errorf("credentials_script execution failed: %w", err)
	}

	// Parse YAML response from stdout
	var response scriptResponse
	err = yaml.Unmarshal(stdout.Bytes(), &response)
	if err != nil {
		return nil, errors.New("failed to parse credentials_script YAML output")
	}

	// Validate required field
	if response.Password == "" && response.AuthToken == "" {
		return nil, errors.New("credentials_script must return either 'password' or 'authToken' field")
	}

	return &response, nil
}

// parseSchedule converts schedule string to duration
// Special value "always" returns 0 duration
// An unset schedule runs every request; an invalid duration falls back to 24h.
func parseSchedule(schedule string) time.Duration {
	if schedule == "always" || schedule == "" {
		return 0
	}

	duration, err := time.ParseDuration(schedule)
	if err != nil {
		// Default to 24h if invalid
		return 24 * time.Hour
	}

	return duration
}

func (c *credentialsCache) freshCredentials(schedule time.Duration) (credentials, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if schedule > 0 && !c.cachedAt.IsZero() && time.Since(c.cachedAt) < schedule {
		return c.credentials, true
	}
	return credentials{}, false
}

func (c *credentialsCache) updateCache(creds credentials) credentials {
	c.mu.Lock()
	defer c.mu.Unlock()
	creds.generation = c.credentials.generation + 1
	c.credentials = creds
	c.cachedAt = time.Now()
	return creds
}

func (c *credentialsCache) invalidate(generation uint64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	// A delayed 401 must not invalidate credentials published after that request.
	if generation != 0 && c.credentials.generation == generation {
		c.cachedAt = time.Time{}
	}
}

// loadCredentialsFile loads credentials from a YAML file
func loadCredentialsFile(filePath string, pollerName string) (string, string, error) {
	if filePath == "" {
		return "", "", errors.New("credentials_file path is empty")
	}

	// Read the file
	contents, err := os.ReadFile(filePath)
	if err != nil {
		return "", "", fmt.Errorf("failed to read credentials_file %s: %w", filePath, err)
	}

	// Parse the YAML
	var cfg config.ESeries
	err = yaml.Unmarshal(contents, &cfg)
	if err != nil {
		return "", "", fmt.Errorf("failed to parse credentials_file %s: %w", filePath, err)
	}

	// Look for the matching poller
	poller, ok := cfg.Pollers[pollerName]
	if !ok || poller == nil {
		return "", "", fmt.Errorf("poller '%s' not found in credentials_file %s", pollerName, filePath)
	}

	// Return the credentials
	return poller.Username, poller.Password, nil
}
