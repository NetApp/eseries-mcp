# Tools

The following tools are provided by the E-Series MCP server.

E-Series MCP provides a set of tools that can be used to interact with the SANtricity Web Services API embedded in E-Series and EF-Series controllers. These tools are designed to help users discover and manage their E-Series storage systems more efficiently. The tools are categorized based on their functionality, such as API discovery, storage pool management, volume management, host and host group management, volume mapping, snapshot management, and multi-system management.

All E-Series MCP tools are annotated with hint metadata: `readOnlyHint`, `idempotentHint`, and `destructiveHint`. The `readOnlyHint` indicates that the tool does not modify any data and is safe to use for discovery and information retrieval. The `destructiveHint` indicates that the tool performs actions that can modify or delete data, and should be used with caution.

If you want to run the E-Series MCP server in read-only mode, you can start the server with the `--read-only` flag. In this mode, only tools with the `readOnlyHint` will be available for use, ensuring that no modifications can be made to the E-Series storage system.

To run without mcp-session-id header validation (e.g. behind proxies that strip session headers), use the `--stateless` flag. See the [configuration documentation](install.md#configuration) for more details.

To respond with `application/json` instead of `text/event-stream` (e.g. behind gateways that do not relay SSE/chunked responses), use the `--json-response` flag. See the [configuration documentation](install.md#configuration) for more details.

## Create and modify tools

Each kind of object has one `create_*` tool and one `modify_*` tool, which keeps the tool list small:

- `create_*` creates an object.
- `modify_*` takes an `operation` parameter. `operation: update` changes the object with the fields in the tool's update object, e.g. `volume_update` for `modify_volume`; `operation: delete` deletes it. The object is named by the same parameter in both cases, e.g. `volume_name`.

For example, renaming a volume and deleting it are both `modify_volume` calls:

```json
{"system_name": "ef600", "volume_name": "vol1", "operation": "update", "volume_update": {"new_volume_name": "vol2"}}
{"system_name": "ef600", "volume_name": "vol2", "operation": "delete"}
```

Volume mappings, host ports and snapshot images have nothing to update, so they have separate create and delete tools instead: `create_volume_mapping`/`delete_volume_mapping`, `add_host_port`/`remove_host_port` and `create_snapshot`/`delete_snapshot`.

## Storage systems and names

Every tool that works on a storage system takes `system_name`, the name of a poller in `eseries.yaml`. Names are matched case-insensitively. Objects are always addressed by name (their SANtricity user label), never by id; the server looks up the id.

## API Discovery

- `list_eseries_endpoints` (available when the API catalog is loaded)
- `search_eseries_endpoints` (available when the API catalog is loaded)
- `describe_eseries_endpoint` (available when the API catalog is loaded)
- `eseries_get` — GET any path of the storage system, e.g. `/volumes`, `/hosts`, `/mel-events`. Paths are relative to `/devmgr/v2/storage-systems/{system-id}`; a full path is accepted too. Because the embedded API has no field selection, record limits or name filters, `fields` (top-level fields), `match` (exact field values) and `max_records` are applied by the server after the response arrives.

## Storage Pool Management

- `create_storage_pool` — a volume group (`raid0`, `raid1`, `raid5`, `raid6`) or a Dynamic Disk Pool (`ddp`). Give `drive_ids`, or `drive_count` (optionally `drive_media_type`) to let the storage system pick the recommended unassigned drives.
- `modify_storage_pool` — `operation: update` renames the pool; `operation: delete` requires `delete_volumes: true`, even if the pool appears empty. This consents to deleting the pool, its volumes, and its thin volumes. On controllers where `delete-volumes=false` still cascades, reading the inventory first cannot prevent another client from creating a volume before deletion.

## Volume Management

- `create_volume` — thick volume in a storage pool. `size` accepts bytes or KB/MB/GB/TB. `segment_size_kb` defaults to 128 and `data_assurance_enabled` to the storage system default.
- `modify_volume` — `operation: update` renames the volume and/or expands it. A size below the current capacity is refused. When the current capacity already equals `volume_update.size`, the tool skips expansion and can finish a pending rename. If both changes are requested, the tool checks the observed capacity before renaming. An accepted or interrupted request whose result is unconfirmed is not retried automatically: check the actual volume and its capacity before retrying. `operation: delete` deletes the volume; deleting a mapped volume fails unless `allow_delete_while_mapped` is set.

## Host Management

- `create_host` — with an optional host type (index, code such as `LnxALUA`, or name such as `VMware ESXi`), host group, and host ports.
- `modify_host` — `operation: update` renames the host, changes its host type, moves it into a host group or removes it from its host group; `operation: delete` deletes it.
- `add_host_port` — add iSCSI IQNs, FC WWPNs, NVMe-oF host NQNs, InfiniBand GUIDs or SAS addresses to a host. Ports without a label are labelled `<host>_<n>`.
- `remove_host_port` — remove host ports by identifier.

## Host Group Management

- `create_host_group` — optionally with existing hosts as members.
- `modify_host_group` — `operation: update` renames the host group and/or adds hosts; `operation: delete` deletes it.

## Volume Mapping

- `create_volume_mapping` — map a volume to a host or a host group, optionally at a given `lun` (0-4095); otherwise the storage system picks the LUN.
- `delete_volume_mapping` — remove the mapping of a volume to a host or host group.

## Snapshot Management

- `create_snapshot_group` — for a volume, with optional repository storage pool, repository size (percentage of the base volume), warning threshold, auto-delete limit and full policy (`purgepit` or `failbasewrites`).
- `modify_snapshot_group` — `operation: update` renames it or changes its threshold and policies; `operation: delete` deletes it with its snapshot images and repository.
- `create_snapshot` — create a snapshot image in a snapshot group. Returns its sequence number.
- `delete_snapshot` — delete a snapshot image by snapshot group and sequence number.

## Multi-System Management

- `list_registered_systems` — the configured storage systems with array name, model, controller firmware version and status. A system that cannot be reached is listed without details.

# Design

## Target API

The server talks to the SANtricity Web Services API embedded in each controller, at `https://<addr>:8443/devmgr/v2/storage-systems/<id>/...`, with HTTP basic authentication or a SANtricity access token (see [Access tokens](prepare-eseries.md#access-tokens)). The system id is discovered with `GET /devmgr/v2/storage-systems`, which returns exactly one storage system on an embedded API, and cached for 24 hours. Pointing `addr` at a Web Services Proxy, which manages several storage systems, is rejected with an error. Port 8443 is used when `addr` has no port.

## Configuration

`eseries.yaml` uses the Harvest configuration format, so an existing `harvest.yml` can be used as is. Only pollers with an E-Series collector (`Eseries`, `EseriesPerf` or `EseriesMel`) are used; pollers without one, including pollers with no collectors, are skipped.

## Behavior

- **No pagination, field selection or server-side filters.** The embedded API returns whole collections. Lookups by name fetch the collection and match the label; a label that matches more than one object is reported as ambiguous rather than guessed. `eseries_get` applies `fields`, `match` and `max_records` itself.
- **No asynchronous jobs.** E-Series write requests complete synchronously, so there is no job polling. Volume expansion and pool initialization continue in the background on the storage system.
- **One catalog version.** The API catalog is generated from the Swagger document of one Web Services version and is not filtered by the version of each storage system.
- **No usage reporting.** E-Series-MCP sends nothing to the storage system other than the requests needed for each tool.
- **Errors.** E-Series errors are reported as `message: <errorMessage> code: <retcode>`. When the storage system returns no retcode, the HTTP status is used as the code. When a path does not exist, `eseries_get` suggests similar catalog paths.
- **Names.** SANtricity labels allow letters, digits, `_`, `-` and `#`, up to 30 characters. Tools validate names before calling the storage system.

## API catalog

`generate api-catalog --poller <name>` downloads the Swagger document from `/devmgr/v2/swagger` (read-only) and writes `conf/eseries_api_catalog.json`. Only paths under `/storage-systems/{system-id}` that return JSON are kept, made relative to the storage system. Support-bundle and file-transfer paths are excluded.

## Out of scope for v1

Mirroring (synchronous and asynchronous), consistency groups, thin volumes, snapshot volumes (views), snapshot rollback, drive and controller management, and firmware upgrades. All of them can be read with `eseries_get`.
