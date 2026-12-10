// © 2026 NetApp Inc., and its contributors

package cmd

import (
	"context"
	"fmt"
	"slices"
	"sort"
	"strings"

	"github.com/goccy/go-yaml"
	"github.com/netapp/eseries-mcp/catalog"
	"github.com/netapp/eseries-mcp/config"
	"github.com/netapp/eseries-mcp/rest"
)

type GenerateCmd struct {
	APICatalog APICatalogCmd `cmd:"api-catalog" help:"Generate API catalog JSON by downloading swagger from an E-Series storage system"`
}

type APICatalogCmd struct {
	Poller string `required:"" name:"poller" help:"Poller name from config to download swagger from (e.g. dc1)"`
	Output string `name:"output" default:"conf/eseries_api_catalog.json" help:"Destination path for the generated catalog JSON"`
}

func (c *APICatalogCmd) Run(cli *CLI) error {
	cfg, err := config.ReadConfig(cli.ConfigPath)
	if err != nil {
		return fmt.Errorf("read config %s: %w", cli.ConfigPath, err)
	}
	poller, ok := cfg.Pollers[c.Poller]
	if reason, skipped := cfg.Skipped[c.Poller]; skipped {
		return fmt.Errorf("poller %q skipped: %s", c.Poller, reason)
	}
	if !ok {
		return fmt.Errorf("poller %q not found in %s", c.Poller, cli.ConfigPath)
	}
	client := rest.New(poller)

	remote, err := client.GetSystemInfo(context.Background())
	if err != nil {
		return fmt.Errorf("get storage system info from %s: %w", poller.Addr, err)
	}

	data, err := client.FetchSwagger()
	if err != nil {
		return fmt.Errorf("download swagger from %s: %w", poller.Addr, err)
	}
	fmt.Printf("Downloaded swagger from %s (%s, firmware %s, %d bytes)\n", poller.Addr, remote.Name, remote.FirmwareVersion, len(data))
	return generateAPICatalog(data, c.Output)
}

type swaggerDoc struct {
	Info        swaggerInfo              `yaml:"info"`
	Paths       map[string]swaggerPath   `yaml:"paths"`
	Definitions map[string]swaggerSchema `yaml:"definitions"`
}

type swaggerInfo struct {
	Version string `yaml:"version"`
}

type swaggerPath struct {
	Get *swaggerOperation `yaml:"get"`
}

type swaggerParameter struct {
	Name        string `yaml:"name"`
	In          string `yaml:"in"`
	Description string `yaml:"description"`
	Type        string `yaml:"type"`
}

type swaggerOperation struct {
	Summary     string                     `yaml:"summary"`
	Description string                     `yaml:"description"`
	Tags        []string                   `yaml:"tags"`
	Produces    []string                   `yaml:"produces"`
	Deprecated  bool                       `yaml:"deprecated"`
	Parameters  []swaggerParameter         `yaml:"parameters"`
	Responses   map[string]swaggerResponse `yaml:"responses"`
}

type swaggerResponse struct {
	Schema swaggerSchema `yaml:"schema"`
}

type swaggerSchema struct {
	Ref         string                   `yaml:"$ref"`
	Type        string                   `yaml:"type"`
	Description string                   `yaml:"description"`
	Items       *swaggerSchema           `yaml:"items"`
	Properties  map[string]swaggerSchema `yaml:"properties"`
}

// systemScope is the path prefix of every endpoint that operates on one storage system.
// Catalog paths are relative to it, matching the eseries_get path argument.
const systemScope = "/storage-systems/{system-id}"

func isExcludedPath(path string) bool {
	for _, prefix := range catalog.ExcludedPathPrefixes {
		if strings.HasPrefix(path, prefix) {
			return true
		}
	}
	return false
}

// returnsJSON reports whether the operation can return JSON. Endpoints that only return files are
// not useful to eseries_get.
func returnsJSON(op *swaggerOperation) bool {
	if len(op.Produces) == 0 {
		return true
	}
	return slices.Contains(op.Produces, "application/json")
}

