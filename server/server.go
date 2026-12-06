package server

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"reflect"
	"runtime/debug"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/modelcontextprotocol/go-sdk/auth"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/modelcontextprotocol/go-sdk/oauthex"
	"github.com/netapp/eseries-mcp/catalog"
	"github.com/netapp/eseries-mcp/config"
	"github.com/netapp/eseries-mcp/descriptions"
	"github.com/netapp/eseries-mcp/eseries"
	"github.com/netapp/eseries-mcp/rest"
	"github.com/netapp/eseries-mcp/server/lock"
	"github.com/netapp/eseries-mcp/tool"
	"github.com/netapp/eseries-mcp/version"
	"golang.org/x/sync/singleflight"
)

type Options struct {
	Host           string
	InspectTraffic bool
	IsTest         bool
	Port           int
	ReadOnly       bool
	Stateless      bool
	JSONResponse   bool
	TestHTTPClient *http.Client // Optional HTTP client for testing
}

type App struct {
	logger         *slog.Logger
	cfg            *config.ESeries
	options        Options
	locks          *lock.Map
	catalog        catalog.APICatalog
	catalogVersion string
	jwksURI        string
	algOverride    []string
	scope          string
	oauthEnabled   bool
	audience       string
	issuer         string
	jwksMu         sync.RWMutex
	jwksKeys       map[string]any
	derivedAlgs    map[string]bool
	keyAlg         map[string]string
	jwksFetched    time.Time
	jwksRefresh    singleflight.Group
	httpClient     *http.Client
	versionCache   sync.Map
	systemIndex    map[string]string // lowercase name → canonical config name
	credCaches     map[string]*rest.CredentialsCache
	certFile       string
	keyFile        string
}

type cachedVersion struct {
	remote  eseries.Remote
	fetched time.Time
}

const versionCacheTTL = 24 * time.Hour
const jwksCacheTTL = 5 * time.Minute

type jwksResponse struct {
	Keys []jwkKey `json:"keys"`
}

type OIDCConfig struct {
	Issuer  string `json:"issuer"`
	JwksURI string `json:"jwks_uri"`
}

type jwkKey struct {
	Kty string `json:"kty"`
	Kid string `json:"kid"`
	Use string `json:"use"`
	Alg string `json:"alg"`
	Crv string `json:"crv"`
	N   string `json:"n"`
	E   string `json:"e"`
	X   string `json:"x"`
	Y   string `json:"y"`
}

