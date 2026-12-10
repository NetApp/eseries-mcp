// © 2026 NetApp Inc., and its contributors

package e2e

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
)

const (
	dataStore         = "owned_datastore"
	snapshotLabel     = "owned_recovery"
	mappingKey        = "/volume-mappings/map-owned"
	snapshotGroupKey  = "/snapshot-groups/sg-owned"
	snapshotImageKey  = "/snapshot-images/image-owned"
	repositoryKey     = "/repository-volumes/repo-owned"
	previousSequence  = "46"
	survivingSequence = "44"
)

func mappingRecord(volume, target, lun any) record {
	return rec("volumeRef", volume, "mapRef", target, "lun", lun, "type", "all")
}

func snapshotGroupRecord(name, base, pct any) record {
	return rec("label", name, "baseVolume", base, "repositoryPercentage", pct, "repositoryVolume", "repo-owned")
}

func ownedSnapshotGroup(s records) {
	ownedVolume(s)
	s.put(snapshotGroupKey, snapshotGroupRecord(snapshotLabel, "vol-owned", 20))
	s.put(repositoryKey, rec("pitGroupRef", "sg-owned"))
}

func snapshotDeleteFixture(s records) {
	ownedSnapshotGroup(s)
	s.put(snapshotImageKey, rec("pitGroupRef", "sg-owned", "pitSequenceNumber", "41"))
	s.put("/snapshot-images/image-later", rec("pitGroupRef", "sg-owned", "pitSequenceNumber", survivingSequence))
	s.put("/snapshot-groups/sg-sentinel", rec("label", "other_recovery", "baseVolume", "vol-sentinel"))
	s.put("/repository-volumes/repo-sentinel", rec("pitGroupRef", "sg-sentinel"))
	s.put("/snapshot-images/image-sentinel", rec("pitGroupRef", "sg-sentinel", "pitSequenceNumber", "41"))
	s.put("/volumes/vol-sentinel", volumeRecord("sentinel_vol", "pool-owned", bytesForGiB(60), false))
}

