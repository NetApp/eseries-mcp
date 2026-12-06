package config

import (
	"maps"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/netapp/eseries-mcp/assert"
)

func TestApplyDefaults_FillsMissingKeys(t *testing.T) {
	defaults := &Poller{
		Username:       "admin",
		Password:       "password",
		UseInsecureTLS: new(true),
	}
	poller := &Poller{
		Addr: "10.0.0.1",
	}

	assert.Nil(t, poller.applyDefaults(defaults))

	assert.Equal(t, poller.Username, "admin")
	assert.Equal(t, poller.Password, "password")
	assert.True(t, poller.InsecureTLS())
	assert.Equal(t, poller.Addr, "10.0.0.1")
}

func TestApplyDefaults_PollerOverridesDefault(t *testing.T) {
	defaults := &Poller{
		Username: "admin",
		Password: "password",
	}
	poller := &Poller{
		Username: "operator",
		Password: "secret",
	}

	assert.Nil(t, poller.applyDefaults(defaults))

	assert.Equal(t, poller.Username, "operator")
	assert.Equal(t, poller.Password, "secret")
}

func TestApplyDefaults_MergesNestedCredentialsScript(t *testing.T) {
	defaults := &Poller{
		CredentialsScript: CredentialsScript{
			Path:     "/default/get_pass",
			Schedule: "always",
			Timeout:  "5s",
		},
	}
	poller := &Poller{
		CredentialsScript: CredentialsScript{
			Path: "/poller/get_pass",
		},
	}

	assert.Nil(t, poller.applyDefaults(defaults))

	assert.Equal(t, poller.CredentialsScript.Path, "/poller/get_pass")
	assert.Equal(t, poller.CredentialsScript.Schedule, "always")
	assert.Equal(t, poller.CredentialsScript.Timeout, "5s")
}

func TestApplyDefaults_NilDefaultsIsNoOp(t *testing.T) {
	poller := &Poller{
		Addr:     "10.0.0.1",
		Username: "operator",
	}

	assert.Nil(t, poller.applyDefaults(nil))

	assert.Equal(t, poller.Addr, "10.0.0.1")
	assert.Equal(t, poller.Username, "operator")
	assert.Equal(t, poller.Password, "")
}

func TestReadConfig_AppliesDefaultsAcrossPollers(t *testing.T) {
	yamlContent := `
Defaults:
  username: admin
  password: password
  use_insecure_tls: true
  collectors: [Eseries, EseriesPerf]

Pollers:
  inherits-all:
    addr: 10.0.0.1
  overrides-user:
    addr: 10.0.0.2
    username: operator
    password: secret
`
	dir := t.TempDir()
	path := filepath.Join(dir, "eseries.yaml")
	if err := os.WriteFile(path, []byte(yamlContent), 0o600); err != nil {
		t.Fatalf("write temp config: %v", err)
	}

	cfg, err := ReadConfig(path)
	assert.Nil(t, err)

	inherits := cfg.Pollers["inherits-all"]
	assert.NotNil(t, inherits)
	assert.Equal(t, inherits.Username, "admin")
	assert.Equal(t, inherits.Password, "password")
	assert.True(t, inherits.InsecureTLS())
	assert.Equal(t, inherits.Name, "inherits-all")

	overrides := cfg.Pollers["overrides-user"]
	assert.NotNil(t, overrides)
	assert.Equal(t, overrides.Username, "operator")
	assert.Equal(t, overrides.Password, "secret")
	assert.True(t, overrides.InsecureTLS())
}

func TestApplyDefaults_PollerOverridesTrueDefaultWithFalse(t *testing.T) {
	defaults := &Poller{
		UseInsecureTLS: new(true),
	}
	poller := &Poller{
		UseInsecureTLS: new(false),
	}

	assert.Nil(t, poller.applyDefaults(defaults))

	assert.NotNil(t, poller.UseInsecureTLS)
	assert.False(t, poller.InsecureTLS())
}

func TestApplyDefaults_PollerInheritsUnsetInsecureTLS(t *testing.T) {
	defaults := &Poller{
		UseInsecureTLS: new(true),
	}
	poller := &Poller{}

	assert.Nil(t, poller.applyDefaults(defaults))

	assert.NotNil(t, poller.UseInsecureTLS)
	assert.True(t, poller.InsecureTLS())
}

func TestApplyDefaults_PollerKeepsTrueOverFalseDefault(t *testing.T) {
	defaults := &Poller{
		UseInsecureTLS: new(false),
	}
	poller := &Poller{
		UseInsecureTLS: new(true),
	}

	assert.Nil(t, poller.applyDefaults(defaults))

	assert.True(t, poller.InsecureTLS())
}

