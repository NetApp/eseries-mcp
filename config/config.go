package config

import (
	"fmt"
	"net"
	"os"
	"slices"
	"strings"

	"github.com/goccy/go-yaml"
	"github.com/goccy/go-yaml/ast"
	"github.com/netapp/eseries-mcp/third_party/mergo"
)

const (
	AppName = "eseries-mcp"
)

func ReadConfig(path string) (*ESeries, error) {
	contents, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}

	var cfg ESeries
	err = yaml.Unmarshal(contents, &cfg)
	if err != nil {
		return nil, fmt.Errorf("error unmarshalling config: %w", err)
	}

	// Read the config again to determine poller order
	var orderedConfig OrderedConfig
	err = yaml.Unmarshal(contents, &orderedConfig)
	if err != nil {
		return nil, fmt.Errorf("error unmarshalling ordered config: %w", err)
	}
	cfg.PollersOrdered = orderedConfig.Pollers.namesInOrder

	// Set the Name field for each poller and apply Defaults for any
	// key that is missing from the poller's own configuration.
	for name, poller := range cfg.Pollers {
		// A poller listed with no settings decodes to nil; Harvest treats it
		// as an empty poller that inherits Defaults.
		if poller == nil {
			poller = &Poller{}
			cfg.Pollers[name] = poller
		}
		poller.Name = name
		if err := poller.applyDefaults(cfg.Defaults); err != nil {
			return nil, fmt.Errorf("error applying defaults to poller %q: %w", name, err)
		}
	}

	// Drop non-E-Series pollers (ONTAP, Unix, StorageGRID, ...) and pollers
	// with no addr. Runs after applyDefaults so values inherited from Defaults
	// count.
	cfg.Skipped = make(map[string]string)
	for name, poller := range cfg.Pollers {
		switch {
		case !poller.IsESeries():
			cfg.Skipped[name] = SkipReasonNotESeries
		case poller.Addr == "":
			cfg.Skipped[name] = SkipReasonNoAddr
		default:
			continue
		}
		delete(cfg.Pollers, name)
	}
	cfg.PollersOrdered = slices.DeleteFunc(cfg.PollersOrdered, func(name string) bool {
		_, skipped := cfg.Skipped[name]
		return skipped
	})

	return &cfg, nil
}

// SkipReasonNotESeries is the ESeries.Skipped reason for a poller without E-Series collectors.
const SkipReasonNotESeries = "no E-Series collectors"

// SkipReasonNoAddr is the ESeries.Skipped reason for a poller with no addr, which
// eseries-mcp cannot connect to.
const SkipReasonNoAddr = "no addr"

// eseriesCollectors are Harvest's E-Series collector names; keep them in sync with
// Harvest. Names match exactly, as in Harvest.
var eseriesCollectors = map[string]struct{}{
	"Eseries":     {},
	"EseriesPerf": {},
	"EseriesMel":  {},
}

// IsESeries reports whether the poller targets E-Series: at least one of its
// collectors is an E-Series collector. Harvest treats a poller without
// collectors as ONTAP, so such a poller is not E-Series.
func (p *Poller) IsESeries() bool {
	for _, c := range p.Collectors {
		if _, ok := eseriesCollectors[c]; ok {
			return true
		}
	}
	return false
}

// DefaultPort is the HTTPS port of the embedded SANtricity Web Services API.
// Harvest also connects to it when addr has no port.
const DefaultPort = "8443"

// HostPort returns addr with DefaultPort appended when addr has no port.
func (p *Poller) HostPort() string {
	if _, _, err := net.SplitHostPort(p.Addr); err == nil {
		return p.Addr
	}
	host := strings.TrimSuffix(strings.TrimPrefix(p.Addr, "["), "]")
	return net.JoinHostPort(host, DefaultPort)
}

// applyDefaults fills any unset (zero-valued) field on the poller with the
// corresponding value from defaults. A value explicitly set on the poller
// always takes precedence over the default. Nested structs are merged
// field-by-field, so a poller can override one sub-field while inheriting
// the rest.
//
// Pointer fields such as UseInsecureTLS distinguish "unset" (nil) from an
// explicit value. mergo.WithoutDereference keeps a non-nil pointer on the
// poller intact, so a poller can override a true default back to false.
func (p *Poller) applyDefaults(defaults *Poller) error {
	if defaults == nil {
		return nil
	}

	return mergo.Merge(p, *defaults, mergo.WithoutDereference)
}

// InsecureTLS reports the effective use_insecure_tls value, treating an unset
// (nil) field as false.
func (p *Poller) InsecureTLS() bool {
	return p.UseInsecureTLS != nil && *p.UseInsecureTLS
}

type ESeries struct {
	Pollers        map[string]*Poller `yaml:"Pollers,omitempty"`
	Defaults       *Poller            `yaml:"Defaults,omitempty"`
	McpAuth        *OAuth             `yaml:"McpAuth,omitempty"`
	TLS            *TLS               `yaml:"Tls,omitempty"`
	PollersOrdered []string           `yaml:"-"` // poller names in same order as yaml config
	Skipped        map[string]string  `yaml:"-"` // dropped poller -> reason
}

