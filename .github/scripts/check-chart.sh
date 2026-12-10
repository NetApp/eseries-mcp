#!/usr/bin/env bash
set -euo pipefail

helm="${1:?helm}"
chart="${2:?chart}"
version="${3:?expected app version}"
repository="${4:-ghcr.io/netapp/eseries-mcp}"
mode="${5:-secure}"
expected_image="$repository:$version"

temp="$(mktemp -d)"
trap 'rm -rf "$temp"' EXIT

render() {
  "$helm" template eseries-mcp "$chart" --kube-version 1.27.0 "$@"
}

reject() {
  local expected="$1" output
  shift
  if output="$(render "$@" 2>&1)" || ! grep -Fq -- "$expected" <<< "$output"; then
    printf 'Expected chart render to fail with %s, got:\n%s\n' "$expected" "$output" >&2
    exit 1
  fi
}

"$helm" lint --strict --kube-version 1.27.0 "$chart"
deployment="$(render --show-only templates/deployment.yaml)"
grep -Fq "image: \"$expected_image\"" <<< "$deployment"
grep -Fq 'enableServiceLinks: false' <<< "$deployment"
grep -Fq 'mountPath: /opt/mcp/eseries.yaml' <<< "$deployment"
grep -Fq 'path: /health' <<< "$deployment"

custom="$(render --show-only templates/deployment.yaml --set service.port=8083 \
  --set eseriesConfig.existingSecret=array-config --set-string image.tag=override \
  --set 'imagePullSecrets[0].name=registry-login')"
grep -Fq "image: \"$repository:override\"" <<< "$custom"
grep -Fq 'containerPort: 8083' <<< "$custom"
grep -Fq 'secretName: array-config' <<< "$custom"
grep -Fq 'name: registry-login' <<< "$custom"

[[ "$mode" != legacy ]] || exit 0
[[ "$(grep -Ec '^[[:space:]]+- --read-only$' <<< "$deployment")" == 1 ]]
[[ "$(grep -Ec '^[[:space:]]+- --read-only$' <<< "$custom")" == 1 ]]
grep -Fq '"helm.sh/hook": test' <<< "$(render --show-only templates/tests/test-connection.yaml)"

legacy="$(render --show-only templates/deployment.yaml --set 'extraArgs={--read-only,--stateless}' \
  --set image.repository=eseries-mcp --set-string image.tag=local --set image.pullPolicy=Never)"
[[ "$(grep -Ec '^[[:space:]]+- \"--read-only\"$' <<< "$legacy")" == 1 ]]
[[ "$(grep -c -- '--read-only' <<< "$legacy")" == 1 ]]
grep -Fq -- '- "--stateless"' <<< "$legacy"
grep -Fq 'image: "eseries-mcp:local"' <<< "$legacy"

cat > "$temp/writes.yaml" <<'YAML'
allowWrites: true
eseriesConfig:
  data:
    McpAuth:
      issuer: https://idp.example.com/realms/storage
      audience: https://mcp.example.com
    Tls:
      cert_file: /certs/tls.crt
      key_file: /certs/tls.key
extraVolumes:
  - name: mcp-tls
    secret:
      secretName: mcp-server-tls
extraVolumeMounts:
  - name: mcp-tls
    mountPath: /certs
    readOnly: true
YAML

"$helm" lint --strict --kube-version 1.27.0 "$chart" -f "$temp/writes.yaml"
native="$(render -f "$temp/writes.yaml")"
if grep -Eq -- '(^[[:space:]]+- .*--read-only|"helm.sh/hook": test)' <<< "$native"; then
  echo 'An explicit native TLS write install rendered --read-only or the HTTP test hook' >&2
  exit 1
fi
[[ "$(grep -c 'scheme: HTTPS' <<< "$native")" == 2 ]]
grep -Fq 'secretName: mcp-server-tls' <<< "$native"
grep -Fq 'mountPath: /certs' <<< "$native"
rendered_config="$(awk '/eseries.yaml: "/ { gsub(/"/, "", $2); print $2 }' <<< "$native" | base64 -d)"
grep -Fxq 'McpAuth:' <<< "$rendered_config"
grep -Fq 'issuer: https://idp.example.com/realms/storage' <<< "$rendered_config"
grep -Fxq 'Tls:' <<< "$rendered_config"
grep -Fq 'key_file: /certs/tls.key' <<< "$rendered_config"

# TLS can be terminated at a preconfigured Gateway. It does not change the
# HTTP probes or hook on the backend, and the Secret can be managed externally.
edge="$(render --set allowWrites=true --set eseriesConfig.existingSecret=array-config \
  --set httpRoute.enabled=true --set 'httpRoute.parentRefs[0].name=mcp-gateway' \
  --set 'httpRoute.parentRefs[0].sectionName=https' --set 'extraArgs={--port,8080}')"
grep -Fq 'secretName: array-config' <<< "$edge"
grep -Fq 'sectionName: https' <<< "$edge"
grep -Fq '"helm.sh/hook": test' <<< "$edge"
if grep -Eq -- '(^[[:space:]]+- .*--read-only|scheme: HTTPS)' <<< "$edge"; then
  echo 'An externally terminated write install changed the MCP mode or backend HTTP probes' >&2
  exit 1
fi

render -f "$temp/writes.yaml" --set eseriesConfig.data.Tls=null \
  --set ingress.enabled=true --set 'ingress.tls[0].hosts[0]=chart-example.local' \
  --set 'ingress.tls[0].secretName=mcp-server-tls' > /dev/null

secret_tls="$(render -f "$temp/writes.yaml" --set eseriesConfig.existingSecret=array-config \
  --set eseriesConfig.data.Tls.key_file= --set livenessProbe.httpGet.scheme=HTTPS \
  --set readinessProbe.httpGet.scheme=HTTPS)"
[[ "$(grep -c 'scheme: HTTPS' <<< "$secret_tls")" == 2 ]]
grep -Fq 'secretName: array-config' <<< "$secret_tls"
if grep -Fq '"helm.sh/hook": test' <<< "$secret_tls"; then
  echo 'An external native TLS config rendered the HTTP test hook' >&2
  exit 1
fi

reject 'extraArgs cannot disable --read-only' --set 'extraArgs[0]=--read-only=false'
reject 'allowWrites must be a boolean' --set-string allowWrites=false
reject 'write-enabled network exposure with inline configuration requires' --set allowWrites=true --set ingress.enabled=true
reject 'McpAuth requires both issuer and audience' -f "$temp/writes.yaml" --set eseriesConfig.data.McpAuth.audience=
reject 'McpAuth.issuer must use HTTPS' -f "$temp/writes.yaml" --set ingress.enabled=true \
  --set eseriesConfig.data.McpAuth.issuer=http://idp.example.com
reject 'case-sensitive keys' --set eseriesConfig.data.mcpauth.issuer=https://idp.example.com
reject 'Tls requires both cert_file and key_file' -f "$temp/writes.yaml" --set eseriesConfig.data.Tls.key_file=
reject 'HTTP health probes are incompatible' -f "$temp/writes.yaml" --set readinessProbe.httpGet.scheme=HTTP
reject 'listenerSet.tlsSecretName is required' --set listenerSet.enabled=true
