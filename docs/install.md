# Installation

Get started with the [prebuilt Docker preview image](#pull-the-preview-image). You don't need Go or a source checkout.

For Kubernetes deployments, use the Helm chart documented in [Deploy on Kubernetes with Helm](helm.md).

## Container Images

### Pull the Preview Image

The dedicated preview package is pending publication. Once it is public, this pull does not require a GitHub account or registry login. The image is built for `linux/amd64`; on ARM hosts, Docker needs amd64 emulation.

```bash
ESERIES_MCP_IMAGE=ghcr.io/netapp/eseries-mcp-preview:26.12.1-preview.1
docker pull --platform linux/amd64 "$ESERIES_MCP_IMAGE"
```

If the preview release has not been published, use an authorized [private install](#pull-a-private-image) or [build from source](#building-from-source). Registry access is separate from authentication to the running MCP server and its storage systems.

### Pull a Private Image

The existing package `ghcr.io/netapp/eseries-mcp` is separate from the preview package. Current private release [26.12.0](https://github.com/NetApp/eseries-mcp/releases/tag/26.12.0) is versioned; `latest` tracks the promoted stable build and `nightly` tracks development builds from `main`. For the private package, sign in with your GitHub username and a classic personal access token with `read:packages`. Your account needs read access to the package.

```bash
docker login ghcr.io
ESERIES_MCP_IMAGE=ghcr.io/netapp/eseries-mcp:26.12.0
docker pull --platform linux/amd64 "$ESERIES_MCP_IMAGE"
```

Keep the same shell for [MCP Client Integration](#mcp-client-integration). If you have repository access but cannot pull from GHCR, [load a prebuilt CI image](#load-a-prebuilt-ci-image).

### Load a Prebuilt CI Image

If you have read access to the repository, open a successful `main` push run in the [Image workflow](https://github.com/NetApp/eseries-mcp/actions/workflows/image.yml?query=branch%3Amain+event%3Apush+is%3Asuccess) and download `eseries-mcp-image` from the run's **Artifacts** section. No registry login is needed. The artifact is a `linux/amd64` image; on ARM hosts, Docker needs amd64 emulation.

Extract the download and run these commands from the extracted directory:

```bash
docker load --input image.tar &&
  ESERIES_MCP_IMAGE=$(sed -n 's/^tag=//p' image-tag.txt)
```

Keep the same shell for the server setup below. If there is no successful run yet or the artifact has expired (artifacts are retained for 14 days), [build from source](#building-from-source).

## MCP Client Integration

To integrate the E-Series MCP server with an MCP client such as GitHub Copilot in VS Code, configure your `mcp.json` file to connect to the server.

After pulling, loading, or building the image, create `eseries.yaml` as described in [Configuration File](#configuration-file). From the directory containing that file, start the E-Series MCP server:

```bash
docker run -d \
  --name eseries-mcp-server \
  -p 127.0.0.1:8083:8083 \
  --mount "type=bind,source=$PWD/eseries.yaml,target=/opt/mcp/eseries.yaml,readonly" \
  "$ESERIES_MCP_IMAGE" \
  start --port 8083 --host 0.0.0.0 --read-only
```

In Docker, `--host 0.0.0.0` makes the server reachable through the published port. `127.0.0.1` in `-p` limits access to the Docker host. Use a SANtricity `storage.monitor` account with this read-only setup. To intentionally enable write tools, omit `--read-only` and use a `storage.admin` account only for systems you intend to manage.

Then configure `.vscode/mcp.json` with the Streamable HTTP endpoint. With other MCP clients, use the same endpoint in the client's own configuration format.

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

Before exposing the server to other machines, configure [MCP OAuth](mcp-oauth.md) and [HTTPS](prepare-eseries.md#serving-over-https-tls). MCP OAuth tokens authenticate clients to this server; SANtricity credentials authenticate the server to storage controllers.

Once connected, try the [storage system inventory prompt](examples.md#storage-systems).

## Building from Source

### Prerequisites

- Access to the [source repository](https://github.com/NetApp/eseries-mcp) and Git
- Go (see `.go.env` in the repository root for the pinned version)
- Docker for container builds; [Just](https://just.systems/) if you use the build recipe

### Clone the Repository

Clone the `eseries-mcp` repository. Authenticate to GitHub first if the repository is private.

```bash
git clone https://github.com/NetApp/eseries-mcp.git
cd eseries-mcp
```

### Build Docker Image

The `just docker-build` recipe builds a `linux/amd64` image and defaults to `eseries-mcp:latest`. To use the tag shown in this guide:

```bash
just DOCKER_TAG=eseries-mcp:local docker-build
```

Alternatively, build for Docker's default platform directly from the repository root:

```bash
. ./.go.env
docker build --build-arg "GO_VERSION=$GO_VERSION" -t eseries-mcp:local .
```

### Running the Built Docker Image

After building the image, set the shell variable to your local tag:

```bash
ESERIES_MCP_IMAGE=eseries-mcp:local
```

Return to [MCP Client Integration](#mcp-client-integration) to start the server without pulling an image.

??? note "Run a Go binary instead"

    To run without Docker, place your [configuration file](#configuration-file) in the repository root and run these commands from that directory so the server can also find `conf/eseries_api_catalog.json`:

    ```bash
    go build -o eseries-mcp .
    ./eseries-mcp start --port 8083 --read-only
    ```

    The binary binds to `localhost` when `--host` is omitted. Use the same `mcp.json` from [MCP Client Integration](#mcp-client-integration).

## Configuration File

The server uses a YAML configuration file to identify the E-Series or EF-Series storage systems it can connect to. Before creating the file, [prepare the storage systems and their SANtricity credentials](prepare-eseries.md#user-permission-requirements).

By default, the server reads `eseries.yaml` from its working directory (`/opt/mcp` in the container). You can select a different path with `--config` or `ESERIES_MCP_CONFIG`.

Use [eseries-example.yaml](https://github.com/NetApp/eseries-mcp/blob/main/eseries-example.yaml) as a template, or save the example below as `eseries.yaml` and replace the example address and credentials. You can also use an existing [Harvest](https://github.com/NetApp/harvest) config: pollers are eligible only if they have `addr` and an E-Series collector (`Eseries`, `EseriesPerf`, or `EseriesMel`) after applying `Defaults`.

```yaml
Pollers:
  array1:
    addr: 192.0.2.11 # Replace with the controller's management address; default port is 8443.
    collectors: [Eseries]
    username: monitor
    password: "<SANTRICITY_PASSWORD>"
```

Instead of storing a password in `eseries.yaml`, use a [credentials file](prepare-eseries.md#credentials-file) or a [credentials script](prepare-eseries.md#credentials-script). The script can return a password or a [SANtricity access token](prepare-eseries.md#access-tokens) (SANtricity OS 11.74 and later).

The `--mount` option in [MCP Client Integration](#mcp-client-integration) makes this file available at `/opt/mcp/eseries.yaml` in the container. Mount any separate credential files or scripts at the paths the server will use inside the container.

## Logs

To view the MCP server logs:

```bash
docker logs eseries-mcp-server
```

## Configuration

For complete configuration options and environment variables, run:

```bash
docker run --rm "$ESERIES_MCP_IMAGE" start --help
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
docker run --rm "$ESERIES_MCP_IMAGE" --version
```

Or if the container is already running:

```bash
docker logs eseries-mcp-server 2>&1 | grep "eseries-mcp version"
```

## Next Steps

- Explore [Prepare E-Series Storage Systems](prepare-eseries.md)
- Explore [Usage Examples](examples.md)
