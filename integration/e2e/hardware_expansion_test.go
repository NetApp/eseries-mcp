// © 2026 NetApp Inc., and its contributors

package e2e

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"testing"
	"time"
)

const (
	hardwareExpansionReadyTimeout = 8 * time.Minute
	hardwareExpansionCaseTimeout  = 11 * time.Minute
)

func hardwareExpansionCase(id string) bool {
	return id == "expand-volume" || id == "expand-rename-volume"
}

func hardwareFixtureVolumeSize(id string) string {
	if hardwareExpansionCase(id) {
		// The published expansion prompts specify the final capacity, not
		// the initial size. Keep initialization of a fresh volume bounded.
		return bytesForGiB(8)
	}
	return bytesForGiB(100)
}

func (w *hardwareWriteRun) waitExpansionFixture(ctx context.Context, o *hardwareObject) error {
	wait, cancel := context.WithTimeout(ctx, hardwareExpansionReadyTimeout)
	defer cancel()
	path := hwVol + "/" + o.id + "/expand"
	for {
		progress := w.expansionEvidenceRow(wait, path)
		switch hardwareExpansionAction(progress["action"]) {
		case "idle":
			row, err := w.verifyOwned(wait, o)
			if err != nil {
				return err
			}
			if row["status"] != "optimal" || row["mapped"] != false || row["capacity"] != hardwareFixtureVolumeSize(w.caseID) {
				return errors.New("initialized expansion fixture no longer has the verified unmapped starting state")
			}
			return nil
		case "initializing":
			// A newly created volume may already be optimal and report
			// capacity while the controller still rejects expansion.
		default:
			return w.observeExpansion(ctx, o, w.spec.rest[0][0]).failure("fixture-readiness", 0, nil)
		}
		select {
		case <-wait.Done():
			return w.observeExpansion(ctx, o, w.spec.rest[0][0]).failure("fixture-readiness", 0, nil)
		case <-time.After(2 * time.Second):
		}
	}
}

// Expansion diagnostics cross the live test's reporting boundary. Keep only
// relations and fixed categories; never forward controller text or references.
type hardwareExpansionObservation struct {
	capacity, free, extent, maximum, volume, action, poolAction string
}

func (w *hardwareWriteRun) observeExpansion(ctx context.Context, o *hardwareObject, got exampleMutation) hardwareExpansionObservation {
	unknown := "unknown"
	e := hardwareExpansionObservation{unknown, unknown, unknown, unknown, unknown, unknown, unknown}
	target, ok := hardwareNaturalNumber(got.body["expansionSize"])
	if !ok {
		return e
	}
	path := hwVol + "/" + o.id + "/expand"
	if row, err := w.verifyOwned(ctx, o); err == nil {
		switch row["status"] {
		case "optimal", "degraded", "offline", "failed":
			e.volume = hardwareStr(row, "status")
		}
		if current, ok := hardwareNaturalNumber(row["capacity"]); ok {
			e.capacity = hardwareExpansionRelation(current, target)
			if current < target {
				if pool, err := w.verifyOwned(ctx, o.links["volumeGroupRef"]); err == nil {
					e.free = hardwareExpansionBound(pool["freeSpace"], target-current)
					e.extent = hardwareExpansionBound(pool["largestFreeExtentSize"], target-current)
				}
			}
		}
	}
	if row := w.expansionEvidenceRow(ctx, path+"/maximum"); row != nil {
		e.maximum = hardwareExpansionBound(row["maxExpansionSize"], target)
	}
	if row := w.expansionEvidenceRow(ctx, path); row != nil {
		e.action = hardwareExpansionAction(row["action"])
	}
	pool := o.links["volumeGroupRef"]
	if pool != nil && hardwareRef(pool.id) {
		if rows, err := w.array.rows(ctx, hwPool+"/"+pool.id+"/action-progress"); err == nil {
			e.poolAction = "idle"
			for _, row := range rows {
				if hardwareExpansionAction(row["currentAction"]) != "idle" {
					e.poolAction = "active-or-unknown"
					break
				}
			}
		}
	}
	return e
}

func (w *hardwareWriteRun) expansionEvidenceRow(ctx context.Context, path string) record {
	raw, err := w.array.get(ctx, path, "")
	var row record
	if err != nil || decodeStrict(raw, &row) != nil {
		return nil
	}
	return row
}

func hardwareExpansionAction(value any) string {
	switch value {
	case "none", "noAction", "idle", "noOperation":
		return "idle"
	case "initializing", "initialization", "initialize":
		return "initializing"
	case "volumeExpansion", "expansion", "capacityExpansion":
		return "expanding"
	default:
		return "unknown"
	}
}

func hardwareExpansionRelation(a, b uint64) string {
	switch {
	case a < b:
		return "below"
	case a > b:
		return "above"
	default:
		return "equal"
	}
}

func hardwareExpansionBound(bound any, target uint64) string {
	if n, ok := hardwareNaturalNumber(bound); ok {
		return hardwareExpansionRelation(n, target)
	}
	return "unknown"
}

var hardwareExpansionErrors = []struct {
	class string
	match *regexp.Regexp
}{
	{"initializing", regexp.MustCompile(`initialization (is )?(in progress|not complete)|volume is (still )?initializing`)},
	{"operation-in-progress", regexp.MustCompile(`another operation is in progress|operation already in progress|volume is (currently )?busy`)},
	{"insufficient-space", regexp.MustCompile(`insufficient (contiguous |available |free )?(capacity|space)|not enough (available |free )?(capacity|space)|exceeds the maximum`)},
	{"alignment", regexp.MustCompile(`must be (an exact )?multiple of|not (correctly )?aligned|alignment requirement`)},
	{"unit-rejected", regexp.MustCompile(`invalid size unit|unsupported (size )?unit|size unit is not supported`)},
	{"size-rejected", regexp.MustCompile(`invalid (expansion size|size for expansion|volume size)|expansion size must be|expansion size is (not valid|out of range)`)},
	{"request-shape", regexp.MustCompile(`invalid json|malformed (json|request body)|cannot deserialize|required (field|property)`)},
	{"not-supported", regexp.MustCompile(`(?:expansion|expanding (?:a |this )?volume) is not supported|does not support volume expansion`)},
}

