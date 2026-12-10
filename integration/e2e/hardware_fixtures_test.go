// © 2026 NetApp Inc., and its contributors

package e2e

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/netapp/eseries-mcp/eseries"
)

type hardwareWriteRun struct {
	array                 *hardwareController
	spec                  exampleCase
	caseID, nonce         string
	drives                []string
	raid, media           string
	names, ports          map[string]string
	objects               map[string]*hardwareObject
	hostType              uint64
	wireCount             int
	poolCandidates        bool
	mutationErr           error
	snapshotSequence      string
	resolvedMappingLUN    string
	baselineSnapshotRepos map[string]bool
}

func hardwareRequirement(id string, opts *hardwareWrite, selected string) string {
	switch id {
	case "inventory", "controllers", "critical-mel", "unmapped-volumes", "volume-fields", "pool-fields":
		return ""
	case "delete-pool-cascade":
		return "blocked: the checked-in API contract can read thin volumes but has no verified create and cleanup contract for a disposable thin volume and its expandable repository"
	case "create-raid1", "create-ddp", "rename-pool", "refuse-pool-cascade",
		"create-volume", "expand-volume", "expand-rename-volume", "delete-volume",
		"create-linux-host", "create-vmware-host", "add-nqn", "remove-iqn", "create-host-group", "add-host-membership", "delete-host",
		"map-host", "map-host-group", "unmap-host", "create-snapshot-group", "create-snapshot", "delete-snapshot", "delete-snapshot-group":
		if opts == nil || opts.Case != id || selected != id {
			return "requires selecting this case individually and explicitly opting in to its disposable write fixtures in private hardware settings"
		}
	default:
		return "blocked: no verified hardware prerequisites or projection for this published case"
	}
	return ""
}

func hardwareReadCase(c exampleCase) bool {
	return c.steps[0][0].name == inventoryTool || c.steps[0][0].name == queryTool
}

func newHardwareWrite(a *hardwareController, id string, c exampleCase, opts *hardwareWrite) (*hardwareWriteRun, error) {
	random := make([]byte, 8)
	if _, err := rand.Read(random); err != nil {
		return nil, errors.New("cannot establish a unique hardware fixture namespace")
	}
	w := &hardwareWriteRun{array: a, spec: c, caseID: id, nonce: hex.EncodeToString(random), objects: map[string]*hardwareObject{},
		names: map[string]string{}, ports: map[string]string{}, drives: slices.Clone(opts.DriveIDs), raid: "raid1"}
	for i, name := range []string{poolLabel, renamedPool, ddpLabel, volumeLabel, newVolume, dataStore, hostLabel, vmwareLabel, secondVMware, thirdVMware, groupLabel, snapshotLabel} {
		w.names[name] = fmt.Sprintf("ee%s_%02d", w.nonce, i+1)
	}
	w.ports[fixtureIQN] = "iqn.2024-01.com.example:e2e-" + w.nonce
	w.ports[sentinelPort] = "iqn.2024-01.com.example:e2e-other-" + w.nonce
	w.ports[fixtureNQN] = "nqn.2014-08.org.nvmexpress:uuid:" + w.nonce[:8] + "-" + w.nonce[8:12] + "-4" + w.nonce[13:16] + "-a000-000000000001"

	if id == "create-ddp" {
		w.raid, w.media = "raidDiskPool", "ssd"
	}
	if hardwareNeedsPool(id) {
		n := 2
		if id == "create-ddp" {
			n = 11
		}
		if len(w.drives) != n {
			return nil, fmt.Errorf("requires exactly %d explicitly approved idle drive IDs for the run-owned pool", n)
		}
		unique := map[string]bool{}
		for _, drive := range w.drives {
			if !hardwareRef(drive) || unique[drive] {
				return nil, errors.New("approved drive IDs must be distinct SANtricity references")
			}
			unique[drive] = true
		}
	}
	for _, protocol := range hardwareProtocols(id) {
		if !slices.Contains(opts.Protocols, protocol) {
			return nil, fmt.Errorf("requires private confirmation of %s support on the isolated test system", protocol)
		}
	}
	if id == "create-vmware-host" {
		if len(opts.FCWWPNs) != 2 {
			return nil, errors.New("requires two tester-owned idle FC WWPNs, not arbitrary synthetic fabric identities")
		}
		for i, alias := range []string{firstFCWire, secondFCWire} {
			port := eseries.NormalizePortID(opts.FCWWPNs[i])
			if b, err := hex.DecodeString(port); err != nil || len(b) != 8 || port == w.ports[firstFCWire] {
				return nil, errors.New("FC WWPNs must be valid and distinct")
			}
			w.ports[alias] = port
		}
	}
	return w, nil
}

