// © 2026 NetApp Inc., and its contributors

package e2e

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/goccy/go-yaml"
	"github.com/netapp/eseries-mcp/config"
)

type settings struct {
	ArrayConfig     string        `json:"array_config"`
	SystemName      string        `json:"system_name"`
	RegisteredAlias string        `json:"registered_alias"`
	ServerBinary    string        `json:"server_binary"`
	Model           modelSettings `json:"model"`
}

type modelSettings struct {
	Endpoint    string `json:"endpoint"`
	Name        string `json:"name"`
	APIKeyEnv   string `json:"api_key_env"`
	UserEnv     string `json:"user_env,omitempty"`
	NoAuth      bool   `json:"no_auth"`
	AllowHosted bool   `json:"allow_hosted"`
}

type modelConnection struct {
	endpoint string
	name     string
	apiKey   string
	user     string
	local    bool
}

var envName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

func loadSettings(path string, getenv func(string) string) (settings, modelConnection, error) {
	var cfg settings
	p, err := os.ReadFile(path) //nolint:gosec // Tester explicitly selects this local file; paths outside the repo are supported.
	if err != nil {
		return cfg, modelConnection{}, errors.New("cannot read the private E2E configuration")
	}
	if err := decodeStrict(p, &cfg); err != nil {
		return cfg, modelConnection{}, errors.New("E2E configuration must be a JSON object with the documented fields")
	}
	if strings.TrimSpace(cfg.ArrayConfig) == "" || strings.TrimSpace(cfg.SystemName) == "" {
		return cfg, modelConnection{}, errors.New("E2E configuration requires array_config and system_name")
	}
	if cfg.RegisteredAlias != strings.TrimSpace(cfg.RegisteredAlias) {
		return cfg, modelConnection{}, errors.New("E2E registered_alias must not have leading or trailing whitespace")
	}
	model, err := validateModel(cfg.Model, getenv)
	if err != nil {
		return cfg, modelConnection{}, err
	}
	dir := filepath.Dir(path)
	cfg.ArrayConfig = relativeTo(dir, cfg.ArrayConfig)
	if cfg.ServerBinary != "" {
		cfg.ServerBinary = relativeTo(dir, cfg.ServerBinary)
	}
	return cfg, model, nil
}

func validateModel(cfg modelSettings, getenv func(string) string) (modelConnection, error) {
	var model modelConnection
	if strings.TrimSpace(cfg.Name) == "" {
		return model, errors.New("E2E model.name is required")
	}
	u, err := url.Parse(cfg.Endpoint)
	if err != nil || u.Hostname() == "" || u.User != nil || u.Fragment != "" || u.RawQuery != "" || u.ForceQuery ||
		!strings.HasSuffix(u.Path, "/chat/completions") {
		return model, errors.New("E2E model.endpoint must be a complete Chat Completions URL without credentials, query, or fragment")
	}
	if port := u.Port(); port != "" {
		if number, err := strconv.ParseUint(port, 10, 16); err != nil || number == 0 {
			return model, errors.New("E2E model.endpoint has an invalid port")
		}
	}
	ip, _ := netip.ParseAddr(u.Hostname())
	model.local = ip.IsLoopback()
	switch {
	case model.local && (u.Scheme == "http" || u.Scheme == "https"):
	case !model.local && u.Scheme == "https" && cfg.AllowHosted:
	default:
		return model, errors.New("E2E model.endpoint requires a literal loopback IP, or HTTPS with explicit model.allow_hosted")
	}
	if cfg.NoAuth {
		if !model.local || cfg.APIKeyEnv != "" {
			return model, errors.New("E2E model.no_auth is only for loopback and cannot be combined with model.api_key_env")
		}
	} else {
		if !envName.MatchString(cfg.APIKeyEnv) {
			return model, errors.New("E2E model.api_key_env must name an environment variable or model.no_auth must be explicit")
		}
		model.apiKey = getenv(cfg.APIKeyEnv)
		if strings.TrimSpace(model.apiKey) == "" || strings.ContainsAny(model.apiKey, "\r\n") {
			return model, errors.New("the E2E model key environment variable is missing or invalid")
		}
	}
	if cfg.UserEnv != "" {
		if !envName.MatchString(cfg.UserEnv) {
			return model, errors.New("E2E model.user_env must name an environment variable")
		}
		model.user = getenv(cfg.UserEnv)
		if strings.TrimSpace(model.user) == "" || strings.ContainsAny(model.user, "\r\n\x00") {
			return model, errors.New("the E2E model user environment variable is missing or invalid")
		}
	}
	model.endpoint, model.name = u.String(), cfg.Name
	return model, nil
}

func relativeTo(dir, path string) string {
	if filepath.IsAbs(path) {
		return path
	}
	return filepath.Join(dir, path)
}

// selectArray copies only the selected poller's effective connection settings.
// In particular, inbound MCP auth, other arrays and executable hooks are not copied.
func selectArray(cfg settings) (*config.Poller, error) {
	arrayConfig, err := config.ReadConfig(cfg.ArrayConfig)
	if err != nil {
		return nil, errors.New("cannot read the private SANtricity configuration")
	}
	p := arrayConfig.Pollers[cfg.SystemName]
	if p == nil || p.IsDisabled {
		return nil, errors.New("system_name must select an enabled E-Series poller in array_config")
	}
	if p.CredentialsScript.Path != "" {
		return nil, errors.New("E2E requires inline or file credentials; executable credential scripts are not run")
	}
	registered := cfg.SystemName
	if cfg.RegisteredAlias != "" {
		registered = cfg.RegisteredAlias
	}
	selected := &config.Poller{
		Name:           registered,
		Addr:           p.Addr,
		Collectors:     config.Collectors{"Eseries"},
		Username:       p.Username,
		Password:       p.Password,
		UseInsecureTLS: p.UseInsecureTLS,
	}
	if p.CredentialsFile != "" {
		selected.CredentialsFile = relativeTo(filepath.Dir(cfg.ArrayConfig), p.CredentialsFile)
		if info, err := os.Stat(selected.CredentialsFile); err != nil || !info.Mode().IsRegular() {
			return nil, errors.New("the selected poller's credentials file is not available")
		}
	} else if p.Username == "" || p.Password == "" {
		return nil, errors.New("the selected poller requires inline or file credentials")
	}
	return selected, nil
}

func isolatedConfig(p *config.Poller) ([]byte, error) {
	arrayConfig := config.ESeries{Pollers: map[string]*config.Poller{p.Name: p}}
	b, err := yaml.Marshal(arrayConfig)
	if err != nil {
		return nil, errors.New("cannot prepare the isolated SANtricity configuration")
	}
	return b, nil
}

func decodeStrict(raw []byte, v any) error {
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if err := d.Decode(v); err != nil {
		return err
	}
	if err := d.Decode(new(json.RawMessage)); !errors.Is(err, io.EOF) {
		return errors.New("unexpected trailing JSON")
	}
	return nil
}