func NewApp(cfg *config.ESeries, o Options, logger *slog.Logger) (*App, error) {
	var err error
	index := make(map[string]string, len(cfg.Pollers))
	credCaches := make(map[string]*rest.CredentialsCache, len(cfg.Pollers))
	for name := range cfg.Pollers {
		key := strings.ToLower(name)
		if existing, collision := index[key]; collision {
			return nil, fmt.Errorf("poller names %q and %q differ only by case; rename one to avoid ambiguity", existing, name)
		}
		index[key] = name
		credCaches[name] = &rest.CredentialsCache{}
	}

	var certFile, keyFile string
	if cfg.TLS != nil {
		certFile = strings.TrimSpace(cfg.TLS.CertFile)
		keyFile = strings.TrimSpace(cfg.TLS.KeyFile)
		if (certFile == "") || (keyFile == "") {
			return nil, fmt.Errorf("section `Tls` requires both cert_file and key_file to be set; got cert_file=%q key_file=%q", certFile, keyFile)
		}
	}

	httpClient := o.TestHTTPClient
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 10 * time.Second}
	}

	jwksURI := ""
	issuer := ""
	scope := ""
	audience := ""
	oauthEnabled := false
	var algOverride []string

	if cfg.McpAuth != nil {
		issuer = strings.TrimSpace(cfg.McpAuth.Issuer)
		audience = strings.TrimSpace(cfg.McpAuth.Audience)
		if issuer == "" || audience == "" {
			return nil, errors.New("McpAuth.issuer and McpAuth.audience both are required to enable OAuth")
		}
		jwksURI, err = getJwksURI(issuer, httpClient, logger)
		if err != nil {
			return nil, fmt.Errorf("failed to discover jwks_uri from issuer %s, Error: %w", issuer, err)
		}
		algOverride = normalizeAlgs(cfg.McpAuth.Alg)

		if cfg.McpAuth.Scope != "" {
			scope = strings.TrimSpace(cfg.McpAuth.Scope)
		}
		oauthEnabled = true
	} else {
		logger.Error("OAuth bearer auth disabled as McpAuth is not configured. Falling back to non-oauth workflow")
	}

	app := &App{
		cfg:          cfg,
		logger:       logger,
		options:      o,
		locks:        lock.New(),
		jwksURI:      jwksURI,
		algOverride:  algOverride,
		scope:        scope,
		oauthEnabled: oauthEnabled,
		audience:     audience,
		issuer:       issuer,
		jwksKeys:     make(map[string]any),
		derivedAlgs:  make(map[string]bool),
		keyAlg:       make(map[string]string),
		httpClient:   httpClient,
		systemIndex:  index,
		credCaches:   credCaches,
		certFile:     certFile,
		keyFile:      keyFile,
	}

	// When OAuth is enabled, pre-warm the JWKS so a misconfigured issuer fails
	// fast at startup. With no explicit algorithm override this also derives the
	// permitted signing algorithms from the issuer's published keys.
	if oauthEnabled {
		if err := app.refreshJWKS(); err != nil {
			return nil, fmt.Errorf("failed to fetch jwks from %s: %w", jwksURI, err)
		}
	}

	const catalogPath = "conf/eseries_api_catalog.json"
	if cat, ver, err := catalog.Load(catalogPath); err == nil {
		app.catalog = cat
		app.catalogVersion = ver
		logger.Info("loaded API catalog", slog.Int("endpoints", len(cat)), slog.String("api_version", ver), slog.String("path", catalogPath))
	} else {
		logger.Warn("API catalog not found — catalog tools disabled", slog.String("path", catalogPath))
	}

	return app, nil
}

func (a *App) StartServer() {
	a.logger.Info(version.String())
	if a.options.ReadOnly {
		a.logger.Info("MCP server is running in read-only mode; mutating operations are disabled")
	}
	if a.options.Stateless {
		a.logger.Info("MCP server is running in stateless mode; mcp-session-id header validation is disabled")
	}
	if a.options.JSONResponse {
		a.logger.Info("MCP server is responding with application/json instead of text/event-stream")
	}
	if a.oauthEnabled {
		a.logger.Info("OAuth bearer auth enabled using McpAuth")
	} else {
		a.logger.Error("OAuth bearer auth disabled. Falling back to non-oauth workflow")
	}

	server := a.createMCPServer()
	a.runHTTPServer(server)
}

