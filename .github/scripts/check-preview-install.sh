#!/usr/bin/env bash
# © 2026 NetApp Inc., and its contributors

set -euo pipefail

helm="${1:?helm}"
root="$(cd "$(dirname "$0")/../.." && pwd)"
export RELEASE_CHANNEL=preview
source "$root/.github/scripts/release-targets.sh"
temp="$(mktemp -d)"
trap 'rm -rf "$temp"' EXIT

# Exercise the optional preview packaging path offline without depending on
# the public install guides, which now point to the standard release packages.
version=0.0.0-preview.1
bash "$root/.github/scripts/package-chart.sh" "$helm" "$root/charts/eseries-mcp" "$version" "$temp"
archive="$temp/eseries-mcp-$version.tgz"
grep -Fxq "version: $version" <<< "$("$helm" show chart "$archive")"
bash "$root/.github/scripts/check-chart.sh" "$helm" "$archive" "$version" "$registry"
