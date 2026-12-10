// © 2026 NetApp Inc., and its contributors

package e2e

import (
	"errors"
	"maps"
	"slices"
	"strings"

	"github.com/netapp/eseries-mcp/eseries"
)

const hardwareDeleteSnapshotSequenceAlias = "41"

func (w *hardwareWriteRun) projectedName(private string) string {
	for alias, label := range w.names {
		if label == private {
			return alias
		}
	}
	return ""
}

func (w *hardwareWriteRun) projectedID(private string) string {
	if !hardwareRef(private) {
		return ""
	}
	for _, k := range slices.Sorted(maps.Keys(w.objects)) {
		if w.objects[k].id == private {
			_, ref := splitResource(k)
			return ref
		}
	}
	return ""
}

func (w *hardwareWriteRun) projectRows(path string, rows []record) (string, error) {
	if path == "/host-types" {
		matches := false
		for _, row := range rows {
			n, ok := hardwareNaturalNumber(row["index"])
			if ok && n == w.hostType {
				matches = true
			}
		}
		if !matches {
			return "[]", nil
		}
		if w.caseID == "create-vmware-host" {
			return hardwareEncode([]record{rec("code", "VmwTPGSALUA", "index", 10, "name", "VMware ESXi")})
		}
		return hardwareEncode([]record{rec("code", "LINUX", "index", 28, "name", "Linux DM-MP (Kernel 3.10 or later)")})
	}
	public := publicHardwareCollection(path)
	collection := []record{}
	for _, row := range rows {
		if w.ownedByID(public, hardwareStr(row, "id")) == nil {
			continue
		}
		item := rec("id", w.projectedID(hardwareStr(row, "id")))
		if alias := w.projectedName(hardwareStr(row, "label")); alias != "" {
			item["label"] = alias
		}
		for _, key := range []string{"volumeGroupRef", "volumeRef", "mapRef", "baseVolume", "pitGroupRef", "clusterRef"} {
			if alias := w.projectedID(hardwareStr(row, key)); alias != "" {
				item[key] = alias
			}
		}
		for _, key := range []string{"mapped", "capacity", "freeSpace", "totalRaidedSpace"} {
			if v, ok := row[key].(bool); ok && key == "mapped" {
				item[key] = v
			} else if n, ok := hardwareNaturalNumber(row[key]); ok {
				item[key] = n
			}
		}
		if public == hwHost {
			ports, err := hardwareHostPorts(row)
			if err != nil {
				return "", err
			}
			var safe []record
			for _, port := range ports {
				for alias, address := range w.ports {
					if address != eseries.NormalizePortID(hardwareStr(port, "address")) {
						continue
					}
					switch kind := strings.ToLower(hardwareStr(port, "type")); kind {
					case "iscsi", "fc", "nvmeof":
						safe = append(safe, rec("address", alias, "type", kind))
					}
				}
			}
			item["hostSidePorts"] = safe
		}
		if public == hwImage && w.caseID == "delete-snapshot" && item["id"] == "image-owned" {
			item["pitSequenceNumber"] = hardwareDeleteSnapshotSequenceAlias
		}
		collection = append(collection, item)
	}
	if path != public && public != "unknown collection" {
		if len(collection) != 1 {
			return "", errors.New("detail read did not resolve exactly one owned fixture")
		}
		return hardwareEncode(collection[0])
	}
	return hardwareEncode(collection)
}