func (a *App) createMCPServer() *mcp.Server {
	instructions := "IMPORTANT:" + descriptions.Instructions

	server := mcp.NewServer(&mcp.Implementation{Name: config.AppName, Version: version.Info()}, &mcp.ServerOptions{
		Instructions: instructions,
		Logger:       a.logger,
	})

	addTool(a, server, "list_registered_systems", descriptions.ListSystems, readOnlyAnnotation, a.ListSystems)

	addTool(a, server, "create_storage_pool", descriptions.CreateStoragePool, createAnnotation, a.CreateStoragePool)
	addTool(a, server, "create_volume", descriptions.CreateVolume, createAnnotation, a.CreateVolume)
	addTool(a, server, "create_host", descriptions.CreateHost, createAnnotation, a.CreateHost)
	addTool(a, server, "create_host_group", descriptions.CreateHostGroup, createAnnotation, a.CreateHostGroup)
	addTool(a, server, "create_snapshot_group", descriptions.CreateSnapshotGroup, createAnnotation, a.CreateSnapshotGroup)

	addTool(a, server, "add_host_port", descriptions.AddHostPort, createAnnotation, a.AddHostPort)
	addTool(a, server, "remove_host_port", descriptions.RemoveHostPort, deleteAnnotation, a.RemoveHostPort)

	addTool(a, server, "create_volume_mapping", descriptions.CreateVolumeMapping, createAnnotation, a.CreateVolumeMapping)
	addTool(a, server, "delete_volume_mapping", descriptions.DeleteVolumeMapping, deleteAnnotation, a.DeleteVolumeMapping)

	addTool(a, server, "create_snapshot", descriptions.CreateSnapshot, createAnnotation, a.CreateSnapshot)
	addTool(a, server, "delete_snapshot", descriptions.DeleteSnapshot, deleteAnnotation, a.DeleteSnapshot)

	addTool(a, server, "modify_storage_pool", descriptions.ModifyStoragePool, updateAnnotation, a.ModifyStoragePool)
	addTool(a, server, "modify_volume", descriptions.ModifyVolume, updateAnnotation, a.ModifyVolume)
	addTool(a, server, "modify_host", descriptions.ModifyHost, updateAnnotation, a.ModifyHost)
	addTool(a, server, "modify_host_group", descriptions.ModifyHostGroup, updateAnnotation, a.ModifyHostGroup)
	addTool(a, server, "modify_snapshot_group", descriptions.ModifySnapshotGroup, updateAnnotation, a.ModifySnapshotGroup)

	if a.catalog != nil {
		addTool(a, server, "list_eseries_endpoints", descriptions.ListESeriesEndpoints, readOnlyAnnotation, a.ListESeriesEndpoints)
		addTool(a, server, "search_eseries_endpoints", descriptions.SearchESeriesEndpoints, readOnlyAnnotation, a.SearchESeriesEndpoints)
		addTool(a, server, "describe_eseries_endpoint", descriptions.DescribeESeriesEndpoint, readOnlyAnnotation, a.DescribeESeriesEndpoint)
	}
	addTool(a, server, "eseries_get", descriptions.ESeriesGet, readOnlyAnnotation, a.ESeriesGet)

	return server
}

func (a *App) runHTTPServer(server *mcp.Server) {
	var handler http.Handler

	var urlPath, transportMethod string
	address := net.JoinHostPort(a.options.Host, strconv.Itoa(a.options.Port))
	tlsEnabled := a.certFile != "" && a.keyFile != ""
	if tlsEnabled {
		urlPath = "https://" + address
		transportMethod = "HTTPS"
	} else {
		urlPath = "http://" + address
		transportMethod = "HTTP"
	}

	a.logger.Info("starting MCP server over",
		slog.String("transport", transportMethod),
		slog.String("url", urlPath),
		slog.String("host", a.options.Host),
		slog.Int("port", a.options.Port))

	handler = mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server {
		return server
	}, &mcp.StreamableHTTPOptions{Stateless: a.options.Stateless, JSONResponse: a.options.JSONResponse})

	if a.options.InspectTraffic {
		prevHandler := handler
		loggingHandler := http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			body, err := io.ReadAll(req.Body)
			if err != nil {
				a.logger.Error("failed to read request body", slog.Any("error", err))
				http.Error(w, "failed to read request body", http.StatusBadRequest)
				return
			}
			//goland:noinspection GoUnhandledErrorResult
			req.Body.Close() //nolint:gosec
			req.Body = io.NopCloser(bytes.NewBuffer(body))
			fmt.Println(req.Method, string(body))

			lrw := &loggingResponseWriter{ResponseWriter: w, statusCode: http.StatusOK}
			prevHandler.ServeHTTP(lrw, req)
			fmt.Printf("Response: status=%d, body=\n%s\n", lrw.statusCode, lrw.body.String())
		})
		handler = loggingHandler
	}

	// Setup routing
	mux := http.NewServeMux()

	// Health check endpoint
	mux.HandleFunc("/health", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("OK"))
	})

	if a.oauthEnabled {
		var scopesSupported []string
		if a.scope != "" {
			scopesSupported = []string{a.scope}
		}
		metadata := &oauthex.ProtectedResourceMetadata{
			Resource:             a.audience,
			ScopesSupported:      scopesSupported,
			AuthorizationServers: []string{a.issuer},
		}
		mux.Handle("/.well-known/oauth-protected-resource", auth.ProtectedResourceMetadataHandler(metadata))

		// MCP endpoint (OAuth authorization required, with logging)
		mux.Handle("/", LoggingMiddleware(a.OAuthMiddleware(handler)))
	} else {
		mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {

			w.Header().Set("Access-Control-Allow-Origin", "*")
			w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
			w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Mcp-Protocol-Version, Mcp-Session-Id")

			if r.Method == http.MethodOptions {
				w.WriteHeader(http.StatusOK)
				return
			}

			handler.ServeHTTP(w, r)
		})
	}

	//goland:noinspection HttpUrlsUsage
	a.logger.Info("MCP server endpoint available", slog.String("url", urlPath))
	a.logger.Info("Server ready to accept connections")

	httpServer := &http.Server{
		Addr:              address,
		Handler:           mux,
		ReadHeaderTimeout: 60 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	if tlsEnabled {
		httpServer.TLSConfig = &tls.Config{
			MinVersion: tls.VersionTLS13,
		}
		if err := httpServer.ListenAndServeTLS(a.certFile, a.keyFile); err != nil && !errors.Is(err, http.ErrServerClosed) {
			a.logger.Error("http server failed to start",
				slog.Any("error", err),
				slog.String("url", urlPath),
				slog.String("cert_file", a.certFile),
				slog.String("key_file", a.keyFile))
			os.Exit(1)
		}
	} else {
		if err := httpServer.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			a.logger.Error("http server failed to start",
				slog.Any("error", err))
			os.Exit(1)
		}
	}

	a.logger.Info("mcp server shutdown gracefully")
}