func hardwareNeedsPool(id string) bool {
	switch id {
	case "create-raid1", "create-ddp", "rename-pool", "refuse-pool-cascade", "create-volume", "delete-volume",
		"expand-volume", "expand-rename-volume", "map-host", "map-host-group", "unmap-host",
		"create-snapshot-group", "create-snapshot", "delete-snapshot", "delete-snapshot-group":
		return true
	}
	return false
}

func hardwareProtocols(id string) []string {
	switch id {
	case "create-linux-host", "remove-iqn", "delete-host", "map-host", "unmap-host":
		return []string{"iscsi"}
	case "add-nqn":
		return []string{"iscsi", "nvmeof"}
	case "create-vmware-host":
		return []string{"fc"}
	}
	return nil
}

func (w *hardwareWriteRun) track(key string, aliases ...string) *hardwareObject {
	collection, _ := splitResource(key)
	o := &hardwareObject{collection: collection}
	for _, alias := range aliases {
		o.names = append(o.names, w.names[alias])
	}
	w.objects[key] = o
	return o
}

func (w *hardwareWriteRun) provision(ctx context.Context, o *hardwareObject, body record) (record, error) {
	if err := w.checkCreate(ctx, o, body); err != nil {
		return nil, err
	}
	_, status, sendErr := w.mutate(ctx, post(o.collection, body))
	if sendErr != nil || !hardwareAccepted(status) {
		return nil, fmt.Errorf("fixture creation in %s was not confirmed (HTTP %d); no retry", o.collection, status)
	}
	return w.claimAndVerify(ctx, o)
}

func (w *hardwareWriteRun) claimAndVerify(ctx context.Context, o *hardwareObject) (record, error) {
	if err := w.claim(ctx, o); err != nil {
		return nil, err
	}
	return w.verifyOwned(ctx, o)
}

func (w *hardwareWriteRun) checkCreate(ctx context.Context, o *hardwareObject, body record) error {
	for _, parent := range o.links {
		if _, err := w.verifyOwned(ctx, parent); err != nil {
			return err
		}
	}
	switch o.collection {
	case hwPool:
		if err := w.driveScope(ctx, ""); err != nil {
			return err
		}
	case hwVol:
		pool, err := w.verifyOwned(ctx, o.links["volumeGroupRef"])
		want, sizeKnown := hardwareNaturalNumber(body["size"])
		free, freeKnown := hardwareNaturalNumber(pool["freeSpace"])
		if err != nil || !sizeKnown || !freeKnown || free < want {
			return errors.New("run-owned pool does not confirm enough free capacity for the fixture")
		}
	case hwHost:
		if err := w.checkPortsFree(ctx, body); err != nil {
			return err
		}
	case hwMap:
		target := o.links["mapRef"]
		if target.collection == hwGroup {
			empty, err := w.verifyMembers(ctx, nil)
			if err != nil || !empty {
				return errors.New("mapping group is not independently confirmed empty")
			}
		} else {
			row, err := w.verifyOwned(ctx, target)
			if err != nil || !hardwareNull(row["clusterRef"]) ||
				!hardwareExactPorts(row, []string{w.ports[fixtureIQN], w.ports[sentinelPort]}) {
				return errors.New("mapping host has changed initiators or membership")
			}
		}
	case hwSG:
		rows, err := w.array.rows(ctx, hwRepo)
		if err != nil {
			return fmt.Errorf("firmware must expose snapshot repository inventory: %w", err)
		}
		w.baselineSnapshotRepos = map[string]bool{}
		for _, row := range rows {
			ref := hardwareStr(row, "id")
			if !hardwareRef(ref) || w.baselineSnapshotRepos[ref] {
				return errors.New("snapshot repository inventory lacks unique IDs")
			}
			w.baselineSnapshotRepos[ref] = true
		}
	case hwImage:
		if err := w.verifySnapshotDependents(ctx, o.links["pitGroupRef"]); err != nil {
			return err
		}
	}
	return w.begin(ctx, o)
}

