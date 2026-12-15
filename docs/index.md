# E-Series Model Context Protocol Server

The E-Series Model Context Protocol (MCP) server gives clients such as GitHub Copilot in VS Code access to your NetApp E-Series and EF-Series storage systems. Use it to automate self-service provisioning and lifecycle management.

It supports multi-system management, storage pool and volume lifecycle operations, hosts and host groups, volume mappings, and snapshots.

:star2: Use Cases

- **AI-Assisted Storage Management**: Ask an MCP client to inspect storage health, capacity, and events.
- **Self-Service Provisioning**: Create volumes and map them to hosts.
- **Data Protection**: Manage snapshot groups and snapshot images.
- **Multi-System Management**: Manage multiple storage systems through one MCP endpoint.
- **Custom Workflows**: Combine storage tools into workflows that fit your environment.

## What is MCP?

The [Model Context Protocol](https://modelcontextprotocol.io/docs/getting-started/intro) (MCP) is an open standard that enables interactions between MCP clients and external data sources.
E-Series-MCP provides tools to query and provision storage so you can ask questions or request changes in natural language.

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

MCP clients connect to one E-Series MCP server over Streamable HTTP. The server reads controller addresses and credential settings from named pollers in `eseries.yaml`. When a client calls a tool with a `system_name`, the server selects the matching poller and calls the SANtricity Web Services API embedded in that storage system's controller (`https://<controller>:8443/devmgr/v2`). Clients do not supply array credentials.

```mermaid
graph LR
    client["MCP Client<br/>GitHub Copilot in VS Code"] -->|Streamable HTTP| server["E-Series MCP Server"]
    config["eseries.yaml<br/>Named pollers and credentials"] -.-> server
    server -->|HTTPS| array1["E-Series System 1<br/>SANtricity Embedded API"]
    server -->|HTTPS| array2["E-Series System 2<br/>SANtricity Embedded API"]
    server -->|HTTPS| array3["EF-Series System 3<br/>SANtricity Embedded API"]
```

## Prerequisites

- NetApp E-Series or EF-Series storage system(s) with SANtricity Web Services enabled on the controllers, and credentials for a user with the required role
- Docker, Kubernetes with Helm, or the Go toolchain for running the MCP server
- Network connectivity from MCP server to your storage system controllers on port 8443

## Next Steps

- [Get started with Docker](install.md#pull-the-release-image) or [Helm](helm.md#install-from-github-releases) using the published release
- [Configure Environment Variables](install.md#configuration)
- Try the [Usage Examples](examples.md)
