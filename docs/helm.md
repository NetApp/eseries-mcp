# Deploy on Kubernetes with Helm

E-Series-MCP includes an official Helm chart in this repository at `charts/eseries-mcp`.

## Prerequisites

- Kubernetes 1.27+
- Helm 3.12+
- Network connectivity from the E-Series-MCP pod to your E-Series storage systems
- If using `externalSecret.enabled` (see [Configuration](#configuration)):
  the [External Secrets Operator](https://external-secrets.io) CRDs and a
  `SecretStore`/`ClusterSecretStore` already installed in the cluster. The
  chart only renders the `ExternalSecret`, not the operator or the store.

## Installing

```bash
helm install my-release oci://ghcr.io/netapp/charts/eseries-mcp --version <chart-version>
```

See the [package page](https://github.com/orgs/NetApp/packages/container/package/charts%2Feseries-mcp)
for available versions. Nightly builds are published as `1.0.0-nightly`
(overwritten on each nightly run); releases are published under the app's own
version, e.g. `26.4.0`.

Or, from a local clone of this repository:

```bash
helm install my-release ./charts/eseries-mcp
```

This works out of the box with no E-Series storage systems configured yet. The server
starts but has nothing to poll, and the post-install notes say so. Provide
`eseriesConfig.data` or `eseriesConfig.existingSecret` via a values file to
configure real storage systems.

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
           addr: 10.0.0.1
           collectors: [Eseries]
           username: admin
           password: changeme
           use_insecure_tls: false
   ```

   See [`eseries-example.yaml`](https://github.com/NetApp/eseries-mcp/blob/main/eseries-example.yaml)
   for the complete schema (`Pollers`, `Defaults`, `McpAuth`, `Tls`).

2. Bring your own `Secret`. This is recommended for anything beyond local
   testing. Source it from an external secrets manager through the CSI
   secrets-store driver or the External Secrets Operator instead of putting
   credentials in a values file.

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
               addr: {{ .array1_addr }}
               collectors: [Eseries]
               username: {{ .array1_user }}
               password: {{ .array1_password }}
               use_insecure_tls: false
   ```

   Most current ESO installs are on the `external-secrets.io/v1` API, which
   is the default. Set `externalSecret.apiVersion` to
   `external-secrets.io/v1beta1` if your cluster's ESO hasn't been upgraded
   yet.

   The chart mounts `eseries.yaml` via `subPath`, so kubelet does not
   propagate an in-place Secret update into the running container. When ESO
   refreshes the Secret on `refreshInterval`, roll the deployment yourself
   to pick up the change, e.g. `kubectl rollout restart deployment`. This
   also applies to `eseriesConfig.existingSecret`; only `eseriesConfig.data`
   triggers an automatic rollout, via a checksum pod annotation.

If none of these are set, the server still starts with no configured storage systems.

## Exposing the service

By default the chart only creates a `ClusterIP` `Service`. Three exposure modes
are available, all disabled by default:

- `ingress.enabled: true` creates a plain Kubernetes `Ingress`.
- `httpRoute.enabled: true` creates a Gateway API `HTTPRoute`. This requires
  the Gateway API to be installed and a `Gateway` to attach to via
  `httpRoute.parentRefs`.
- `listenerSet.enabled: true` creates a Gateway API `ListenerSet`. This
  requires Gateway API 1.5 or newer and is useful when `httpRoute` should
  attach to a shared per-app listener instead of directly to a `Gateway`.

## Multiple replicas

The server keeps per-session MCP state in-process. If you scale
`replicaCount` above `1`, also add `--stateless` to `extraArgs` and make sure
your `Service` or `Ingress` does not rely on sticky sessions.

## Upgrade

```bash
helm upgrade --install my-release ./charts/eseries-mcp
```

Or, for a release installed from the OCI chart:

```bash
helm upgrade --install my-release oci://ghcr.io/netapp/charts/eseries-mcp --version <chart-version>
```

## Uninstall

```bash
helm uninstall my-release
```

## k3d smoke test

Use this to verify the chart behavior in a local k3d cluster:

```bash
k3d cluster create eseries-mcp-smoke
helm lint ./charts/eseries-mcp
helm install eseries-mcp ./charts/eseries-mcp
kubectl rollout status deployment/eseries-mcp --timeout=120s
kubectl port-forward service/eseries-mcp 8080:8080
curl -i http://127.0.0.1:8080/health
```

Expected response:

- HTTP status `200 OK`
- Body `OK`

Delete the local test cluster when done:

```bash
k3d cluster delete eseries-mcp-smoke
```
