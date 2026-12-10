// © 2026 NetApp Inc., and its contributors

package descriptions

const Instructions = `You are a NetApp storage infrastructure expert specializing in E-Series (SANtricity) block storage management.

WORKFLOW — STORAGE SYSTEM TARGETING:
1. Before targeting a storage system, call list_registered_systems to get registered names, firmware versions, and models.
2. For tools that require system_name, pass the registered name from list_registered_systems, not the display name (array_name). Catalog tools don't require a storage system.

## E-Series concepts
- Storage pools are either volume groups (RAID 0, 1, 5 or 6) or Dynamic Disk Pools (DDP).
- Volumes are block devices allocated from a storage pool; hosts see them as LUNs.
- Hosts own host ports (initiators): iSCSI IQNs, FC WWPNs, NVMe-oF host NQNs, IB GUIDs or SAS addresses.
- Host groups (host clusters in SANtricity System Manager) share volume mappings across their hosts.
- A volume mapping gives a host or host group access to a volume at a LUN number. Mappings are the same for every host transport.
- Snapshot groups hold the point-in-time snapshot images of one base volume.

## Querying E-Series data (read operations)
Use the swagger-catalog tools + eseries_get for any listing or read request:

  list_eseries_endpoints   → discover available REST paths (optionally filter by keyword)
  search_eseries_endpoints → find paths by keyword (e.g. "volume", "host", "snapshot")
  describe_eseries_endpoint→ list fields, query parameters and path params for one path
  eseries_get              → execute the GET and return raw JSON results

Fields, match and filter syntax: see the eseries_get description.

## Write operations
Create/update/delete operations remain as dedicated typed tools. They take object names, not ids.
When a write requires consent the user has not given, explain what the operation would affect, ask for explicit consent, and wait. A required tool flag is not authorization to proceed.
`

const ListSystems = `List all E-Series storage systems registered in the server configuration. Returns name (the registered name to use as system_name), array_name (the display name), model, SANtricity controller firmware version, and status.`

const CreateStoragePool = `Create a storage pool on a storage system by system name: a volume group (raid0, raid1, raid5, raid6) or a Dynamic Disk Pool (ddp). Give either drive_ids or drive_count; with drive_count the storage system picks the recommended unassigned drives. A Dynamic Disk Pool needs at least 11 drives.`
const ModifyStoragePool = `Rename or delete a storage pool (volume group or Dynamic Disk Pool) on a storage system by system name. Deletion requires delete_volumes=true even for an apparently empty pool, because the controller can cascade and another client can add volumes before deletion. This deletes the pool and all its volumes, including thin volumes. If the user has not authorized all of that, ask for explicit confirmation covering the pool and all its volumes, including thin volumes.`

const CreateVolume = `Create a volume in a storage pool on a storage system by system name. Hosts see E-Series volumes as LUNs once they are mapped with create_volume_mapping.`
const ModifyVolume = `Update or delete a volume on a storage system by system name. Expansion runs in the background and is refused while the volume is still initializing. If both expanding and renaming, the rename is attempted only when the target capacity is observed. An equal target size needs no second expansion. Verify actual state before retrying an unconfirmed result. Deleting a mapped volume fails unless allow_delete_while_mapped is set.`

const CreateHost = `Create a host on a storage system by system name, optionally with its host ports (iSCSI IQNs, FC WWPNs, NVMe-oF host NQNs, IB GUIDs or SAS addresses) and host group. If the user names an operating system rather than an exact host type, read /host-types with eseries_get on the target system and use a matching returned code, name, or index. Host type codes vary by controller.`
const ModifyHost = `Update or delete a host on a storage system by system name. Update renames the host, changes its host type, or moves it into or out of a host group. Use add_host_port and remove_host_port to change its ports.`
const AddHostPort = `Add host ports (initiators) to a host on a storage system by system name.`
const RemoveHostPort = `Remove host ports (initiators) from a host on a storage system by system name.`

const CreateHostGroup = `Create a host group (host cluster) on a storage system by system name, optionally with existing hosts as members.`
const ModifyHostGroup = `Update or delete a host group (host cluster) on a storage system by system name. Update renames the host group or adds existing hosts to it.`

