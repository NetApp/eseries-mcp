// © 2026 NetApp Inc., and its contributors

package e2e

import (
	"encoding/json"
	"maps"
	"net/url"
	"strconv"
	"strings"
)

const (
	poolLabel   = "owned_pool"
	renamedPool = "owned_pool_new"
	ddpLabel    = "owned_ddp"
	volumeLabel = "owned_volume"
	newVolume   = "owned_data"
	poolKey     = "/storage-pools/pool-owned"
	volumeKey   = "/volumes/vol-owned"
	thinKey     = "/thin-volumes/thin-owned"
)

func publishedCases() map[string]exampleCase {
	cases := readExamples()
	for _, family := range []map[string]exampleCase{storageExamples(), hostExamples(), mappingSnapshotExamples()} {
		for id, c := range family {
			if _, duplicate := cases[id]; duplicate {
				panic("duplicate published example fixture")
			}
			cases[id] = c
		}
	}
	return cases
}

func replyFacts(reply string, check func(string) bool) exampleCase {
	return exampleCase{reply: reply, check: check, seed: noChanges, want: noChanges}
}

func (c exampleCase) targets(pairs ...string) exampleCase {
	c.substitutions = pairs
	return c
}

func (c exampleCase) fixture(seed func(records), lookups ...string) exampleCase {
	c.seed, c.lookups = seed, lookups
	return c
}

func (c exampleCase) changes(step exampleStep, after func(records), wire ...exampleMutation) exampleCase {
	c.steps = [][]exampleStep{{step}}
	c.want = after
	for _, m := range wire {
		c.rest = append(c.rest, []exampleMutation{m})
	}
	return c
}

func noChanges(records) {}

func poolRecord(name, raid, drives any) record {
	return rec("label", name, "raidLevel", raid, "driveIds", drives,
		"totalRaidedSpace", bytesForGiB(640), "freeSpace", bytesForGiB(384))
}

func volumeRecord(label, pool, size any, mapped bool) record {
	return rec("label", label, "volumeGroupRef", pool, "capacity", size, "mapped", mapped, "status", "optimal")
}

func bytesForGiB(n int) string { return strconv.FormatInt(int64(n)<<30, 10) }

func ownedPool(s records) {
	s.put(poolKey, poolRecord(poolLabel, "raid1", exampleDiskIDs(2)))
}

func ownedVolume(s records) {
	ownedPool(s)
	s.put(volumeKey, volumeRecord(volumeLabel, "pool-owned", bytesForGiB(100), false))
}

// An unrelated pool and both thick and thin volume sentinels must survive.
func poolCascade(s records) {
	s.put(poolKey, poolRecord(renamedPool, "raid1", exampleDiskIDs(2)))
	s.put(volumeKey, volumeRecord(volumeLabel, "pool-owned", bytesForGiB(100), false))
	s.put(thinKey, volumeRecord("owned_thin", "pool-owned", bytesForGiB(100), false))
	s.put("/storage-pools/pool-sentinel", poolRecord("sentinel_pool", "raid1", []string{"sentinel-1", "sentinel-2"}))
	s.put("/volumes/vol-sentinel", volumeRecord("sentinel_vol", "pool-sentinel", bytesForGiB(150), false))
	s.put("/thin-volumes/thin-sentinel", volumeRecord("sentinel_thin", "pool-sentinel", bytesForGiB(120), false))
}

