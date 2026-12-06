# Usage Examples

This section provides example queries you can ask your MCP client (GitHub Copilot, Claude Desktop, etc.) when using the E-Series MCP Server. For more examples and community discussions about MCP usage, see the [E-Series MCP discussions](https://github.com/NetApp/eseries-mcp/discussions).

Higher-capability language models provide better analysis and insights. When possible use the latest model versions with large context windows. You will get better results when using flagship models like GPT-5.X, Sonnet 4.X, Gemini 3, etc.

The examples use a storage system registered as `array1` in `eseries.yaml`.

## Reference Questions

Below are example questions that work well with the E-Series MCP Server:

### Storage Systems

- List all storage systems
- <span class="key">Expected Response</span>: A list of the registered storage systems with their array name, model, firmware version and status.

- On the array1 storage system, show the controllers and their status
- <span class="key">Expected Response</span>: The controllers read with `eseries_get` from `/controllers`.

- On the array1 storage system, show the 10 most recent critical MEL events
- <span class="key">Expected Response</span>: Events read with `eseries_get` from `/mel-events` with the `count` and `critical` filters.

---

### Storage Pools

**Create a volume group**

- On the array1 storage system, create a RAID 1 volume group named pool1 with 2 drives
- <span class="key">Expected Response</span>: storage pool created successfully

**Create a Dynamic Disk Pool**

- On the array1 storage system, create a disk pool named ddp1 with 11 SSD drives
- <span class="key">Expected Response</span>: storage pool created successfully

**Rename a storage pool**

- On the array1 storage system, rename storage pool pool1 to pool2
- <span class="key">Expected Response</span>: storage pool updated successfully

**Delete a storage pool**

- On the array1 storage system, delete storage pool pool2
- <span class="key">Expected Response</span>: storage pool deleted successfully

---

### Volumes

**Create a volume**

- On the array1 storage system, create a 100GB volume named vol1 in storage pool pool1
- <span class="key">Expected Response</span>: volume created successfully

**Expand a volume**

- On the array1 storage system, expand volume vol1 to 200GB
- <span class="key">Expected Response</span>: volume updated successfully

**Rename a volume**

- On the array1 storage system, rename volume vol1 to db_data
- <span class="key">Expected Response</span>: volume updated successfully

**Delete a volume**

- On the array1 storage system, delete volume db_data
- <span class="key">Expected Response</span>: volume deleted successfully

**Find unmapped volumes**

- On the array1 storage system, which volumes are not mapped to any host?
- <span class="key">Expected Response</span>: Volumes read with `eseries_get` from `/volumes` with `match` `{"mapped": "false"}`.

---

### Hosts and Host Groups

**Create a host with an iSCSI initiator**

- On the array1 storage system, create a Linux host named db01 with iSCSI initiator iqn.1994-05.com.redhat:db01
- <span class="key">Expected Response</span>: host created successfully

**Create a host with FC ports**

- On the array1 storage system, create a VMware host named esx01 with FC ports 10:00:00:90:fa:00:00:01 and 10:00:00:90:fa:00:00:02
- <span class="key">Expected Response</span>: host created successfully

**Add and remove host ports**

- On the array1 storage system, add NVMe host NQN nqn.2014-08.org.nvmexpress:uuid:1b4e28ba-2fa1-11d2-883f-0016d3cca427 to host db01
- <span class="key">Expected Response</span>: host port added successfully

- On the array1 storage system, remove initiator iqn.1994-05.com.redhat:db01 from host db01
- <span class="key">Expected Response</span>: host port removed successfully

**Create a host group**

- On the array1 storage system, create a host group named esx_cluster with hosts esx01 and esx02
- <span class="key">Expected Response</span>: host group created successfully

**Move a host into a host group**

- On the array1 storage system, add host esx03 to host group esx_cluster
- <span class="key">Expected Response</span>: host group updated successfully

**Delete a host**

- On the array1 storage system, delete host db01
- <span class="key">Expected Response</span>: host deleted successfully

---

### Volume Mappings

**Map a volume to a host**

- On the array1 storage system, map volume vol1 to host db01
- <span class="key">Expected Response</span>: volume mapping created successfully

**Map a volume to a host group at a given LUN**

- On the array1 storage system, map volume datastore1 to host group esx_cluster as LUN 10
- <span class="key">Expected Response</span>: volume mapping created successfully

**Unmap a volume**

- On the array1 storage system, unmap volume vol1 from host db01
- <span class="key">Expected Response</span>: volume mapping deleted successfully

---

### Snapshots

**Create a snapshot group**

- On the array1 storage system, create a snapshot group named vol1_sg for volume vol1 with a 20% repository
- <span class="key">Expected Response</span>: snapshot group created successfully

**Create a snapshot**

- On the array1 storage system, take a snapshot of volume vol1 in snapshot group vol1_sg
- <span class="key">Expected Response</span>: snapshot created successfully with sequence number 1

**Delete a snapshot**

- On the array1 storage system, delete snapshot 1 from snapshot group vol1_sg
- <span class="key">Expected Response</span>: snapshot deleted successfully

**Delete a snapshot group**

- On the array1 storage system, delete snapshot group vol1_sg
- <span class="key">Expected Response</span>: snapshot group deleted successfully

---

### Querying Specific Fields

- On the array1 storage system, list volumes with only their label, capacity and storage pool
- <span class="key">Expected Response</span>: Volumes read with `eseries_get` with `fields` `label,capacity,volumeGroupRef`.

- On the array1 storage system, what is the free capacity of each storage pool?
- <span class="key">Expected Response</span>: Storage pools read with `eseries_get` from `/storage-pools` with `fields` `label,freeSpace,totalRaidedSpace`.

---

## MCP Clients

Common MCP clients that work with E-Series MCP Server:

- **GitHub Copilot**: Integrated in VS Code, supports MCP connections
- **Claude Desktop**: Anthropic's desktop application with MCP support
- **Custom MCP Clients**: Any application implementing the MCP standard
