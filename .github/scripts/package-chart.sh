#!/usr/bin/env bash
# © 2026 NetApp Inc., and its contributors

set -euo pipefail

helm="${1:?helm}"
source_chart="${2:?chart source}"
version="${3:?image version}"
destination="${4:?destination}"
source "$(dirname "$0")/release-targets.sh"
chart_version="$version"
[[ "$version" != nightly ]] || chart_version=1.0.0-nightly

if [[ "${RELEASE_CHANNEL:-private}" == preview ]]; then
  # Stage a copy so both source-chart installs and existing private charts keep
  # their default repository. Published preview charts pull the preview image.
  staging="$(mktemp -d)"
  trap 'rm -rf "$staging"' EXIT
  cp -R "$source_chart" "$staging/eseries-mcp"
  source_chart="$staging/eseries-mcp"
  awk -v repo="$registry" '
    $0 == "  repository: ghcr.io/netapp/eseries-mcp" { $0 = "  repository: " repo; found++ }
    { print }
    END { if (found != 1) exit 1 }
  ' "$source_chart/values.yaml" > "$staging/values.yaml"
  mv "$staging/values.yaml" "$source_chart/values.yaml"
fi

"$helm" package "$source_chart" --version "$chart_version" --app-version "$version" --destination "$destination"