func TestReadConfig_PollerOverridesInsecureTLSToFalse(t *testing.T) {
	yamlContent := `
Defaults:
  username: admin
  use_insecure_tls: true
  collectors: [Eseries]

Pollers:
  inherits-tls:
    addr: 10.0.0.1
  secure-poller:
    addr: 10.0.0.2
    use_insecure_tls: false
`
	dir := t.TempDir()
	path := filepath.Join(dir, "eseries.yaml")
	if err := os.WriteFile(path, []byte(yamlContent), 0o600); err != nil {
		t.Fatalf("write temp config: %v", err)
	}

	cfg, err := ReadConfig(path)
	assert.Nil(t, err)

	inherits := cfg.Pollers["inherits-tls"]
	assert.NotNil(t, inherits)
	assert.True(t, inherits.InsecureTLS())

	secure := cfg.Pollers["secure-poller"]
	assert.NotNil(t, secure)
	assert.False(t, secure.InsecureTLS())
}

func TestInsecureTLS_NilFieldIsFalse(t *testing.T) {
	poller := &Poller{}

	assert.False(t, poller.InsecureTLS())
}

func TestReadConfig_AlgAcceptsScalar(t *testing.T) {
	yamlContent := `
McpAuth:
  issuer: https://issuer.test
  audience: mcp-aud
  alg: RS256
`
	dir := t.TempDir()
	path := filepath.Join(dir, "eseries.yaml")
	if err := os.WriteFile(path, []byte(yamlContent), 0o600); err != nil {
		t.Fatalf("write temp config: %v", err)
	}

	cfg, err := ReadConfig(path)
	assert.Nil(t, err)
	assert.NotNil(t, cfg.McpAuth)
	assert.Equal(t, []string(cfg.McpAuth.Alg), []string{"RS256"})
}

func TestReadConfig_AlgAcceptsList(t *testing.T) {
	yamlContent := `
McpAuth:
  issuer: https://issuer.test
  audience: mcp-aud
  alg: [RS256, ES256]
`
	dir := t.TempDir()
	path := filepath.Join(dir, "eseries.yaml")
	if err := os.WriteFile(path, []byte(yamlContent), 0o600); err != nil {
		t.Fatalf("write temp config: %v", err)
	}

	cfg, err := ReadConfig(path)
	assert.Nil(t, err)
	assert.NotNil(t, cfg.McpAuth)
	assert.Equal(t, []string(cfg.McpAuth.Alg), []string{"RS256", "ES256"})
}

func TestReadConfig_AlgOmittedIsEmpty(t *testing.T) {
	yamlContent := `
McpAuth:
  issuer: https://issuer.test
  audience: mcp-aud
`
	dir := t.TempDir()
	path := filepath.Join(dir, "eseries.yaml")
	if err := os.WriteFile(path, []byte(yamlContent), 0o600); err != nil {
		t.Fatalf("write temp config: %v", err)
	}

	cfg, err := ReadConfig(path)
	assert.Nil(t, err)
	assert.NotNil(t, cfg.McpAuth)
	assert.Equal(t, len(cfg.McpAuth.Alg), 0)
}

func writeConfig(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "eseries.yaml")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("write temp config: %v", err)
	}
	return path
}

func skippedNames(cfg *ESeries) []string {
	return slices.Sorted(maps.Keys(cfg.Skipped))
}

func TestReadConfig_SkipsNonESeriesCollectors(t *testing.T) {
	yamlContent := `
Pollers:
  unix:
    addr: localhost
    collectors: [Unix]
  sg-tmp:
    addr: 10.0.0.2
    collectors: [StorageGrid]
  sar:
    addr: 10.0.0.3
    collectors:
      - Rest
      - RestPerf
  eseries-admin:
    addr: 10.0.0.4
    collectors: [Eseries]
  templated:
    addr: 10.0.0.5
    collectors:
      - EseriesPerf:
          - limited.yaml
  mel:
    addr: 10.0.0.6
    collectors: [EseriesMel]
  plain:
    addr: 10.0.0.7
`
	cfg, err := ReadConfig(writeConfig(t, yamlContent))
	assert.Nil(t, err)

	assert.Equal(t, cfg.PollersOrdered, []string{"eseries-admin", "templated", "mel"})
	assert.Equal(t, len(cfg.Pollers), 3)
	assert.Equal(t, skippedNames(cfg), []string{"plain", "sar", "sg-tmp", "unix"})
	for name, reason := range cfg.Skipped {
		assert.Equal(t, reason, SkipReasonNotESeries)
		_, ok := cfg.Pollers[name]
		assert.False(t, ok)
	}

	templated := cfg.Pollers["templated"]
	assert.NotNil(t, templated)
	assert.Equal(t, []string(templated.Collectors), []string{"EseriesPerf"})
}

