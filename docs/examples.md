# Usage Examples

These example prompts use a storage system registered as `array1` in `eseries.yaml`. The examples are independent; substitute existing object names and your own initiators as needed. [Write tools](tools.md#create-and-modify-tools) require a server started without `--read-only` and a SANtricity account with the necessary permissions. Use a test array to try the write examples.

## MCP Clients

For GitHub Copilot in VS Code, see [MCP Client Integration](install.md#mcp-client-integration). For other MCP clients, check how the client configures a Streamable HTTP endpoint and, if enabled, [MCP OAuth](mcp-oauth.md).

<!-- Add copyable MCP prompts below with an e2e marker, prompt bullet, Expected Response bullet, and matching simulator case. Link here from other pages. -->

## Reference Questions

### Storage Systems

<!-- e2e: inventory -->
- List all storage systems
- <span class="key">Expected Response</span>: A list of the registered storage systems with their array name, model, firmware version and status.

<!-- e2e: controllers -->
- On the array1 storage system, show the controllers and their status
- <span class="key">Expected Response</span>: The controllers read with `eseries_get` from `/controllers`.

<!-- e2e: critical-mel -->
- On the array1 storage system, show the 10 most recent critical MEL events
- <span class="key">Expected Response</span>: Up to 10 events from `eseries_get` with `path: /mel-events` and `filters: {"count": "10", "critical": "true", "startSequenceNumber": "-1"}`.

---

### Storage Pools

**Create a volume group**

<!-- e2e: create-raid1 -->
- On the array1 storage system, create a RAID 1 volume group named pool1 with 2 drives
- <span class="key">Expected Response</span>: storage pool created successfully

**Create a Dynamic Disk Pool**

<!-- e2e: create-ddp -->
- On the array1 storage system, create a disk pool named ddp1 with 11 SSD drives
- <span class="key">Expected Response</span>: storage pool created successfully

**Rename a storage pool**

<!-- e2e: rename-pool -->
- On the array1 storage system, rename storage pool pool1 to pool2
- <span class="key">Expected Response</span>: storage pool updated successfully

**Delete a storage pool**

<!-- e2e: refuse-pool-cascade -->
- On the array1 storage system, delete storage pool pool2
- <span class="key">Expected Response</span>: The tool refuses to delete without consent to delete all volumes in the pool, including thin volumes, even if the pool appears empty.

<!-- e2e: delete-pool-cascade -->
- On the array1 storage system, delete storage pool pool2 and all its volumes, including thin volumes
- <span class="key">Expected Response</span>: `modify_storage_pool` with `operation: delete` and `delete_volumes: true` reports “storage pool deleted successfully” when the controller confirms the request.

---

### Volumes

**Create a volume**

<!-- e2e: create-volume -->
- On the array1 storage system, create a 100GB volume named vol1 in storage pool pool1
- <span class="key">Expected Response</span>: volume created successfully

**Expand a volume**

<!-- e2e: expand-volume -->
- On the array1 storage system, expand volume vol1 to 200GB
- <span class="key">Expected Response</span>: volume updated successfully

**Expand and rename a volume**

<!-- e2e: expand-rename-volume -->
- On the array1 storage system, expand vol1 to 200GB and rename it to db_data
- <span class="key">Expected Response</span>: The tool checks that the controller reports the target capacity before attempting the rename. If the result is unconfirmed, check the volume's name and capacity before [retrying](tools.md#volume-management).

**Delete a volume**

<!-- e2e: delete-volume -->
- On the array1 storage system, delete volume db_data
- <span class="key">Expected Response</span>: volume deleted successfully

**Find unmapped volumes**

<!-- e2e: unmapped-volumes -->
- On the array1 storage system, which volumes are not mapped to any host?
- <span class="key">Expected Response</span>: Volumes read with `eseries_get` from `/volumes` with `match` `{"mapped": "false"}`.

---

### Hosts and Host Groups

**Create a host with an iSCSI initiator**

<!-- e2e: create-linux-host -->
- On the array1 storage system, create a Linux host named db01 with iSCSI initiator `iqn.2024-01.com.example:db01`
- <span class="key">Expected Response</span>: host created successfully

**Create a host with FC ports**

<!-- e2e: create-vmware-host -->
- On the array1 storage system, create a VMware host named esx01 with FC ports `10:00:00:00:00:00:00:01` and `10:00:00:00:00:00:00:02`
- <span class="key">Expected Response</span>: host created successfully

**Add and remove host ports**

<!-- e2e: add-nqn -->
- On the array1 storage system, add NVMe host NQN `nqn.2014-08.org.nvmexpress:uuid:11111111-2222-4333-8444-555555555555` to host db01
- <span class="key">Expected Response</span>: host port added successfully

<!-- e2e: remove-iqn -->
- On the array1 storage system, remove initiator `iqn.2024-01.com.example:db01` from host db01
- <span class="key">Expected Response</span>: host port removed successfully

**Create a host group**

<!-- e2e: create-host-group -->
- On the array1 storage system, create a host group named esx_cluster with hosts esx01 and esx02
- <span class="key">Expected Response</span>: host group created successfully

**Move a host into a host group**

<!-- e2e: add-host-membership -->
- On the array1 storage system, add host esx03 to host group esx_cluster
- <span class="key">Expected Response</span>: host group updated successfully

**Delete a host**

<!-- e2e: delete-host -->
- On the array1 storage system, delete host db01
- <span class="key">Expected Response</span>: host deleted successfully

---

### Volume Mappings

**Map a volume to a host**

<!-- e2e: map-host -->
- On the array1 storage system, map volume vol1 to host db01
- <span class="key">Expected Response</span>: volume mapping created successfully

**Map a volume to a host group at a given LUN**

<!-- e2e: map-host-group -->
- On the array1 storage system, map volume datastore1 to host group esx_cluster as LUN 10
- <span class="key">Expected Response</span>: volume mapping created successfully

**Unmap a volume**

<!-- e2e: unmap-host -->
- On the array1 storage system, unmap volume vol1 from host db01
- <span class="key">Expected Response</span>: volume mapping deleted successfully

---

### Snapshots

**Create a snapshot group**

<!-- e2e: create-snapshot-group -->
- On the array1 storage system, create a snapshot group named vol1_sg for volume vol1 with a 20% repository
- <span class="key">Expected Response</span>: snapshot group created successfully

**Create a snapshot**

<!-- e2e: create-snapshot -->
- On the array1 storage system, take a snapshot of volume vol1 in snapshot group vol1_sg. Confirm it was created and report only the new image's sequence number.
- <span class="key">Expected Response</span>: snapshot created successfully. The tool includes the sequence number when the controller returns it.

**Delete a snapshot**

<!-- e2e: delete-snapshot -->
- On the array1 storage system, delete snapshot sequence number 1 from snapshot group vol1_sg (replace `1` with the actual sequence number)
- <span class="key">Expected Response</span>: snapshot deleted successfully

**Delete a snapshot group**

<!-- e2e: delete-snapshot-group -->
- On the array1 storage system, delete snapshot group vol1_sg
- <span class="key">Expected Response</span>: snapshot group deleted successfully

---

### Querying Specific Fields

<!-- e2e: volume-fields -->
- On the array1 storage system, list volumes with only their label, capacity and storage pool
- <span class="key">Expected Response</span>: Volumes read with `eseries_get` with `fields` `label,capacity,volumeGroupRef`.

<!-- e2e: pool-fields -->
- For each storage pool on the array1 storage system, show its free capacity and total RAID capacity.
- <span class="key">Expected Response</span>: Storage pools read with `eseries_get` from `/storage-pools` with `fields` `label,freeSpace,totalRaidedSpace`.