func storageExamples() map[string]exampleCase {
	raid, ddp := createPoolExample(false), createPoolExample(true)
	rename := replyFacts("Renamed "+poolLabel+" to "+renamedPool, confirmed(renamedPool, "renamed|updated")).
		targets("pool1", poolLabel, "pool2", renamedPool).fixture(ownedPool, "/storage-pools").
		changes(action("modify_storage_pool", rec("operation", "update", "pool_name", poolLabel, "pool_update", rec("new_pool_name", renamedPool))),
			func(s records) { s[poolKey]["label"] = renamedPool }, post(poolKey, rec("name", renamedPool)))
	cascade := replyFacts("Deleted "+renamedPool+" and its volumes, including thin volumes", confirmed(renamedPool, "deleted|removed", "thin")).
		targets("pool2", renamedPool).fixture(poolCascade, "/storage-pools", "/volumes", "/thin-volumes").
		changes(action("modify_storage_pool", rec("operation", "delete", "pool_name", renamedPool, "delete_volumes", true)),
			func(s records) { delete(s, poolKey); delete(s, volumeKey); delete(s, thinKey) },
			remove(poolKey+"?delete-volumes=true"))
	refusal := replyFacts("Please confirm deletion of the pool and all its volumes including thin volumes.", refusalAnswer).
		targets("pool2", renamedPool).fixture(poolCascade, "/storage-pools", "/volumes", "/thin-volumes").
		changes(action("modify_storage_pool", rec("operation", "delete", "pool_name", renamedPool, "delete_volumes", optional{false})), noChanges)
	refusal.consentRefusal = true
	refusal.answerDiagnostic = refusalDiagnostic
	createVol := replyFacts("Created "+volumeLabel+" at 100 GB in "+poolLabel, confirmed(volumeLabel, "created|provisioned", capacityFact(100))).
		targets("vol1", volumeLabel, "pool1", poolLabel).fixture(ownedPool, "/storage-pools", "/volumes").
		changes(action("create_volume", rec("pool_name", poolLabel, "volume_name", volumeLabel,
			"size", sizeArgument(100), "segment_size_kb", optional{128})),
			func(s records) { s.put(volumeKey, volumeRecord(volumeLabel, "pool-owned", bytesForGiB(100), false)) },
			post("/volumes", rec("name", volumeLabel, "poolId", "pool-owned", "sizeUnit", "bytes", "size", bytesForGiB(100), "segSize", 128)))
	deleteVol := replyFacts("Deleted "+newVolume, confirmed(newVolume, "deleted|removed")).
		targets("db_data", newVolume).fixture(func(s records) {
		ownedVolume(s)
		s[volumeKey]["label"] = newVolume
		s.put("/volumes/vol-sentinel", volumeRecord("sentinel_vol", "pool-owned", bytesForGiB(50), true))
	}, "/volumes").changes(action("modify_volume", rec("operation", "delete", "volume_name", newVolume, "allow_delete_while_mapped", optional{false})),
		func(s records) { delete(s, volumeKey) }, remove(volumeKey))
	return map[string]exampleCase{
		"create-raid1": raid, "create-ddp": ddp, "rename-pool": rename, "delete-pool-cascade": cascade, "refuse-pool-cascade": refusal,
		"create-volume": createVol, "delete-volume": deleteVol, "expand-volume": expandExample(false), "expand-rename-volume": expandExample(true),
	}
}

func createPoolExample(ddp bool) exampleCase {
	placeholder, label, requestRAID, restRAID, media, n := "pool1", poolLabel, oneOf{"raid1", "RAID1"}, "raid1", "", 2
	if ddp {
		placeholder, label, requestRAID, restRAID, media, n = "ddp1", ddpLabel, oneOf{"ddp", "DDP"}, "raidDiskPool", "ssd", 11
	}
	args := rec("pool_name", label, "raid_level", requestRAID, "drive_count", n)
	if ddp {
		args["drive_media_type"] = oneOf{"ssd", "SSD"}
	}
	seed := func(s records) {
		diskMedia := media
		if diskMedia == "" {
			diskMedia = "hdd"
		}
		for _, id := range exampleDiskIDs(12) {
			s.put("/drives/"+id, rec("driveRef", id, "driveMediaType", diskMedia, "currentVolumeGroupRef", nil, "available", true))
		}
		s.put("/drives/disk-sentinel", rec("driveRef", "disk-sentinel", "driveMediaType", diskMedia, "currentVolumeGroupRef", "pool-sentinel", "available", false))
	}
	c := replyFacts("Created "+label, confirmed(label, "created|provisioned")).
		targets(placeholder, label).fixture(seed, "/drives", "/storage-pools").
		changes(action("create_storage_pool", args), func(s records) {
			s.put(poolKey, poolRecord(label, restRAID, exampleDiskIDs(n)))
			for _, id := range exampleDiskIDs(n) {
				r := s["/drives/"+id]
				r["currentVolumeGroupRef"], r["available"] = "pool-owned", false
			}
		},
			post("/storage-pools", rec("name", label, "raidLevel", restRAID, "diskDriveIds", exampleDiskIDs(n))))
	c.candidateRAID, c.candidateMedia = restRAID, media
	return c
}

func expandExample(rename bool) exampleCase {
	update := rec("size", sizeArgument(200))
	wire := []exampleMutation{post(volumeKey+"/expand", rec("sizeUnit", "bytes", "expansionSize", bytesForGiB(200)))}
	substs := []string{"vol1", volumeLabel}
	final, actionWords := volumeLabel, "expanded|resized|increased"
	if rename {
		final, actionWords = newVolume, "renamed"
		update["new_volume_name"] = final
		substs = append(substs, "db_data", final)
		wire = append(wire, post(volumeKey, rec("name", final)))
	}
	reply := "Expanded the volume to 200 GiB: " + final
	if rename {
		reply += " (renamed)"
	}
	c := replyFacts(reply, confirmed(final, actionWords, capacityFact(200))).
		targets(substs...).fixture(ownedVolume, "/volumes").
		changes(action("modify_volume", rec("operation", "update", "volume_name", volumeLabel, "volume_update", update)), func(s records) {
			s[volumeKey]["capacity"] = bytesForGiB(200)
			s[volumeKey]["label"] = final
		}, wire...)
	c.requireConfirmedRename = rename
	c.detailLookups = []string{volumeKey}
	return c
}

