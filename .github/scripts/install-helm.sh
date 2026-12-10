#!/usr/bin/env bash
# © 2026 NetApp Inc., and its contributors

set -euo pipefail

temp="$(mktemp -d)"
trap 'rm -rf "$temp"' EXIT
curl --fail --silent --show-error --output "$temp/helm.tgz" \
  https://get.helm.sh/helm-v3.22.2-linux-amd64.tar.gz
(
  cd "$temp"
  echo "ceb5ab7ba9f8e973a79c23fe68b5932dbf4f943cb2de0679aaf54e68794a9ffd  helm.tgz" | sha256sum -c
  tar -xzf helm.tgz
  install linux-amd64/helm "${1:?Helm output path}"
)
