#!/usr/bin/env bash
# © 2026 NetApp Inc., and its contributors

# Shared by the registry scripts, with no side effects on the packages.
case "${RELEASE_CHANNEL:-private}" in
  private)
    registry=ghcr.io/netapp/eseries-mcp
    chart_repo=netapp/charts
    chart_package='charts%2Feseries-mcp'
    ;;
  preview)
    registry=ghcr.io/netapp/eseries-mcp-preview
    chart_repo=netapp/preview/charts
    chart_package='preview%2Fcharts%2Feseries-mcp'
    ;;
  *) echo "Unknown release channel: $RELEASE_CHANNEL" >&2; exit 1 ;;
esac
chart_oci="oci://ghcr.io/$chart_repo"
