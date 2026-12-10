// © 2026 NetApp Inc., and its contributors

package e2e

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
)

const hardwareOtherImage = "/snapshot-images/hardware-other-image"

func (w *hardwareWriteRun) prepareSnapshots(ctx context.Context) error {
	for _, path := range []string{hwSG, hwImage, hwRepo, "/snapshot-schedules", "/snapshot-volumes"} {
		if _, err := w.array.rows(ctx, path); err != nil {
			return fmt.Errorf("snapshot fixtures require observable %s on this firmware: %w", path, err)
		}
	}
	group := w.track(snapshotGroupKey, snapshotLabel)
	group.links = map[string]*hardwareObject{"baseVolume": w.objects[volumeKey]}
	if w.caseID == "create-snapshot-group" {
		return nil
	}
	if _, err := w.provision(ctx, group, rec("name", group.names[0], "baseMappableObjectId", w.objects[volumeKey].id,
		"repositoryPercentage", 20, "storagePoolId", w.objects[poolKey].id)); err != nil {
		return err
	}
	image := w.track(snapshotImageKey)
	image.links = map[string]*hardwareObject{"pitGroupRef": group}
	if w.caseID != "create-snapshot" {
		row, err := w.provision(ctx, image, rec("groupId", group.id))
		if err != nil {
			return err
		}
		w.snapshotSequence, err = hardwareImageSequence(row)
		if err != nil {
			return err
		}
	}
	// Preserve a separate image for the delete-one case, and establish a
	// different run-owned sequence for the create or group-cascade cases.
	other := w.track(hardwareOtherImage)
	other.links = image.links
	_, err := w.provision(ctx, other, rec("groupId", group.id))
	return err
}

func hardwareImageSequence(row record) (string, error) {
	n, ok := hardwareNaturalNumber(row["pitSequenceNumber"])
	if !ok {
		return "", errors.New("SANtricity did not report a valid snapshot sequence")
	}
	return strconv.FormatUint(n, 10), nil
}

func (w *hardwareWriteRun) verifyRepository(ctx context.Context, group *hardwareObject, row record) error {
	if row["consistencyGroup"] != false || !hardwareNull(row["consistencyGroupRef"]) {
		return errors.New("snapshot group is not confirmed standalone")
	}
	ref := hardwareStr(row, "repositoryVolume")
	if !hardwareRef(ref) || w.baselineSnapshotRepos[ref] || group.repo != "" && group.repo != ref {
		return errors.New("snapshot group has no uniquely new and stable repository reference")
	}
	repositories, err := w.array.rows(ctx, hwRepo)
	if err != nil {
		return err
	}
	var selected record
	for _, r := range repositories {
		if r["id"] == ref {
			if selected != nil {
				return errors.New("snapshot repository ID is ambiguous")
			}
			selected = r
		}
	}
	members, ok := hardwareStrings(selected["memberRefs"])
	if !ok || len(members) == 0 || !slices.Contains([]any{group.id, w.objects[volumeKey].id}, selected["baseObjectId"]) {
		return errors.New("firmware does not expose snapshot repository members bound to the owned group/base")
	}
	seen := map[string]bool{}
	for _, member := range members {
		if !hardwareRef(member) || seen[member] || member == w.objects[volumeKey].id {
			return errors.New("snapshot repository member references are not distinct from the base volume")
		}
		seen[member] = true
		raw, err := w.array.get(ctx, hwVol+"/"+member, "")
		if err != nil {
			return errors.New("firmware does not expose snapshot repository member placement")
		}
		var volume record
		if decodeStrict(raw, &volume) != nil || volume["id"] != member || volume["volumeGroupRef"] != w.objects[poolKey].id ||
			volume["mapped"] != false {
			return errors.New("repository member is not proven unmapped and inside the disposable storage pool")
		}
	}
	group.repo = ref
	return nil
}

func (w *hardwareWriteRun) verifySnapshotDependents(ctx context.Context, group *hardwareObject) error {
	if !hardwareRef(group.repo) {
		return errors.New("snapshot group repository is not verified")
	}
	images, err := w.array.rows(ctx, hwImage)
	if err != nil {
		return err
	}
	for _, row := range images {
		if !hardwareRef(hardwareStr(row, "pitGroupRef")) {
			return errors.New("snapshot image inventory lacks group ownership")
		}
		if row["pitGroupRef"] == group.id {
			id := hardwareStr(row, "id")
			if w.ownedByID(hwImage, id) == nil {
				return errors.New("snapshot group contains an image outside the run scope")
			}
		}
	}
	base := group.links["baseVolume"].id
	if err := w.ensureNoRefs(ctx, "/snapshot-volumes", "baseVol", base); err != nil {
		return err
	}
	if err := w.ensureNoRefs(ctx, "/snapshot-schedules", "targetObject", group.id); err != nil {
		return err
	}
	return w.ensureNoRefs(ctx, "/snapshot-schedules", "targetObject", base)
}

func (w *hardwareWriteRun) confirmSnapshotCascade(ctx context.Context, group *hardwareObject) (bool, error) {
	images, err := w.array.rows(ctx, hwImage)
	if err != nil {
		return false, err
	}
	repositories, err := w.array.rows(ctx, hwRepo)
	if err != nil {
		return false, err
	}
	if !hardwareRef(group.repo) {
		return false, errors.New("cannot establish deletion of an unverified repository")
	}
	return !slices.ContainsFunc(images, func(r record) bool { return r["pitGroupRef"] == group.id }) &&
		!slices.ContainsFunc(repositories, func(r record) bool { return r["id"] == group.repo }), nil
}