func (w *hardwareWriteRun) findHostType(ctx context.Context, vmware bool) error {
	rows, err := w.array.rows(ctx, "/host-types")
	if err != nil {
		return fmt.Errorf("cannot read required host types: %w", err)
	}
	codes := []string{"linux", "lnxalua"}
	if vmware {
		codes = []string{"vmwtpgsalua"}
	}
	for _, code := range codes {
		var suitable []record
		for _, row := range rows {
			if sameName(hardwareStr(row, "code"), code) {
				suitable = append(suitable, row)
			}
		}
		if len(suitable) == 1 {
			row := suitable[0]
			n, ok := hardwareNaturalNumber(row["index"])
			if ok && n <= 65535 && (w.caseID != "add-nqn" || row["nvmeSupported"] == true) {
				w.hostType = n
				return nil
			}
		}
	}
	return errors.New("firmware did not identify one suitable Linux/VMware host type (including NVMe support when required)")
}

func (w *hardwareWriteRun) host(ctx context.Context, key, alias string, addPorts bool) error {
	o := w.track(key, alias)
	body := rec("name", o.names[0], "hostType", rec("index", w.hostType))
	if addPorts {
		body["ports"] = []any{
			rec("type", "iscsi", "port", w.ports[fixtureIQN], "label", o.names[0]+"_1"),
			rec("type", "iscsi", "port", w.ports[sentinelPort], "label", o.names[0]+"_2"),
		}
	}
	row, err := w.provision(ctx, o, body)
	if err != nil {
		return err
	}
	ports := []string{}
	if addPorts {
		ports = append(ports, w.ports[fixtureIQN], w.ports[sentinelPort])
	}
	if !hardwareNull(row["clusterRef"]) || !hardwareExactPorts(row, ports) {
		return errors.New("host fixture did not establish the requested ungrouped host and initiators")
	}
	return nil
}