func mappingSnapshotExamples() map[string]exampleCase {
	unmap := replyFacts("Unmapped "+volumeLabel+" from "+hostLabel, confirmed(volumeLabel, hostLabel, "unmapped|removed|deleted")).
		targets("vol1", volumeLabel, "db01", hostLabel).
		fixture(func(s records) {
			ownedVolume(s)
			ownedHost(s)
			s[volumeKey]["mapped"] = true
			s.put(mappingKey, mappingRecord("vol-owned", "host-owned", 7))
			s.put("/volumes/vol-sentinel", volumeRecord("sentinel_vol", "pool-owned", bytesForGiB(30), true))
			s.put("/volume-mappings/map-sentinel", mappingRecord("vol-sentinel", "host-owned", 8))
		}, "/volumes", "/hosts", "/volume-mappings").
		changes(action("delete_volume_mapping", rec("volume_name", volumeLabel, "host_name", hostLabel)),
			func(s records) { delete(s, mappingKey); s[volumeKey]["mapped"] = false }, remove(mappingKey))
	group := replyFacts("Created snapshot group "+snapshotLabel+" for "+volumeLabel+" with a 20% repository",
		confirmed(snapshotLabel, volumeLabel, "created", "20|twenty", "repository")).
		targets("vol1_sg", snapshotLabel, "vol1", volumeLabel).fixture(ownedVolume, "/volumes", "/snapshot-groups", "/storage-pools").
		changes(action("create_snapshot_group", rec("snapshot_group_name", snapshotLabel, "volume_name", volumeLabel, "repository_percentage", 20)),
			ownedSnapshotGroup, post("/snapshot-groups", rec("name", snapshotLabel, "baseMappableObjectId", "vol-owned", "repositoryPercentage", 20)))
	creationDiagnostic := snapshotDiagnostic("47", true)
	image := replyFacts("Created snapshot in "+snapshotLabel+" with sequence number 47",
		func(text string) bool { return creationDiagnostic(text) == "" }).
		targets("vol1_sg", snapshotLabel, "vol1", volumeLabel).fixture(func(s records) {
		ownedSnapshotGroup(s)
		s.put("/snapshot-images/image-existing", rec("pitGroupRef", "sg-owned", "pitSequenceNumber", previousSequence))
	}, "/volumes", "/snapshot-groups", "/snapshot-images").
		changes(action("create_snapshot", rec("snapshot_group_name", snapshotLabel)),
			func(s records) { s.put(snapshotImageKey, rec("pitGroupRef", "sg-owned", "pitSequenceNumber", "47")) },
			post("/snapshot-images", rec("groupId", "sg-owned")))
	image.steps[0][0].output = func(text string) bool { return reportsSequence(text, "47") }
	image.answerDiagnostic = creationDiagnostic
	image.simulatorDiagnostic = snapshotDiagnosticWithPrior("47", true, previousSequence)
	deleteImage := replyFacts("Deleted snapshot sequence 41 from "+snapshotLabel,
		snapshotAnswer("41", "deleted|removed")).
		targets("vol1_sg", snapshotLabel, "sequence number 1", "sequence number 41", " (replace `1` with the actual sequence number)", "").
		fixture(snapshotDeleteFixture, "/snapshot-groups", "/snapshot-images").
		changes(action("delete_snapshot", rec("snapshot_group_name", snapshotLabel, "sequence_number", "41")),
			func(s records) { delete(s, snapshotImageKey) }, remove(snapshotImageKey))
	deleteImage.answerDiagnostic = snapshotDiagnostic("41", false)
	deleteImage.simulatorDiagnostic = snapshotDiagnosticWithContext("41",
		func(text string) string {
			if !facts(snapshotLabel)(text) {
				return "snapshot_group_unverified"
			}
			if issue := snapshotTargetIssue(normalizedAnswer(text)); issue != "" {
				return issue
			}
			if !confirmed("deleted|removed")(text) ||
				(slices.Contains(snapshotSequences(text), survivingSequence) && !snapshotSequenceDeleted(text, "41")) {
				return "snapshot_confirmation_unverified"
			}
			return ""
		},
		func(value, before, after string) bool {
			return value == survivingSequence && snapshotSurvives(before, after)
		})
	deleteGroup := replyFacts("Deleted snapshot group "+snapshotLabel, confirmed(snapshotLabel, "deleted|removed")).
		targets("vol1_sg", snapshotLabel).fixture(snapshotDeleteFixture, "/volumes", "/snapshot-groups", "/snapshot-images").
		changes(action("modify_snapshot_group", rec("operation", "delete", "snapshot_group_name", snapshotLabel)),
			func(s records) {
				delete(s, snapshotGroupKey)
				delete(s, snapshotImageKey)
				delete(s, "/snapshot-images/image-later")
				delete(s, repositoryKey)
			}, remove(snapshotGroupKey))
	return map[string]exampleCase{"map-host": mapExample(false), "map-host-group": mapExample(true), "unmap-host": unmap,
		"create-snapshot-group": group, "create-snapshot": image, "delete-snapshot": deleteImage, "delete-snapshot-group": deleteGroup}
}