// stripHTML removes HTML tags and normalises whitespace from swagger descriptions.
func stripHTML(s string) string {
	var b strings.Builder
	inTag := false
	for _, r := range s {
		switch {
		case r == '<':
			inTag = true
		case r == '>':
			inTag = false
			b.WriteByte(' ')
		case !inTag:
			b.WriteRune(r)
		}
	}
	result := strings.Join(strings.Fields(b.String()), " ")
	return strings.TrimSpace(result)
}

// extractFieldDescs returns the top-level properties of the object an endpoint returns, or of
// the items when it returns an array.
func extractFieldDescs(op *swaggerOperation, defs map[string]swaggerSchema) map[string]catalog.FieldInfo {
	resp, ok := op.Responses["200"]
	if !ok {
		return nil
	}
	schema := resp.Schema
	if schema.Type == "array" && schema.Items != nil {
		schema = *schema.Items
	}
	props := schema.Properties
	if schema.Ref != "" {
		def, ok := defs[strings.TrimPrefix(schema.Ref, "#/definitions/")]
		if !ok {
			return nil
		}
		props = def.Properties
	}
	result := make(map[string]catalog.FieldInfo, len(props))
	for name, prop := range props {
		result[name] = catalog.FieldInfo{Desc: stripHTML(strings.TrimSpace(prop.Description))}
	}
	if len(result) == 0 {
		return nil
	}
	return result
}

func extractSummary(op *swaggerOperation) string {
	s := strings.TrimSpace(op.Summary)
	if s == "" {
		s = strings.TrimSpace(op.Description)
	}
	lines := strings.SplitN(s, "\n", 2)
	s = stripHTML(lines[0])
	s = strings.TrimRight(s, "\r\n\t .:")
	if len(s) > 200 {
		s = s[:200]
	}
	return s
}

func generateAPICatalog(data []byte, outputPath string) error {
	var doc swaggerDoc
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return fmt.Errorf("parse swagger: %w", err)
	}

	cat := make(catalog.APICatalog, 256)
	skipped := 0

	paths := make([]string, 0, len(doc.Paths))
	for p := range doc.Paths {
		paths = append(paths, p)
	}
	sort.Strings(paths)

	for _, fullPath := range paths {
		sp := doc.Paths[fullPath]
		if sp.Get == nil {
			continue
		}

		// Only endpoints of a single storage system; the rest configure the Web Services itself.
		var path string
		switch {
		case fullPath == systemScope:
			path = "/"
		case strings.HasPrefix(fullPath, systemScope+"/"):
			path = strings.TrimPrefix(fullPath, systemScope)
		default:
			skipped++
			continue
		}

		op := sp.Get
		if op.Deprecated || !returnsJSON(op) || isExcludedPath(path) {
			skipped++
			continue
		}

		pathParams := make(map[string]catalog.PathParamInfo)
		filters := make(map[string]catalog.FilterInfo)
		for _, p := range op.Parameters {
			switch p.In {
			case "path":
				if p.Name == "system-id" {
					continue
				}
				ppi := catalog.PathParamInfo{}
				if d := strings.TrimSpace(p.Description); d != "" {
					ppi.Desc = stripHTML(d)
				}
				pathParams[p.Name] = ppi
			case "query":
				t := p.Type
				if t == "string" {
					t = ""
				}
				fi := catalog.FilterInfo{Type: t}
				if d := strings.TrimSpace(p.Description); d != "" {
					fi.Desc = stripHTML(d)
				}
				filters[p.Name] = fi
			}
		}

		ep := catalog.APIEndpoint{
			Summary: extractSummary(op),
			Tags:    op.Tags,
			Fields:  extractFieldDescs(op, doc.Definitions),
		}
		if len(pathParams) > 0 {
			ep.PathParams = pathParams
		}
		if len(filters) > 0 {
			ep.Filters = filters
		}

		cat[path] = ep
	}

	if err := catalog.Save(cat, doc.Info.Version, outputPath); err != nil {
		return fmt.Errorf("save catalog: %w", err)
	}

	fmt.Printf("Generated catalog: %d endpoints written to %s (%d paths skipped)\n",
		len(cat), outputPath, skipped)
	return nil
}