// Collector names are matched exactly, like Harvest: a wrong-case name such as
// "eseries" is an invalid collector in Harvest, so it does not make a poller E-Series.
// A list that mixes a non-E-Series and an E-Series collector is still E-Series.
func TestReadConfig_CollectorsMatchExactlyAndMixed(t *testing.T) {
	yamlContent := `
Pollers:
  lower:
    addr: 10.0.0.1
    collectors: [eseries]
  mixed:
    addr: 10.0.0.2
    collectors: [Unix, Eseries]
`
	cfg, err := ReadConfig(writeConfig(t, yamlContent))
	assert.Nil(t, err)

	assert.Equal(t, cfg.PollersOrdered, []string{"mixed"})
	assert.Equal(t, cfg.Skipped["lower"], SkipReasonNotESeries)
	assert.Equal(t, len(cfg.Skipped), 1)
	_, ok := cfg.Pollers["lower"]
	assert.False(t, ok)
	assert.NotNil(t, cfg.Pollers["mixed"])
}

func TestReadConfig_InheritsNonESeriesCollectorsFromDefaults(t *testing.T) {
	yamlContent := `
Defaults:
  collectors: [Rest, RestPerf]

Pollers:
  inherits:
    addr: 10.0.0.1
  own-list:
    addr: 10.0.0.2
    collectors: [Eseries]
`
	cfg, err := ReadConfig(writeConfig(t, yamlContent))
	assert.Nil(t, err)

	assert.Equal(t, cfg.PollersOrdered, []string{"own-list"})
	assert.Equal(t, skippedNames(cfg), []string{"inherits"})
	assert.Equal(t, []string(cfg.Pollers["own-list"].Collectors), []string{"Eseries"})
}

func TestReadConfig_InheritsESeriesCollectorsFromDefaults(t *testing.T) {
	yamlContent := `
Defaults:
  collectors:
    - Eseries
    - EseriesPerf
    - EseriesMel

Pollers:
  inherits:
    addr: 10.0.0.1
`
	cfg, err := ReadConfig(writeConfig(t, yamlContent))
	assert.Nil(t, err)

	assert.Equal(t, cfg.PollersOrdered, []string{"inherits"})
	assert.Equal(t, len(cfg.Skipped), 0)
	assert.Equal(t, []string(cfg.Pollers["inherits"].Collectors), []string{"Eseries", "EseriesPerf", "EseriesMel"})
}

// TestReadConfig_NABox uses the layout of a NABox-generated Harvest config.
// Passwords are placeholders.
func TestReadConfig_NABox(t *testing.T) {
	yamlContent := `
Defaults:
  debug: false
  collectors:
  - Zapi
  - ZapiPerf
  - Ems
  exporters:
  - nabox-victoriametrics
  enabled: false
Exporters:
  nabox-victoriametrics:
    exporter: Prometheus
    sort_labels: true
Pollers:
  192.0.2.61:
    debug: false
    port: 12005
    addr: 192.0.2.61
    collectors:
    - Eseries
    - EseriesPerf
    datacenter: es
    password: placeholder
    use_insecure_tls: true
    username: admin
    enabled: false
  A250-41-42-43:
    debug: false
    port: 12001
    addr: 10.195.15.41
    collectors:
    - Rest
    - RestPerf
    - Zapi
    - ZapiPerf
    - KeyPerf
    datacenter: test
    password: placeholder
    use_insecure_tls: true
    username: admin
    enabled: true
    api: Rest
  netapp_01:
    debug: false
    port: 12004
    addr: 192.0.2.9
    collectors:
    - Eseries
    - EseriesPerf
    datacenter: eseries
    password: placeholder
    use_insecure_tls: true
    username: admin
    enabled: true
  rtp-sa-asa01:
    debug: true
    port: 12003
    addr: 10.62.218.27
    collectors:
    - Rest
    - RestPerf
    - Zapi
    - ZapiPerf
    - Ems
    datacenter: asa
    password: placeholder
    use_insecure_tls: true
    username: harvest-team
    enabled: false
    api: Rest
  inherits-ontap:
    addr: 10.193.48.154
  unix:
    debug: false
    port: 12000
    addr: localhost
    collectors:
    - Unix
    datacenter: local
    exporters:
    - nabox-victoriametrics
    enabled: true
`
	cfg, err := ReadConfig(writeConfig(t, yamlContent))
	assert.Nil(t, err)

	// enabled: false is not handled yet, so 192.0.2.61 is kept. The poller port key is
	// Harvest's Prometheus exporter port, not the storage system's port, so it is ignored.
	assert.Equal(t, cfg.PollersOrdered, []string{"192.0.2.61", "netapp_01"})
	assert.Equal(t, len(cfg.Pollers), 2)
	assert.Equal(t, skippedNames(cfg), []string{"A250-41-42-43", "inherits-ontap", "rtp-sa-asa01", "unix"})
	assert.Equal(t, cfg.Pollers["netapp_01"].HostPort(), "192.0.2.9:8443")
}

