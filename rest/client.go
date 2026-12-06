package rest

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/carlmjohnson/requests"
	"github.com/netapp/eseries-mcp/config"
	"github.com/netapp/eseries-mcp/eseries"
	"github.com/netapp/eseries-mcp/version"
)

// apiRoot is the base path of the embedded SANtricity Web Services REST API.
const apiRoot = "/devmgr/v2"

type Client struct {
	poller     *config.Poller
	httpClient *http.Client
	credCache  *credentialsCache
	initOnce   sync.Once
	systemID   string
}

// credentials holds authentication information
type credentials struct {
	Username  string
	Password  string
	AuthToken string
}

func (c *Client) checkStatus(statusCode int) error {
	switch statusCode {
	case http.StatusOK, http.StatusCreated, http.StatusAccepted, http.StatusNoContent:
		return nil
	}
	return fmt.Errorf("failed to finish the request, unexpected status code: %d", statusCode)
}

func eseriesValidator(response *http.Response) error {
	if response.StatusCode >= http.StatusBadRequest {
		var sysErr eseries.SystemError
		err := requests.ToJSON(&sysErr)(response)
		if err != nil {
			return fmt.Errorf("unexpected status code: %d", response.StatusCode)
		}
		sysErr.StatusCode = response.StatusCode
		return sysErr
	}
	return nil
}

func (c *Client) newClient() *http.Client {
	transport := &http.Transport{
		TLSClientConfig: &tls.Config{
			InsecureSkipVerify: c.poller.InsecureTLS(), //nolint:gosec
		},
	}
	aClient := &http.Client{
		Transport: transport,
		Timeout:   2 * time.Minute,
	}

	return aClient
}

func New(p *config.Poller) *Client {
	return &Client{
		poller:     p,
		httpClient: nil,
		credCache:  &credentialsCache{},
	}
}

// NewWithClient creates a new Client with a custom HTTP client for testing
func NewWithClient(p *config.Poller, aClient *http.Client) *Client {
	return &Client{
		poller:     p,
		httpClient: aClient,
		credCache:  &credentialsCache{},
	}
}

// UseCredentialsCache makes the client share cache with the other clients of the same poller, so
// the poller's credentials_script runs once per schedule instead of once per client.
func (c *Client) UseCredentialsCache(cache *CredentialsCache) {
	c.credCache = &cache.credentialsCache
}

// SetSystemID sets the storage system identifier used to build system-scoped paths.
// When it is not set, the client discovers it on first use.
func (c *Client) SetSystemID(id string) {
	c.systemID = id
}

// getHTTPClient returns the custom client if set, otherwise creates a new default client
func (c *Client) getHTTPClient() *http.Client {
	c.initOnce.Do(func() {
		if c.httpClient == nil {
			c.httpClient = c.newClient()
		}
	})
	return c.httpClient
}

// GetSystemInfo returns the storage system served by the embedded Web Services API.
// Like Harvest, it discovers the system identifier instead of requiring it in the config.
func (c *Client) GetSystemInfo(ctx context.Context) (eseries.Remote, error) {
	var systems []eseries.StorageSystem

	builder := c.baseRequestBuilder(apiRoot+"/storage-systems", nil, nil).
		ToJSON(&systems)

	if err := c.buildAndExecuteRequest(ctx, builder); err != nil {
		return eseries.Remote{}, err
	}

	if len(systems) == 0 {
		return eseries.Remote{}, errors.New("the Web Services API returned no storage systems")
	}
	if len(systems) > 1 {
		return eseries.Remote{}, fmt.Errorf("the Web Services API returned %d storage systems; point addr at a controller's embedded Web Services API, not a Web Services Proxy", len(systems))
	}

	s := systems[0]
	r := eseries.Remote{
		ID:              s.ID,
		Name:            s.Name,
		WWN:             s.WWN,
		Model:           strings.TrimSpace(s.Model),
		Status:          s.Status,
		FirmwareVersion: s.FwVersion,
	}
	c.systemID = r.ID
	return r, nil
}

// systemPath returns the API path of a resource on the storage system, e.g.
// systemPath(ctx, "/volumes") is /devmgr/v2/storage-systems/1/volumes.
func (c *Client) systemPath(ctx context.Context, resource string) (string, error) {
	if c.systemID == "" {
		if _, err := c.GetSystemInfo(ctx); err != nil {
			return "", err
		}
	}
	return apiRoot + "/storage-systems/" + url.PathEscape(c.systemID) + resource, nil
}

// baseRequestBuilder creates a request builder with common configuration:
// - Base URL with poller address
// - HTTP client
// - Response headers copying
// - Status code validator
// - E-Series error validator
func (c *Client) baseRequestBuilder(endpoint string, statusCode *int, responseHeaders http.Header) *requests.Builder {
	aClient := c.getHTTPClient()
	builder := requests.
		URL(`https://` + c.poller.HostPort() + endpoint).
		Client(aClient).
		Accept("application/json")

	if responseHeaders != nil {
		builder = builder.CopyHeaders(responseHeaders)
	}

	return builder.
		AddValidator(func(response *http.Response) error {
			if statusCode != nil {
				*statusCode = response.StatusCode
			}
			return nil
		}).
		UserAgent("eseries-mcp/" + version.Info()).
		AddValidator(eseriesValidator)
}

