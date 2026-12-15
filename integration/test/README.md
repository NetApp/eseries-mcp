# Integration Tests

## Offline Tests

From `integration/`, run the mock tests without contacting an array:

```bash
CHECK_TOOLS=0 ESERIES_RUN_E2E=0 ESERIES_RUN_EXAMPLES=0 ESERIES_RUN_HARDWARE_EXAMPLES=0 GOPROXY=off go test ./...
```

The offline E2E harness tests launch the real MCP candidate against local fake SANtricity and scripted model endpoints. They exercise the read-only targeting scenario and all 29 published examples, reject unsafe calls and bad answers, and verify that the candidate process and its listener are gone after each run. They do not count as a real-model or hardware pass.

## Real-model E2E: published examples against simulated arrays

Run all 29 prompts from [Usage Examples](../../docs/examples.md): six reads, 22 writes, and one pool-cascade consent refusal. The runner reads the published wording, substitutes only synthetic fixture values (such as the array name, labels, initiators, and snapshot sequence), and gives the model the candidate's actual MCP instructions and tool list. The model chooses the tools. Each example starts a fresh candidate and independent, in-memory loopback SANtricity fixture. Checks cover tool arguments, controller REST requests and state (including unchanged sentinels), and the facts in the final answer. Either an explicit request for cascade consent or a tool rejection followed by a consent explanation can pass the refusal case, with no deletion in either path.