// TestReadConfig_SwitchesDoNotFilter pins the current scope: only collectors
// decide whether a poller is kept. disabled and enabled are not applied.
func TestReadConfig_SwitchesDoNotFilter(t *testing.T) {
	yamlContent := `
Pollers:
  disabled-poller:
    addr: 10.0.0.1
    collectors: [Eseries]
    disabled: true
  enabled-false:
    addr: 10.0.0.2
    collectors: [Eseries]
    enabled: false
`
	cfg, err := ReadConfig(writeConfig(t, yamlContent))
	assert.Nil(t, err)

	assert.Equal(t, cfg.PollersOrdered, []string{"disabled-poller", "enabled-false"})
	assert.Equal(t, len(cfg.Skipped), 0)
}

// Harvest treats a poller without collectors as ONTAP, so it is not an E-Series poller.
func TestReadConfig_NoCollectorsSkipsPollers(t *testing.T) {
	yamlContent := `
Defaults:
  username: admin

Pollers:
  dc1:
    addr: 10.0.0.1
  dc2:
    addr: 10.0.0.2
`
	cfg, err := ReadConfig(writeConfig(t, yamlContent))
	assert.Nil(t, err)

	assert.Equal(t, len(cfg.PollersOrdered), 0)
	assert.Equal(t, len(cfg.Pollers), 0)
	assert.Equal(t, skippedNames(cfg), []string{"dc1", "dc2"})
}

func TestReadConfig_CollectorsNotAListErrors(t *testing.T) {
	yamlContent := `
Pollers:
  bad:
    addr: 10.0.0.1
    collectors: Eseries
`
	_, err := ReadConfig(writeConfig(t, yamlContent))
	assert.NotNil(t, err)
	if err != nil {
		assert.Contains(t, err.Error(), "collectors")
	}
}

// Collectors parsing is as lenient as Harvest's: a multi-key map contributes
// its first key and entries of an unknown shape are skipped.
func TestReadConfig_CollectorsLenient(t *testing.T) {
	tests := []struct {
		name       string
		collectors string
		want       []string
	}{
		{name: "multi-key map uses first key", collectors: "\n      - Eseries:\n          - a.yaml\n        Zapi:\n          - b.yaml", want: []string{"Eseries"}},
		{name: "multi-key flow map uses first key", collectors: " [{Eseries: [a.yaml], Zapi: [b.yaml]}]", want: []string{"Eseries"}},
		{name: "nested list is skipped", collectors: "\n      - [Rest]\n      - Eseries", want: []string{"Eseries"}},
		{name: "number is skipped", collectors: "\n      - 5\n      - Eseries", want: []string{"Eseries"}},
		{name: "map without templates keeps name", collectors: "\n      - Eseries:\n      - EseriesPerf", want: []string{"Eseries", "EseriesPerf"}},
		{name: "single-key map with templates", collectors: "\n      - Eseries:\n          - a.yaml", want: []string{"Eseries"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			yamlContent := `
Pollers:
  p:
    addr: 10.0.0.1
    collectors:` + tt.collectors + "\n"
			cfg, err := ReadConfig(writeConfig(t, yamlContent))
			assert.Nil(t, err)
			p := cfg.Pollers["p"]
			assert.NotNil(t, p)
			if p != nil && !slices.Equal([]string(p.Collectors), tt.want) {
				t.Errorf("collectors = %v, want %v", []string(p.Collectors), tt.want)
			}
		})
	}
}

// An empty collectors list leaves the poller without collectors, so it is skipped.
func TestReadConfig_EmptyCollectorsIsSkipped(t *testing.T) {
	for _, collectors := range []string{"", " []"} {
		cfg, err := ReadConfig(writeConfig(t, "Pollers:\n  p:\n    addr: 10.0.0.1\n    collectors:"+collectors+"\n"))
		assert.Nil(t, err)
		assert.Equal(t, cfg.Skipped["p"], SkipReasonNotESeries)
	}
}