// buildAndExecuteRequest is a helper method that handles the common pattern of:
// 1. Getting authentication credentials
// 2. Building a request with authentication
// 3. Executing the request
func (c *Client) buildAndExecuteRequest(ctx context.Context, builder *requests.Builder) error {
	creds, err := c.getAuth(ctx)
	if err != nil {
		return err
	}

	if creds.AuthToken != "" {
		builder = builder.Bearer(creds.AuthToken)
	} else {
		builder = builder.BasicAuth(creds.Username, creds.Password)
	}

	return builder.Fetch(ctx)
}

// getAuth returns the appropriate authentication credentials
// Priority: credentials_script > credentials_file > inline config
func (c *Client) getAuth(ctx context.Context) (credentials, error) {
	// If credentials_script is configured, use it
	if c.poller.CredentialsScript.Path != "" {
		return c.getScriptCredentials(ctx)
	}

	// If credentials_file is configured, use it
	if c.poller.CredentialsFile != "" {
		return c.getFileCredentials()
	}

	// Use inline config credentials
	return credentials{
		Username:  c.poller.Username,
		Password:  c.poller.Password,
		AuthToken: "",
	}, nil
}

// getFileCredentials fetches credentials from the configured file
func (c *Client) getFileCredentials() (credentials, error) {
	username, password, err := loadCredentialsFile(c.poller.CredentialsFile, c.poller.Name)
	if err != nil {
		return credentials{}, err
	}

	// If username is not in the file, use the one from the main config
	if username == "" && c.poller.Username != "" {
		username = c.poller.Username
	}

	return credentials{
		Username:  username,
		Password:  password,
		AuthToken: "",
	}, nil
}

// getScriptCredentials fetches credentials from the configured script
func (c *Client) getScriptCredentials(ctx context.Context) (credentials, error) {
	schedule := parseSchedule(c.poller.CredentialsScript.Schedule)

	// Check if we need to refresh credentials
	if !c.credCache.shouldRefreshCredentials(schedule) {
		return c.credCache.getCredentials(), nil
	}

	// Execute the script to get new credentials
	response, err := executeCredentialsScript(ctx, c.poller)
	if err != nil {
		return credentials{}, err
	}

	// Determine username: use script response if provided, otherwise use config
	username := response.Username
	if username == "" && c.poller.Username != "" {
		username = c.poller.Username
	}

	// Update cache
	c.credCache.updateCache(username, response.Password, response.AuthToken)

	return credentials{
		Username:  username,
		Password:  response.Password,
		AuthToken: response.AuthToken,
	}, nil
}

// getJSON GETs a system-scoped resource and decodes the response into out.
func (c *Client) getJSON(ctx context.Context, resource string, out any) error {
	path, err := c.systemPath(ctx, resource)
	if err != nil {
		return err
	}
	builder := c.baseRequestBuilder(path, nil, nil).
		ToJSON(out)
	return c.buildAndExecuteRequest(ctx, builder)
}

// send issues a POST or DELETE with an optional JSON body against a system-scoped resource
// and decodes the response into out when it is not nil.
func (c *Client) send(ctx context.Context, method, resource string, params url.Values, body, out any) error {
	path, err := c.systemPath(ctx, resource)
	if err != nil {
		return err
	}
	var (
		statusCode int
		buf        bytes.Buffer
	)
	responseHeaders := http.Header{}

	builder := c.baseRequestBuilder(path, &statusCode, responseHeaders).
		Method(method).
		ToBytesBuffer(&buf)
	if len(params) > 0 {
		builder = builder.Params(params)
	}
	if body != nil {
		builder = builder.BodyJSON(body)
	}

	if err := c.buildAndExecuteRequest(ctx, builder); err != nil {
		return err
	}
	if err := c.checkStatus(statusCode); err != nil {
		return err
	}
	if out != nil && buf.Len() > 0 {
		if err := json.Unmarshal(buf.Bytes(), out); err != nil {
			return fmt.Errorf("failed to decode E-Series response from %s: %w", path, err)
		}
	}
	return nil
}

// GenericGet GETs a system-scoped resource, e.g. /volumes, and returns the raw JSON.
// The embedded Web Services API does not paginate, so the whole response is returned.
func (c *Client) GenericGet(ctx context.Context, resource string, params url.Values) (json.RawMessage, error) {
	path, err := c.systemPath(ctx, resource)
	if err != nil {
		return nil, err
	}
	if resource == "/" {
		path = strings.TrimSuffix(path, "/")
	}

	var buf bytes.Buffer
	builder := c.baseRequestBuilder(path, nil, nil).
		ToBytesBuffer(&buf)
	if len(params) > 0 {
		builder = builder.Params(params)
	}
	if err := c.buildAndExecuteRequest(ctx, builder); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// FetchSwagger downloads the Swagger 2.0 document the embedded Web Services API serves for its v2 API.
func (c *Client) FetchSwagger() ([]byte, error) {
	var buf bytes.Buffer
	builder := c.baseRequestBuilder(apiRoot+"/swagger", nil, nil).
		ToBytesBuffer(&buf)
	if err := c.buildAndExecuteRequest(context.Background(), builder); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
