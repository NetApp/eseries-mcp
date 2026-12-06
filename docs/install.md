# Installation

The E-Series MCP Server is distributed as a Docker container image, or you can build it from source.

For Kubernetes deployments, use the official Helm chart documented in [Deploy on Kubernetes with Helm](helm.md).

## Container Images

E-Series MCP Server is available as pre-built container images:

| Image                              | Description               |
|------------------------------------|---------------------------|
| `ghcr.io/netapp/eseries-mcp:latest`  | Stable release version    |
| `ghcr.io/netapp/eseries-mcp:nightly` | Latest development builds |

## MCP Client Integration

To integrate the E-Series MCP server with your MCP client (e.g., GitHub Copilot, Claude Desktop), configure your `mcp.json` file to connect to the MCP server.

Start the E-Series MCP server:

```bash
docker run -d \
  --name eseries-mcp-server \
  -p 8083:8083 \
  -v /path/to/your/eseries.yaml:/opt/mcp/eseries.yaml \
  ghcr.io/netapp/eseries-mcp:latest \
  start --port 8083 --host 0.0.0.0
```

If you only want to bind to localhost, omit the `--host` option.

See [Configuration File](#configuration-file) below for details on preparing `eseries.yaml`.

Then configure your mcp.json:

```json
{
  "servers": {
    "eseries-mcp": {
      "type": "http",
      "url": "http://your-server-ip:8083"
    }
  }
}
```

## Building from Source

### Prerequisites

- Go(check `.go.env` in the repository root for the exact required version)
- Git
- [Just](https://just.systems/)
- Docker (optional, for building Docker images)

### Clone the Repository

First, clone the eseries-mcp repository:

```bash
git clone https://github.com/NetApp/eseries-mcp.git
cd eseries-mcp
```

### Build Docker Image

Build your own Docker image from source:

```bash
# Build the Docker image using make (creates eseries-mcp:latest by default)
just docker-build

# Or specify a custom tag
just docker-build DOCKER_TAG=eseries-mcp:local
```

Alternatively, build directly with Docker:

```bash
# From the eseries-mcp repository root
docker build -f Dockerfile -t eseries-mcp:local .
```

### Running the Built Docker Image

After building, use your local image in your MCP client configuration. See [MCP Client Integration](#mcp-client-integration) above for configuration examples - just replace `ghcr.io/netapp/eseries-mcp:latest` with your local image tag (e.g., `eseries-mcp:local`).

## Configuration File

The server requires a YAML config file that defines which E-Series storage systems to connect to. It uses the [Harvest](https://github.com/NetApp/harvest) configuration format, so an existing `harvest.yml` can be used as is: only pollers with an E-Series collector (`Eseries`, `EseriesPerf` or `EseriesMel`) are used.
By default, it looks for `eseries.yaml` in its working directory (`/opt/mcp` inside the container).

Create your config file based on the [eseries-example.yaml](https://github.com/NetApp/eseries-mcp/blob/main/eseries-example.yaml) template:

```yaml
Pollers:
  array1:
    addr: 10.0.0.1 # a controller's management address; port 8443 is used unless addr has a port
    collectors: [Eseries]
    username: admin
    password: password
    use_insecure_tls: true
```

Instead of a password in the config file, a poller can use a `credentials_file`, or a `credentials_script` that returns a password or a SANtricity access token (SANtricity OS 11.74 and later), which is sent as a bearer token. See [Authentication](prepare-eseries.md#authentication) and [Access tokens](prepare-eseries.md#access-tokens).

Mount it into the container using `-v`:

```bash
docker run -d \
  --name eseries-mcp-server \
  -p 8083:8083 \
  -v /path/to/your/eseries.yaml:/opt/mcp/eseries.yaml \
  ghcr.io/netapp/eseries-mcp:latest \
  start --port 8083 --host 0.0.0.0
```

## Logs

To view the MCP server logs:

```bash
docker logs <container-id>
```

## Configuration

For complete configuration options and environment variables, run:

```bash
docker run --rm ghcr.io/netapp/eseries-mcp:latest start --help
```

This displays all available environment variables with descriptions, authentication options, and advanced settings.

Some commonly used flags:

| Flag                | Description                                                                                                                                                                                                                                                                                                                                                                                                                                         |
|---------------------|-----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| `--read-only`       | Disable all mutating operations. Only read-only tools are registered.                                                                                                                                                                                                                                                                                                                                                                               |
| `--stateless`       | Disable mcp-session-id header validation. Required when deploying behind proxies or gateways that do not preserve session headers, e.g. on-premises data gateways.                                                                                                                                                                                                                                                                                  |
| `--json-response`   | Respond with application/json instead of text/event-stream. Required when deploying behind proxies or gateways that do not relay SSE/chunked responses, e.g. on-premises data gateways.                                                                                                                                                                                                                                                             |
| `--inspect-traffic` | Log all MCP HTTP request and response bodies for debugging.                                                                                                                                                                                                                                                                                                                                                                                         |

## Checking the Version

```bash
docker run --rm ghcr.io/netapp/eseries-mcp:latest --version
```

Or if the container is already running:

```bash
docker logs eseries-mcp-server 2>&1 | grep "eseries-mcp version"
```

## Next Steps

- Explore [Prepare E-Series](prepare-eseries.md)
- Explore [Usage Examples](examples.md)