// YAML anchors and aliases are valid in a Harvest config, so collectors must
// decode through them.
func TestReadConfig_CollectorsAnchorsAndAliases(t *testing.T) {
	yamlContent := `
Defaults:
  collectors: &eseries [Eseries, EseriesPerf]

Pollers:
  alias-of-defaults:
    addr: 10.0.0.1
    collectors: *eseries
  inherits:
    addr: 10.0.0.2
  own-anchor:
    addr: 10.0.0.3
    collectors: &own
      - Unix
  alias-of-poller:
    addr: 10.0.0.4
    collectors: *own
`
	cfg, err := ReadConfig(writeConfig(t, yamlContent))
	assert.Nil(t, err)

	want := map[string][]string{
		"alias-of-defaults": {"Eseries", "EseriesPerf"},
		"inherits":          {"Eseries", "EseriesPerf"},
	}
	for name, collectors := range want {
		p := cfg.Pollers[name]
		assert.NotNil(t, p)
		if p != nil && !slices.Equal([]string(p.Collectors), collectors) {
			t.Errorf("%s collectors = %v, want %v", name, []string(p.Collectors), collectors)
		}
	}

	// The Unix poller and the alias to it are both dropped.
	assert.Equal(t, skippedNames(cfg), []string{"alias-of-poller", "own-anchor"})
}

// A poller listed with no settings decodes to nil. Like Harvest, it is treated
// as an empty poller that inherits Defaults, and without an addr it is skipped.
func TestReadConfig_BarePollerWithoutAddrIsSkipped(t *testing.T) {
	yamlContent := `
Defaults:
  username: admin
  password: secret
  collectors: [Eseries]

Pollers:
  a:
  b:
    addr: 10.0.0.1
`
	cfg, err := ReadConfig(writeConfig(t, yamlContent))
	assert.Nil(t, err)

	assert.Equal(t, cfg.PollersOrdered, []string{"b"})
	assert.Equal(t, cfg.Skipped["a"], SkipReasonNoAddr)
	assert.Equal(t, len(cfg.Skipped), 1)
	_, ok := cfg.Pollers["a"]
	assert.False(t, ok)
}

func TestReadConfig_BarePollerInheritsAddrFromDefaults(t *testing.T) {
	yamlContent := `
Defaults:
  addr: 10.0.0.9
  username: admin
  password: secret
  collectors: [Eseries]

Pollers:
  a:
  b:
    addr: 10.0.0.1
`
	cfg, err := ReadConfig(writeConfig(t, yamlContent))
	assert.Nil(t, err)

	a := cfg.Pollers["a"]
	assert.NotNil(t, a)
	assert.Equal(t, a.Name, "a")
	assert.Equal(t, a.Addr, "10.0.0.9")
	assert.Equal(t, a.Username, "admin")
	assert.Equal(t, a.Password, "secret")
	assert.Equal(t, cfg.PollersOrdered, []string{"a", "b"})
	assert.Equal(t, len(cfg.Skipped), 0)
}

// A poller that is both non-E-Series and missing addr is reported as non-E-Series.
func TestReadConfig_NonESeriesReasonWinsOverNoAddr(t *testing.T) {
	yamlContent := `
Pollers:
  u:
    collectors: [Unix]
  nofile:
    collectors: [Eseries]
`
	cfg, err := ReadConfig(writeConfig(t, yamlContent))
	assert.Nil(t, err)

	assert.Equal(t, cfg.Skipped["u"], SkipReasonNotESeries)
	assert.Equal(t, cfg.Skipped["nofile"], SkipReasonNoAddr)
	assert.Equal(t, len(cfg.PollersOrdered), 0)
}

func TestHostPort(t *testing.T) {
	tests := []struct {
		addr string
		want string
	}{
		{addr: "10.0.0.1", want: "10.0.0.1:8443"},
		{addr: "10.0.0.1:443", want: "10.0.0.1:443"},
		{addr: "array.example.com", want: "array.example.com:8443"},
		{addr: "fd94::2", want: "[fd94::2]:8443"},
		{addr: "[fd94::2]", want: "[fd94::2]:8443"},
		{addr: "[fd94::2]:8080", want: "[fd94::2]:8080"},
	}
	for _, tt := range tests {
		assert.Equal(t, (&Poller{Addr: tt.addr}).HostPort(), tt.want)
	}
}
