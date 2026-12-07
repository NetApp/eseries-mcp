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
  --version 26.12.0 --set 'imagePullSecrets[0].name=ghcr-pull'
```

See the [chart package](https://github.com/orgs/NetApp/packages/container/package/charts%2Feseries-mcp)
for available versions. If you have release access but cannot pull the OCI chart,
download `eseries-mcp-26.12.0.tgz` from the release and use that file in place of
the OCI URL and `--version`. Kubernetes still needs access to the image.

To develop from a local checkout with an image already loaded into the cluster:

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
   ```

   See [`eseries-example.yaml`](https://github.com/NetApp/eseries-mcp/blob/main/eseries-example.yaml)
   and [Prepare E-Series Storage Systems](prepare-eseries.md) for the configuration schema. Set `extraArgs: [--read-only]` when using a monitor account.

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

If you set `Tls` in `eseries.yaml`, mount the certificate and key using `extraVolumes` and `extraVolumeMounts`, and set both `livenessProbe.httpGet.scheme` and `readinessProbe.httpGet.scheme` to `HTTPS`. The chart's `helm test` hook currently checks `/health` over HTTP; for native TLS, check the HTTPS endpoint as shown in [Prepare E-Series Storage Systems](prepare-eseries.md#connect-an-mcp-client-using-the-test-certificate).

## Multiple Replicas

The server keeps per-session MCP state in-process. If you scale
`replicaCount` above `1`, also add `--stateless` to `extraArgs` and make sure
your `Service` or `Ingress` does not rely on sticky sessions.

## Upgrade

Pass the same image and configuration values you used at install, plus any changes. For example, with those values in `values.yaml`:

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