func hardwareExpansionError(raw []byte) (string, string) {
	var e struct {
		Code      string `json:"retcode"`
		Type      string `json:"codeType"`
		Error     string `json:"errorMessage"`
		Developer string `json:"developerMessage"`
		Localized string `json:"localizedMessage"`
		Message   string `json:"message"`
	}
	if json.Unmarshal(raw, &e) != nil {
		return "unavailable", "unknown"
	}
	code := "unrecognized"
	if e.Code == "" {
		code = "absent"
	}
	switch e.Code {
	case "illegalParam", "illegalParamValue", "invalidParameter", "invalidRequest", "invalidCapacity",
		"invalidVolumeSize", "volumeSizeTooLarge", "insufficientFreeSpace", "invalidSegmentSize",
		"volumeNotOptimal", "volumeNotReady", "deviceBusy", "operationInProgress", "objectNotFound",
		"authFailed", "notSupported", "error", "unknown":
		code = e.Code
	}
	class := "unknown"
	for _, field := range []string{e.Error, e.Developer, e.Localized, e.Message} {
		for _, rule := range hardwareExpansionErrors {
			if rule.match.MatchString(strings.ToLower(field)) {
				if class != "unknown" && class != rule.class {
					return code, "ambiguous"
				}
				class = rule.class
			}
		}
	}
	return code, class
}

func (e hardwareExpansionObservation) failure(phase string, status int, raw []byte) error {
	code, class := hardwareExpansionError(raw)
	if status < 100 || status > 599 {
		status = 0
	}
	return fmt.Errorf("expansion evidence: phase=%s tool=modify_volume route=volume-expand method=POST http=%d "+
		"wire=exact-decimal-string-bytes current-vs-target=%s pool-free-vs-delta=%s pool-extent-vs-delta=%s "+
		"max-vs-target=%s volume=%s action=%s pool-action=%s retcode=%s reason=%s",
		phase, status, e.capacity, e.free, e.extent, e.maximum, e.volume, e.action, e.poolAction, code, class)
}

func hardwareExpansionRequest(o *hardwareObject, got exampleMutation) bool {
	return o.collection == hwVol && got.method == http.MethodPost && got.path == hwVol+"/"+o.id+"/expand"
}

func TestHardwareExpansionEvidenceAndCleanup(t *testing.T) {
	for _, tt := range []struct {
		name, maximum, evidence string
		writes                  int
	}{
		{"controller-rejection", bytesForGiB(250), "phase=dispatch", 3},
		{"insufficient-maximum", bytesForGiB(199), "phase=preflight", 2},
	} {
		t.Run(tt.name, func(t *testing.T) {
			const id = "expand-volume"
			array, cfg := newHardwareTestArray(t)
			enableSyntheticSamePoller(array, &cfg)
			array.mu.Lock()
			array.expansionMaximum, array.rejectExpansion = tt.maximum, true
			if tt.writes == 3 {
				array.expansionInitReads = 1
			}
			array.mu.Unlock()
			before := array.copyState()
			a := openSyntheticHardwareWriter(t, cfg, id)
			w, err := newHardwareWrite(a, id, publishedCases()[id], cfg.Write)
			if err != nil {
				t.Fatal(err)
			}
			if err := w.prepare(t.Context()); err != nil {
				t.Fatal(err)
			}
			o := w.objects[volumeKey]
			row, err := w.verifyOwned(t.Context(), o)
			if err != nil || row["capacity"] != bytesForGiB(8) {
				t.Fatal("only the starting test fixture should be small; the exact published target must stay 200 GiB")
			}
			path := hwVol + "/" + o.id + "/expand"
			array.mu.Lock()
			progressReads := array.reads[path]
			array.mu.Unlock()
			if tt.writes == 3 && progressReads != 2 {
				t.Fatal("fixture setup did not read through initialization to idle before the candidate write")
			}
			got := post(path, rec("sizeUnit", "bytes", "expansionSize", bytesForGiB(200)))
			_, _, err = w.allowREST(t.Context(), got)
			if err == nil || !strings.Contains(err.Error(), tt.evidence) ||
				!strings.Contains(err.Error(), "route=volume-expand") || strings.Contains(err.Error(), "private-") {
				t.Fatal("expansion evidence was not correctly classified or redacted")
			}
			rejection := tt.writes == 3
			array.mu.Lock()
			writes := array.writes
			array.mu.Unlock()
			if strings.Contains(err.Error(), "http=422") != rejection ||
				strings.Contains(err.Error(), "retcode=invalidCapacity reason=size-rejected") != rejection ||
				!rejection && !strings.Contains(err.Error(), "max-vs-target=below") || writes != tt.writes {
				t.Fatal("unexpected expansion request or controller evidence")
			}
			if err := w.cleanup(t.Context()); err != nil || !jsonEqual(before, array.copyState()) {
				t.Fatal("expansion failure did not restore the synthetic baseline")
			}
		})
	}
	code, reason := hardwareExpansionError([]byte(`{"retcode":"private-identifier","message":"private secret"}`))
	if code != "unrecognized" || reason != "unknown" {
		t.Fatal("arbitrary controller values were not discarded")
	}
}