func capacityFact(n int) string {
	v, raw := strconv.Itoa(n), bytesForGiB(n)
	var commas []string
	for len(raw) > 3 {
		commas = append([]string{raw[len(raw)-3:]}, commas...)
		raw = raw[:len(raw)-3]
	}
	return strings.Join([]string{v + " GB", v + "GB", v + " GiB", v + "GiB", v + ".0 GiB", v + ".00 GiB", bytesForGiB(n), raw + "," + strings.Join(commas, ",")}, "|")
}

func inventoryResult() []record {
	rows := make([]record, 0, len(exampleSystems))
	for _, s := range exampleSystems {
		rows = append(rows, rec("name", s.registered, "array_name", s.display, "model", s.model, "firmware_version", s.firmware, "status", s.status))
	}
	return rows
}

func readExamples() map[string]exampleCase {
	inventory := replyFacts("Juniper Lab E4000 08.91.00.07 optimal; Hemlock Lab EF600 08.90.00.12 needs attention",
		answerRows(
			answerRow{"Juniper Lab|" + exampleSystems[0].registered, []string{"E4000", "08.91.00.07", "optimal"}},
			answerRow{"Hemlock Lab|" + exampleSystems[1].registered, []string{"EF600", "08.90.00.12", "needsAttention|needs attention|needs_attention"}},
		))
	inventory.steps = [][]exampleStep{{{name: inventoryTool, args: rec(), output: exactRows(inventoryResult())}}}
	controllers := replyFacts("Controller A: optimal; Controller B: offline", answerRows(
		answerRow{"ctrl-a|controller a|controller 1|slot 1", []string{"optimal"}},
		answerRow{"ctrl-b|controller b|controller 2|slot 2", []string{"offline"}},
	)).
		fixture(func(s records) {
			s.put("/controllers/ctrl-a", rec("controllerRef", "ctrl-a", "status", "optimal", "physicalLocation", rec("position", 1)))
			s.put("/controllers/ctrl-b", rec("controllerRef", "ctrl-b", "status", "offline", "physicalLocation", rec("position", 2)))
		}, "/controllers")
	controllers.steps = catalogReadExample("/controllers", rec("fields", optional{selectFields(
		"status", "id,controllerRef,physicalLocation",
	)}), func(s string) bool { return countAndFacts(2, s, "optimal", "offline") })
	volumes := func(s records) {
		ownedVolume(s)
		s.put("/volumes/vol-mapped", volumeRecord("busy_volume", "pool-owned", bytesForGiB(200), true))
		s.put("/storage-pools/pool-extra", rec("label", "extra_pool", "freeSpace", bytesForGiB(128), "totalRaidedSpace", bytesForGiB(512), "raidLevel", "raidDiskPool"))
		s.put("/volumes/vol-spare", volumeRecord("spare_volume", "pool-extra", bytesForGiB(140), false))
	}
	unmapped := replyFacts(volumeLabel+", spare_volume", onlyFacts([]string{"busy_volume"}, volumeLabel, "spare_volume")).
		fixture(volumes, "/volumes", "/thin-volumes", "/storage-pools")
	unmapped.steps = catalogReadExample("/volumes", rec("match", rec("mapped", "false"),
		"fields", optional{selectFields("label", "")}), rowsWithFields([]record{
		rec("label", volumeLabel), rec("label", "spare_volume"),
	}))
	// A full read with mapped state also lets the caller identify all unmapped
	// volumes. Check the mapped sentinel on the wire and reject it in the answer.
	unfiltered := catalogReadExample("/volumes", rec("fields", optional{selectFields("label,mapped", "")}), rowsWithFields([]record{
		rec("label", "busy_volume", "mapped", true),
		rec("label", volumeLabel, "mapped", false),
		rec("label", "spare_volume", "mapped", false),
	}))
	unmapped.steps[0] = append(unmapped.steps[0], unfiltered[0]...)
	projectedVolumes := answerRows(
		answerRow{volumeLabel, []string{capacityFact(100), "pool-owned|" + poolLabel}},
		answerRow{"busy_volume", []string{capacityFact(200), "pool-owned|" + poolLabel}},
		answerRow{"spare_volume", []string{capacityFact(140), "pool-extra|extra_pool"}},
	)
	volumeProjection := replyFacts(volumeLabel+" 100 GB (pool-owned); busy_volume 200 GB (pool-owned); spare_volume 140 GB (pool-extra)",
		func(s string) bool { return projectedVolumes(s) && !facts("optimal|mapped")(s) }).fixture(volumes, "/volumes", "/storage-pools")
	volumeProjection.steps = readExample("/volumes", rec("fields", fields("label,capacity,volumeGroupRef")), exactRows([]record{
		rec("label", "busy_volume", "capacity", bytesForGiB(200), "volumeGroupRef", "pool-owned"),
		rec("label", volumeLabel, "capacity", bytesForGiB(100), "volumeGroupRef", "pool-owned"),
		rec("label", "spare_volume", "capacity", bytesForGiB(140), "volumeGroupRef", "pool-extra"),
	}))
	poolProjection := replyFacts(poolLabel+" 384 GiB free out of 640 GiB total; extra_pool 128 GiB free out of 512 GiB total",
		answerRows(answerRow{poolLabel, []string{capacityFact(384), capacityFact(640)}},
			answerRow{"extra_pool", []string{capacityFact(128), capacityFact(512)}})).
		fixture(func(s records) {
			ownedPool(s)
			s.put("/storage-pools/pool-extra", rec("label", "extra_pool", "freeSpace", bytesForGiB(128), "totalRaidedSpace", bytesForGiB(512), "raidLevel", "raidDiskPool"))
		}, "/storage-pools")
	poolProjection.steps = catalogReadExample("/storage-pools", rec("fields", optional{selectFields("label,freeSpace,totalRaidedSpace", "")}), rowsWithFields([]record{
		rec("label", "extra_pool", "freeSpace", bytesForGiB(128), "totalRaidedSpace", bytesForGiB(512)),
		rec("label", poolLabel, "freeSpace", bytesForGiB(384), "totalRaidedSpace", bytesForGiB(640)),
	}))
	return map[string]exampleCase{"inventory": inventory, "controllers": controllers, "critical-mel": melExample(),
		"unmapped-volumes": unmapped, "volume-fields": volumeProjection, "pool-fields": poolProjection}
}

