#!/usr/bin/env bash
set -euo pipefail

helm="${1:?helm}"
chart="${2:?chart}"
version="${3:?expected app version}"
expected_image="ghcr.io/netapp/eseries-mcp:$version"

"$helm" lint --strict --kube-version 1.27.0 "$chart"
deployment="$("$helm" template eseries-mcp "$chart" --kube-version 1.27.0 \
  --show-only templates/deployment.yaml)"
grep -Fq "image: \"$expected_image\"" <<< "$deployment"
grep -Fq 'enableServiceLinks: false' <<< "$deployment"
grep -Fq 'mountPath: /opt/mcp/eseries.yaml' <<< "$deployment"
grep -Fq 'path: /health' <<< "$deployment"

deployment="$("$helm" template eseries-mcp "$chart" --kube-version 1.27.0 \
  --show-only templates/deployment.yaml --set service.port=8083 \
  --set eseriesConfig.existingSecret=array-config --set-string image.tag=override \
  --set 'imagePullSecrets[0].name=registry-login')"
grep -Fq 'image: "ghcr.io/netapp/eseries-mcp:override"' <<< "$deployment"
grep -Fq 'containerPort: 8083' <<< "$deployment"
grep -Fq 'secretName: array-config' <<< "$deployment"
grep -Fq 'name: registry-login' <<< "$deployment"
