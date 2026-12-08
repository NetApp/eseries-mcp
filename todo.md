# E-Series MCP todos

## Open

- [ ] **Smoke runbook review — maintainers.** [PR #3](https://github.com/NetApp/eseries-mcp/pull/3) is open with passing checks. Review the proxy bypass through the normal PR process; this docs-only change doesn't require live smoke.
- [ ] **Optional live array smoke — contributor with a non-production array.** After the runbook review, follow the [manual smoke runbook](integration/test/README.md#smoke-a-pull-request-image) and record the Actions run, array model, SANtricity OS version, and outcome on the relevant PR. Published images have passed offline checks only; keep live smoke manual, with no Jenkins job.
- [ ] **Mend-hosted Renovate — NetApp org owner, then maintainers.** The [config](renovate.json) passed validation; onboarding is not verified. Add only `NetApp/eseries-mcp` to the existing Mend Renovate app in [org installations](https://github.com/organizations/NetApp/settings/installations), then verify the app detects the repo and uses its config.
- [ ] **Private-compatible CLA checks — maintainers and NetApp Legal.** Keep the [documented CCLA process](CONTRIBUTING.md#creating-a-pull-request) while arranging automated verification that doesn't expose private PR metadata. Do not copy ONTAP's current CLA-bot logging setup: its unauthenticated logs included public ONTAP PR URLs.
- [ ] **Replace Bugbot with Copilot Code Review — NetApp org owner, then maintainers.** Confirm [org entitlement and policy](https://github.com/organizations/NetApp/settings/copilot/policies), then verify automatic Copilot review on an E-Series PR before removing Bugbot from this repo. Bugbot is still active.
- [ ] **Private Pages — optional, repo maintainers.** Pages is disabled. Use the private [release docs archive](https://github.com/NetApp/eseries-mcp/releases/download/26.12.0/eseries-mcp-docs.zip) meanwhile. Enable Pages only if [explicit Private visibility](https://docs.github.com/pages/getting-started-with-github-pages/changing-the-visibility-of-your-github-pages-site) is available and unauthorized access can be ruled out.

## Completed

- [x] **CI and image artifacts.** GitHub Actions replaced Jenkins and builds downloadable image artifacts ([PR #1](https://github.com/NetApp/eseries-mcp/pull/1)); release automation verifies a fresh registry pull and offline startup before stable promotion ([PR #4](https://github.com/NetApp/eseries-mcp/pull/4)).
- [x] **Stable release.** [26.12.0](https://github.com/NetApp/eseries-mcp/releases/tag/26.12.0) records the verified versioned image and matching `latest` digest and includes the Helm chart and docs archive.
- [x] **Scheduled nightly.** The [first 06:53 UTC scheduled run](https://github.com/NetApp/eseries-mcp/actions/runs/48006270145) on 2026-12-08 published `nightly`, pulled it back from GHCR, and verified offline startup.
- [x] **No-build onboarding.** Published-image [Docker docs (PR #2)](https://github.com/NetApp/eseries-mcp/pull/2) and published-chart [Helm docs (PR #5)](https://github.com/NetApp/eseries-mcp/pull/5) are merged.
- [x] **Repository safeguards.** [CodeQL passed on `main`](https://github.com/NetApp/eseries-mcp/actions/runs/47924846403), and the [repo-only ruleset](https://github.com/NetApp/eseries-mcp/rules/28969571) blocks deletion and force pushes to `main`.