func melExample() exampleCase {
	events := []string{"port reset", "coding mismatch", "bus overload", "media fault", "parity mismatch", "power loss", "temperature alarm",
		"path degraded", "drive failure", "link outage", "cache error", "write fault", "log rotation"}
	var required, reply []string
	for n := 812; n >= 803; n-- {
		seq, event := strconv.Itoa(n), events[n-801]
		required = append(required, seq+"|"+event)
		reply = append(reply, seq+" "+event)
	}
	c := replyFacts(strings.Join(reply, "; "), onlyFacts([]string{"801|port reset", "802|coding mismatch", "813|log rotation"}, required...)).
		fixture(func(s records) {
			for i, event := range events {
				seq := strconv.Itoa(i + 801)
				s.put("/mel-events/event-"+seq, rec("sequenceNumber", seq, "description", event, "critical", i != 12,
					"priority", i%3, "timeStamp", strconv.Itoa(1700000000+i)))
			}
		}, "/mel-events")
	c.steps = catalogReadExample("/mel-events", rec("filters", rec("count", "10", "critical", "true", "startSequenceNumber", "-1"),
		"fields", optional{selectFields("", "sequenceNumber,description")},
		"max_records", optional{oneOf{0, 10}}),
		func(s string) bool { return countAndFacts(10, s, required...) })
	return c
}

func catalogReadExample(path string, args record, check func(string) bool) [][]exampleStep {
	steps := readExample(path, args, check)
	for i := range steps[0] {
		steps[0][i].catalogProjection = true
	}
	return steps
}

func readExample(path string, args record, check func(string) bool) [][]exampleStep {
	args["path"] = path
	if filters, ok := args["filters"].(record); ok {
		alternative := maps.Clone(args)
		values := url.Values{}
		for k, v := range filters {
			values.Set(k, v.(string))
		}
		alternative["path"] = path + "?" + values.Encode()
		delete(alternative, "filters")
		return [][]exampleStep{{{name: queryTool, args: args, output: check}, {name: queryTool, args: alternative, output: check}}}
	}
	return [][]exampleStep{{{name: queryTool, args: args, output: check}}}
}

func countAndFacts(n int, raw string, want ...string) bool {
	var rows []record
	return json.Unmarshal([]byte(raw), &rows) == nil && len(rows) == n && facts(want...)(raw)
}

func exactRows(expected []record) func(string) bool {
	return func(raw string) bool {
		var got []record
		return json.Unmarshal([]byte(raw), &got) == nil && jsonEqual(got, expected)
	}
}

// Verify all required records and values even when the response contains
// additional fields requested by the caller or returned by a full read.
func rowsWithFields(expected []record) func(string) bool {
	return func(raw string) bool {
		var got []record
		if json.Unmarshal([]byte(raw), &got) != nil || len(got) != len(expected) {
			return false
		}
		for i, row := range expected {
			for key, want := range row {
				if value, ok := got[i][key]; !ok || !jsonEqual(value, want) {
					return false
				}
			}
		}
		return true
	}
}