func (w *hardwareWriteRun) prepare(ctx context.Context) error {
	id := w.caseID
	if err := w.preflightCleanup(ctx); err != nil {
		return err
	}
	if hardwareNeedsPool(id) {
		if _, _, err := w.candidates(ctx); err != nil {
			return err
		}
		alias := poolLabel
		switch id {
		case "create-ddp":
			alias = ddpLabel
		case "refuse-pool-cascade":
			alias = renamedPool
		}
		pool := w.track(poolKey, alias)
		if id == "rename-pool" {
			pool.names = append(pool.names, w.names[renamedPool])
		}
		if id == "create-raid1" || id == "create-ddp" {
			return nil
		}
		if _, err := w.provision(ctx, pool, rec("name", pool.names[0], "raidLevel", w.raid, "diskDriveIds", w.drives)); err != nil {
			return err
		}
		if id == "rename-pool" || id == "refuse-pool-cascade" {
			return nil
		}
		vlabel := volumeLabel
		switch id {
		case "delete-volume":
			vlabel = newVolume
		case "map-host-group":
			vlabel = dataStore
		}
		volume := w.track(volumeKey, vlabel)
		volume.links = map[string]*hardwareObject{"volumeGroupRef": pool}
		if id == "expand-rename-volume" {
			volume.names = append(volume.names, w.names[newVolume])
		}
		if id == "create-volume" {
			return nil
		}
		start := hardwareFixtureVolumeSize(id)
		row, err := w.provision(ctx, volume, rec("name", volume.names[0], "poolId", pool.id, "sizeUnit", "bytes", "size", start, "segSize", 128))
		if err != nil {
			return err
		}
		if row["mapped"] != false || row["capacity"] != start {
			return errors.New("fixture volume was not confirmed unmapped at the required starting capacity")
		}
		if hardwareExpansionCase(id) {
			// Start the model only once the independently owned fixture can
			// accept expansion. An optimal status alone is not proof.
			if err := w.waitExpansionFixture(ctx, volume); err != nil {
				return err
			}
		}
	}
	switch id {
	case "create-linux-host", "create-vmware-host":
		if err := w.findHostType(ctx, id == "create-vmware-host"); err != nil {
			return err
		}
		alias := hostLabel
		if id == "create-vmware-host" {
			alias = vmwareLabel
		}
		w.track(hostKey, alias)
	case "add-nqn", "remove-iqn", "delete-host", "map-host", "unmap-host":
		if err := w.findHostType(ctx, false); err != nil {
			return err
		}
		if err := w.host(ctx, hostKey, hostLabel, true); err != nil {
			return err
		}
	case "create-host-group", "add-host-membership":
		if err := w.findHostType(ctx, true); err != nil {
			return err
		}
		for _, fixture := range [][2]string{{esxKey, vmwareLabel}, {esxTwoKey, secondVMware}} {
			if err := w.host(ctx, fixture[0], fixture[1], false); err != nil {
				return err
			}
		}
		if id == "add-host-membership" {
			if err := w.host(ctx, esxThreeKey, thirdVMware, false); err != nil {
				return err
			}
		}
	}
	switch id {
	case "create-host-group", "add-host-membership", "map-host-group":
		group := w.track(groupKey, groupLabel)
		body := rec("name", group.names[0])
		if id == "add-host-membership" {
			body["hosts"] = []string{w.objects[esxKey].id}
		}
		if id != "create-host-group" {
			if _, err := w.provision(ctx, group, body); err != nil {
				return err
			}
		}
	}
	switch id {
	case "map-host", "map-host-group", "unmap-host":
		target := w.objects[hostKey]
		if id == "map-host-group" {
			target = w.objects[groupKey]
		}
		mapping := w.track(mappingKey)
		mapping.links = map[string]*hardwareObject{"volumeRef": w.objects[volumeKey], "mapRef": target}
		if id == "unmap-host" {
			if _, err := w.provision(ctx, mapping, rec("targetId", target.id, "mappableObjectId", w.objects[volumeKey].id, "lun", 7)); err != nil {
				return err
			}
		}
	case "create-snapshot-group", "create-snapshot", "delete-snapshot", "delete-snapshot-group":
		return w.prepareSnapshots(ctx)
	}
	return nil
}

