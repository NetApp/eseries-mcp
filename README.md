# What is NetApp E-Series-MCP?

> E-Series-MCP is NetApp's Model Context Protocol server for E-Series and EF-Series.

E-Series-MCP connects MCP clients such as GitHub Copilot in VS Code to the SANtricity Web Services API on your storage controllers. Use one server to inspect multiple storage systems and manage storage pools, volumes, hosts, host groups, mappings, and snapshots.

:star2: Use Cases

- **AI-Assisted Storage Management**: Ask an MCP client to inspect storage health, capacity, and events.
- **Self-Service Provisioning**: Create volumes and map them to hosts.
- **Data Protection**: Manage snapshot groups and snapshot images.
- **Multi-System Management**: Manage multiple storage systems through one MCP endpoint.

E-Series-MCP is written in Go and licensed under the [Apache License 2.0](LICENSE).

## Quick Start

1. [Prepare a storage system](docs/prepare-eseries.md) and create an `eseries.yaml` with its management address and credentials.
2. [Build and start the MCP server](docs/install.md), or [deploy with Helm](docs/helm.md). Use `--read-only` if you only need discovery and queries.
3. [Connect your MCP client](docs/install.md#mcp-client-integration) and try “List all storage systems.”

## Community

See [Getting Help](SUPPORT.md#getting-help) for NetApp Discord and GitHub Discussions. :wave:

## Documentation

:closed_book: [Overview](docs/index.md) · [MCP Tools](docs/tools.md) · [Usage Examples](docs/examples.md)

With [Material for MkDocs](https://squidfunk.github.io/mkdocs-material/) installed, run `just docs` from the repository root to preview the documentation site locally.

---

<p align="center">
Developed with :blue_heart: by <strong><a href="https://netapp.com">NetApp</a></strong> - <a href="https://www.netapp.com/us/company/trust-center/index.aspx">Privacy Policy</a>
</p>