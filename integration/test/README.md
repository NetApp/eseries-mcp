# Integration Tests

The integration tests drive E-Series-MCP with an LLM and check the results on a real storage system.
The repository does not include a test storage system; you must provide your own.

The tests create and delete objects whose names start with `mcptest_`, for example hosts.
Use a storage system where that is safe, and never one with production data.

## Prerequisites

- `eseries.yaml` in `integration/test/` — an E-Series-MCP config file with a poller for your test storage system (**do not commit**, it is gitignored). The tests check results through the Web Services API with the poller's `username` and `password`, so set them inline:
  ```yaml
  Pollers:
    my-test-array:
      addr: 192.0.2.10
      username: admin
      password: <password>
      use_insecure_tls: true
      collectors:
        - Eseries
  ```
- `ESERIES_TEST_SYSTEM` — the name of that poller, e.g. `my-test-array`. Export it, or set it in `.eseries-mcp.env`.
- `.eseries-mcp.env` in `integration/test/` — LLM credentials (**do not commit**):
  ```
  LLM_USER=<your-username>
  LLM_TOKEN=<your-llm-token>
  ESERIES_TEST_SYSTEM=<poller name>
  ```
  Get your token from https://llm-proxy-api.ai.openeng.netapp.com/ui/
- Start the MCP server with the same config: `ESERIES_MCP_CONFIG=integration/test/eseries.yaml go run main.go start --inspect-traffic --port 8083`

Tests that need a storage system are skipped, with a message that says what is missing, when `ESERIES_TEST_SYSTEM` is not set or `integration/test/eseries.yaml` does not exist.

## Running

```bash
just ci
```
