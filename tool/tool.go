// © 2026 NetApp Inc., and its contributors

package tool

type ListSystemParams struct{}

type StoragePoolCreate struct {
	System     string   `json:"system_name" jsonschema:"Use the name field from list_registered_systems, not array_name."`
	Name       string   `json:"pool_name" jsonschema:"storage pool name"`
	RaidLevel  string   `json:"raid_level" jsonschema:"RAID level: raid0, raid1, raid5, raid6 for a volume group, or ddp for a Dynamic Disk Pool"`
	DriveIDs   []string `json:"drive_ids,omitzero" jsonschema:"identifiers of the unassigned drives to use. Do not set with drive_count"`
	DriveCount int      `json:"drive_count,omitzero" jsonschema:"number of unassigned drives to use; the storage system picks the recommended drives. Do not set with drive_ids"`
	MediaType  string   `json:"drive_media_type,omitzero" jsonschema:"drive media type to pick from when drive_count is set: hdd or ssd"`
}

type StoragePoolModify struct {
	System            string            `json:"system_name" jsonschema:"Use the name field from list_registered_systems, not array_name."`
	Operation         string            `json:"operation" jsonschema:"storage pool operation type (e.g., update, delete)"`
	Name              string            `json:"pool_name" jsonschema:"storage pool name"`
	DeleteVolumes     bool              `json:"delete_volumes,omitzero" jsonschema:"Required true for deletion even if the pool appears empty. Consents to deleting the pool and all its volumes including thin volumes"`
	StoragePoolUpdate StoragePoolUpdate `json:"pool_update,omitzero" jsonschema:"update storage pool operation"`
}

type StoragePoolUpdate struct {
	NewName string `json:"new_pool_name,omitzero" jsonschema:"new storage pool name for rename operation"`
}

type VolumeCreate struct {
	System        string `json:"system_name" jsonschema:"Use the name field from list_registered_systems, not array_name."`
	Pool          string `json:"pool_name" jsonschema:"name of the storage pool (volume group or Dynamic Disk Pool) to create the volume in"`
	Name          string `json:"volume_name" jsonschema:"volume name"`
	Size          string `json:"size" jsonschema:"size of the volume (e.g., '10GB', '1TB')"`
	SegmentSizeKB int    `json:"segment_size_kb,omitzero" jsonschema:"segment size in KiB (e.g., 32, 64, 128, 256, 512). Defaults to 128. Dynamic Disk Pools only support 128"`
	DataAssurance *bool  `json:"data_assurance_enabled,omitzero" jsonschema:"enable Data Assurance (T10 PI) for the volume"`
}

type VolumeModify struct {
	System                 string       `json:"system_name" jsonschema:"Use the name field from list_registered_systems, not array_name."`
	Operation              string       `json:"operation" jsonschema:"volume operation type (e.g., update, delete)"`
	Name                   string       `json:"volume_name" jsonschema:"volume name"`
	AllowDeleteWhileMapped bool         `json:"allow_delete_while_mapped,omitzero" jsonschema:"Allows deletion of a mapped volume. This parameter should be used with caution"`
	VolumeUpdate           VolumeUpdate `json:"volume_update,omitzero" jsonschema:"update volume operation"`
}

type VolumeUpdate struct {
	NewName string `json:"new_volume_name,omitzero" jsonschema:"new volume name for rename operation"`
	Size    string `json:"size,omitzero" jsonschema:"target size of the volume (e.g., '20GB'). The current size needs no expansion; smaller sizes are rejected"`
}

type HostPort struct {
	Type  string `json:"type" jsonschema:"host port type: iscsi, fc, nvmeof, ib or sas"`
	Port  string `json:"port" jsonschema:"host port identifier: iSCSI IQN, FC WWPN, NVMe host NQN, IB GUID or SAS address"`
	Label string `json:"label,omitzero" jsonschema:"host port label. Defaults to the host name followed by a number"`
}

type HostCreate struct {
	System    string     `json:"system_name" jsonschema:"Use the name field from list_registered_systems, not array_name."`
	Name      string     `json:"host_name" jsonschema:"host name"`
	HostType  string     `json:"host_type,omitzero" jsonschema:"host type code, name or index returned by /host-types on the target system. Do not guess a code or omit it when the user requests an operating system. Omit only to use the controller's default host type"`
	HostGroup string     `json:"host_group_name,omitzero" jsonschema:"host group to add the host to"`
	Ports     []HostPort `json:"ports,omitzero" jsonschema:"host ports (initiators) of the host"`
}

