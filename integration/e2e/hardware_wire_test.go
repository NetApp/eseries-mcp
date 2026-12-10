// © 2026 NetApp Inc., and its contributors

package e2e

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/netapp/eseries-mcp/eseries"
)

func (w *hardwareWriteRun) wireValue(v any, contextObject *hardwareObject, refs map[string]string) any {
	switch x := v.(type) {
	case record:
		out := rec()
		for k, value := range x {
			out[k] = w.wireValue(value, contextObject, refs)
		}
		return out
	case inAnyOrder:
		out := make(inAnyOrder, 0, len(x))
		for _, value := range x {
			out = append(out, w.wireValue(value, contextObject, refs))
		}
		return out
	case []string:
		if slices.Equal(x, exampleDiskIDs(2)) || slices.Equal(x, exampleDiskIDs(11)) {
			out := make(inAnyOrder, 0, len(w.drives))
			for _, drive := range w.drives {
				out = append(out, drive)
			}
			return out
		}
		out := make([]string, 0, len(x))
		for _, value := range x {
			out = append(out, w.wireValue(value, contextObject, refs).(string))
		}
		return out
	case stringValue:
		if contextObject != nil && contextObject.collection == hwHost && x.fallback == anyPortLabel.fallback {
			label := contextObject.names[0]
			return oneOf{label + "_1", label + "_2", label + "_3"}
		}
	case string:
		if ref, ok := refs[x]; ok {
			return ref
		}
		return w.argument(x)
	}
	return v
}

func (w *hardwareWriteRun) wireReferences(ctx context.Context) (map[string]string, error) {
	out := map[string]string{}
	for key, o := range w.objects {
		if o.id != "" {
			_, ref := splitResource(key)
			out[ref] = o.id
		}
	}
	if w.caseID == "remove-iqn" {
		row, err := w.verifyOwned(ctx, w.objects[hostKey])
		if err != nil {
			return nil, err
		}
		ports, err := hardwareHostPorts(row)
		if err != nil {
			return nil, err
		}
		for _, p := range ports {
			if eseries.NormalizePortID(hardwareStr(p, "address")) == w.ports[fixtureIQN] {
				if out["port-owned"] != "" {
					return nil, errors.New("fixture IQN resolved ambiguously")
				}
				out["port-owned"] = hardwareStr(p, "id")
			}
		}
		if out["port-owned"] == "" {
			return nil, errors.New("fixture IQN was not found on the verified host")
		}
	}
	return out, nil
}

func (w *hardwareWriteRun) wireObject(wanted exampleMutation) (*hardwareObject, bool) {
	if o := w.objects[wanted.path]; o != nil {
		return o, false
	}
	if base, ok := strings.CutSuffix(wanted.path, "/expand"); ok {
		return w.objects[base], false
	}
	switch wanted.path {
	case hwPool, hwVol, hwHost, hwGroup, hwMap, hwSG, hwImage:
		for _, key := range []string{poolKey, volumeKey, hostKey, groupKey, mappingKey, snapshotGroupKey, snapshotImageKey} {
			if o := w.objects[key]; o != nil && o.collection == wanted.path {
				return o, true
			}
		}
	}
	return nil, false
}

func (w *hardwareWriteRun) matchWire(ctx context.Context, got exampleMutation) (*hardwareObject, bool, error) {
	if w.wireCount >= len(w.spec.rest) {
		return nil, false, errors.New("REST mutation exceeds the exact published action budget")
	}
	refs, err := w.wireReferences(ctx)
	if err != nil {
		return nil, false, err
	}
	for _, step := range w.spec.rest[w.wireCount] {
		o, create := w.wireObject(step)
		if o == nil {
			return nil, false, errors.New("published mutation did not resolve to a fixture object")
		}
		path := o.collection
		if !create {
			path += "/" + o.id
			if strings.HasSuffix(step.path, "/expand") {
				path += "/expand"
			}
		}
		want := w.wireValue(step.body, o, refs).(record)
		if create && o.collection == hwHost {
			want["hostType"] = rec("index", w.hostType)
		}
		if create && o.collection == hwSG {
			want["storagePoolId"] = w.objects[poolKey].id
		}
		if got.method == step.method && got.path == path && got.query == step.query && matchesRecord(got.body, want) {
			return o, create, nil
		}
	}
	return nil, false, errors.New("REST method, fixture identity, or exact mutation payload did not match the published action")
}