type systemInfo struct {
	Name            string `json:"name"`
	ArrayName       string `json:"array_name"`
	FirmwareVersion string `json:"firmware_version"`
	Model           string `json:"model"`
	Status          string `json:"status"`
}

func (a *App) resolveSystem(input string) (string, bool) {
	canonical, ok := a.systemIndex[strings.ToLower(input)]
	return canonical, ok
}

func (a *App) getSystemRemote(ctx context.Context, system string) (eseries.Remote, error) {
	canonical, ok := a.resolveSystem(system)
	if !ok {
		return eseries.Remote{}, fmt.Errorf("storage system %s not found", system)
	}

	if cached, ok := a.versionCache.Load(canonical); ok {
		cv := cached.(cachedVersion)
		if time.Since(cv.fetched) < versionCacheTTL {
			return cv.remote, nil
		}
	}

	remote, err := a.newClient(canonical).GetSystemInfo(ctx)
	if err != nil {
		return eseries.Remote{}, err
	}
	a.versionCache.Store(canonical, cachedVersion{remote: remote, fetched: time.Now()})
	return remote, nil
}

func (a *App) ListSystems(ctx context.Context, _ *mcp.CallToolRequest, _ tool.ListSystemParams) (*mcp.CallToolResult, any, error) {
	systems := slices.Clone(a.cfg.PollersOrdered)
	slices.Sort(systems)

	infos := make([]systemInfo, 0, len(systems))
	for _, name := range systems {
		remote, err := a.getSystemRemote(ctx, name)
		if err != nil {
			a.logger.Warn("failed to fetch storage system info", slog.String("system", name), slog.String("error", err.Error()))
			infos = append(infos, systemInfo{Name: name})
			continue
		}
		infos = append(infos, systemInfo{
			Name:            name,
			ArrayName:       remote.Name,
			FirmwareVersion: remote.FirmwareVersion,
			Model:           remote.Model,
			Status:          remote.Status,
		})
	}

	data, err := json.Marshal(infos)
	if err != nil {
		return errorResult(err), nil, err
	}
	return &mcp.CallToolResult{
		Content: []mcp.Content{
			&mcp.TextContent{Text: string(data)},
		},
	}, nil, nil
}

func (a *App) ListESeriesEndpoints(_ context.Context, _ *mcp.CallToolRequest, p tool.ListEndpointsParams) (*mcp.CallToolResult, any, error) {
	var results []catalog.SearchResult
	exact := true
	if p.Match != "" {
		results, exact = a.catalog.Search(p.Match)
	} else {
		results = a.catalog.ListAll()
	}
	if len(results) == 0 {
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: "No endpoints found"}}}, nil, nil
	}

	var sb strings.Builder
	if exact {
		fmt.Fprintf(&sb, "Found %d endpoints:\n", len(results))
	} else {
		fmt.Fprintf(&sb, "No exact match for %q. Closest endpoints:\n", p.Match)
	}
	for _, r := range results {
		fmt.Fprintf(&sb, "%s — %s\n", r.Path, r.Endpoint.Summary)
	}
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: sb.String()}}}, nil, nil
}