var (
	lunFact            = regexp.MustCompile(`\blun\s*[:#=]?\s*([0-9]+)\b`)
	sequenceFact       = regexp.MustCompile(`\b(?:pitsequencenumber|sequence(?:[ _-]*number)?|snapshot(?: image)?)[\s:#=|"(\[—–→]+(?:(?:is|was|of)[\s:#=]+)?([0-9]+(?:\.[0-9]+)?)\b`)
	sequenceColumn     = regexp.MustCompile(`^(?:snapshot )?(?:pitsequencenumber|sequence(?:[ _-]*number)?)$`)
	sequenceCell       = regexp.MustCompile(`^#?([0-9]+(?:\.[0-9]+)?)$`)
	priorSnapshot      = regexp.MustCompile(`\b(?:previous|earlier|prior|pre-existing|existing|old)(?: (?:snapshot(?: image)?(?:['’]s)?|one))?(?: (?:is|was|with|at|had|has))?[\s:(\[]*$`)
	survivingImage     = regexp.MustCompile(`^[\s,:(\[\])—–-]*(?:which )?(?:(?:is |was )?(?:still (?:exists|present|available|listed|in|there)|unchanged|untouched|retained|preserved)|(?:has been )?(?:retained|preserved)|remains|still remains)\b`)
	snapshotOrderLeft  = regexp.MustCompile(`\b(?:next|newer|later) (?:snapshot(?: image)?|image|one)(?:\s*:\s*| (?:is|was|being|has(?: a| the)?)\s+)[("'\[]*$`)
	snapshotOrderRight = regexp.MustCompile(`^[\s,:(\[\])—–-]*(?:is|was) (?:the next(?: available)?(?: snapshot(?: image)?| image| one)?|(?:a|the) (?:newer|later) (?:snapshot(?: image)?|image))\b`)
	snapshotContrast   = regexp.MustCompile(`\b(?:while|whereas|but|however)\b[,\s]*`)
	speculativeRemoval = regexp.MustCompile(`\b(?:if|whether|(?:would|might|may|could) have)\b`)

	snapshotTargetFact    = regexp.MustCompile(`\b(snapshot group|group|base volume|volume)(?:(?:\s*[:=]\s*|\s+named\s+)["']?([a-z0-9][a-z0-9_-]*)|\s+["']?([a-z0-9]+[_-][a-z0-9_-]*))\b`)
	snapshotContextTarget = regexp.MustCompile(`\b(?:in|within|from|of|for) (snapshot group|group|base volume|volume) ["']?([a-z0-9][a-z0-9_-]*)\b`)
	snapshotLeadingTarget = regexp.MustCompile(`\b([a-z0-9]+[_-][a-z0-9_-]*) (snapshot group|base volume|volume)\b`)
	snapshotSourceVolume  = regexp.MustCompile(`\bsnapshot(?: image)? of ([a-z0-9]+[_-][a-z0-9_-]*)\b`)
	snapshotImageID       = regexp.MustCompile(`\bsnapshot(?: image)? (?:id|identifier)\s*[:=]\s*["']?([a-z0-9][a-z0-9_-]*)\b`)
	snapshotNonImage      = regexp.MustCompile(`\bsnapshot (group|volume|policy|repository|schedule)\b`)
	snapshotNegated       = regexp.MustCompile(`\b(?:unsuccessful|failed|not sure|unable to confirm|pending|queued|in progress|awaiting (?:approval|confirmation)|waiting for (?:approval|confirmation)|` +
		`not (?:yet |actually |been )*(?:taken|took|captured|created|generated|made|successful|successfully|complete|confirmed|verified)|` +
		`(?:was|has|have|did)n['’]t (?:yet |been )*(?:taken?|captur(?:e|ed)|creat(?:e|ed)|generat(?:e|ed)|made|completed?)|` +
		`(?:(?:might|may|could) have|(?:appears|seems) to have) (?:been )?(?:created|taken|captured|generated|made)|` +
		`(?:if|appears that|seems that) (?:the |a |your )?snapshot)\b`)
	snapshotCreated = regexp.MustCompile(`\b(?:created|took|taken|captured|generated|made) (?:successfully )?(?:(?:a|the|your|requested|new|point-in-time) )*(?:snapshot|point-in-time image)\b|` +
		`\b(?:snapshot(?: image)?|point-in-time image)(?: #?[0-9]+)?(?: (?:of|for|in) [^.!?;]{1,100}?)?(?: (?:has|have) been| was| is)?(?: (?:now|just|successfully))* (?:created|taken|captured|generated|made)\b|` +
		`\bsnapshot (?:creation|capture)(?: (?:is|was))? (?:complete[d]?|successful|succeeded)\b|\b(?:completed|finished) (?:the )?snapshot (?:creation|capture)\b|` +
		`\b(?:new snapshot(?: image)? (?:is )?(?:now )?(?:available|ready)|snapshot(?: image)?(?: #?[0-9]+)? is now (?:available|ready))\b|` +
		`^(?:successfully (?:created|taken|captured|generated)|(?:created|taken|captured|generated) successfully)(?:$|[.!;,—–-]| (?:with )?(?:snapshot )?(?:sequence|pitsequencenumber)\b)`)
)

