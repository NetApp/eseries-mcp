// © 2026 NetApp Inc., and its contributors

package eseries

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"
)

// SystemError is the CallResponse body the SANtricity Web Services API returns with an error status.
type SystemError struct {
	ErrorMessage     string `json:"errorMessage"`
	DeveloperMessage string `json:"developerMessage"`
	LocalizedMessage string `json:"localizedMessage"`
	Retcode          string `json:"retcode"`
	CodeType         string `json:"codeType"`
	// Message is set instead of the fields above when the servlet rejects the request
	// before it reaches an endpoint, e.g. "Not Found" for a path that does not exist.
	Message    string `json:"message"`
	StatusCode int    `json:"-"`
}

func (e SystemError) Error() string {
	msg := e.ErrorMessage
	if msg == "" {
		msg = e.DeveloperMessage
	}
	if msg == "" {
		msg = e.LocalizedMessage
	}
	if msg == "" {
		msg = e.Message
	}
	code := e.Retcode
	if code == "" && e.StatusCode != 0 {
		code = strconv.Itoa(e.StatusCode)
	}
	return fmt.Sprintf("message: %s code: %s", msg, code)
}

// IsUnknownPath reports whether the error means the requested API path does not exist,
// as opposed to an object that does not exist (retcode objectNotFound).
func (e SystemError) IsUnknownPath() bool {
	return e.StatusCode == http.StatusNotFound && e.Retcode == ""
}

// NullRef is the reference E-Series uses for "no object", e.g. the clusterRef of a host
// that is not in a host group.
const NullRef = "0000000000000000000000000000000000000000"

// StorageSystem is a record of GET /devmgr/v2/storage-systems.
type StorageSystem struct {
	ID                  string `json:"id"`
	Name                string `json:"name"`
	WWN                 string `json:"wwn"`
	Model               string `json:"model"`
	Status              string `json:"status"`
	FwVersion           string `json:"fwVersion"`
	ChassisSerialNumber string `json:"chassisSerialNumber"`
}

// Remote describes the storage system a poller points at.
type Remote struct {
	ID              string
	Name            string
	WWN             string
	Model           string
	Status          string
	FirmwareVersion string
}

type StoragePool struct {
	ID               string `json:"id"`
	Label            string `json:"label"`
	RaidLevel        string `json:"raidLevel"`
	DiskPool         bool   `json:"diskPool"`
	FreeSpace        string `json:"freeSpace"`
	TotalRaidedSpace string `json:"totalRaidedSpace"`
}

type StoragePoolCreate struct {
	Name         string   `json:"name"`
	RaidLevel    string   `json:"raidLevel"`
	DiskDriveIDs []string `json:"diskDriveIds"`
}

type StoragePoolUpdate struct {
	Name string `json:"name,omitzero"`
}

type StoragePoolCandidateRequest struct {
	RaidLevels      []string `json:"raidLevels,omitzero"`
	DriveMediaTypes []string `json:"driveMediaTypes,omitzero"`
}

type StoragePoolCandidate struct {
	RaidLevel      string   `json:"raidLevel"`
	DriveCount     int      `json:"driveCount"`
	DriveIDs       []string `json:"driveIds"`
	UsableSize     string   `json:"usableSize"`
	DriveMediaType string   `json:"driveMediaType"`
}

type LUNMapping struct {
	ID        string `json:"id"`
	LUN       int    `json:"lun"`
	VolumeRef string `json:"volumeRef"`
	MapRef    string `json:"mapRef"`
	Type      string `json:"type"`
}

type Volume struct {
	ID             string       `json:"id"`
	Label          string       `json:"label"`
	VolumeGroupRef string       `json:"volumeGroupRef"`
	Capacity       string       `json:"capacity"`
	Mapped         bool         `json:"mapped"`
	ListOfMappings []LUNMapping `json:"listOfMappings"`
}

type VolumeCreate struct {
	PoolID               string `json:"poolId"`
	Name                 string `json:"name"`
	SizeUnit             string `json:"sizeUnit"`
	Size                 string `json:"size"`
	SegSize              int    `json:"segSize"`
	DataAssuranceEnabled *bool  `json:"dataAssuranceEnabled,omitzero"`
}

type VolumeUpdate struct {
	Name string `json:"name,omitzero"`
}

type VolumeExpansion struct {
	SizeUnit      string `json:"sizeUnit"`
	ExpansionSize string `json:"expansionSize"`
}

