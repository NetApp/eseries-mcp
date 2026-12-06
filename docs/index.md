# E-Series Model Context Protocol Server

The E-Series Model Context Protocol (MCP) server provides MCP clients like GitHub Copilot, Claude Desktop, and other large language models (LLMs) access to your NetApp E-Series and EF-Series storage systems: create automation tools enabling self-service provisioning and lifecycle management.

Supports multi-system management, storage pool and volume lifecycle operations, host and host group management, volume mappings, and snapshots.

:star2: Use Cases

- **AI-Assisted Storage Management**: Direct integration with AI assistants via MCP
- **Self-Service Provisioning**: Allow users to provision volumes and map them to hosts through natural language commands.
- **Data Protection**: Snapshot group and snapshot image management
- **Multi-System Management**: Manage multiple E-Series storage systems through a single MCP interface.
- **Custom Workflows**: Create custom workflows and automations tailored to your specific storage environment.

## What is MCP?

The [Model Context Protocol](https://modelcontextprotocol.io/docs/getting-started/intro) (MCP) is an open standard that enables interactions between MCP clients and external data sources.
The E-Series MCP server provides APIs for large language models (LLMs) to query and provision E-Series storage objects. This allows you to leverage AI assistants like GitHub Copilot and Claude Desktop to manage your E-Series storage systems through natural language commands.

## What You Can Ask

The E-Series MCP server allows you to ask natural language questions about your E-Series storage systems and:

- create storage pools (volume groups and Dynamic Disk Pools)
- provision, expand and delete volumes
- create hosts with iSCSI, FC, NVMe-oF, InfiniBand or SAS host ports, and group them into host groups
- map volumes to hosts and host groups
- create and delete snapshots
- read anything else the SANtricity Web Services API exposes, such as drives, controllers and MEL events
- and much more! See more [examples](examples.md)

## Architecture

The E-Series MCP server supports streamable HTTP that can handle multiple client connections. The MCP server can talk with multiple storage systems with centralized credential management and unified tool interfaces. All tools operate through registered storage system configurations rather than requiring credentials for each API call, providing enhanced security and simplified multi-system workflows.

The server talks to the SANtricity Web Services API embedded in each storage system's controllers (`https://<controller>:8443/devmgr/v2`).

```mermaid
graph LR
    A[MCP Client<br/>GitHub Copilot<br/>Claude Desktop] --> B[E-Series MCP Server]
    B --> C[E-Series System 1]
    B --> D[E-Series System 2]
    B --> E[EF-Series System 3]
    B --> F[Storage System ...]
```

## Prerequisites

- NetApp E-Series or EF-Series storage system(s) with SANtricity Web Services enabled on the controllers, and credentials for a user with the required role
- Docker environment for running the MCP server
- Network connectivity from MCP server to your storage system controllers on port 8443

## Next Steps

- [Install the MCP Server](install.md)
- [Configure Environment Variables](install.md#configuration)
- Try the [Usage Examples](examples.md)