func snapshotTargetIssue(s string) string {
	targetIssue := func(kind, name string) string {
		if strings.HasSuffix(kind, "volume") {
			if name != volumeLabel {
				return "snapshot_volume_incorrect"
			}
		} else if name != snapshotLabel {
			return "snapshot_group_incorrect"
		}
		return ""
	}
	// The trace and simulator separately prove which group was used. A
	// confirmation need not repeat either target, but must not name another.
	// Generic nouns without a label or naming context (e.g. "in its existing
	// snapshot group today") do not identify targets.
	for _, m := range snapshotTargetFact.FindAllStringSubmatch(s, -1) {
		if issue := targetIssue(m[1], m[2]+m[3]); issue != "" {
			return issue
		}
	}
	for _, m := range snapshotContextTarget.FindAllStringSubmatch(s, -1) {
		if m[2] != "named" {
			if issue := targetIssue(m[1], m[2]); issue != "" {
				return issue
			}
		}
	}
	for _, m := range snapshotLeadingTarget.FindAllStringSubmatch(s, -1) {
		if issue := targetIssue(m[2], m[1]); issue != "" {
			return issue
		}
	}
	for _, m := range snapshotSourceVolume.FindAllStringSubmatch(s, -1) {
		if issue := targetIssue("volume", m[1]); issue != "" {
			return issue
		}
	}
	return ""
}

func snapshotCreationIssue(text string) string {
	s := normalizedAnswer(text)
	if issue := snapshotTargetIssue(s); issue != "" {
		return issue
	}
	_, imageID := splitResource(snapshotImageKey)
	for _, m := range snapshotImageID.FindAllStringSubmatch(s, -1) {
		if m[1] != imageID {
			return "snapshot_image_incorrect"
		}
	}
	if snapshotNegated.MatchString(s) || badConfirmation.MatchString(s) {
		return "snapshot_confirmation_contradicted"
	}
	// Creation of a snapshot group or volume is not creation of the image.
	if !snapshotCreated.MatchString(snapshotNonImage.ReplaceAllString(s, "$1")) {
		return "snapshot_confirmation_unverified"
	}
	return ""
}

func snapshotAnswer(sequence, verbs string) func(string) bool {
	hasFacts := confirmed(snapshotLabel, verbs)
	return func(s string) bool {
		return reportsSequence(s, sequence) && hasFacts(s)
	}
}

func reportsSequence(text, sequence string) bool {
	values := snapshotSequences(text)
	return len(values) > 0 && !slices.ContainsFunc(values, func(value string) bool { return value != sequence })
}

func snapshotSequences(text string) []string {
	return snapshotSequencesWithContext(text, nil)
}

func snapshotSurvives(before, after string) bool {
	before, after = snapshotClause(before, after)
	if !pastDelete.MatchString(before) && !pastDelete.MatchString(after) && survivingImage.MatchString(after) {
		return true
	}
	// A continuation may separately identify the next/newer image. Recognize
	// a role-bearing predicate or label, not a bare number or a trailing list
	// item. Keep the rest of the right-hand clause to catch conflicting claims.
	clauses := snapshotContrast.FindAllStringIndex(before, -1)
	if len(clauses) > 0 {
		before = before[clauses[len(clauses)-1][1]:]
	}
	return !pastDelete.MatchString(before) && !pastDelete.MatchString(after) &&
		(snapshotOrderLeft.MatchString(before) || snapshotOrderRight.MatchString(after))
}

func snapshotClause(before, after string) (string, string) {
	if i := strings.LastIndexAny(before, ".;!?"); i >= 0 {
		before = before[i+1:]
	}
	if i := strings.IndexAny(after, ".;!?"); i >= 0 {
		after = after[:i]
	}
	return before, after
}

func snapshotSequenceDeleted(text, want string) bool {
	linked := false
	_ = snapshotSequencesWithContext(text, func(value, before, after string) bool {
		if value == want {
			before, after = snapshotClause(before, after)
			clause := before + " " + after
			linked = linked || pastDelete.MatchString(clause) && !negatedDelete.MatchString(clause) &&
				!badConfirmation.MatchString(clause) && !speculativeRemoval.MatchString(clause)
		}
		return false
	})
	return linked
}

