#!/usr/bin/env bash
# © 2026 NetApp Inc., and its contributors

set -euo pipefail

helm="${1:?helm}"
root="$(cd "$(dirname "$0")/../.." && pwd)"
export RELEASE_CHANNEL=preview
source "$root/.github/scripts/release-targets.sh"
temp="$(mktemp -d)"
trap 'rm -rf "$temp"' EXIT

# Read the actual reader-facing pins, package the chart the same way as the
# release job, and verify both the chart version and its default image offline.
version="$(awk -F: -v image="ESERIES_MCP_IMAGE=$registry" '$1 == image { print $2 }' "$root/docs/install.md")"
[[ "$version" =~ ^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)-preview\.(0|[1-9][0-9]*)$ ]]
awk -v path="$chart_oci/eseries-mcp" -v version="$version" '
  $1 == "helm" && $2 == "install" && $4 == path && $5 == "\\" {
    if (getline && $1 == "--version" && $2 == version && NF == 2) found++
  }
  END { if (found != 1) exit 1 }
' "$root/docs/helm.md"
bash "$root/.github/scripts/package-chart.sh" "$helm" "$root/charts/eseries-mcp" "$version" "$temp"
archive="$temp/eseries-mcp-$version.tgz"
grep -Fxq "version: $version" <<< "$("$helm" show chart "$archive")"
bash "$root/.github/scripts/check-chart.sh" "$helm" "$archive" "$version" "$registry"