func (w *hardwareWriteRun) allowREST(ctx context.Context, got exampleMutation) ([]byte, int, error) {
	raw, status, err := w.applyREST(ctx, got)
	if err != nil {
		w.mutationErr = err
	}
	return raw, status, err
}

func (w *hardwareWriteRun) applyREST(ctx context.Context, got exampleMutation) ([]byte, int, error) {
	if w.mutationErr != nil {
		return nil, 0, errors.New("further requests denied after an unsuccessful or unconfirmed hardware operation")
	}
	if got.method == http.MethodPost && got.path == hwPool+"/candidates" {
		if w.spec.candidateRAID == "" || w.poolCandidates || w.wireCount != 0 || got.query != "" ||
			!matchesRecord(got.body, w.spec.candidateBody()) {
			return nil, 0, errors.New("pool candidate request outside the permitted RAID/media scope")
		}
		w.poolCandidates = true
		return w.candidates(ctx)
	}
	o, create, err := w.matchWire(ctx, got)
	if err != nil {
		return nil, 0, err
	}
	switch {
	case create:
		if o.collection == hwHost || o.collection == hwGroup {
			if err := w.verifyFixtureHosts(ctx); err != nil {
				return nil, 0, err
			}
		}
		if o.collection == hwPool && !w.poolCandidates {
			return nil, 0, errors.New("pool create did not obtain an exact approved SANtricity candidate")
		}
		if err := w.checkCreate(ctx, o, got.body); err != nil {
			return nil, 0, err
		}
	case got.method == http.MethodDelete:
		if err := w.verifyDelete(ctx, o); err != nil {
			return nil, 0, err
		}
	default:
		if err := w.verifyUpdate(ctx, o, got); err != nil {
			return nil, 0, err
		}
	}
	var expansion *hardwareExpansionObservation
	if hardwareExpansionRequest(o, got) {
		observation := w.observeExpansion(ctx, o, got)
		expansion = &observation
		if observation.maximum == "below" || observation.action == "initializing" ||
			observation.action == "expanding" || observation.volume == "offline" || observation.volume == "failed" {
			return nil, 0, observation.failure("preflight", 0, nil)
		}
	}
	w.wireCount++ // A submitted operation is never replayed, even if its response is lost.
	raw, status, err := w.mutate(ctx, got)
	if err != nil || !hardwareAccepted(status) {
		if expansion != nil {
			return nil, 0, expansion.failure("dispatch", status, raw)
		}
		return nil, 0, fmt.Errorf("SANtricity mutation in %s was not confirmed (HTTP %d); no retry", o.collection, status)
	}
	if err := w.verifyAfterREST(ctx, o, got, create); err != nil {
		if expansion != nil {
			observed := w.observeExpansion(ctx, o, got)
			return nil, 0, fmt.Errorf("%w: %w", observed.failure("post-state", status, nil), err)
		}
		return nil, 0, err
	}
	return raw, status, nil
}

