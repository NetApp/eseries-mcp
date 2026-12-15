# Release Notes

- [Changelog](https://github.com/NetApp/eseries-mcp/blob/main/CHANGELOG.md)
- [GitHub Releases](https://github.com/NetApp/eseries-mcp/releases)

The [26.12.0 release](https://github.com/NetApp/eseries-mcp/releases/tag/26.12.0) provides the matching [Docker image](install.md#pull-the-release-image) and [Helm chart](helm.md#install-from-github-releases). Neither download requires signing in.

## Versioned documentation

For docs matching a release, select its source tag in this repository. A run
of the private [Image workflow](https://github.com/NetApp/eseries-mcp/actions/workflows/image.yml)
with `publish_docs` enabled also provides an `eseries-mcp-docs-<version>`
artifact. Download the artifact and extract the enclosed
`eseries-mcp-docs.zip`. To view the versioned static site locally, run this
from the extracted site's directory:

```bash
python3 -m http.server 8000 --bind 127.0.0.1
```

Open `http://127.0.0.1:8000`. These artifacts are not deployed to GitHub
Pages. Before switching to Pages, require a **Private** project site in
repository Settings → Pages and verify unauthorized visitors cannot read it.
Do not publish if the private selection is unavailable. See GitHub's
[Pages visibility requirements](https://docs.github.com/pages/getting-started-with-github-pages/changing-the-visibility-of-your-github-pages-site).