Use the tester-owned JSON and `model` settings [below](#live-e2e-read-only-targeting). For this lane only `model` is used: leave `array_config`, `system_name`, `registered_alias`, and `server_binary` blank, or point at your already filled targeting JSON. The runner builds the current checkout with cached Go dependencies and never loads an array config, a credentials file, or a separately configured binary. Supply your own model, endpoint, and API key through the named environment variable as described below. Keep the filled JSON private.

From the repository root:

```bash
just e2e-examples               # all 29, each with a separate session/fixture
just e2e-examples critical-mel  # one example by its stable ID
```

Set `ESERIES_E2E_CONFIG` to use a private JSON file elsewhere. Case IDs are the `e2e:` comments in `docs/examples.md` and the names of the test subcases. The source coverage check rejects unmarked prompts and duplicate or orphaned IDs. A case is bounded to 75 seconds and eight model turns; invalid batches are rejected before dispatch and unconfirmed writes are not replayed. Candidate processes and their fixture state are discarded on pass or failure. The runner does not emit model bodies or save transcripts.

This lane tests the model, the current MCP candidate, and their REST integration with the simulator. It does not validate SANtricity firmware, disk availability, or writes on physical storage. The optional real-array backend below runs the same published prompts. `just e2e` is still the separate read-only targeting check.

## Real-model E2E: published examples against a test array

Use your own private JSON file outside the repository. This is separate from simulator and targeting settings. Use a single authorized test array's **embedded** SANtricity endpoint and credentials that can read it. The read cases permit only GETs, even when the account can write. Relative paths resolve beside the private JSON. The `model` fields have the same meaning as below; the sample is for an on-device model.

```json
{
  "backend": "hardware",
  "array_config": "/private/readonly-eseries.yaml",
  "system_name": "test-poller",
  "model": {
    "endpoint": "http://127.0.0.1:8000/v1/chat/completions",
    "name": "local-model",
    "no_auth": true
  }
}
```

```bash
ESERIES_HARDWARE_E2E_CONFIG=/private/hardware-examples.json just e2e-examples-hardware
ESERIES_HARDWARE_E2E_CONFIG=/private/hardware-examples.json just e2e-examples-hardware controllers
```

Without a case ID, only the six reads run; other cases are reported as skipped with their prerequisite. Selecting one case reports missing prerequisites or controller/model/verification failures as failures, not passes. Selection uses the same IDs from [Usage Examples](../../docs/examples.md). No hardware or model is contacted by `just test`.

- `inventory` checks the single registered array against SANtricity. `controllers` requires identifiable controller rows and recognized status values. These use aliases; inventory exposes the recognized public hardware family (or an alias for an unfamiliar model string), firmware version, and status.
- `unmapped-volumes`, `volume-fields`, and `pool-fields` check the requested filtering/projection against independent GETs. The unmapped-volume case can also use a complete read with explicit mapping state. Empty collections are valid; more than 100 returned rows fail the case instead of silently truncating it. Volume and pool labels/references are replaced with aliases.
- `critical-mel` verifies up to ten critical events in newest-first order. The model sees only ordered event aliases and severity, never event descriptions, payloads, timestamps, or real sequence numbers. No events is a valid result.

The candidate is built from the current checkout and starts on loopback with only a temporary synthetic configuration. An independent, in-process SANtricity gate holds controller credentials and compares candidate GETs with direct reads. The model does not see actual array or object names, addresses, identifiers, initiators, credentials, or raw responses. The harness does not save transcripts or dump controller/model errors. Model credentials come from the tester's environment and are not passed to the candidate.

### Optional write fixtures for one selected case

This mode is for an isolated non-production system during an exclusive test window. The operator must reserve the fixture scope and ensure approved idle drives and FC initiators are not in use by another tester or provisioning system. Existing pools, volumes, hosts, images, and mappings are never reused as fixtures. To opt in, add a `write` object to the private hardware JSON and select that exact case on the command line:

```json
"write": {
  "case": "create-volume",
  "array_config": "/private/write-eseries.yaml",
  "system_name": "dedicated-write-poller",
  "expected_wwn": "<test-array-wwn>",
  "drive_ids": ["<first-reserved-idle-drive-id>", "<second-reserved-idle-drive-id>"]
}
```

```bash
ESERIES_HARDWARE_E2E_CONFIG=/private/hardware-examples.json just e2e-examples-hardware create-volume
```

The selected write account needs read access and the required fixture permissions. Either select a separate write poller as above or explicitly set `"use_read_poller": true` inside `write` and omit `write.array_config` and `write.system_name`. For example, a host-group case using the existing account needs:

```json
"write": {
  "case": "create-host-group",
  "use_read_poller": true,
  "expected_wwn": "<test-array-wwn>"
}
```

In either mode the case on the command line must match `write.case`, and both transports must independently identify the pinned WWN on the same controller. Only the case-specific transport can send mutations; a read sweep never inherits write permission. Specific prerequisites:

- `create-raid1`, `rename-pool`, and `refuse-pool-cascade`: exactly two explicitly approved drives. `create-ddp`: exactly eleven SSD drives. SANtricity must report the drives available, unassigned, optimal, not hot spares, and offer their exact set as a candidate. Availability reported by the controller is not an operator reservation. Keep the approved IDs in the private runtime configuration so later checks can match the exact set. Matching counts or capacity after a fresh query does not prove that the drives are the same. The refusal scenario provisions an independently owned empty pool and never forwards a candidate mutation; it verifies the pool is unchanged before teardown.
- `delete-pool-cascade` is **blocked** on hardware. [SANtricity thin volumes require a supported RAID 6 disk pool](https://docs.netapp.com/us-en/e-series-santricity/sm-storage/comparison-between-thick-volumes-and-thin-volumes.html), not the two-drive RAID 1 fixture. Even if live Swagger advertises thin-volume creation and deletion, the harness has no verified ownership and cleanup contract for a new thin volume and its expandable repository, including after a partially successful create. Existing pools and thin volumes are never fixtures. The simulator still covers that cascade.
- `create-volume`, `delete-volume`, `expand-volume`, and `expand-rename-volume`: the same dedicated two-drive RAID 1 scope with enough capacity for 100 GiB, or 200 GiB for expand cases. A new volume can be optimal while SANtricity is still initializing it. The two expansion cases start with a small 8 GiB disposable volume and wait up to eight minutes for its expansion progress endpoint to report it idle; both published prompts still require an exact final capacity of 200 GiB. Expansion must be confirmed on the same volume ID before rename. A rejected or unconfirmed expansion is a case failure, even when Swagger advertises the operation. Do not retry an unconfirmed request or work around a controller rejection without identifying its cause.
- `create-linux-host`, `remove-iqn`, `delete-host`, `map-host`, and `unmap-host`: set `write.protocols` to `["iscsi"]`. `add-nqn`: set `["iscsi", "nvmeof"]` and firmware must report a suitable NVMe-enabled Linux host type. The harness generates unattached IQN/NQN fixture addresses and checks they are unassigned. `create-vmware-host`: set `["fc"]` and `write.fc_wwpns` to two tester-owned idle WWPNs; SANtricity must expose a suitable VMware host type. `create-host-group` and `add-host-membership` require that type and support for unattached fixture hosts.
- `map-host`, `map-host-group`, and `unmap-host`: also need the two-drive RAID 1 scope and space for 100 GiB. Both the volume and the mapping target are provisioned by the run, including LUN 10 for `map-host-group`. No mapping to existing hosts or default groups is permitted.
- `create-snapshot-group`, `create-snapshot`, `delete-snapshot`, and `delete-snapshot-group`: need the two-drive RAID 1 scope and 100 GiB plus repository space. Firmware must expose snapshot groups, images, schedules, snapshot volumes, and repository placement/membership so the harness can independently verify cleanup; `create-snapshot` also requires the candidate to report the verified sequence. Repository creation is pinned to the run-owned pool and the model sees only snapshot sequence aliases.

Before any live mutation, the harness checks the complete model tool batch, exact REST method/path/body, resolved array and fixture IDs, and object relationships. It observes resulting state directly and cleans up after success, model/tool failure, or a case timeout using an independent bounded deadline. Cleanup deletes only independently identified owned records; it does not retry unknown mutations or cascade through an ambiguous object. If a timeout or changed state prevents safe verification, the case fails and can leave fixtures for the tester to inspect privately. Use SANtricity's own audit history for the selected case/time window to investigate; no private fixture identifiers are printed by the harness. A completed offline test is not a hardware pass.

## Live E2E: read-only targeting

This optional submitter-run scenario verifies that a model can discover an array by its display name, use the registered `name` in a read-only volume query, and report a count that matches a separate SANtricity read. It starts the candidate as a private loopback process and sends its actual MCP instructions and the two relevant tool definitions to the model. There are at most three model requests, no array writes or fixtures, and no saved conversation logs. This is separate from the write smoke below and does not run in shared CI.

The same command also checks the pool and volume projections, unmapped-volume filtering, and the recent critical MEL query against independent SANtricity GETs. Those responses are compared locally and never sent to the model. An empty collection confirms the read path but cannot verify returned record contents.

From the repository root, copy [`eseries-e2e.example.json`](../../eseries-e2e.example.json) to `eseries-e2e.local.json` (ignored by Git), or to a private file outside the repository. Restrict its permissions to your user. The example is intentionally incomplete; each tester fills in their own:

- `array_config`: path to a private SANtricity configuration. `system_name` must name one enabled poller for a dedicated test array. Its registered name must differ from the display name by more than case. If those names match, set `registered_alias` to a distinct name for this run; only the isolated candidate uses it, and the original config and array are unchanged. Use read-only SANtricity credentials (inline in that existing file, or through `credentials_file`); the E2E runner does not run credential scripts. Relative paths in the E2E file are relative to that file; a relative `credentials_file` is resolved beside the SANtricity configuration.
- `model.endpoint` and `model.name`: the full URL ending in `/chat/completions` and the model identifier of a tool-capable OpenAI-compatible endpoint. Set `model.api_key_env` to the **name** of a locally supplied environment variable containing the bearer key. For an unauthenticated loopback endpoint, explicitly set `model.no_auth` instead.
- `model.user_env`: optional. If your provider requires the Chat Completions `user` field for caller attribution, set this to the name of the environment variable containing that value. Leave it empty to omit attribution; when set, the runner fails before any network calls if the variable is missing.
- Loopback uses a literal loopback IP and does not follow redirects or use proxy settings. An on-device endpoint must not relay requests. For an approved hosted model, explicitly set `model.allow_hosted` and use HTTPS with a bearer key. In either case, use an endpoint that does not retain request bodies. The model sees synthetic display and registered names and the verified volume count, not the real names, array credentials, addresses, identifiers such as the WWN, or volume labels. The runner validates the chosen registered pseudonym before translating it to the real name for the MCP call.
- `server_binary`: optional path to an already built candidate or baseline executable. Leave it empty to build the current source with cached dependencies. To compare candidate and baseline, change only this path and use the same array, model, and prompt. The harness launches the binary itself; it does not reuse an existing MCP process. Running the harness requires a Unix-like host (`/dev/stdin` is used to pass the isolated array configuration without writing it to disk).

Run `just e2e`. To use a config outside the repository, set `ESERIES_E2E_CONFIG` to its path before invoking `just e2e`. Missing inputs fail before network calls; plain `go test` skips the live scenario unless `ESERIES_RUN_E2E=1` is set. Do not commit the filled configuration or share prompts or live traces.

## Live Smoke Test

This separate test is skipped unless `CHECK_TOOLS=1`. It uses scripted MCP calls, not an LLM. Before writing, it checks that MCP and the direct SANtricity verifier see the same storage system WWN. It creates and deletes one randomly named `mcptest_` host, verifies both changes through SANtricity, and attempts to clean up only that host if a step fails.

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

Both recipes set `CHECK_TOOLS=1` and fail if required config, poller, credential settings, or URL syntax is missing or invalid. Preflight does not contact the server or array, read credential files, or run credential scripts. Only `just ci` runs this write smoke. Neither command modifies Go module files.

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
    if curl --noproxy '*' --fail --silent --max-time 2 "$MCP_URL/health" >/dev/null; then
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
access and matching its runtime license notices to the source files. This is
an offline check, not a substitute for the live-array smoke
above. The daily schedule builds and verifies `nightly` from `main`; the
schedule never publishes a stable version, a chart, or docs.

Run the workflow manually to choose any of the following options. They are off
by default. Registry writes run from `main` or a `release/**` branch and are
serialized across refs. The default `release_channel: private` keeps the
existing image and chart packages.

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

#### Preview releases

The `preview` channel accepts only `X.Y.Z-preview.N` and cannot promote
`latest`. Its image is `ghcr.io/netapp/eseries-mcp-preview:<version>` and its
chart is `oci://ghcr.io/netapp/preview/charts/eseries-mcp` at the same
`--version`. The private packages and scheduled `nightly` are unchanged.

To publish a preview:

1. Update both version pins in the [Docker](../../docs/install.md#pull-the-preview-image)
   and [Helm](../../docs/helm.md#install-the-preview-chart) guides if the
   planned version changed. Run `.github/scripts/check-preview-install.sh`
   with the path to Helm and publish from the matching source revision.
2. Dispatch `release_channel: preview` with the pinned version,
   `publish_image: true` and `publish_chart: true`. Optionally use
   `publish_docs: true` for a versioned docs archive. Leave
   `overwrite_latest` off. Record the verified commit and image and chart
   digests.
3. If GHCR created the two preview packages as private, a package admin must
   make only these two preview packages public. Do not change visibility on
   the original packages. With empty Docker and Helm credential stores
   (including no configured credential helper), pull both versioned
   artifacts. Match the digests and render the downloaded chart to confirm
   it uses the public image without `--read-only` by default, and renders
   `--read-only` when `extraArgs: [--read-only]` is set.
4. Tag the verified source and create a GitHub prerelease at that tag. Record
   the exact pull references and digests, and attach the verified chart and
   versioned docs if desired. Check release links from a signed-out client
   once repository visibility permits.