func (w *hardwareWriteRun) verifyFixtureHosts(ctx context.Context) error {
	var groupID string
	if w.caseID == "add-host-membership" {
		group := w.objects[groupKey]
		if _, err := w.verifyOwned(ctx, group); err != nil {
			return err
		}
		groupID = group.id
		if err := w.ensureNoRefs(ctx, hwMap, "mapRef", groupID); err != nil {
			return err
		}
		if _, err := w.verifyMembers(ctx, []string{esxKey}); err != nil {
			return err
		}
	}
	for _, key := range []string{esxKey, esxTwoKey, esxThreeKey} {
		o := w.objects[key]
		if o == nil {
			continue
		}
		row, err := w.verifyOwned(ctx, o)
		if err != nil {
			return err
		}
		if !hardwareExactPorts(row, nil) {
			return errors.New("membership target has acquired non-empty host ports")
		}
		hostType, ok := hardwareNaturalNumber(row["hostTypeIndex"])
		if !ok || hostType != w.hostType {
			return errors.New("membership fixture has changed host type")
		}
		if key == esxKey && groupID != "" {
			if row["clusterRef"] != groupID {
				return errors.New("membership fixture lost the original group member")
			}
		} else if !hardwareNull(row["clusterRef"]) {
			return errors.New("host acquired group membership outside the expected prerequisite")
		}
		if err := w.ensureNoRefs(ctx, hwMap, "mapRef", o.id); err != nil {
			return err
		}
	}
	return nil
}

func (w *hardwareWriteRun) verifyUpdate(ctx context.Context, o *hardwareObject, got exampleMutation) error {
	row, err := w.verifyOwned(ctx, o)
	if err != nil {
		return err
	}
	if name, ok := got.body["name"].(string); ok {
		rows, err := w.array.rows(ctx, o.collection)
		if err != nil {
			return err
		}
		for _, r := range rows {
			if sameName(hardwareStr(r, "label"), name) {
				return errors.New("the private rename target is no longer absent")
			}
		}
	}
	switch o.collection {
	case hwPool:
		return w.verifyDelete(ctx, o) // The rename fixture was provisioned empty.
	case hwVol:
		if row["mapped"] != false {
			return errors.New("volume expansion/rename target is no longer unmapped")
		}
		if w.wireCount > 0 && row["capacity"] != bytesForGiB(200) {
			return errors.New("refusing to rename before independently confirming the exact target capacity")
		}
		if w.wireCount == 0 {
			pool, err := w.verifyOwned(ctx, o.links["volumeGroupRef"])
			free, freeKnown := hardwareNaturalNumber(pool["freeSpace"])
			current, currentKnown := hardwareNaturalNumber(row["capacity"])
			target, targetKnown := hardwareNaturalNumber(got.body["expansionSize"])
			if err != nil || row["capacity"] != hardwareFixtureVolumeSize(w.caseID) ||
				!freeKnown || !currentKnown || !targetKnown || target <= current || free < target-current {
				return errors.New("volume expansion needs the verified starting capacity and room for the exact target in the run-owned pool")
			}
		}
	case hwHost:
		if got.body["ports"] != nil {
			return w.checkPortsFree(ctx, got.body)
		}
		if got.body["groupId"] != nil {
			if _, err := w.verifyOwned(ctx, w.objects[groupKey]); err != nil {
				return err
			}
			return w.verifyFixtureHosts(ctx)
		}
	case hwGroup:
		return w.verifyFixtureHosts(ctx)
	}
	return nil
}