func (a *App) SearchESeriesEndpoints(_ context.Context, _ *mcp.CallToolRequest, p tool.SearchEndpointsParams) (*mcp.CallToolResult, any, error) {
	if p.Query == "" {
		return errorResult(errors.New("query parameter is required")), nil, nil
	}
	results, exact := a.catalog.Search(p.Query)
	if len(results) == 0 {
		return &mcp.CallToolResult{
			Content: []mcp.Content{&mcp.TextContent{Text: "No endpoints found matching: " + p.Query}},
		}, nil, nil
	}

	var sb strings.Builder
	if exact {
		fmt.Fprintf(&sb, "Found %d endpoints matching %q:\n", len(results), p.Query)
	} else {
		fmt.Fprintf(&sb, "No exact match for %q. Closest endpoints:\n", p.Query)
	}
	for _, r := range results {
		fmt.Fprintf(&sb, "%s — %s\n", r.Path, r.Endpoint.Summary)
	}
	sb.WriteString("\nCall describe_eseries_endpoint for fields and path parameters before calling eseries_get.")
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: sb.String()}}}, nil, nil
}

func (a *App) DescribeESeriesEndpoint(_ context.Context, _ *mcp.CallToolRequest, p tool.DescribeEndpointParams) (*mcp.CallToolResult, any, error) {
	if p.Path == "" {
		return errorResult(errors.New("path parameter is required")), nil, nil
	}
	path, _ := normalizePath(p.Path)
	ep, ok := a.catalog[path]
	if !ok {
		return &mcp.CallToolResult{
			Content: []mcp.Content{&mcp.TextContent{Text: "Endpoint not found: " + p.Path + ". Use list_eseries_endpoints or search_eseries_endpoints to discover valid paths."}},
		}, nil, nil
	}

	var sb strings.Builder
	fmt.Fprintf(&sb, "%s — %s\n", path, ep.Summary)

	if len(ep.PathParams) > 0 {
		names := make([]string, 0, len(ep.PathParams))
		for k := range ep.PathParams {
			names = append(names, k)
		}
		sort.Strings(names)
		sb.WriteString("Path parameters required, supply via path_params in eseries_get:\n")
		for _, name := range names {
			pp := ep.PathParams[name]
			if pp.Desc != "" {
				fmt.Fprintf(&sb, "  %s — %s\n", name, pp.Desc)
			} else {
				fmt.Fprintf(&sb, "  %s\n", name)
			}
		}
	}

	if len(ep.Filters) > 0 {
		names := make([]string, 0, len(ep.Filters))
		for k := range ep.Filters {
			names = append(names, k)
		}
		sort.Strings(names)
		sb.WriteString("Query parameters, supply via filters in eseries_get:\n")
		for _, name := range names {
			f := ep.Filters[name]
			var ann string
			if f.Type != "" && f.Type != "string" {
				ann = "(" + f.Type + ")"
			}
			if f.Desc != "" {
				fmt.Fprintf(&sb, "  %s%s — %s\n", name, ann, f.Desc)
			} else {
				fmt.Fprintf(&sb, "  %s%s\n", name, ann)
			}
		}
	}

	if len(ep.Fields) > 0 {
		names := make([]string, 0, len(ep.Fields))
		for k := range ep.Fields {
			names = append(names, k)
		}
		sort.Strings(names)
		sb.WriteString("Fields (top-level fields of each returned object, usable in fields and match):\n")
		for _, name := range names {
			f := ep.Fields[name]
			if f.Desc != "" {
				fmt.Fprintf(&sb, "  %s — %s\n", name, f.Desc)
			} else {
				fmt.Fprintf(&sb, "  %s\n", name)
			}
		}
	}

	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: sb.String()}}}, nil, nil
}

