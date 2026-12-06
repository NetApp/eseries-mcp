# Integration Tests

`go test ./...` from `integration/` runs the offline mock tests and skips the live smoke test. The live test uses direct MCP calls, not an LLM. It checks the registered system, then creates and deletes one randomly named `mcptest_` host and verifies the changes through the SANtricity API. If the test fails partway through, it attempts to clean up only that host.

Use a dedicated non-production array. Configure a poller in an untracked `eseries.yaml` (default: `integration/test/eseries.yaml`) or set `ESERIES_TEST_CONFIG` to your config's absolute path. Start an MCP server with that same config and enable its write tools. The verifier uses the configured inline, file, or script authentication and discovers the system ID through SANtricity.

- Set `ESERIES_TEST_SYSTEM` to the poller name.
- Set `MCP_URL` if the server does not listen on `http://127.0.0.1:8083`.
- If MCP requires OAuth, supply a bearer from your OIDC provider in `ESERIES_TEST_MCP_BEARER`. This bearer is separate from outbound SANtricity credentials.

```bash
just ci-preflight  # validates local config; makes no network connections
just ci
```

`just ci` opts in explicitly and fails if prerequisites are missing. Neither command modifies Go module files.

## Jenkins

The artifact job builds and archives an AMD64 image without publishing by default. `RUN_TEST` invokes the smoke job with the commit, version, tag, image ID, selected poller name, and Jenkins secret-file credential ID for the config. The smoke job needs Docker, curl, `just`, a Go installation that can select the pinned toolchain from `.go.env`, and read access to the build's archived artifact. It mounts the secret file only at runtime, never during an image build. Use outbound credentials the smoke runner and container can both access; any additional files or scripts must be provisioned separately. The smoke container's loopback health check uses HTTP; use the local instructions above for a server with native TLS.

Configure `GIT_ESERIES_MCP_TOKEN` as a read-only Jenkins username/password credential (GitHub username and token). For image or chart publishing, explicitly enable `DOCKER_PUBLISH` or `CHART_PUBLISH` and supply `GHCR_CREDENTIALS_ID` with package write access. For docs publishing, explicitly enable `DOCS_PUBLISH` and supply `DOCS_CREDENTIALS_ID` with access to update `gh-pages`. Publishing `latest` additionally requires `OVERWRITE_DOCKER_LATEST_TAG`. The default nightly version does not turn publishing on.
