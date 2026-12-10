#!/usr/bin/env bash
# © 2026 NetApp Inc., and its contributors

set -euo pipefail

image="${1:?image reference}"
version="${2:?version}"
commit="${3:?commit}"

metadata="$(docker run --rm --platform linux/amd64 --pull=never --network none "$image" --version)"
if [[ "$metadata" != "eseries-mcp version $version (commit $commit) (build date "*' linux/amd64' ]]; then
  printf 'Unexpected image identity: %s\n' "$metadata" >&2
  exit 1
fi

temp="$(mktemp -d)"
container=""
cleanup() {
  if [[ -n "$container" ]]; then
    docker rm -f "$container" >/dev/null 2>&1 || true
  fi
  rm -rf "$temp"
}
trap cleanup EXIT
printf 'Pollers: {}\n' > "$temp/eseries.yaml"
chmod 644 "$temp/eseries.yaml"
container="$(docker run -d --platform linux/amd64 --pull=never --network none \
  --read-only --user 1000:1000 \
  --mount "type=bind,source=$temp/eseries.yaml,target=/opt/mcp/eseries.yaml,readonly" \
  "$image" start --host 127.0.0.1 --port 8083 --read-only)"

# The distroless debug image includes BusyBox. Probe inside its isolated
# network namespace, so neither the server nor the probe can reach an array.
for _ in {1..20}; do
  if [[ "$(docker exec "$container" /busybox/busybox wget -q -T 2 -O - \
    http://127.0.0.1:8083/health 2>/dev/null)" == OK ]]; then
    printf 'Healthy offline: %s\n' "$metadata"
    exit 0
  fi
  [[ "$(docker inspect --format '{{.State.Running}}' "$container")" == true ]] || break
  sleep 1
done
docker logs "$container" >&2
echo 'Image failed its offline /health check' >&2
exit 1
