#!/usr/bin/env bash
# © 2026 NetApp Inc., and its contributors

set -euo pipefail

source "$(dirname "$0")/release-targets.sh"

manifest_digest() {
  docker buildx imagetools inspect "$1" --format '{{.Manifest.Digest}}'
}

require_digest() {
  [[ "$1" =~ ^sha256:[a-f0-9]{64}$ ]]
}

pull_candidate() {
  local digest="$1" version="$2" pull_log
  require_digest "$digest"
  # Pull by tag and check what GHCR actually returned, then run that digest.
  pull_log="$(docker pull --platform linux/amd64 "$registry:$version")"
  printf '%s\n' "$pull_log" >&2
  [[ "$(awk '/^Digest: / {print $2}' <<< "$pull_log")" == "$digest" ]]
}

case "${1:?operation}" in
  push)
    version="${2:?version}"
    local_image="${3:?local image}"
    image_id="${4:?image ID}"
    target="$registry:$version"
    [[ "$version" != latest ]]
    [[ "$(docker image inspect --format '{{.Id}}' "$local_image")" == "$image_id" ]]
    if [[ "$version" != nightly ]]; then
      # Never rebuild over an existing version. A retry of the same artifact
      # may reuse it; otherwise use the existing_digest verification path.
      if result="$(manifest_digest "$target" 2>&1)"; then
        pull_candidate "$result" "$version"
        [[ "$(docker image inspect --format '{{.Id}}' "$registry@$result")" == "$image_id" ]] || {
          echo "Version $version already exists with a different image; use existing_digest to verify it" >&2
          exit 1
        }
        echo "digest=$result" >> "$GITHUB_OUTPUT"
        exit 0
      fi
      if [[ "$result" != "ERROR: $target: not found" ]]; then
        # GHCR can deny a manifest lookup before the preview package's first
        # push. Confirm that package metadata also reports it missing. A
        # private package hidden from this token cannot grant it push access.
        if [[ "${RELEASE_CHANNEL:-private}" != preview || "$result" != $'error from registry: denied\ndenied' ]]; then
          printf '%s\n' "$result" >&2
          exit 1
        fi
        package_api="orgs/NetApp/packages/container/${registry##*/}"
        if metadata="$(gh api "$package_api" --jq .name 2>&1)"; then
          printf 'Cannot resolve %s in existing package %s; refusing to push.\n' "$target" "$metadata" >&2
          exit 1
        elif [[ "$metadata" != *'(HTTP 404)'* ]]; then
          printf 'Cannot establish whether the preview image package exists: %s\n' "$metadata" >&2
          exit 1
        fi
        printf 'Preview image package not found; attempting first publish of %s.\n' "$target"
      fi
    fi
    push_log="$(docker tag "$local_image" "$target" && docker push "$target")"
    printf '%s\n' "$push_log"
    digest="$(awk '/ digest: sha256:/ {print $3}' <<< "$push_log")"
    require_digest "$digest"
    echo "digest=$digest" >> "$GITHUB_OUTPUT"
    ;;
  verify)
    version="${2:?version}"
    digest="${3:?digest}"
    expected_commit="${4:-}"
    image_id="${5:-}"
    pull_candidate "$digest" "$version"
    image="$registry@$digest"
    if [[ -n "$image_id" ]]; then
      [[ "$(docker image inspect --format '{{.Id}}' "$image")" == "$image_id" ]]
    fi
    commit="$(docker image inspect --format '{{index .Config.Labels "org.opencontainers.image.revision"}}' "$image")"
    [[ "$commit" =~ ^[a-f0-9]{40}$ && ( -z "$expected_commit" || "$commit" == "$expected_commit" ) ]]
    [[ "$(docker image inspect --format '{{index .Config.Labels "org.opencontainers.image.version"}}' "$image")" == "$version" ]]
    bash "$(dirname "$0")/smoke-image.sh" "$image" "$version" "$commit"
    {
      echo "digest=$digest"
      echo "commit=$commit"
    } >> "$GITHUB_OUTPUT"
    printf 'Verified `%s:%s` → `%s` (source `%s`).\n' "$registry" "$version" "$digest" "$commit" >> "$GITHUB_STEP_SUMMARY"
    ;;
  promote)
    version="${2:?version}"
    digest="${3:?digest}"
    require_digest "$digest"
    stable='^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$'
    [[ "$version" =~ $stable ]]
    [[ "$(manifest_digest "$registry:$version")" == "$digest" ]]
    if current="$(manifest_digest "$registry:latest" 2>&1)"; then
      require_digest "$current"
      if [[ "$current" == "$digest" ]]; then
        echo "latest already points to $digest"
        exit 0
      fi
      docker pull --platform linux/amd64 "$registry@$current"
      current_version="$(docker image inspect --format '{{index .Config.Labels "org.opencontainers.image.version"}}' "$registry@$current")"
      # A queued or retried old dispatch must not roll back a newer stable.
      if [[ ! "$current_version" =~ $stable || "$current_version" == "$version" ||
        "$(printf '%s\n%s\n' "$current_version" "$version" | sort -V | tail -n 1)" != "$version" ]]; then
        echo "Refusing to replace latest ($current_version, $current) with $version ($digest)" >&2
        exit 1
      fi
    elif [[ "$current" != "ERROR: $registry:latest: not found" ]]; then
      printf '%s\n' "$current" >&2
      exit 1
    fi
    # Copy the registry manifest as-is; don't wrap it in a new index.
    docker buildx imagetools create --prefer-index=false --tag "$registry:latest" "$registry@$digest"
    [[ "$(manifest_digest "$registry:latest")" == "$digest" ]]
    printf 'Promoted `%s:latest` to verified digest `%s`.\n' "$registry" "$digest" >> "$GITHUB_STEP_SUMMARY"
    ;;
  *) exit 2 ;;
esac