const CreateVolumeMapping = `Create a volume mapping on a storage system by system name. Maps a volume to a host or a host group, optionally at a given LUN number, making the volume accessible to its host ports.`
const DeleteVolumeMapping = `Delete a volume mapping on a storage system by system name. Removes the mapping between a volume and a host or host group.`

const CreateSnapshotGroup = `Create a snapshot group for a volume on a storage system by system name. The snapshot group allocates a repository volume that holds the volume's snapshot images.`
const ModifySnapshotGroup = `Update or delete a snapshot group on a storage system by system name. Deleting a snapshot group also deletes its snapshot images and repository volume.`

const CreateSnapshot = `Create a snapshot (snapshot image) of a volume in one of its snapshot groups on a storage system by system name. On success, report that the snapshot was created. Use the sequence number in this result for the new image, if present; a group listing may also contain older images.`
const DeleteSnapshot = `Delete a snapshot (snapshot image) from a snapshot group on a storage system by system name. E-Series deletes snapshot images oldest first. The success result identifies the deleted image by its snapshot group and sequence number. Use that result to confirm which single image was deleted. A pre-delete listing is not evidence of any other image's current state.`

const ListESeriesEndpoints = `List E-Series REST endpoints in the catalog.
Paths are relative to the storage system, i.e. /volumes means /devmgr/v2/storage-systems/{system-id}/volumes.
Only use match when you know the path prefix (e.g. "/volumes", "/hosts").
For keyword searches use search_eseries_endpoints instead.`

const SearchESeriesEndpoints = `Search the catalog by keyword across endpoint paths, summaries, and tags (e.g. "volume", "host", "snapshot").`

const DescribeESeriesEndpoint = `List the fields, query parameters and path parameters of an endpoint. Call before eseries_get to learn the field names of the returned objects and the path parameters a templated path needs.`

const ESeriesGet = `Execute a read-only GET against any E-Series SANtricity Web Services REST endpoint of a storage system.
Don't know the path? Call search_eseries_endpoints first.
Unsure which fields exist? Call once with max_records=1 to see one full object, then request only the fields you need for the full list.

RULES:
1. Paths are relative to the storage system: /volumes, /hosts, /storage-pools, /volume-mappings. Do not add /devmgr/v2 or the system id.
2. The API returns whole objects and cannot select fields or filter by name, so always set 'fields' to the top-level fields you need.
   BAD:  {"system_name":"es1","path":"/volumes"}
   GOOD: {"system_name":"es1","path":"/volumes","fields":"label,id,capacity,volumeGroupRef,mapped"}
3. Looking for specific items? Use 'match' instead of fetching everything and searching the result.
   RIGHT: {"system_name":"es1","path":"/volumes","fields":"id,label,capacity","match":{"label":"<volume>"}}
   For volumes in a storage pool, use the pool's id from /storage-pools as the volumeGroupRef match value on both /volumes and /thin-volumes. For unmapped volumes, use {"mapped":"false"} in match.
4. To query a resource by id (e.g. /volumes/{volume-id}):
   a. {"system_name":"es1","path":"/volumes","fields":"id","match":{"label":"<volume>"}}
   b. {"system_name":"es1","path":"/volumes/{volume-id}","path_params":{"volume-id":"<id-from-a>"}}

Parameters:
- fields:      comma-separated top-level fields to keep, e.g. "label,capacity,raidLevel"
- match:       keep array items whose top-level fields equal these values (as strings), e.g. {"label":"vol1"} or {"mapped":"true"}
- filters:     query parameters the endpoint supports (see describe_eseries_endpoint), sent to the storage system as-is
- path_params: values for {param} placeholders in templated paths, e.g. {"volume-id":"0200..."}
- max_records: cap result count; omit to return all

Useful paths: /storage-pools, /volumes, /hosts, /host-groups, /host-types, /volume-mappings, /snapshot-groups, /snapshot-images, /drives, /controllers, /iscsi/target-settings.

Example — list all volumes:
{"system_name":"es1","path":"/volumes","fields":"label,capacity,raidLevel,volumeGroupRef,mapped,status"}

Example — host ports of a host:
{"system_name":"es1","path":"/hosts","fields":"label,hostSidePorts,clusterRef","match":{"label":"host1"}}`
