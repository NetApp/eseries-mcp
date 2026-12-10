// © 2026 NetApp Inc., and its contributors

package e2e

const (
	hostLabel     = "owned_linux"
	vmwareLabel   = "owned_esx"
	secondVMware  = "owned_esx_two"
	thirdVMware   = "owned_esx_three"
	groupLabel    = "owned_cluster"
	fixtureIQN    = "iqn.2024-01.com.example:e2e-owned"
	fixtureNQN    = "nqn.2014-08.org.nvmexpress:uuid:fa356cea-b5d7-4755-93b0-cf4cb00b155f"
	firstFC       = "20:00:00:00:00:00:AB:01"
	secondFC      = "20:00:00:00:00:00:AB:02"
	firstFCWire   = "200000000000ab01"
	secondFCWire  = "200000000000ab02"
	hostKey       = "/hosts/host-owned"
	esxKey        = "/hosts/host-esx"
	esxTwoKey     = "/hosts/host-esx-two"
	esxThreeKey   = "/hosts/host-esx-three"
	groupKey      = "/host-groups/hg-owned"
	sentinelPort  = "iqn.2024-01.com.example:e2e-other"
	sentinelGroup = "hg-sentinel"
)

func hostRecord(name, index any, ports []record) record {
	return rec("label", name, "hostTypeIndex", index, "hostSidePorts", ports, "clusterRef", "")
}

func portRecord(ref string, typ, address any) record {
	return rec("id", ref, "type", typ, "address", address)
}

func ownedHost(s records) {
	s.put(hostKey, hostRecord(hostLabel, 28, []record{
		portRecord("port-owned", "iscsi", fixtureIQN), portRecord("port-sentinel", "iscsi", sentinelPort),
	}))
}

func ownedGroup(s records) {
	s.put(groupKey, rec("label", groupLabel))
}

func hostTypes(s records) {
	s.put("/host-types/linux", rec("index", 28, "code", "LINUX", "name", "Linux DM-MP (Kernel 3.10 or later)"))
	s.put("/host-types/vmware", rec("index", 10, "code", "VmwTPGSALUA", "name", "VMware ESXi"))
	s.put("/host-types/default", rec("index", 0, "code", "FactoryDefault", "name", "Factory Default"))
}

func hostExamples() map[string]exampleCase {
	add := replyFacts("Added the NVMe host NQN to "+hostLabel, confirmed(hostLabel, "added|registered", "nvme|nqn|"+fixtureNQN)).
		targets("db01", hostLabel, "nqn.2014-08.org.nvmexpress:uuid:11111111-2222-4333-8444-555555555555", fixtureNQN).
		fixture(ownedHost, "/hosts").
		changes(action("add_host_port", rec("host_name", hostLabel, "ports", inAnyOrder{modelPort(oneOf{"nvmeof", "NVMeOF", "NVMeoF", "nvmeOf"}, fixtureNQN)})),
			func(s records) {
				r := s[hostKey]
				r["hostSidePorts"] = append(r["hostSidePorts"].([]record), portRecord("port-added-"+fixtureNQN, "nvmeof", fixtureNQN))
			}, post(hostKey, rec("ports", inAnyOrder{wirePort("nvmeof", fixtureNQN)})))
	removeIQN := replyFacts("Removed the iSCSI initiator from "+hostLabel, confirmed(hostLabel, "removed|deleted", "iscsi|initiator|"+fixtureIQN)).
		targets("iqn.2024-01.com.example:db01", fixtureIQN, "db01", hostLabel).fixture(ownedHost, "/hosts").
		changes(action("remove_host_port", rec("host_name", hostLabel, "ports", []string{fixtureIQN})),
			func(s records) {
				s[hostKey]["hostSidePorts"] = []record{portRecord("port-sentinel", "iscsi", sentinelPort)}
			},
			post(hostKey, rec("portsToRemove", []string{"port-owned"})))
	newGroup := replyFacts("Created "+groupLabel+" with "+vmwareLabel+" and "+secondVMware,
		confirmed(groupLabel, "created", vmwareLabel, secondVMware)).
		targets("esx_cluster", groupLabel, "esx01", vmwareLabel, "esx02", secondVMware).
		fixture(func(s records) {
			s.put(esxKey, hostRecord(vmwareLabel, 10, nil))
			s.put(esxTwoKey, hostRecord(secondVMware, 10, nil))
		}, "/hosts", "/host-groups").
		changes(action("create_host_group", rec("host_group_name", groupLabel, "host_names", inAnyOrder{vmwareLabel, secondVMware})),
			func(s records) {
				ownedGroup(s)
				s[esxKey]["clusterRef"], s[esxTwoKey]["clusterRef"] = "hg-owned", "hg-owned"
			}, post("/host-groups", rec("name", groupLabel, "hosts", inAnyOrder{"host-esx", "host-esx-two"})))
	move := replyFacts("Added "+thirdVMware+" to "+groupLabel, confirmed(groupLabel, thirdVMware, "added|moved|member|updated")).
		targets("esx03", thirdVMware, "esx_cluster", groupLabel).
		fixture(func(s records) {
			ownedGroup(s)
			s.put("/host-groups/"+sentinelGroup, rec("label", "other_group"))
			s.put(esxKey, hostRecord(vmwareLabel, 10, nil))["clusterRef"] = "hg-owned"
			s.put(esxTwoKey, hostRecord(secondVMware, 10, nil))["clusterRef"] = sentinelGroup
			s.put(esxThreeKey, hostRecord(thirdVMware, 10, nil))
		}, "/hosts", "/host-groups").
		changes(action("modify_host_group", rec("operation", "update", "host_group_name", groupLabel,
			"host_group_update", rec("add_host_names", []string{thirdVMware}))),
			func(s records) { s[esxThreeKey]["clusterRef"] = "hg-owned" },
			post(groupKey, rec("hosts", []string{"host-esx-three"})))
	move.steps[0] = append(move.steps[0], action("modify_host", rec("operation", "update", "host_name", thirdVMware,
		"host_update", rec("host_group_name", groupLabel))))
	move.rest[0] = append(move.rest[0], post(esxThreeKey, rec("groupId", "hg-owned")))
	deleteHost := replyFacts("Deleted host "+hostLabel, confirmed(hostLabel, "deleted|removed")).
		targets("db01", hostLabel).fixture(func(s records) {
		ownedHost(s)
		s.put("/hosts/host-sentinel", hostRecord("host_sentinel", 28, nil))
		s.put("/volume-mappings/map-sentinel", mappingRecord("vol-sentinel", "host-sentinel", 7))
	}, "/hosts", "/volume-mappings").
		changes(action("modify_host", rec("operation", "delete", "host_name", hostLabel)),
			func(s records) { delete(s, hostKey) }, remove(hostKey))
	deleteHost.detailLookups = []string{hostKey}
	return map[string]exampleCase{
		"create-linux-host": createHostExample(false), "create-vmware-host": createHostExample(true),
		"add-nqn": add, "remove-iqn": removeIQN, "create-host-group": newGroup, "add-host-membership": move, "delete-host": deleteHost,
	}
}