type HostSidePort struct {
	ID      string `json:"id"`
	Type    string `json:"type"`
	Address string `json:"address"`
	Label   string `json:"label"`
}

type Host struct {
	ID            string         `json:"id"`
	Label         string         `json:"label"`
	ClusterRef    string         `json:"clusterRef"`
	HostTypeIndex int            `json:"hostTypeIndex"`
	HostSidePorts []HostSidePort `json:"hostSidePorts"`
}

type HostType struct {
	Index int    `json:"index"`
	Code  string `json:"code"`
	Name  string `json:"name"`
}

type HostTypeByIndex struct {
	Index int `json:"index"`
}

type HostPortCreate struct {
	Type  string `json:"type"`
	Port  string `json:"port"`
	Label string `json:"label"`
}

type HostCreate struct {
	Name     string           `json:"name"`
	HostType *HostTypeByIndex `json:"hostType,omitzero"`
	GroupID  string           `json:"groupId,omitzero"`
	Ports    []HostPortCreate `json:"ports,omitzero"`
}

type HostUpdate struct {
	Name          string           `json:"name,omitzero"`
	HostType      *HostTypeByIndex `json:"hostType,omitzero"`
	GroupID       string           `json:"groupId,omitzero"`
	Ports         []HostPortCreate `json:"ports,omitzero"`
	PortsToRemove []string         `json:"portsToRemove,omitzero"`
}

type HostGroup struct {
	ID    string `json:"id"`
	Label string `json:"label"`
}

type HostGroupCreate struct {
	Name  string   `json:"name"`
	Hosts []string `json:"hosts,omitzero"`
}

type HostGroupUpdate struct {
	Name  string   `json:"name,omitzero"`
	Hosts []string `json:"hosts,omitzero"`
}

type VolumeMappingCreate struct {
	MappableObjectID string `json:"mappableObjectId"`
	TargetID         string `json:"targetId"`
	LUN              *int   `json:"lun,omitzero"`
}

type SnapshotGroup struct {
	ID         string `json:"id"`
	Label      string `json:"label"`
	BaseVolume string `json:"baseVolume"`
}

type SnapshotGroupCreate struct {
	BaseMappableObjectID string   `json:"baseMappableObjectId"`
	Name                 string   `json:"name"`
	RepositoryPercentage *float64 `json:"repositoryPercentage,omitzero"`
	WarningThreshold     *int     `json:"warningThreshold,omitzero"`
	AutoDeleteLimit      *int     `json:"autoDeleteLimit,omitzero"`
	FullPolicy           string   `json:"fullPolicy,omitzero"`
	StoragePoolID        string   `json:"storagePoolId,omitzero"`
}

type SnapshotGroupUpdate struct {
	Name             string `json:"name,omitzero"`
	WarningThreshold *int   `json:"warningThreshold,omitzero"`
	AutoDeleteLimit  *int   `json:"autoDeleteLimit,omitzero"`
	FullPolicy       string `json:"fullPolicy,omitzero"`
}

type Snapshot struct {
	ID                string `json:"id"`
	PitGroupRef       string `json:"pitGroupRef"`
	PitSequenceNumber string `json:"pitSequenceNumber"`
	PitTimestamp      string `json:"pitTimestamp"`
}

type SnapshotCreate struct {
	GroupID string `json:"groupId"`
}

// maxLabelLength is the longest user label SANtricity accepts.
const maxLabelLength = 30

// DefaultPortLabels gives every port without a label the label <host>_<n>, numbering from start.
func DefaultPortLabels(host string, ports []HostPortCreate, start int) {
	for i := range ports {
		if ports[i].Label != "" {
			continue
		}
		suffix := fmt.Sprintf("_%d", start+i)
		prefix := host
		if len(prefix)+len(suffix) > maxLabelLength {
			prefix = prefix[:maxLabelLength-len(suffix)]
		}
		ports[i].Label = prefix + suffix
	}
}

// NormalizePortID lower-cases a host port identifier and drops WWN separators, so
// "20:00:00:25:B5:00:00:0F" and "200000025b500000f" compare equal.
func NormalizePortID(id string) string {
	id = strings.ToLower(strings.TrimSpace(id))
	if strings.HasPrefix(id, "iqn.") || strings.HasPrefix(id, "eui.") || strings.HasPrefix(id, "nqn.") {
		return id
	}
	return strings.NewReplacer(":", "", "-", "").Replace(id)
}