func (a *App) ESeriesGet(ctx context.Context, _ *mcp.CallToolRequest, p tool.ESeriesGetParams) (*mcp.CallToolResult, any, error) {
	if p.System == "" {
		return errorResult(errors.New("system_name is required")), nil, nil
	}
	if p.Path == "" {
		return errorResult(errors.New("path is required")), nil, nil
	}
	if !strings.HasPrefix(p.Path, "/") {
		return errorResult(fmt.Errorf("path must start with /, got %q", p.Path)), nil, nil
	}
	var query string
	p.Path, query = normalizePath(p.Path)

	if p.PathParams == nil {
		p.PathParams = make(map[string]string)
	}
	if p.Filters == nil {
		p.Filters = make(map[string]string)
	}
	if query != "" {
		if err := applyPathQuery(&p, query); err != nil {
			return errorResult(err), nil, nil
		}
	}

	// The catalog is keyed by the template path, not the resolved one.
	templatePath := p.Path

	// Resolve any path-parameter placeholders (e.g. {volume-id}) before making the request.
	resolvedPath := p.Path
	for k, v := range p.PathParams {
		escaped := url.PathEscape(v)
		resolvedPath = strings.ReplaceAll(resolvedPath, "{"+k+"}", escaped)
	}
	if strings.Contains(resolvedPath, "{") {
		return errorResult(fmt.Errorf("path %q has unresolved placeholders. Provide their values via path_params (e.g. {\"volume-id\": \"<value>\"})", resolvedPath)), nil, nil
	}
	p.Path = resolvedPath

	a.locks.RLock(p.System)
	defer a.locks.RUnlock(p.System)

	client, err := a.getClient(ctx, p.System)
	if err != nil {
		return errorResult(err), nil, err
	}

	params := url.Values{}
	for k, v := range p.Filters {
		params.Set(k, v)
	}
	unknown := a.unknownFields(templatePath, p.Fields)

	raw, err := client.GenericGet(ctx, p.Path, params)
	if err != nil {
		err = a.withPathSuggestions(err, templatePath)
		return errorResult(err), nil, err
	}

	shaped, err := shapeResponse(raw, p.Fields, p.Match, p.MaxRecords)
	if err != nil {
		return errorResult(err), nil, err
	}

	// Hints go in separate content items so the JSON in the first one stays parseable.
	content := []mcp.Content{&mcp.TextContent{Text: string(shaped)}}
	if len(unknown) > 0 {
		content = append(content, &mcp.TextContent{
			Text: "Not in the E-Series API schema for this endpoint, so likely missing: " + strings.Join(unknown, ", ") + ". Call describe_eseries_endpoint for valid fields.",
		})
	}
	return &mcp.CallToolResult{Content: content}, nil, nil
}

const systemPrefix = "/storage-systems/"

// normalizePath reduces a path to the form used by the catalog, relative to the storage system:
// it removes a leading /devmgr/v2 and /storage-systems/{system-id} (or a literal system id),
// drops a trailing slash, and splits off any query string.
func normalizePath(path string) (string, string) {
	path, query, _ := strings.Cut(path, "?")
	path = strings.TrimPrefix(path, "/devmgr/v2")
	if tail, ok := strings.CutPrefix(path, systemPrefix); ok {
		_, after, found := strings.Cut(tail, "/")
		if found {
			path = "/" + after
		} else {
			path = "/"
		}
	}
	if path == "" {
		path = "/"
	}
	if len(path) > 1 {
		path = strings.TrimSuffix(path, "/")
	}
	return path, query
}

// applyPathQuery moves query parameters written in the path into fields, max_records and filters,
// without overriding values set explicitly.
func applyPathQuery(p *tool.ESeriesGetParams, query string) error {
	values, err := url.ParseQuery(query)
	if err != nil {
		return fmt.Errorf("invalid query string in path %q: put query parameters in filters instead", query)
	}
	for k, v := range values {
		switch k {
		case "fields":
			if p.Fields == "" {
				p.Fields = v[0]
			}
		case "max_records":
			if n, err := strconv.Atoi(v[0]); err == nil && p.MaxRecords == 0 {
				p.MaxRecords = n
			}
		default:
			if _, ok := p.Filters[k]; !ok {
				p.Filters[k] = v[0]
			}
		}
	}
	return nil
}

