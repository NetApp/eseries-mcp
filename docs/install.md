# Installation

Build E-Series-MCP from source as a Docker image or a Go binary. For Kubernetes, use the [Helm chart](helm.md) in this repository.

## Container Images

The commands below use the locally built image `eseries-mcp:local`. The optional Jenkins publish job targets `ghcr.io/netapp/eseries-mcp:<version>`. It does not publish by default, so do not assume any tag is available. If your team has published an image, sign in to its registry if required and substitute the exact tag in the Docker commands.

## Building from Source

### Prerequisites

- Access to the [source repository](https://github.com/NetApp/eseries-mcp) and Git
- Go (see `.go.env` in the repository root for the pinned version)
- Docker for container builds; [Just](https://just.systems/) if you use the build recipe

### Clone the Repository

```bash
git clone https://github.com/NetApp/eseries-mcp.git
cd eseries-mcp
```

Authenticate to GitHub first if the repository is private.

### Build a Docker Image

The `just docker-build` recipe builds a `linux/amd64` image and defaults to `eseries-mcp:latest`. To use the tag shown in this guide:

```bash
just DOCKER_TAG=eseries-mcp:local docker-build
```

Alternatively, build for Docker's default platform directly from the repository root:

```bash
. ./.go.env
docker build --build-arg "GO_VERSION=$GO_VERSION" -t eseries-mcp:local .
```

### Build a Go Binary

```bash
go build -o eseries-mcp .
```

Run the binary from the repository root so it can find `conf/eseries_api_catalog.json`.

## Configuration File

The server reads `eseries.yaml` from its working directory by default (`/opt/mcp` in the container). You can select a different path with `--config` or `ESERIES_MCP_CONFIG`.

Use [eseries-example.yaml](https://github.com/NetApp/eseries-mcp/blob/main/eseries-example.yaml) as a template, or save the example below as `eseries.yaml` and replace the example address and credentials. You can also use an existing [Harvest](https://github.com/NetApp/harvest) config: pollers are eligible only if they have `addr` and an E-Series collector (`Eseries`, `EseriesPerf`, or `EseriesMel`) after applying `Defaults`.

```yaml
Pollers:
  array1:
    addr: 192.0.2.11 # Replace with the controller's management address; default port is 8443.
    collectors: [Eseries]
    username: monitor
    password: "<SANTRICITY_PASSWORD>"
```

See [Prepare E-Series Storage Systems](prepare-eseries.md) for role selection and TLS. Instead of storing a password in `eseries.yaml`, use a [credentials file](prepare-eseries.md#credentials-file) or a [credentials script](prepare-eseries.md#credentials-script). The script can return a password or a [SANtricity access token](prepare-eseries.md#access-tokens) (SANtricity OS 11.74 and later).

## MCP Client Integration

Start the server with the config mounted read-only and the published port bound to your local machine:

```bash
docker run -d \
  --name eseries-mcp-server \
  -p 127.0.0.1:8083:8083 \
  --mount "type=bind,source=$PWD/eseries.yaml,target=/opt/mcp/eseries.yaml,readonly" \
  eseries-mcp:local \
  start --port 8083 --host 0.0.0.0 --read-only
```

`--host 0.0.0.0` makes the server reachable through Docker's published port; `127.0.0.1` in `-p` limits access on the host. If you're running the binary directly, omit `--host` to use its `localhost` default:

```bash
./eseries-mcp start --port 8083 --read-only
```

For GitHub Copilot in VS Code, put this Streamable HTTP endpoint in `.vscode/mcp.json`. With other MCP clients, use the same endpoint in the client's own configuration format.

```json
{
  "servers": {
    "eseries-mcp": {
      "type": "http",
      "url": "http://127.0.0.1:8083/"
    }
  }
}
```

For write tools, omit `--read-only` and configure a SANtricity user with the required permissions. Before exposing the server to other machines, configure [MCP OAuth](mcp-oauth.md) and [HTTPS](prepare-eseries.md#serving-over-https-tls).

## Logs

To view the MCP server logs:

```bash
docker logs eseries-mcp-server
```

## Configuration

For complete configuration options and environment variables, run:

```bash
docker run --rm eseries-mcp:local start --help
```

| Flag | Environment Variable | Description |
|------|----------------------|-------------|
| `--config` | `ESERIES_MCP_CONFIG` | Path to the config file. Defaults to `eseries.yaml` in the working directory. |
| `--host` | — | Listening address. Defaults to `localhost`. |
| `--port` | `ESERIES_MCP_PORT` | Listening port. Defaults to `8080`; this guide uses `8083`. |
| — | `LOG_LEVEL` | Set to `debug`, `info` (the default), `warn`, or `error`. |
| `--read-only` | — | Register only read-only tools. |
| `--stateless` | — | Disable `Mcp-Session-Id` header validation. Use behind proxies or gateways that do not preserve session headers. |
| `--json-response` | — | Use `application/json` instead of `text/event-stream` for POST responses. Use behind gateways that cannot relay SSE. |
| `--inspect-traffic` | — | Log MCP request and response bodies for debugging. These bodies can contain storage data. |

Use the config file for authentication; see [MCP OAuth](mcp-oauth.md) and [storage system authentication](prepare-eseries.md#authentication).

## Checking the Version

```bash
docker run --rm eseries-mcp:local --version
```

Or if the container is already running:

```bash
docker logs eseries-mcp-server 2>&1 | grep "eseries-mcp version"
```

## Next Steps

- Explore [Prepare E-Series Storage Systems](prepare-eseries.md)
- Explore [Usage Examples](examples.md)
