#!/usr/bin/env bash
# © 2026 NetApp Inc., and its contributors

set -euo pipefail

helm="${1:?helm}"
source_chart="${2:?chart source}"
version="${3:?image version}"
digest="${4:?verified image digest}"
commit="${5:?source commit}"
source "$(dirname "$0")/release-targets.sh"
package_api="orgs/NetApp/packages/container/$chart_package"
chart_version="$version"
[[ "$version" != nightly ]] || chart_version=1.0.0-nightly

# The original chart namespace stays private. A dedicated preview package may
# be private at bootstrap or public after maintainers change its visibility.
accept_visibility() {
  [[ "$1" == private || ( "${RELEASE_CHANNEL:-private}" == preview && "$1" == public ) ]]
}
anonymous="$(curl -q --silent --show-error --output /dev/null --write-out '%{http_code}' \
  --get --data-urlencode 'service=ghcr.io' \
  --data-urlencode "scope=repository:$chart_repo/eseries-mcp:pull" https://ghcr.io/token)"
if [[ "${RELEASE_CHANNEL:-private}" == private ]]; then
  [[ "$anonymous" == 401 || "$anonymous" == 403 ]] || {
    echo "Expected GHCR to deny anonymous access to the chart namespace (HTTP $anonymous)" >&2
    exit 1
  }
fi
package_exists=true
if visibility="$(gh api "$package_api" --jq .visibility 2>&1)"; then
  accept_visibility "$visibility" || { echo "Unexpected chart package visibility: $visibility" >&2; exit 1; }
elif [[ "$visibility" == *'(HTTP 404)'* && ( "$anonymous" == 401 || "$anonymous" == 403 ) ]]; then
  package_exists=false
else
  printf 'Cannot establish chart package visibility: %s\n' "$visibility" >&2
  exit 1
fi

temp="$(mktemp -d)"
trap 'rm -rf "$temp"' EXIT
mkdir -p "$temp/expected" "$temp/actual"
bash "$(dirname "$0")/package-chart.sh" "$helm" "$source_chart" "$version" "$temp"
archive="$temp/eseries-mcp-$chart_version.tgz"
mode=secure
if [[ "${RELEASE_CHANNEL:-private}" == private ]] && ! grep -q '^allowWrites:' "$source_chart/values.yaml"; then
  # Older private releases can still be checked without expecting new defaults.
  mode=legacy
fi
bash "$(dirname "$0")/check-chart.sh" "$helm" "$archive" "$version" "$registry" "$mode"
printf '%s' "$GH_TOKEN" | docker login ghcr.io -u "$GITHUB_ACTOR" --password-stdin
[[ "$(docker buildx imagetools inspect "$registry:$version" --format '{{.Manifest.Digest}}')" == "$digest" ]]
printf '%s' "$GH_TOKEN" | "$helm" registry login ghcr.io -u "$GITHUB_ACTOR" --password-stdin

result=''
if [[ "$version" != nightly && "$package_exists" == true ]] &&
  result="$("$helm" pull "$chart_oci/eseries-mcp" --version "$chart_version" --destination "$temp/actual" 2>&1)"; then
  # A retry may verify an existing archive, but never overwrite a release chart.
  :
else
  if [[ "$version" != nightly && "$package_exists" == true && "$result" != *': not found'* ]]; then
    printf 'Cannot resolve the existing chart version: %s\n' "$result" >&2
    exit 1
  fi
  "$helm" push "$archive" "$chart_oci"
  result="$("$helm" pull "$chart_oci/eseries-mcp" --version "$chart_version" --destination "$temp/actual" 2>&1)" || {
    printf '%s\n' "$result" >&2
    exit 1
  }
fi
printf '%s\n' "$result"
chart_digest="$(awk '/^Digest: / { print $2 }' <<< "$result")"
[[ "$chart_digest" =~ ^sha256:[a-f0-9]{64}$ ]]

visibility="$(gh api "$package_api" --jq .visibility)"
accept_visibility "$visibility"
pulled="$temp/actual/eseries-mcp-$chart_version.tgz"
tar -xf "$archive" -C "$temp/expected"
tar -xf "$pulled" -C "$temp/actual"
diff -r "$temp/expected/eseries-mcp" "$temp/actual/eseries-mcp"
bash "$(dirname "$0")/check-chart.sh" "$helm" "$pulled" "$version" "$registry" "$mode"
printf 'Pulled and rendered chart `%s/eseries-mcp:%s` (`%s`, %s) from `%s` for image `%s:%s` (`%s`).\n' \
  "$chart_oci" "$chart_version" "$chart_digest" "$visibility" "$commit" "$registry" "$version" "$digest" >> "$GITHUB_STEP_SUMMARY"
