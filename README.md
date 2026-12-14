# What is NetApp E-Series-MCP?

> [!IMPORTANT]
> **E-Series MCP is in preview.** Features and configuration may change.

> E-Series-MCP is NetApp's Model Context Protocol server for E-Series and EF-Series.

The E-Series Model Context Protocol (MCP) server gives clients such as GitHub Copilot in VS Code access to your NetApp E-Series and EF-Series storage systems. Use it to automate self-service provisioning and lifecycle management.

It supports multi-system management, storage pool and volume lifecycle operations, hosts and host groups, volume mappings, and snapshots through the embedded SANtricity Web Services API.

:star2: Use Cases

- **AI-Assisted Storage Management**: Ask an MCP client to inspect storage health, capacity, and events.
- **Self-Service Provisioning**: Create volumes and map them to hosts.
- **Data Protection**: Manage snapshot groups and snapshot images.
- **Multi-System Management**: Manage multiple storage systems through one MCP endpoint.
- **Custom Workflows**: Combine storage tools into workflows that fit your environment.

E-Series-MCP is built with Go. See the [Apache License 2.0](LICENSE).

## Get started with Docker

Start with the [versioned preview image](docs/install.md#pull-the-preview-image) or the [matching Helm chart](docs/helm.md#install-the-preview-chart). Neither requires a source build. The install guides distinguish the no-login preview path after publication from the existing private packages.

# Community

See [Getting Help](SUPPORT.md#getting-help) to report bugs, request features, or ask questions on the project's [GitHub Issues](https://github.com/NetApp/eseries-mcp/issues). :wave:

# Documentation

:closed_book: [E-Series-MCP documentation](docs/index.md) · [Architecture](docs/index.md#architecture)

---

<p align="center">
Developed with :blue_heart: by <strong><a href="https://netapp.com">NetApp</a></strong> - <a href="https://www.netapp.com/us/company/trust-center/index.aspx">Privacy Policy</a>
</p>