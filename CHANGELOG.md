# Change Log

## [Repository](https://github.com/NetApp/eseries-mcp)

## Unreleased

The first version of E-Series-MCP, an MCP server for NetApp E-Series and EF-Series storage systems.

- :medal_sports: Manage storage pools (volume groups and Dynamic Disk Pools), volumes, hosts and host ports, host groups, volume mappings, snapshot groups and snapshots through the SANtricity Web Services API embedded in the controllers.

- :medal_sports: Read any storage system resource with `eseries_get`, and discover the API with `list_eseries_endpoints`, `search_eseries_endpoints` and `describe_eseries_endpoint`, backed by a catalog generated from the Web Services Swagger document.

- :medal_sports: Uses Harvest's configuration format. Pollers with an E-Series collector are picked up from an existing `harvest.yml`.

- :medal_sports: Supports read-only mode, MCP OAuth, TLS, stateless and JSON-response modes, credentials files, and credentials scripts that return a password or a SANtricity access token, and a Helm chart.

- :tophat: Deleting a storage pool requires explicit `delete_volumes: true` consent, even for an apparently empty pool. A combined resize and rename waits for the requested capacity to be observed before renaming; an unconfirmed write is not replayed.

- :hammer: Offline tests run without an array. GitHub Actions builds a downloadable Docker image for `main` and pull requests. Live smoke is a manual step on the author's or reviewer's own array before merge. Publishing the image, chart, and docs is a separate manual workflow.

- :closed_book: See the [installation guide](docs/install.md), [MCP tools](docs/tools.md), and [usage examples](docs/examples.md) in this repository.
