# MCP Tools

E-Series-MCP tools use the SANtricity Web Services API embedded in E-Series and EF-Series controllers. Start the server with `--read-only` to register only tools marked with `readOnlyHint`. Mutating tools also distinguish create operations from potentially destructive updates and deletions using `destructiveHint`.

See [Configuration](install.md#configuration) for `--stateless` and `--json-response` when deploying behind a proxy or gateway.

## Create and Modify Tools

Storage pools, volumes, hosts, host groups, and snapshot groups use the same tool pattern:

- `create_*` creates an object.
- `modify_*` takes an `operation` parameter. `operation: update` changes the object with the fields in the tool's update object, e.g. `volume_update` for `modify_volume`; `operation: delete` deletes it. The object is named by the same parameter in both cases, e.g. `volume_name`.

For example, pass these arguments to `modify_volume` to expand a volume to 200GB and then rename it:

```json
{"system_name": "array1", "volume_name": "vol1", "operation": "update", "volume_update": {"size": "200GB", "new_volume_name": "vol2"}}
```

To delete the renamed volume, use the new name:

```json
{"system_name": "array1", "volume_name": "vol2", "operation": "delete"}
```

Volume mappings, host ports and snapshot images have nothing to update, so they have separate create and delete tools instead: `create_volume_mapping`/`delete_volume_mapping`, `add_host_port`/`remove_host_port` and `create_snapshot`/`delete_snapshot`.

## Storage Systems and Names

Tools that target one storage system take `system_name`, the poller name in `eseries.yaml`, and match it case-insensitively. Management tools look up named objects by their exact SANtricity user label. `eseries_get` accepts IDs for endpoints that require path parameters.

## API Discovery

- `list_eseries_endpoints` (available when the API catalog is loaded)
- `search_eseries_endpoints` (available when the API catalog is loaded)
- `describe_eseries_endpoint` (available when the API catalog is loaded)
- `eseries_get` — GET a path under the storage system, e.g. `/volumes`, `/hosts`, or `/mel-events`. Paths are relative to `/devmgr/v2/storage-systems/{system-id}`; a full API path with that prefix is also accepted. Use `filters` for query parameters supported by the endpoint. The MCP server applies `fields` (comma-separated top-level fields), `match` (exact field values), and `max_records` after the response arrives.

## Storage Pool Management

- `create_storage_pool` — a volume group (`raid0`, `raid1`, `raid5`, `raid6`) or a Dynamic Disk Pool (`ddp`). Give `drive_ids`, or `drive_count` (optionally `drive_media_type`) to let the storage system pick the recommended unassigned drives.
- `modify_storage_pool` — `operation: update` renames the pool; `operation: delete` deletes the pool and its volumes.

!!! warning "Pool deletion requires explicit cascade consent"

    Set `delete_volumes: true` to consent to deleting the pool and all its volumes, including thin volumes. The tool refuses to delete without consent, even if the pool appears empty. A controller can cascade with `delete-volumes=false`, and an inventory check cannot stop another client from adding a volume before deletion.

```json
{"system_name": "array1", "pool_name": "pool2", "operation": "delete", "delete_volumes": true}
```

## Volume Management

- `create_volume` — creates a thick volume in a storage pool. `size` accepts a string in bytes or with KB/MB/GB/TB suffixes (base 1024). `segment_size_kb` defaults to 128; Dynamic Disk Pools only support 128. `data_assurance_enabled` defaults to the storage system default.
- `modify_volume` — `operation: update` renames and/or expands the volume. `volume_update.size` is the target capacity, not the amount to add. Shrinking is refused. `operation: delete` deletes the volume; deleting a mapped volume fails unless `allow_delete_while_mapped` is set.

!!! note "Retrying a resize and rename"

    When both changes are requested, the tool checks that the controller reports the requested capacity for the same volume before renaming it. If the result is unconfirmed or the rename fails, check the volume's current name and capacity before retrying. If it still has the old name and already has the requested capacity, retry with the old name and the same target size; the tool skips expansion and attempts the rename. If the rename already took effect, the old name will no longer resolve. The server does not automatically retry an unconfirmed write.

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
- `create_snapshot` — create a snapshot image in a snapshot group. Reports its sequence number when the controller supplies it.
- `delete_snapshot` — delete a snapshot image by snapshot group and sequence number.

## Multi-System Management

- `list_registered_systems` — the configured storage systems with array name, model, controller firmware version and status. A system that cannot be reached is listed without details.

## Design

### Target API

The server uses Basic authentication or a [SANtricity access token](prepare-eseries.md#access-tokens) to call the controller's embedded API. It discovers the system ID with `GET /devmgr/v2/storage-systems` and caches it for 24 hours. The endpoint must return exactly one system; responses listing several systems, as from a Web Services Proxy, are rejected. Port `8443` is used when `addr` has no port.

See [Configuration File](prepare-eseries.md#configuration-file) for how `eseries.yaml` selects pollers from a Harvest config.

### Behavior

- **Collection lookups.** Lookups by name fetch the whole collection and match the label. If more than one object matches, the tool reports an error instead of choosing one.
- **Unconfirmed writes.** The server does not poll jobs. A controller may continue work such as volume expansion or pool initialization in the background. If a write is accepted but unconfirmed, or its outcome is unknown, verify the storage system before retrying.
- **One catalog version.** The API catalog is generated from the Swagger document of one Web Services version and is not filtered by the version of each storage system.
- **No usage reporting.** E-Series-MCP sends nothing to the storage system other than the requests needed for each tool.
- **Errors.** E-Series errors are reported as `message: <errorMessage> code: <retcode>`. When the storage system returns no retcode, the HTTP status is used as the code. When a path does not exist, `eseries_get` suggests similar catalog paths.
- **Names.** SANtricity labels allow letters, digits, `_`, `-` and `#`, up to 30 characters. Tools validate names before calling the storage system.

### API Catalog

From the repository root, use the following command to regenerate the catalog from a configured poller. It downloads `/devmgr/v2/swagger` (read-only) and writes `conf/eseries_api_catalog.json` by default:

```bash
./eseries-mcp generate api-catalog --poller array1
```

The catalog keeps JSON GET endpoints under `/storage-systems/{system-id}` and excludes support-bundle and file-transfer paths.

## Out of Scope

There are no dedicated write tools for mirroring (synchronous or asynchronous), consistency groups, thin volumes, snapshot volumes (views), snapshot rollback, drive or controller management, or firmware upgrades. Use `eseries_get` for resources that the controller exposes through GET endpoints.
