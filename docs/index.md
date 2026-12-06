# E-Series Model Context Protocol Server

E-Series-MCP gives Model Context Protocol (MCP) clients access to NetApp E-Series and EF-Series storage systems. Use the same server to inspect multiple systems and manage storage pools, volumes, hosts, host groups, volume mappings, and snapshots.

:star2: Use Cases

- **AI-Assisted Storage Management**: Ask an MCP client to inspect storage health, capacity, and events.
- **Self-Service Provisioning**: Create volumes and map them to hosts.
- **Data Protection**: Manage snapshot groups and snapshot images.
- **Multi-System Management**: Manage multiple storage systems through one MCP endpoint.

## What is MCP?

The [Model Context Protocol](https://modelcontextprotocol.io/docs/getting-started/intro) (MCP) is an open standard that lets clients such as VS Code expose external data and tools to AI assistants. E-Series-MCP provides storage management tools so you can ask questions or request changes in natural language.

## What You Can Ask

The E-Series MCP server allows you to ask natural language questions about your E-Series storage systems and:

- create storage pools (volume groups and Dynamic Disk Pools)
- provision, expand and delete volumes
- create hosts with iSCSI, FC, NVMe-oF, InfiniBand or SAS host ports, and group them into host groups
- map volumes to hosts and host groups
- create and delete snapshots
- read storage system resources such as drives, controllers, and Major Event Log (MEL) events

See the [usage examples](examples.md) for sample prompts and expected responses.

## Architecture

MCP clients connect over Streamable HTTP. The server uses a named poller in `eseries.yaml` for each storage system, so clients supply a `system_name`, not array credentials, when calling a tool.

The server connects to the SANtricity Web Services API embedded in each storage system's controllers (`https://<controller>:8443/devmgr/v2`). [MCP client authentication](mcp-oauth.md) and [storage system authentication](prepare-eseries.md#authentication) are configured separately.

```mermaid
graph LR
    A[MCP Client] --> B[E-Series MCP Server]
    B --> C[E-Series System 1]
    B --> D[E-Series System 2]
    B --> E[EF-Series System 3]
    B --> F[Storage System ...]
```

## Prerequisites

- NetApp E-Series or EF-Series storage system(s) with SANtricity Web Services enabled on the controllers, and credentials for a user with the required role
- Docker, Kubernetes with Helm, or the Go toolchain for running the MCP server
- Network connectivity from MCP server to your storage system controllers on port 8443

## Next Steps

- [Prepare E-Series Storage Systems](prepare-eseries.md)
- [Install the MCP Server](install.md)
- Try the [Usage Examples](examples.md)
