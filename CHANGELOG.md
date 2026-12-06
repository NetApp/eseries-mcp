# Change Log
## [Repository](https://github.com/NetApp/eseries-mcp)

## Unreleased

The first version of E-Series-MCP, an MCP server for NetApp E-Series and EF-Series storage systems, built on the design of [ONTAP-MCP](https://github.com/NetApp/ontap-mcp).

- :medal_sports: Manage storage pools (volume groups and Dynamic Disk Pools), volumes, hosts and host ports, host groups, volume mappings, snapshot groups and snapshots through the SANtricity Web Services API embedded in the controllers.

- :medal_sports: Read any storage system resource with `eseries_get`, and discover the API with `list_eseries_endpoints`, `search_eseries_endpoints` and `describe_eseries_endpoint`, backed by a catalog generated from the Web Services Swagger document.

- :medal_sports: Uses Harvest's configuration format. Pollers with an E-Series collector are picked up from an existing `harvest.yml`.

- :medal_sports: Supports read-only mode, MCP OAuth, TLS, stateless and JSON-response modes, credentials files and credentials scripts, and a Helm chart, like ONTAP-MCP.

- :closed_book: Documentation is available at https://netapp.github.io/eseries-mcp/latest/ and the full list of tools is available at https://netapp.github.io/eseries-mcp/latest/tools/.