type OAuth struct {
	Issuer   string      `yaml:"issuer"`
	Audience string      `yaml:"audience"`
	Alg      StringSlice `yaml:"alg,omitempty"`
	Scope    string      `yaml:"scope,omitempty"`
}

// StringSlice accepts either a single YAML scalar (alg: RS256) or a YAML
// sequence (alg: [RS256, ES256]) and always decodes into a slice of strings.
type StringSlice []string

// UnmarshalYAML implements the goccy/go-yaml BytesUnmarshaler interface so the
// field can be configured as a scalar or a list.
func (s *StringSlice) UnmarshalYAML(b []byte) error {
	var list []string
	if err := yaml.Unmarshal(b, &list); err == nil {
		*s = list
		return nil
	}
	var single string
	if err := yaml.Unmarshal(b, &single); err != nil {
		return fmt.Errorf("alg must be a string or a list of strings: %w", err)
	}
	*s = StringSlice{single}
	return nil
}

// Collectors holds collector names. Each entry may be a name (- Rest) or a
// name mapped to templates (- Rest: [x.yaml]); only the names are kept.
type Collectors []string

// UnmarshalYAML decodes the collectors list. It errors only when the value is
// not a list.
func (c *Collectors) UnmarshalYAML(n ast.Node) error {
	if n.Type() == ast.NullType {
		*c = nil
		return nil
	}
	seq, ok := n.(*ast.SequenceNode)
	if !ok {
		return fmt.Errorf("collectors must be a list, got %s", n.Type())
	}
	names := make(Collectors, 0, len(seq.Values))
	for _, entry := range seq.Values {
		switch v := entry.(type) {
		case *ast.StringNode:
			names = append(names, v.Value)
		case *ast.MappingNode:
			if len(v.Values) > 0 {
				names = append(names, toString(v.Values[0].Key))
			}
		case *ast.MappingValueNode:
			names = append(names, toString(v.Key))
		}
	}
	*c = names
	return nil
}

// TLS configures the certificate and private key the MCP server presents to
// its own clients, enabling HTTPS for the streamable-HTTP transport. When the
// top-level Tls block is present, the server starts with ListenAndServeTLS and
// serves over https://; when it is omitted, the server serves plain http://.
//
// This is independent of the per-poller use_insecure_tls option, which only
// controls how E-Series-MCP connects outbound to E-Series storage systems.
//
// Both CertFile and KeyFile are required when the Tls block is set; supplying
// only one is a configuration error (see server.NewApp).
type TLS struct {
	// CertFile is the path to the PEM-encoded server certificate (or
	// certificate chain) the MCP server presents to clients. Required when
	// the tls block is set. Path may be absolute or relative to the working
	// directory.
	CertFile string `yaml:"cert_file,omitempty"`
	// KeyFile is the path to the PEM-encoded private key matching CertFile.
	// Required when the tls block is set. Path may be absolute or relative to
	// the working directory.
	KeyFile string `yaml:"key_file,omitempty"`
}

type Poller struct {
	Addr string `yaml:"addr,omitempty"`

	AuthStyle         string            `yaml:"auth_style,omitempty"`
	CaCertPath        string            `yaml:"ca_cert,omitempty"`
	CertificateScript CertificateScript `yaml:"certificate_script,omitempty"`
	ClientTimeout     string            `yaml:"client_timeout,omitempty"`
	Collectors        Collectors        `yaml:"collectors,omitempty"`
	CredentialsFile   string            `yaml:"credentials_file,omitempty"`
	CredentialsScript CredentialsScript `yaml:"credentials_script,omitempty"`
	Datacenter        string            `yaml:"datacenter,omitempty"`
	IsDisabled        bool              `yaml:"disabled,omitempty"`
	Password          string            `yaml:"password,omitempty"`
	Recorder          Recorder          `yaml:"recorder,omitempty"`
	SslCert           string            `yaml:"ssl_cert,omitempty"`
	SslKey            string            `yaml:"ssl_key,omitempty"`
	UseInsecureTLS    *bool             `yaml:"use_insecure_tls,omitempty"`
	Username          string            `yaml:"username,omitempty"`
	Name              string
}

type CredentialsScript struct {
	Path     string `yaml:"path,omitempty"`
	Schedule string `yaml:"schedule,omitempty"`
	Timeout  string `yaml:"timeout,omitempty"`
}

type CertificateScript struct {
	Path    string `yaml:"path,omitempty"`
	Timeout string `yaml:"timeout,omitempty"`
}

type Recorder struct {
	Path     string `yaml:"path,omitempty"`
	Mode     string `yaml:"mode,omitempty"`      // record or replay
	KeepLast string `yaml:"keep_last,omitempty"` // number of records to keep before overwriting
}

type OrderedConfig struct {
	Pollers Pollers `yaml:"Pollers,omitempty"`
}

type Pollers struct {
	namesInOrder []string
}

func (i *Pollers) UnmarshalYAML(n ast.Node) error {
	if n.Type() == ast.MappingType {
		for _, mn := range n.(*ast.MappingNode).Values {
			i.namesInOrder = append(i.namesInOrder, toString(mn.Key))
		}
	}

	return nil
}

func toString(n ast.Node) string {
	switch v := n.(type) {
	case *ast.StringNode:
		return v.Value
	case *ast.NullNode:
		return ""
	default:
		return n.String()
	}
}
