# Integration Tests

## Offline Tests

From `integration/`, run the mock tests without contacting an array:

```bash
CHECK_TOOLS=0 go test ./...
```

The live test is skipped unless `CHECK_TOOLS=1`. It uses direct MCP calls, not an LLM. Before writing, it checks that MCP and the direct SANtricity verifier see the same storage system WWN. It creates and deletes one randomly named `mcptest_` host, verifies both changes through SANtricity, and attempts to clean up only that host if a step fails.

## Live Smoke Test

### Prerequisites

- A dedicated non-production E-Series or EF-Series array. Both the verifier and the MCP server must be able to reach it.
- A usable [poller configuration](../../docs/prepare-eseries.md#configuration-file) with the controller address, an E-Series collector, and array credentials that support the test. Save it as untracked `integration/test/eseries.yaml` or set `ESERIES_TEST_CONFIG` to an absolute path. The verifier uses the poller's inline, file, or script credentials to discover the system ID. Relative credential paths must resolve from the Go test package's working directory (`integration/test`) and from the MCP server's working directory if the same config is used by both.
- A running [MCP server](../../docs/install.md#mcp-client-integration) configured for the same array with write tools enabled and a SANtricity role that can create and delete hosts. Set `MCP_URL` if it does not listen at `http://127.0.0.1:8083`. For HTTPS, the runner must trust the server certificate.
- `ESERIES_TEST_SYSTEM` set to the exact poller name in the config.
- If MCP requires [OAuth](../../docs/mcp-oauth.md), set `ESERIES_TEST_MCP_BEARER` to an access token from your OIDC provider. This is separate from the SANtricity credentials in the poller.

### Running

From the repository root:

```bash
just ci-preflight  # validates local config; makes no network connections
just ci
```

Both recipes set `CHECK_TOOLS=1` and fail if required config, poller, credential settings, or URL syntax is missing or invalid. Preflight does not contact the server or array, read credential files, or run credential scripts. Only `just ci` runs the live test. Neither command modifies Go module files.

## GitHub Actions

Pull requests targeting `main` or `release/**` and pushes to those branches run `just checks` and build the `linux/amd64` image. The Image workflow uploads that image as the `eseries-mcp-image` artifact for 14 days. The build does not contact an array.

There is no shared E-Series lab, so live smoke stays manual. For a change that affects array behavior, ask someone with a non-production array to smoke the pull request artifact before merge and record the result on the pull request. If nobody has hardware, record that smoke was not run so reviewers know what remains unverified. Docs, CI, and other changes that do not affect array behavior do not need a live run.

### Smoke a pull request image

From the pull request's latest successful Image workflow run, download and extract `eseries-mcp-image`. Use a clean checkout of this repository, with the upstream repository as `origin`. Set the pull request number and paths for your test below. GitHub builds the pull request's test merge commit, so use that commit for the verifier. If the merge commit has changed since the run, download the artifact for the new commit before testing.

```bash
pr=123
artifact_dir=/absolute/path/to/extracted/eseries-mcp-image
export ESERIES_TEST_CONFIG=/absolute/path/to/eseries.yaml
export ESERIES_TEST_SYSTEM=array1
```

Use inline `username` and `password` unless the required credential files or scripts are also available inside the container. If the MCP endpoint requires [OAuth](../../docs/mcp-oauth.md), export `ESERIES_TEST_MCP_BEARER` before running the commands below. This example uses HTTP on loopback; for native MCP TLS, follow [Serving over HTTPS](../../docs/prepare-eseries.md#serving-over-https-tls) and use the local test instructions above with an HTTPS `MCP_URL`.

From the repository root, using Bash or Zsh:

```bash
(
  set -eu
  commit=$(sed -n 's/^commit=//p' "$artifact_dir/image-tag.txt")
  image_id=$(sed -n 's/^image_id=//p' "$artifact_dir/image-tag.txt")
  export ESERIES_TEST_MCP_VERSION
  ESERIES_TEST_MCP_VERSION=$(sed -n 's/^version=//p' "$artifact_dir/image-tag.txt")
  git fetch origin "refs/pull/$pr/merge"
  if [ "$(git rev-parse FETCH_HEAD)" != "$commit" ]; then
    echo "The artifact does not match the current PR merge commit." >&2
    exit 1
  fi
  git switch --detach "$commit"
  docker load --input "$artifact_dir/image.tar"
  metadata=$(docker run --rm --platform linux/amd64 --pull=never --network none "$image_id" --version)
  case "$metadata" in
    "eseries-mcp version $ESERIES_TEST_MCP_VERSION (commit $commit)"*) ;;
    *) echo "Loaded image metadata does not match the artifact." >&2; exit 1 ;;
  esac

  container=$(docker run --rm -d --platform linux/amd64 --pull=never \
    -p 127.0.0.1::8083 \
    --mount "type=bind,source=$ESERIES_TEST_CONFIG,target=/opt/mcp/eseries.yaml,readonly" \
    "$image_id" start --host 0.0.0.0 --port 8083)
  trap 'docker rm -f "$container" >/dev/null 2>&1 || true' EXIT
  MCP_URL="http://$(docker port "$container" 8083/tcp)"
  export MCP_URL
  just ci-preflight
  for attempt in {1..20}; do
    if curl --fail --silent --max-time 2 "$MCP_URL/health" >/dev/null; then
      break
    fi
    if [ "$attempt" -eq 20 ]; then
      echo "The smoke container did not become ready." >&2
      exit 1
    fi
    sleep 1
  done
  just ci
)
```

Post the Actions run link, array model and SANtricity OS version, and test result on the pull request.

### Publishing

The [Image workflow](https://github.com/NetApp/eseries-mcp/actions/workflows/image.yml)
archives the PR/push image only after starting it without network or storage
access. This is a startup check, not a substitute for the live-array smoke
above. The daily schedule builds and verifies `nightly` from `main`; the
schedule never publishes a stable version, a chart, or docs.

Run the workflow manually to choose any of the following options. They are off
by default. Registry writes run from `main` or a `release/**` branch and are
serialized across refs.

- `publish_image` pushes `ghcr.io/netapp/eseries-mcp:<version>`. The
  publishing run must pull the candidate back from GHCR, match its digest,
  binary version, and source revision, and pass the offline startup check.
  Versioned tags other than `nightly` are not overwritten.
- `overwrite_latest` is the explicit promotion switch for a stable `X.Y.Z`
  version. `latest` is reserved and cannot be entered as the version. The
  workflow copies the exact verified manifest to `latest` and refuses to
  roll back a newer stable version on a retry.
- `existing_digest` verifies an existing `version` tag against its `sha256:…`
  digest without a rebuild or image write. Use it alone for a read-only
  recheck, or with an explicit promotion, chart, or docs option to continue
  a release. Leave `publish_image` off in this mode.
- `publish_chart` requires a verified image in the same run. It packages the
  official chart at that image's source commit, pushes to
  `oci://ghcr.io/netapp/charts/eseries-mcp`, and pulls and renders the chart.
  The chart version is `1.0.0-nightly` for `nightly`, otherwise the supplied
  Docker-compatible SemVer. If package access is denied, check that the
  private chart has granted Actions access to `NetApp/eseries-mcp`.
- `publish_docs` builds a versioned site from the selected source and uploads
  it as a private Actions artifact. There is no `gh-pages` push or Pages
  deployment. See [Release Notes](../../docs/release-notes.md#versioned-documentation)
  for how to view it.

If nightly publication fails, dispatch a fresh `nightly` run from `main`:
a re-run of an old workflow cannot replace a newer nightly. Once a stable
release is verified, record its source tag and image digest in GitHub Releases.
