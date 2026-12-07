#!/usr/bin/env bash
set -euo pipefail

helm="${1:?helm}"
source_chart="${2:?chart source}"
version="${3:?image version}"
digest="${4:?verified image digest}"
commit="${5:?source commit}"
package_api='orgs/NetApp/packages/container/charts%2Feseries-mcp'
oci='oci://ghcr.io/netapp/charts'
chart_version="$version"
[[ "$version" != nightly ]] || chart_version=1.0.0-nightly

# New GHCR packages are private by default. Don't push into an existing package
# unless its visibility is confirmed; fail closed on API/permission errors.
anonymous="$(curl --silent --show-error --output /dev/null --write-out '%{http_code}' \
  --get --data-urlencode 'service=ghcr.io' \
  --data-urlencode 'scope=repository:netapp/charts/eseries-mcp:pull' https://ghcr.io/token)"
[[ "$anonymous" == 401 || "$anonymous" == 403 ]] || {
  echo "Expected GHCR to deny anonymous access to the chart namespace (HTTP $anonymous)" >&2
  exit 1
}
package_exists=true
if visibility="$(gh api "$package_api" --jq .visibility 2>&1)"; then
  [[ "$visibility" == private ]] || { echo "Chart package visibility is $visibility, expected private" >&2; exit 1; }
elif [[ "$visibility" == *'(HTTP 404)'* ]]; then
  package_exists=false
else
  printf 'Cannot establish chart package visibility: %s\n' "$visibility" >&2
  exit 1
fi

temp="$(mktemp -d)"
trap 'rm -rf "$temp"' EXIT
mkdir -p "$temp/expected" "$temp/actual"
"$helm" package "$source_chart" --version "$chart_version" --app-version "$version" --destination "$temp"
archive="$temp/eseries-mcp-$chart_version.tgz"
bash "$(dirname "$0")/check-chart.sh" "$helm" "$archive" "$version"
printf '%s' "$GH_TOKEN" | docker login ghcr.io -u "$GITHUB_ACTOR" --password-stdin
[[ "$(docker buildx imagetools inspect "ghcr.io/netapp/eseries-mcp:$version" --format '{{.Manifest.Digest}}')" == "$digest" ]]
printf '%s' "$GH_TOKEN" | "$helm" registry login ghcr.io -u "$GITHUB_ACTOR" --password-stdin

result=''
if [[ "$version" != nightly && "$package_exists" == true ]] &&
  result="$("$helm" pull "$oci/eseries-mcp" --version "$chart_version" --destination "$temp/actual" 2>&1)"; then
  # A retry may verify an existing archive, but never overwrite a release chart.
  printf '%s\n' "$result"
else
  if [[ "$version" != nightly && "$package_exists" == true && "$result" != *': not found'* ]]; then
    printf 'Cannot resolve the existing chart version: %s\n' "$result" >&2
    exit 1
  fi
  "$helm" push "$archive" "$oci"
  "$helm" pull "$oci/eseries-mcp" --version "$chart_version" --destination "$temp/actual"
fi

[[ "$(gh api "$package_api" --jq .visibility)" == private ]]
pulled="$temp/actual/eseries-mcp-$chart_version.tgz"
tar -xf "$archive" -C "$temp/expected"
tar -xf "$pulled" -C "$temp/actual"
diff -r "$temp/expected/eseries-mcp" "$temp/actual/eseries-mcp"
bash "$(dirname "$0")/check-chart.sh" "$helm" "$pulled" "$version"
printf 'Pulled and rendered private chart `%s/eseries-mcp:%s` from `%s` for image `%s` (`%s`).\n' \
  "$oci" "$chart_version" "$commit" "$version" "$digest" >> "$GITHUB_STEP_SUMMARY"
