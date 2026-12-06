# Integration Tests

## Offline Tests

From `integration/`, run the mock tests without contacting an array:

```bash
CHECK_TOOLS=0 go test ./...
```

The live test is skipped unless `CHECK_TOOLS=1`. It uses direct MCP calls, not an LLM. Before writing, it checks that MCP and the direct SANtricity verifier see the same storage system WWN. It creates and deletes one randomly named `mcptest_` host, verifies both changes through SANtricity, and attempts to clean up only that host if a step fails.

## Live Smoke Test

### Prerequisites

- A dedicated non-production E-Series or EF-Series array. Both the verifier and the MCP server must be able to reach it.
- A usable [poller configuration](../../docs/prepare-eseries.md#configuration-file) with the controller address, an E-Series collector, and array credentials that support the test. Save it as untracked `integration/test/eseries.yaml` or set `ESERIES_TEST_CONFIG` to an absolute path. The verifier uses the poller's inline, file, or script credentials to discover the system ID. Relative credential paths must resolve from the Go test package's working directory (`integration/test`) and from the MCP server's working directory if the same config is used by both.
- A running [MCP server](../../docs/install.md#mcp-client-integration) configured for the same array with write tools enabled and a SANtricity role that can create and delete hosts. Set `MCP_URL` if it does not listen at `http://127.0.0.1:8083`. For HTTPS, the runner must trust the server certificate.
- `ESERIES_TEST_SYSTEM` set to the exact poller name in the config.
- If MCP requires [OAuth](../../docs/mcp-oauth.md), set `ESERIES_TEST_MCP_BEARER` to an access token from your OIDC provider. This is separate from the SANtricity credentials in the poller.

### Running

From the repository root:

```bash
just ci-preflight  # validates local config; makes no network connections
just ci
```

Both recipes set `CHECK_TOOLS=1` and fail if required config, poller, credential settings, or URL syntax is missing or invalid. Preflight does not contact the server or array, read credential files, or run credential scripts. Only `just ci` runs the live test. Neither command modifies Go module files.

## Jenkins

The [artifact job](../../jenkins/artifacts/jenkinsfile) builds a `linux/amd64` image from the exact Git commit and archives it as `docker_eseries_mcp.tar`. To run the [smoke job](../JenkinsFile), set `RUN_TEST`, `SMOKE_SYSTEM`, and `SMOKE_CONFIG_CREDENTIALS_ID` (a Jenkins secret-file ID). If the config enables `McpAuth`, also set `SMOKE_MCP_BEARER_CREDENTIALS_ID` (a Jenkins secret-text ID).

The smoke job needs Docker, `curl`, `just`, a Go installation that can select the pinned toolchain from `.go.env`, and read access to the build artifact. It checks out the same commit, loads the archived image, verifies its image ID and embedded commit and version, and starts the image by ID rather than pulling a registry tag. It binds MCP to a loopback port and mounts `eseries.yaml` read-only at runtime. Additional credential files or scripts must be provisioned separately so both the runner and container can access them. The Jenkins health check uses HTTP; for native MCP TLS, use the local instructions above.

### Optional Publishing

Checkout uses `GIT_ESERIES_MCP_TOKEN`, a read-only Jenkins username/password credential (GitHub username and token). Building, running live smoke, and publishing are separate options. No `RUN_TEST` or publish option is enabled by default, including for the default `nightly` version.

- Set `DOCKER_PUBLISH` to push the versioned image to `ghcr.io/netapp/eseries-mcp`. Use `OVERWRITE_DOCKER_LATEST_TAG` to additionally update `latest` when publishing a different version.
- Set `CHART_PUBLISH` to publish the Helm chart at `oci://ghcr.io/netapp/charts/eseries-mcp`. Both GHCR jobs use `GHCR_CREDENTIALS_ID` with package write access.
- Set `DOCS_PUBLISH` with `DOCS_CREDENTIALS_ID` to deploy the selected docs version to `gh-pages`. This does not publish a `latest` docs alias.