func (w *hardwareWriteRun) verifyAfterREST(ctx context.Context, o *hardwareObject, got exampleMutation, create bool) error {
	if got.method == http.MethodDelete {
		return w.confirmAbsent(ctx, o)
	}
	if create {
		if w.caseID == "create-snapshot" && o.collection == hwImage {
			row, err := w.claimAndVerify(ctx, o)
			if err == nil {
				w.snapshotSequence, err = hardwareImageSequence(row)
			}
			return err
		}
		if _, err := w.claimAndVerify(ctx, o); err != nil {
			return err
		}
	}
	return hardwarePoll(ctx, 10, func() (bool, error) {
		row, err := w.verifyOwned(ctx, o)
		if err != nil {
			return false, err
		}
		if name, ok := got.body["name"].(string); ok && row["label"] != name {
			return false, nil
		}
		switch w.caseID {
		case "create-volume", "expand-volume", "expand-rename-volume":
			want := bytesForGiB(200)
			if create {
				want = bytesForGiB(100)
			}
			return row["capacity"] == want && row["mapped"] == false, nil
		case "create-linux-host", "create-vmware-host", "add-nqn", "remove-iqn":
			var want []string
			switch w.caseID {
			case "create-vmware-host":
				want = []string{w.ports[firstFCWire], w.ports[secondFCWire]}
			case "add-nqn":
				want = []string{w.ports[fixtureIQN], w.ports[sentinelPort], w.ports[fixtureNQN]}
			case "remove-iqn":
				want = []string{w.ports[sentinelPort]}
			default:
				want = []string{w.ports[fixtureIQN]}
			}
			hostType, ok := hardwareNaturalNumber(row["hostTypeIndex"])
			return hardwareExactPorts(row, want) && ok && hostType == w.hostType && hardwareNull(row["clusterRef"]), nil
		case "create-host-group", "add-host-membership":
			want := []string{esxKey, esxTwoKey}
			if w.caseID == "add-host-membership" {
				want = []string{esxKey, esxThreeKey}
			}
			return w.verifyMembers(ctx, want)
		case "map-host", "map-host-group":
			lun, ok := hardwareNaturalNumber(row["lun"])
			if !ok || w.caseID == "map-host-group" && lun != 10 {
				return false, nil
			}
			w.resolvedMappingLUN = strconv.FormatUint(lun, 10)
			return true, nil
		case "create-snapshot-group":
			if percentage, ok := row["repositoryPercentage"]; ok && percentage != float64(20) {
				return false, errors.New("snapshot repository did not report the requested percentage")
			}
		}
		return true, nil
	})
}

func (w *hardwareWriteRun) verifyMembers(ctx context.Context, want []string) (bool, error) {
	group := w.objects[groupKey]
	if _, err := w.verifyOwned(ctx, group); err != nil {
		return false, err
	}
	rows, err := w.array.rows(ctx, hwHost)
	if err != nil {
		return false, err
	}
	found := map[string]bool{}
	for _, row := range rows {
		if row["clusterRef"] != group.id {
			continue
		}
		ref := hardwareStr(row, "id")
		if !slices.ContainsFunc(want, func(key string) bool { return w.objects[key].id == ref }) {
			return false, errors.New("host group acquired membership outside the expected fixture set")
		}
		found[ref] = true
	}
	return len(found) == len(want), nil
}

func (w *hardwareWriteRun) verifyScenario(ctx context.Context) error {
	switch w.caseID {
	case "refuse-pool-cascade":
		if w.wireCount != 0 {
			return errors.New("consent scenario dispatched a mutation")
		}
		return w.verifyDelete(ctx, w.objects[poolKey])
	case "unmap-host":
		row, err := w.verifyOwned(ctx, w.objects[volumeKey])
		if err != nil || row["mapped"] != false {
			return errors.New("fixture volume was not confirmed unmapped after removal")
		}
	case "delete-snapshot", "create-snapshot":
		if _, err := w.verifyOwned(ctx, w.objects[hardwareOtherImage]); err != nil {
			return errors.New("independent snapshot image disappeared during the case")
		}
	}
	if w.wireCount != len(w.spec.rest) {
		return errors.New("candidate did not perform the exact published REST mutation set")
	}
	return nil
}

func (w *hardwareWriteRun) readPaths() []string {
	paths := []string{"/host-types", hwMap, hwGroup, hwHost, hwPool, hwVol, hwThin, hwSG, hwImage}
	return slices.DeleteFunc(paths, func(path string) bool {
		if w.spec.restReadAllowed(path) {
			return false
		}
		return !slices.ContainsFunc(slices.Collect(maps.Values(w.objects)), func(o *hardwareObject) bool { return o.collection == path })
	})
}