type HostModify struct {
	System     string     `json:"system_name" jsonschema:"Use the name field from list_registered_systems, not array_name."`
	Operation  string     `json:"operation" jsonschema:"host operation type (e.g., update, delete)"`
	Name       string     `json:"host_name" jsonschema:"host name"`
	HostUpdate HostUpdate `json:"host_update,omitzero" jsonschema:"update host operation"`
}

type HostUpdate struct {
	NewName             string `json:"new_host_name,omitzero" jsonschema:"new host name for rename operation"`
	HostType            string `json:"host_type,omitzero" jsonschema:"new host operating system type as a code, name or index from /host-types"`
	HostGroup           string `json:"host_group_name,omitzero" jsonschema:"host group to move the host into"`
	RemoveFromHostGroup bool   `json:"remove_from_host_group,omitzero" jsonschema:"remove the host from its host group. Do not set with host_group_name"`
}

type HostPortChange struct {
	System string     `json:"system_name" jsonschema:"Use the name field from list_registered_systems, not array_name."`
	Host   string     `json:"host_name" jsonschema:"host name"`
	Ports  []HostPort `json:"ports" jsonschema:"host ports to add"`
}

type HostPortRemove struct {
	System string   `json:"system_name" jsonschema:"Use the name field from list_registered_systems, not array_name."`
	Host   string   `json:"host_name" jsonschema:"host name"`
	Ports  []string `json:"ports" jsonschema:"identifiers of the host ports to remove: iSCSI IQN, FC WWPN, NVMe host NQN, IB GUID or SAS address"`
}

type HostGroupCreate struct {
	System string   `json:"system_name" jsonschema:"Use the name field from list_registered_systems, not array_name."`
	Name   string   `json:"host_group_name" jsonschema:"host group name"`
	Hosts  []string `json:"host_names,omitzero" jsonschema:"names of existing hosts to add to the host group"`
}

type HostGroupModify struct {
	System          string          `json:"system_name" jsonschema:"Use the name field from list_registered_systems, not array_name."`
	Operation       string          `json:"operation" jsonschema:"host group operation type (e.g., update, delete)"`
	Name            string          `json:"host_group_name" jsonschema:"host group name"`
	HostGroupUpdate HostGroupUpdate `json:"host_group_update,omitzero" jsonschema:"update host group operation"`
}

type HostGroupUpdate struct {
	NewName  string   `json:"new_host_group_name,omitzero" jsonschema:"new host group name for rename operation"`
	AddHosts []string `json:"add_host_names,omitzero" jsonschema:"names of existing hosts to add to the host group"`
}

type VolumeMapping struct {
	System    string `json:"system_name" jsonschema:"Use the name field from list_registered_systems, not array_name."`
	Volume    string `json:"volume_name" jsonschema:"volume name"`
	Host      string `json:"host_name,omitzero" jsonschema:"host to map the volume to. Set exactly one of host_name and host_group_name"`
	HostGroup string `json:"host_group_name,omitzero" jsonschema:"host group to map the volume to. Set exactly one of host_name and host_group_name"`
}

type VolumeMappingCreate struct {
	System    string `json:"system_name" jsonschema:"Use the name field from list_registered_systems, not array_name."`
	Volume    string `json:"volume_name" jsonschema:"volume name"`
	Host      string `json:"host_name,omitzero" jsonschema:"host to map the volume to. Set exactly one of host_name and host_group_name"`
	HostGroup string `json:"host_group_name,omitzero" jsonschema:"host group to map the volume to. Set exactly one of host_name and host_group_name"`
	LUN       *int   `json:"lun,omitzero" jsonschema:"LUN number for the mapping. Defaults to the next free LUN"`
}