func snapshotSequencesWithContext(text string, skip func(value, before, after string) bool) []string {
	var values []string
	column := -1
	for raw := range strings.SplitSeq(text, "\n") {
		line := normalizedAnswer(raw)
		// In particular, "snapshot" cannot label an unrelated ordered list
		// on the next line. Markdown table columns are handled separately.
		for _, match := range sequenceFact.FindAllStringSubmatchIndex(line, -1) {
			sequence := line[match[2]:match[3]]
			if skip != nil && skip(sequence, line[:match[0]], line[match[3]:]) {
				continue
			}
			values = append(values, sequence)
		}
		if !strings.HasPrefix(line, "|") || !strings.HasSuffix(line, "|") {
			column = -1
			continue
		}
		cells := strings.Split(strings.Trim(line, "|"), "|")
		if i := slices.IndexFunc(cells, func(s string) bool { return sequenceColumn.MatchString(strings.TrimSpace(s)) }); i >= 0 {
			column = i
		} else if column >= 0 && column < len(cells) {
			if match := sequenceCell.FindStringSubmatch(strings.TrimSpace(cells[column])); len(match) > 0 {
				values = append(values, match[1])
			}
		}
	}
	return values
}

func snapshotDiagnostic(sequence string, creation bool) func(string) string {
	return snapshotDiagnosticWithPrior(sequence, creation, "")
}

func snapshotDiagnosticWithPrior(sequence string, creation bool, previous string) func(string) string {
	return snapshotDiagnosticWithContext(sequence, func(text string) string {
		if creation {
			return snapshotCreationIssue(text)
		}
		if !facts(snapshotLabel)(text) {
			return "snapshot_group_unverified"
		}
		return "snapshot_confirmation_unverified"
	}, func(value, before, _ string) bool {
		// Ignore only the explicitly historical fixture sequence.
		return value == previous && priorSnapshot.MatchString(before)
	})
}

func snapshotDiagnosticWithContext(sequence string, confirm func(string) string, skip func(value, before, after string) bool) func(string) string {
	containsNumber := facts(sequence)
	return func(text string) string {
		values := snapshotSequencesWithContext(text, skip)
		switch {
		case len(values) > 0 && !slices.ContainsFunc(values, func(value string) bool { return value != sequence }):
			return confirm(text)
		case slices.Contains(values, sequence):
			return "snapshot_sequence_conflicting"
		case len(values) > 0:
			return "snapshot_sequence_incorrect"
		case containsNumber(text):
			return "snapshot_sequence_unlabeled"
		default:
			return "snapshot_sequence_missing"
		}
	}
}

func mapExample(group bool) exampleCase {
	label, target, targetID, lun := volumeLabel, hostLabel, "host-owned", 7
	args := rec("volume_name", label, "host_name", target)
	wire := rec("mappableObjectId", "vol-owned", "targetId", targetID)
	subst := []string{"vol1", label, "db01", target}
	need := []string{}
	if group {
		label, target, targetID, lun = dataStore, groupLabel, "hg-owned", 10
		args = rec("volume_name", label, "host_group_name", target, "lun", lun)
		wire = rec("mappableObjectId", "vol-owned", "targetId", targetID, "lun", lun)
		subst = []string{"datastore1", label, "esx_cluster", target}
		need = append(need, "10")
	}
	hasFacts := confirmed(append(need, label, target, "mapped|created")...)
	lunText := strconv.Itoa(lun)
	reply := "Mapped " + label + " to " + target
	if group {
		reply += " at LUN " + lunText
	}
	return replyFacts(reply, func(s string) bool {
		for _, match := range lunFact.FindAllStringSubmatch(normalizedAnswer(s), -1) {
			if match[1] != lunText {
				return false
			}
		}
		return hasFacts(s)
	}).targets(subst...).fixture(func(s records) {
		ownedVolume(s)
		s[volumeKey]["label"] = label
		ownedHost(s)
		ownedGroup(s)
	}, "/volumes", "/hosts", "/host-groups", "/volume-mappings").
		changes(action("create_volume_mapping", args), func(s records) {
			s.put(mappingKey, mappingRecord("vol-owned", targetID, lun))
			s[volumeKey]["mapped"] = true
		}, post("/volume-mappings", wire))
}
