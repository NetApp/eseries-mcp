# Deploy on Kubernetes with Helm

Install the published E-Series-MCP Helm chart without cloning this repository or building an image.

## Prerequisites

- Kubernetes 1.27+
- Helm 3.12+
- Network connectivity from the E-Series-MCP pod to your E-Series storage systems
- An E-Series-MCP image available to the Kubernetes nodes. See [Container Images](install.md#container-images).
- If using `externalSecret.enabled` (see [Configuration](#configuration)):
  the [External Secrets Operator](https://external-secrets.io) CRDs and a
  `SecretStore`/`ClusterSecretStore` already installed in the cluster. The
  chart only renders the `ExternalSecret`, not the operator or the store.

## Installing

### Install the Preview Chart

The dedicated preview packages are pending publication. Once both are public,
neither Helm nor Kubernetes needs a registry login or an `imagePullSecrets`
entry. The chart and its default `linux/amd64` image come from the same
versioned preview build:

```bash
helm install my-release oci://ghcr.io/netapp/preview/charts/eseries-mcp \
  --version 26.12.1-preview.1
```

The preview chart registers both read and write MCP tools by default, with no
storage systems configured. To connect it to arrays, follow
[Configuration](#configuration) and choose the
[SANtricity role](#storage-access-and-read-only-mode) you need. If the preview
packages have not been published, use the authorized private or local paths below.

### Install the Private Chart

The [26.12.0 release](https://github.com/NetApp/eseries-mcp/releases/tag/26.12.0)
has a published Helm chart that defaults to the matching `ghcr.io/netapp/eseries-mcp:26.12.0`
image. Both packages are private. Set `GITHUB_USER` to your GitHub username
and `GHCR_TOKEN` to a personal access token (classic) with `read:packages`;
your account also needs read access to both packages.

Helm's registry login authenticates the chart pull only. Create a
[registry pull Secret](https://kubernetes.io/docs/tasks/configure-pod-container/pull-image-private-registry/)
in the release namespace so Kubernetes can pull the image. This example uses
an existing Secret named `ghcr-pull`.

```bash
printf '%s' "$GHCR_TOKEN" | helm registry login ghcr.io -u "$GITHUB_USER" --password-stdin
helm install my-release oci://ghcr.io/netapp/charts/eseries-mcp \
  --version 26.12.0 --set 'imagePullSecrets[0].name=ghcr-pull' --set 'extraArgs[0]=--read-only'
```

See the [chart package](https://github.com/orgs/NetApp/packages/container/package/charts%2Feseries-mcp)
for available versions. If you have release access but cannot pull the OCI chart,
download `eseries-mcp-26.12.0.tgz` from the release and use that file in place of
the OCI URL and omit `--version`. Kubernetes still needs access to the image.
This example passes `--read-only` to register only read tools.

### Install from a Local Checkout

With an image already loaded into the cluster:

```bash
helm install my-release ./charts/eseries-mcp \
  --set image.repository=eseries-mcp --set-string image.tag=local --set image.pullPolicy=Never
```

The server can start with no storage systems configured. To connect it to real
systems, use one of the methods in [Configuration](#configuration).

## Configuration

The server needs a config file, `eseries.yaml`, describing which E-Series storage systems
to connect to. The chart always sources that file from a Kubernetes `Secret`
mounted at `/opt/mcp/eseries.yaml`.

You can provide it in one of three ways:

1. Let the chart create the `Secret` by setting `eseriesConfig.data` to the full
   contents of `eseries.yaml`, in its native schema:

   ```yaml
   eseriesConfig:
     data:
       Pollers:
         array1:
           addr: 192.0.2.11
           collectors: [Eseries]
           username: monitor
          password: "<SANTRICITY_PASSWORD>"
          use_insecure_tls: false
   ```

   See [`eseries-example.yaml`](https://github.com/NetApp/eseries-mcp/blob/main/eseries-example.yaml)
   and [Prepare E-Series Storage Systems](prepare-eseries.md) for the configuration schema.

2. Bring your own `Secret`. This is recommended for anything beyond local
   testing. Provision it with your secret management tooling instead of putting
   credentials in a Helm values file, which can retain them in release metadata.

   Create a `Secret` with a key named `eseries.yaml`, then set
   `eseriesConfig.existingSecret` to its name. When this is set,
   `eseriesConfig.data` is ignored.

3. Let the chart create and manage an
   [`ExternalSecret`](https://external-secrets.io) for you, by setting
   `externalSecret.enabled` to `true`:

   ```yaml
   externalSecret:
     enabled: true
     secretStoreRef:
       name: my-secret-store
       kind: ClusterSecretStore
     data:
       - secretKey: eseries.yaml
         remoteRef:
           key: secret/eseries-mcp-config
   ```

   `secretStoreRef`, `refreshInterval`, `data`/`dataFrom`, and `template` map
   directly onto the External Secrets Operator's own `ExternalSecret` spec --
   see its [templating guide](https://external-secrets.io/latest/guides/templating/)
   for composing `eseries.yaml` from more than one remote key. When this is
   set, the chart does not render its own `Secret` and `eseriesConfig.data` is
   ignored, same as with `eseriesConfig.existingSecret`.

   If the credentials live as separate keys in the secret backend rather
   than one ready-made `eseries.yaml` blob, use `template` to compose them:

   ```yaml
   externalSecret:
     enabled: true
     secretStoreRef:
       name: my-secret-store
       kind: ClusterSecretStore
     data:
       - secretKey: array1_addr
         remoteRef:
           key: eseries-array1-addr
       - secretKey: array1_user
         remoteRef:
           key: eseries-array1-user
       - secretKey: array1_password
         remoteRef:
           key: eseries-array1-password
     template:
       engineVersion: v2
       data:
         eseries.yaml: |
           Pollers:
             array1:
               addr: {{ .array1_addr | quote }}
               collectors: [Eseries]
               username: {{ .array1_user | quote }}
               password: {{ .array1_password | quote }}
               use_insecure_tls: false
   ```

   Most current ESO installs are on the `external-secrets.io/v1` API, which
   is the default. Set `externalSecret.apiVersion` to
   `external-secrets.io/v1beta1` if your cluster's ESO hasn't been upgraded
   yet.

   The chart mounts `eseries.yaml` via `subPath`, so kubelet does not
   propagate an in-place Secret update into the running container. When ESO
   refreshes the Secret on `refreshInterval`, roll the deployment yourself
   to pick up the change, e.g. `kubectl rollout restart deployment/my-release-eseries-mcp`. This
   also applies to `eseriesConfig.existingSecret`; only `eseriesConfig.data`
   triggers an automatic rollout, via a checksum pod annotation.

If none of these are set, the server still starts with no configured storage systems.
Use trusted SANtricity controller certificates; [`use_insecure_tls`](prepare-eseries.md#configuration-file)
is an outbound testing setting and has no effect on inbound MCP HTTPS.

## Storage Access and Read-Only Mode

Registering a write tool does not grant storage permissions. SANtricity checks
the role of the account configured for the target poller. Use `storage.monitor`
for inventory and monitoring. Use `storage.admin` only on pollers that need to
perform writes; a root administrator account is not needed.

To register only read tools, use a `storage.monitor` account and set:

```yaml
extraArgs: [--read-only]
```

Existing `allowWrites: false` values also add `--read-only`. An explicit
`--read-only` in `extraArgs` takes precedence over `allowWrites: true`.

Before exposing the endpoint remotely, use [MCP OAuth](mcp-oauth.md) and client-facing
HTTPS. `McpAuth` in `eseries.yaml` validates the inbound MCP client's OIDC
token; SANtricity usernames, passwords, and access tokens are separate
credentials under `Pollers`. Clients authorized to use this endpoint share the
capabilities of the configured pollers; restrict the OAuth audience and, when
available, require a scope issued only to the intended operators.

### Authenticated Install with Native TLS

Add these top-level sections to the `eseries.yaml` stored in an existing Secret,
alongside the `Pollers` you prepared. The keys `McpAuth` and `Tls` are
case-sensitive:

```yaml
McpAuth:
  issuer: https://idp.example.com/realms/storage
  audience: https://mcp.example.com
  scope: storage.mcp
Tls:
  cert_file: /certs/tls.crt
  key_file: /certs/tls.key
```

Use the OIDC issuer, audience, and an operator scope issued by your identity
provider. Put `eseries.yaml` in the `eseries-mcp-config` Secret and supply a
Kubernetes TLS Secret named `mcp-server-tls` with a trusted certificate for
the MCP hostname and its matching key. Both Secrets belong in the release
namespace. Save the following as `mcp-tls.yaml`:

```yaml
eseriesConfig:
  existingSecret: eseries-mcp-config
extraVolumes:
  - name: mcp-tls
    secret:
      secretName: mcp-server-tls
extraVolumeMounts:
  - name: mcp-tls
    mountPath: /certs
    readOnly: true
livenessProbe:
  httpGet:
    scheme: HTTPS
readinessProbe:
  httpGet:
    scheme: HTTPS
```

Pass `-f mcp-tls.yaml` to the [versioned preview install](#install-the-preview-chart).
Use an `https://` URL with the certificate's hostname and configure a client with
an [MCP access token](mcp-oauth.md#mcp-client-integration).

## Exposing the Service

By default the chart only creates a `ClusterIP` `Service`. Three exposure modes
are available, all disabled by default:

- `ingress.enabled: true` creates a plain Kubernetes `Ingress`.
- `httpRoute.enabled: true` creates a Gateway API `HTTPRoute`. This requires
  the Gateway API to be installed and a `Gateway` to attach to via
  `httpRoute.parentRefs`.
- `listenerSet.enabled: true` creates a Gateway API `ListenerSet`. This
  requires Gateway API 1.5 or newer and is useful when `httpRoute` should
  attach to a shared per-app listener instead of directly to a `Gateway`.

TLS can terminate at an existing HTTPS Ingress, Gateway, or proxy. If it forwards
plain HTTP to the pod, leave `Tls` and the HTTPS probe overrides out; keep
`McpAuth`, preserve the `Authorization` header, and restrict direct access to
the backend. Use a preconfigured HTTPS listener and disable or redirect plain
HTTP on the client-facing listener. Configure a signed bearer token in the
client explicitly in this setup: the server derives OAuth metadata URLs from
the connection it sees and does not infer HTTPS from proxy headers. If clients
rely on automatic OAuth discovery, use native TLS or a proxy that re-encrypts
the backend connection and preserves the public host.

For inline configuration, the chart rejects incomplete `McpAuth` or `Tls`
blocks. The chart does not require either block to deploy and cannot inspect
existing Secrets or verify where an external proxy terminates TLS.

When `Tls` is inline, the chart sets the HTTP GET probes to HTTPS automatically.
For an existing Secret or ExternalSecret, use the explicit probe overrides
shown above. The HTTP-only `helm test` hook is omitted for native TLS detected
from inline configuration or HTTPS probes. Check `/health` over trusted HTTPS
as shown in [Serving over HTTPS](prepare-eseries.md#connect-an-mcp-client-using-the-test-certificate).

## Multiple Replicas

The server keeps per-session MCP state in-process. If you scale
`replicaCount` above `1`, also add `--stateless` to `extraArgs` and make sure
your `Service` or `Ingress` does not rely on sticky sessions.

## Upgrade

Pass the same image and configuration values you used at install, plus any changes.
Both `extraArgs: [--read-only]` and `allowWrites: false` continue to work. If you
relied on an earlier chart's read-only default, set one of these explicitly.
For example, with your configuration values in `values.yaml`:

```bash
helm upgrade --install my-release ./charts/eseries-mcp -f values.yaml
```

Or, for a release installed from the OCI chart:

Use the OCI URL in place of `./charts/eseries-mcp` and pass `--version` with the published chart version.

## Uninstall

```bash
helm uninstall my-release
```

## k3d Smoke Test

Use [k3d](https://k3d.io/) and a local `eseries-mcp:local` image built for the cluster nodes' architecture. No storage system is needed for this health check:

```bash
k3d cluster create eseries-mcp-smoke
k3d image import eseries-mcp:local --cluster eseries-mcp-smoke
helm lint ./charts/eseries-mcp
helm install eseries-mcp ./charts/eseries-mcp \
  --set image.repository=eseries-mcp --set-string image.tag=local --set image.pullPolicy=Never
kubectl rollout status deployment/eseries-mcp --timeout=120s
kubectl port-forward service/eseries-mcp 8080:8080
```

In another terminal:

```bash
curl -i http://127.0.0.1:8080/health
```

Expected response:

- HTTP status `200 OK`
- Body `OK`

Delete the local test cluster when done:

```bash
k3d cluster delete eseries-mcp-smoke
```