type SnapshotGroupCreate struct {
	System               string   `json:"system_name" jsonschema:"Use the name field from list_registered_systems, not array_name."`
	Name                 string   `json:"snapshot_group_name" jsonschema:"snapshot group name"`
	Volume               string   `json:"volume_name" jsonschema:"name of the base volume"`
	RepositoryPool       string   `json:"repository_pool_name,omitzero" jsonschema:"storage pool for the repository volume. Defaults to the storage system's choice"`
	RepositoryPercentage *float64 `json:"repository_percentage,omitzero" jsonschema:"repository size as a percentage of the base volume size (e.g., 20)"`
	WarningThreshold     *int     `json:"warning_threshold,omitzero" jsonschema:"repository utilization warning threshold percentage"`
	AutoDeleteLimit      *int     `json:"auto_delete_limit,omitzero" jsonschema:"number of snapshots to keep; when non-zero the oldest snapshot is deleted automatically"`
	FullPolicy           string   `json:"full_policy,omitzero" jsonschema:"action when the repository is full: purgepit (delete the oldest snapshot) or failbasewrites"`
}

type SnapshotGroupModify struct {
	System              string              `json:"system_name" jsonschema:"Use the name field from list_registered_systems, not array_name."`
	Operation           string              `json:"operation" jsonschema:"snapshot group operation type (e.g., update, delete)"`
	Name                string              `json:"snapshot_group_name" jsonschema:"snapshot group name"`
	SnapshotGroupUpdate SnapshotGroupUpdate `json:"snapshot_group_update,omitzero" jsonschema:"update snapshot group operation"`
}

type SnapshotGroupUpdate struct {
	NewName          string `json:"new_snapshot_group_name,omitzero" jsonschema:"new snapshot group name for rename operation"`
	WarningThreshold *int   `json:"warning_threshold,omitzero" jsonschema:"repository utilization warning threshold percentage"`
	AutoDeleteLimit  *int   `json:"auto_delete_limit,omitzero" jsonschema:"number of snapshots to keep; when non-zero the oldest snapshot is deleted automatically"`
	FullPolicy       string `json:"full_policy,omitzero" jsonschema:"action when the repository is full: purgepit or failbasewrites"`
}

type SnapshotCreate struct {
	System        string `json:"system_name" jsonschema:"Use the name field from list_registered_systems, not array_name."`
	SnapshotGroup string `json:"snapshot_group_name" jsonschema:"snapshot group to create the snapshot (snapshot image) in"`
}

type SnapshotDelete struct {
	System         string `json:"system_name" jsonschema:"Use the name field from list_registered_systems, not array_name."`
	SnapshotGroup  string `json:"snapshot_group_name" jsonschema:"snapshot group of the snapshot"`
	SequenceNumber string `json:"sequence_number" jsonschema:"pitSequenceNumber of the snapshot image, from /snapshot-images"`
}

type ESeriesGetParams struct {
	System     string            `json:"system_name" jsonschema:"Use the name field from list_registered_systems, not array_name."`
	Fields     string            `json:"fields,omitzero" jsonschema:"a single comma-separated string, not an array, of top-level fields to keep in each returned object, e.g. \"label,capacity,raidLevel\". Omit to return whole objects"`
	Path       string            `json:"path" jsonschema:"E-Series REST API path relative to the storage system, e.g. /volumes or /hosts/{host-id}. A full /devmgr/v2/storage-systems/{system-id}/... path is also accepted"`
	PathParams map[string]string `json:"path_params,omitzero" jsonschema:"values for path placeholders other than system-id when the path contains {param} segments, e.g. {\"volume-id\":\"02000000...\"}. Get the id first from the collection endpoint."`
	Filters    map[string]string `json:"filters,omitzero" jsonschema:"query parameters supported by the endpoint, as a JSON object (see describe_eseries_endpoint)"`
	Match      map[string]string `json:"match,omitzero" jsonschema:"keep only array items whose top-level fields equal these values, compared as strings, e.g. {\"label\":\"vol1\"}"`
	MaxRecords int               `json:"max_records,omitzero" jsonschema:"limit results. omit to return all records"`
}

type ListEndpointsParams struct {
	Match string `json:"match,omitzero" jsonschema:"optional substring or keyword to filter endpoint paths and summaries; omit to return all"`
}

type SearchEndpointsParams struct {
	Query string `json:"query" jsonschema:"keyword to search across endpoint paths, summaries and tags"`
}

type DescribeEndpointParams struct {
	Path string `json:"path" jsonschema:"E-Series REST API path relative to the storage system, e.g. /volumes"`
}