// Do not provision fixtures on firmware where their independently enforced
// teardown cannot even inspect the required relationships.
func (w *hardwareWriteRun) preflightCleanup(ctx context.Context) error {
	require := map[string][]string{}
	if hardwareNeedsPool(w.caseID) {
		require[hwVol], require[hwThin] = []string{"volumeGroupRef"}, []string{"volumeGroupRef"}
		if slices.Contains([]string{"create-volume", "expand-volume", "expand-rename-volume", "delete-volume",
			"map-host", "map-host-group", "unmap-host", "create-snapshot-group", "create-snapshot", "delete-snapshot", "delete-snapshot-group"}, w.caseID) {
			require[hwSG] = []string{"baseVolume"}
			require[hwMap] = []string{"volumeRef"}
		}
	}
	switch w.caseID {
	case "create-linux-host", "create-vmware-host", "add-nqn", "remove-iqn", "delete-host",
		"create-host-group", "add-host-membership", "map-host", "map-host-group", "unmap-host":
		require[hwMap] = append(require[hwMap], "mapRef")
		require[hwHost] = nil
	case "create-snapshot-group", "create-snapshot", "delete-snapshot", "delete-snapshot-group":
		require[hwImage], require[hwRepo] = []string{"pitGroupRef"}, nil
		require["/snapshot-volumes"], require["/snapshot-schedules"] = []string{"baseVol"}, []string{"targetObject"}
	}
	for _, path := range slices.Sorted(maps.Keys(require)) {
		rows, err := w.array.rows(ctx, path)
		if err != nil {
			return fmt.Errorf("cleanup prerequisite: cannot read %s: %w", path, err)
		}
		for _, row := range rows {
			for _, ref := range require[path] {
				if !hardwareRef(hardwareStr(row, ref)) {
					return fmt.Errorf("cleanup prerequisite: %s does not expose unambiguous %s relations", path, ref)
				}
			}
			if path == hwHost {
				if _, err := hardwareHostPorts(row); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func (w *hardwareWriteRun) checkHostPorts(row record) error {
	ports, err := hardwareHostPorts(row)
	if err != nil {
		return err
	}
	for _, port := range ports {
		address := eseries.NormalizePortID(hardwareStr(port, "address"))
		if !slices.Contains(slices.Collect(maps.Values(w.ports)), address) {
			return errors.New("run-owned host contains a non-fixture initiator")
		}
		var want string
		switch {
		case strings.HasPrefix(address, "iqn."):
			want = "iscsi"
		case strings.HasPrefix(address, "nqn."):
			want = "nvmeof"
		default:
			want = "fc"
		}
		if !sameName(hardwareStr(port, "type"), want) {
			return errors.New("fixture initiator has an unexpected protocol")
		}
	}
	return nil
}

func hardwareExactPorts(row record, want []string) bool {
	ports, err := hardwareHostPorts(row)
	if err != nil || len(ports) != len(want) {
		return false
	}
	actual := make([]string, 0, len(ports))
	for _, port := range ports {
		actual = append(actual, eseries.NormalizePortID(hardwareStr(port, "address")))
	}
	want = slices.Clone(want)
	slices.Sort(actual)
	slices.Sort(want)
	return slices.Equal(actual, want)
}

func (w *hardwareWriteRun) checkPortsFree(ctx context.Context, body record) error {
	ports, _ := body["ports"].([]any)
	if len(ports) == 0 {
		return nil
	}
	want := make(map[string]bool, len(ports))
	for _, v := range ports {
		var r record
		switch p := v.(type) {
		case record:
			r = p
		case map[string]any:
			r = p
		}
		address := eseries.NormalizePortID(hardwareStr(r, "port"))
		if address == "" || want[address] || !slices.Contains(slices.Collect(maps.Values(w.ports)), address) {
			return errors.New("initiator is outside the unique fixture scope")
		}
		want[address] = true
	}
	rows, err := w.array.rows(ctx, hwHost)
	if err != nil {
		return err
	}
	for _, row := range rows {
		ports, err := hardwareHostPorts(row)
		if err != nil {
			return err
		}
		for _, port := range ports {
			if want[eseries.NormalizePortID(hardwareStr(port, "address"))] {
				return errors.New("a permitted fixture initiator is already assigned to a host")
			}
		}
	}
	return nil
}

func (w *hardwareWriteRun) argument(value any) any {
	switch v := value.(type) {
	case string:
		if name, ok := w.names[v]; ok {
			return name
		}
		if port, ok := w.ports[eseries.NormalizePortID(v)]; ok {
			return port
		}
		return v
	case map[string]any:
		out := make(map[string]any, len(v))
		for k, child := range v {
			out[k] = w.argument(child)
		}
		return out
	case []any:
		out := make([]any, len(v))
		for i, child := range v {
			out[i] = w.argument(child)
		}
		return out
	default:
		return v
	}
}

func (w *hardwareWriteRun) toolArgs(a allowedExampleCall, args record) record {
	out := w.argument(map[string]any(args)).(map[string]any)
	if a.step == nil {
		return out
	}
	switch a.step.name {
	case "create_host":
		out["host_type"] = strconv.FormatUint(w.hostType, 10)
	case "create_snapshot_group":
		out["repository_pool_name"] = w.objects[poolKey].names[0]
	case "delete_snapshot":
		out["sequence_number"] = w.snapshotSequence
	}
	return out
}