// shapeResponse applies the client-side match, max_records and fields options, which the
// embedded Web Services API does not support itself.
func shapeResponse(raw json.RawMessage, fields string, match map[string]string, maxRecords int) (json.RawMessage, error) {
	keep := splitFields(fields)
	if len(keep) == 0 && len(match) == 0 && maxRecords <= 0 {
		return raw, nil
	}
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		return raw, nil //nolint:nilerr // not JSON, return as-is
	}

	switch val := v.(type) {
	case []any:
		out := make([]any, 0, len(val))
		for _, item := range val {
			if !matches(item, match) {
				continue
			}
			out = append(out, project(item, keep))
			if maxRecords > 0 && len(out) >= maxRecords {
				break
			}
		}
		v = out
	case map[string]any:
		v = project(val, keep)
	}
	data, err := json.Marshal(v)
	if err != nil {
		return nil, fmt.Errorf("failed to encode E-Series response: %w", err)
	}
	return data, nil
}

func splitFields(fields string) []string {
	var keep []string
	for f := range strings.SplitSeq(fields, ",") {
		f = strings.TrimSpace(f)
		if f == "*" || f == "**" {
			return nil
		}
		if f != "" {
			keep = append(keep, f)
		}
	}
	return keep
}

func matches(item any, match map[string]string) bool {
	if len(match) == 0 {
		return true
	}
	obj, ok := item.(map[string]any)
	if !ok {
		return false
	}
	for k, want := range match {
		got, ok := obj[k]
		if !ok {
			return false
		}
		if s, isString := got.(string); isString {
			if s != want {
				return false
			}
			continue
		}
		enc, err := json.Marshal(got)
		if err != nil || string(enc) != want {
			return false
		}
	}
	return true
}

func project(item any, keep []string) any {
	obj, ok := item.(map[string]any)
	if !ok || len(keep) == 0 {
		return item
	}
	out := make(map[string]any, len(keep))
	for _, k := range keep {
		if v, ok := obj[k]; ok {
			out[k] = v
		}
	}
	return out
}

// withPathSuggestions adds catalog paths similar to path when E-Series reports that the API path does not exist.
func (a *App) withPathSuggestions(err error, path string) error {
	var se eseries.SystemError
	if a.catalog == nil || !errors.As(err, &se) || !se.IsUnknownPath() {
		return err
	}
	suggestions := a.catalog.SuggestPaths(path, 5)
	if len(suggestions) == 0 {
		return err
	}
	return fmt.Errorf("%w. Did you mean: %s? Call search_eseries_endpoints to find valid paths",
		err, strings.Join(suggestions, ", "))
}

// unknownFields returns requested fields that are not top-level fields of the response schema
// in the catalog for path. It returns nil when the catalog has no schema for path.
func (a *App) unknownFields(path, fields string) []string {
	ep, ok := a.catalog[path]
	if !ok || len(ep.Fields) == 0 {
		return nil
	}
	var unknown []string
	for _, f := range splitFields(fields) {
		if _, ok := ep.Fields[f]; !ok {
			unknown = append(unknown, f)
		}
	}
	return unknown
}

func errorResult(err error) *mcp.CallToolResult {
	return &mcp.CallToolResult{
		Content: []mcp.Content{
			&mcp.TextContent{Text: err.Error()},
		},
		IsError: true,
	}
}

func (a *App) newClient(canonical string) *rest.Client {
	poller := a.cfg.Pollers[canonical]
	var client *rest.Client
	if a.options.TestHTTPClient != nil {
		client = rest.NewWithClient(poller, a.options.TestHTTPClient)
	} else {
		client = rest.New(poller)
	}
	client.UseCredentialsCache(a.credCaches[canonical])
	return client
}

// getClient returns a client for the named storage system with its system identifier resolved.
func (a *App) getClient(ctx context.Context, system string) (*rest.Client, error) {
	canonical, ok := a.resolveSystem(system)
	if !ok {
		return nil, fmt.Errorf("storage system %s not found", system)
	}
	remote, err := a.getSystemRemote(ctx, canonical)
	if err != nil {
		return nil, err
	}
	client := a.newClient(canonical)
	client.SetSystemID(remote.ID)
	return client, nil
}

