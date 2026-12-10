#!/usr/bin/env bash
# © 2026 NetApp Inc., and its contributors

set -euo pipefail

image="${1:?image reference}"
root="${2:-$(cd "$(dirname "$0")/../.." && pwd)}"

check_notice() {
  local runtime_path="$1" source_path="$2"
  if ! docker run --rm --platform linux/amd64 --pull=never --network none \
      --read-only --user 1000:1000 --entrypoint /busybox/busybox "$image" cat "$runtime_path" \
      | cmp -s "$root/$source_path" -; then
    printf 'Missing, unreadable, or changed runtime notice: %s (%s)\n' "$runtime_path" "$source_path" >&2
    exit 1
  fi
}

check_notice /opt/mcp/LICENSE LICENSE
check_notice /opt/mcp/licenses/mergo/LICENSE third_party/mergo/LICENSE
printf 'Runtime notices match their source files: %s\n' "$image"