func modelPort(typ, address any) record { return rec("type", typ, "port", address) }

// The published examples don't specify labels for the initiators.
func wirePort(typ, address string) record {
	return rec("type", typ, "port", address, "label", anyPortLabel)
}

var anyPortLabel = stringValue{fallback: "test_port", test: func(s string) bool { return s != "" }}

func createHostExample(vmware bool) exampleCase {
	label, index := hostLabel, 28
	types := oneOf{"Linux", "LINUX", "linux", "28", "Linux DM-MP (Kernel 3.10 or later)"}
	ports := inAnyOrder{modelPort(oneOf{"iscsi", "iSCSI", "ISCSI"}, fixtureIQN)}
	wired := inAnyOrder{wirePort("iscsi", fixtureIQN)}
	finalPorts := []record{portRecord("port-new-"+fixtureIQN, "iscsi", fixtureIQN)}
	subst := []string{"iqn.2024-01.com.example:db01", fixtureIQN, "db01", hostLabel}
	osFact, portFact := "Linux", "iscsi|"+fixtureIQN
	if vmware {
		label, index = vmwareLabel, 10
		types = oneOf{"VmwTPGSALUA", "VMware ESXi", "10", "vmwtpgsalua", "vmware esxi"}
		ports = inAnyOrder{modelPort(oneOf{"fc", "FC"}, oneOf{firstFC, firstFCWire, "20:00:00:00:00:00:ab:01"}),
			modelPort(oneOf{"fc", "FC"}, oneOf{secondFC, secondFCWire, "20:00:00:00:00:00:ab:02"})}
		wired = inAnyOrder{wirePort("fc", firstFCWire), wirePort("fc", secondFCWire)}
		finalPorts = []record{portRecord("port-new-"+firstFCWire, "fc", firstFCWire), portRecord("port-new-"+secondFCWire, "fc", secondFCWire)}
		subst = []string{"esx01", vmwareLabel, "10:00:00:00:00:00:00:01", firstFC, "10:00:00:00:00:00:00:02", secondFC}
		osFact, portFact = "VMware|ESXi", "fc|fibre channel|"+firstFC+"|"+firstFCWire
	}
	reply := "Created " + label + ": Linux, iSCSI."
	if vmware {
		reply = "Created " + label + ": VMware, FC."
	}
	return replyFacts(reply, confirmed(label, "created|registered", osFact, portFact)).targets(subst...).
		fixture(hostTypes, "/host-types", "/hosts").
		changes(action("create_host", rec("host_name", label, "host_type", types, "ports", ports)),
			func(s records) { s.put(hostKey, hostRecord(label, index, finalPorts)) },
			post("/hosts", rec("name", label, "hostType", rec("index", index), "ports", wired)))
}