var (
	readOnlyAnnotation = mcp.ToolAnnotations{
		ReadOnlyHint: true,
	}
	createAnnotation = mcp.ToolAnnotations{
		DestructiveHint: new(false),
	}
	updateAnnotation = mcp.ToolAnnotations{
		DestructiveHint: new(true),
		IdempotentHint:  true,
	}
	deleteAnnotation = mcp.ToolAnnotations{
		DestructiveHint: new(true),
		IdempotentHint:  true,
	}
)

func addTool[In, Out any](a *App, server *mcp.Server, name string, description string, annotations mcp.ToolAnnotations, handler mcp.ToolHandlerFor[In, Out]) {
	if a.options.ReadOnly && !annotations.ReadOnlyHint {
		a.logger.Warn("skipping registration of destructive tool in read-only mode", slog.String("tool", name))
		return
	}
	tt := &mcp.Tool{
		Name:        name,
		Description: description,
		Annotations: &annotations,
	}

	// Check if the tool handlers in param has any fields. If it doesn't, create a schema with an empty properties
	// Workaround for https://github.com/modelcontextprotocol/go-sdk/issues/693
	typeFor := reflect.TypeFor[In]()

	if typeFor.Kind() == reflect.Pointer {
		typeFor = typeFor.Elem()
	}

	if typeFor.Kind() == reflect.Struct && typeFor.NumField() == 0 {
		tt.InputSchema = json.RawMessage(`{"type":"object","properties":{}}`)
	}

	safeHandler := func(ctx context.Context, req *mcp.CallToolRequest, params In) (*mcp.CallToolResult, Out, error) {
		var (
			res *mcp.CallToolResult
			out Out
			err error
		)
		func() {
			defer func() {
				if rec := recover(); rec != nil {
					a.logger.Error("panic in tool handler",
						slog.String("tool", name),
						slog.Any("panic", rec),
						slog.String("stack", string(debug.Stack())))
					res = errorResult(fmt.Errorf("internal error in tool %s", name))
				}
			}()
			res, out, err = handler(ctx, req, params)
		}()
		return res, out, err
	}

	mcp.AddTool(server, tt, safeHandler)
}

type loggingResponseWriter struct {
	http.ResponseWriter
	statusCode int
	body       bytes.Buffer
}

func (lrw *loggingResponseWriter) WriteHeader(code int) {
	lrw.statusCode = code
	lrw.ResponseWriter.WriteHeader(code)
}

func (lrw *loggingResponseWriter) Write(b []byte) (int, error) {
	lrw.body.Write(b)
	return lrw.ResponseWriter.Write(b)
}

func (lrw *loggingResponseWriter) Flush() {
	if f, ok := lrw.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

// parseSize parses size strings in multiple formats
// - Raw bytes: "104857600" → 104857600
// - With units: "100MB", "2GB", "1TB"
// - Short units: "100M", "2G", "1T"
// - Case insensitive: "100mb", "2gb", etc.
// Returns size in bytes, or error if format is invalid.
func parseSize(size string) (int64, error) {
	if size == "" {
		return 0, errors.New("size is empty")
	}

	size = strings.TrimSpace(size)

	// Parse with unit suffix first (e.g., "100MB", "2GB", "100M", "2G")
	var num float64
	var unit string

	// Try parsing "100MB", "100GB", "100TB" format
	if n, err := fmt.Sscanf(size, "%f%s", &num, &unit); err == nil && n == 2 {
		// Successfully parsed number with unit
		unit = strings.ToUpper(unit)

		switch unit {
		case "KB", "K":
			return int64(num * 1024), nil
		case "MB", "M":
			return int64(num * 1024 * 1024), nil
		case "GB", "G":
			return int64(num * 1024 * 1024 * 1024), nil
		case "TB", "T":
			return int64(num * 1024 * 1024 * 1024 * 1024), nil
		default:
			return 0, fmt.Errorf("invalid size unit '%s'. Supported: KB, MB, GB, TB (or K, M, G, T), or raw bytes", unit)
		}
	}

	// Try parsing as raw number (bytes) - only if no unit was found
	if sizeBytes, err := strconv.ParseInt(size, 10, 64); err == nil {
		return sizeBytes, nil
	}

	return 0, fmt.Errorf("invalid size format '%s'. Use '100MB', '2GB', '1TB', or raw bytes", size)
}
