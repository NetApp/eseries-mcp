// © 2026 NetApp Inc., and its contributors

package e2e

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

func hardwareRows(raw []byte) ([]record, error) {
	var out []record
	if json.Unmarshal(raw, &out) != nil || out == nil || slices.ContainsFunc(out, func(r record) bool { return r == nil }) {
		return nil, errors.New("expected a SANtricity JSON collection of objects")
	}
	return out, nil
}

func hardwareStr(row record, key string) string {
	s, _ := row[key].(string)
	return s
}

func (a *hardwareController) rows(ctx context.Context, path string) ([]record, error) {
	raw, err := a.get(ctx, path, "")
	if err != nil {
		return nil, err
	}
	return hardwareRows(raw)
}

func hardwareEncode(v any) (string, error) {
	raw, err := json.Marshal(v)
	if err != nil {
		return "", errors.New("cannot encode the verified projection")
	}
	return string(raw), nil
}

// Independently perform the GET and verify its shaped result before any data is
// projected for the model. Compare on-array strings locally; never log a diff.
func hardwareVerifyGet(ctx context.Context, a *hardwareController, args record, candidate string) (string, []record, error) {
	path, _ := args["path"].(string)
	if detail, _ := exampleDetailResource(args); detail != "" {
		path = detail
	}
	query := url.Values{}
	filters, _ := args["filters"].(map[string]any)
	for k, v := range filters {
		query.Set(k, v.(string))
	}
	raw, err := a.get(ctx, path, query.Encode())
	if err != nil {
		return "", nil, err
	}
	var direct []record
	isObject := strings.HasPrefix(strings.TrimSpace(string(raw)), "{")
	if isObject {
		var row record
		if json.Unmarshal(raw, &row) != nil || row == nil {
			return "", nil, errors.New("invalid SANtricity detail response")
		}
		direct = []record{row}
	} else if direct, err = hardwareRows(raw); err != nil {
		return "", nil, err
	}
	match, _ := args["match"].(map[string]any)
	fields, _ := args["fields"].(string)
	maxRecords, _ := args["max_records"].(float64)
	expected, selected := []record{}, []record{}
	for _, row := range direct {
		matches := true
		for key, want := range match {
			if isObject {
				break // The candidate does not filter detail responses.
			}
			value, present := row[key]
			actual, isString := value.(string)
			if !isString {
				actual, _ = hardwareEncode(value)
			}
			matches = matches && present && actual == want
		}
		if !matches {
			continue
		}
		selected = append(selected, row)
		projected := rec()
		if fields == "" {
			projected = row
		} else {
			for key := range strings.SplitSeq(fields, ",") {
				key = strings.TrimSpace(key)
				if key == "*" || key == "**" {
					projected = row
					break
				}
				if value, ok := row[key]; ok {
					projected[key] = value
				}
			}
		}
		expected = append(expected, projected)
		if maxRecords > 0 && float64(len(expected)) == maxRecords {
			break
		}
	}
	var got any
	want := any(expected)
	if isObject {
		want = expected[0]
	}
	if json.Unmarshal([]byte(candidate), &got) != nil || !jsonEqual(got, want) {
		return "", nil, errors.New("candidate GET did not match the independent SANtricity read and requested projection")
	}
	return path, selected, nil
}

type hardwareAliases struct {
	volumes, pools, controllers map[string]string
}

func hardwareAlias(entries map[string]string, key, prefix string) (string, error) {
	if key == "" {
		return "", errors.New("required private identity field is missing from SANtricity")
	}
	if _, ok := entries[key]; !ok {
		entries[key] = fmt.Sprintf("%s-%02d", prefix, len(entries)+1)
	}
	return entries[key], nil
}

var hardwareModelFamily = regexp.MustCompile(`^(?:E?(?:26(?:00|12|24|60)|27(?:00|12|24|60)|28(?:00|12|24|60)|40(?:00|12|60)|54(?:00|12|24|60)|55(?:00|12|24|60)|56(?:00|12|24|60)|57(?:00|12|24|60))|EF(?:280|300C?|540|550|560|570|600C?))$`)
var hardwareFirmware = regexp.MustCompile(`^[0-9]{1,2}(?:\.[0-9]{1,2}){2,3}$`)

func hardwareModelProjection(s string) (string, bool) {
	model := strings.ToUpper(strings.TrimSpace(s))
	for _, prefix := range []string{"NETAPP ", "E-SERIES "} {
		model = strings.TrimPrefix(model, prefix)
	}
	if !hardwareModelFamily.MatchString(model) {
		return "", false
	}
	if !strings.HasPrefix(model, "E") {
		model = "E" + model
	}
	return model, true
}

func hardwareStatus(s string) (string, error) {
	switch strings.ToLower(s) {
	case "optimal", "offline", "online", "failed", "degraded", "unknown", "removed", "missing", "incompatible", "disabled":
		return strings.ToLower(s), nil
	case "needsattention", "needs_attention", "needs attention", "needs-attention":
		return "needs attention", nil
	case "servicemode", "service_mode":
		return "service mode", nil
	case "notpresent", "not_present":
		return "not present", nil
	default:
		return "", errors.New("SANtricity returned a status outside the public status vocabulary")
	}
}

func hardwareInventory(ctx context.Context, a *hardwareController, candidate string, required bool) (string, func(string) bool, error) {
	raw, err := a.pinnedInventory(ctx)
	if err != nil {
		return "", nil, err
	}
	var systems []record
	if systems, err = hardwareRows(raw); err != nil || len(systems) != 1 {
		return "", nil, errors.New("invalid direct SANtricity inventory")
	}
	direct := systems[0]
	rawModel := strings.TrimSpace(hardwareStr(direct, "model"))
	rawFirmware := hardwareStr(direct, "fwVersion")
	rawStatus := hardwareStr(direct, "status")
	name := exampleSystems[0].registered
	rawWant := []record{rec("name", name, "array_name", a.identity.Name, "model", rawModel, "firmware_version", rawFirmware, "status", rawStatus)}
	if !exactRows(rawWant)(candidate) {
		return "", nil, errors.New("MCP inventory did not match the selected SANtricity array")
	}
	alias := exampleSystems[0].display
	if !required {
		body, err := hardwareEncode([]record{rec("name", name, "array_name", alias)})
		return body, nil, err
	}
	model, ok := hardwareModelProjection(rawModel)
	if !ok {
		if rawModel == "" {
			return "", nil, errors.New("SANtricity did not report an inventory model")
		}
		// Product strings on older/OEM firmware are not necessarily in a
		// public vocabulary. Verify the raw value above, then show an alias.
		model = "array-model-01"
	}
	firmware := strings.TrimSpace(rawFirmware)
	if !hardwareFirmware.MatchString(firmware) {
		return "", nil, errors.New("inventory firmware is not a recognizable public version")
	}
	status, err := hardwareStatus(rawStatus)
	if err != nil {
		return "", nil, errors.New("inventory status is outside the recognized public status vocabulary")
	}
	data := []record{rec("name", name, "array_name", alias, "model", model, "firmware_version", firmware, "status", status)}
	body, err := hardwareEncode(data)
	return body, facts(alias+"|"+name, model, firmware, status+"|"+strings.ReplaceAll(status, " ", "")), err
}

func hardwareNaturalNumber(v any) (uint64, bool) {
	switch x := v.(type) {
	case string:
		n, err := strconv.ParseUint(x, 10, 64)
		return n, err == nil
	case float64:
		n := uint64(x)
		return n, x >= 0 && x <= 1<<53 && x == float64(n)
	default:
		return 0, false
	}
}

// Return bounded numeric facts without forwarding arbitrary array strings.
func hardwareCapacity(r record, key string) (string, string, error) {
	n, ok := hardwareNaturalNumber(r[key])
	if !ok {
		return "", "", errors.New("required SANtricity byte capacity is missing or invalid")
	}
	bytes := strconv.FormatUint(n, 10)
	units := []struct {
		suffix string
		unit   uint64
	}{{"B", 1}, {"MB", 1e6}, {"GB", 1e9}, {"TB", 1e12}, {"MiB", 1 << 20}, {"GiB", 1 << 30}, {"TiB", 1 << 40}}
	groups := []string{bytes}
	for _, u := range units {
		if n < u.unit && n != 0 {
			continue
		}
		for precision := range 4 {
			value := strconv.FormatFloat(float64(n)/float64(u.unit), 'f', precision, 64)
			variants := []string{value}
			if strings.Contains(value, ".") {
				variants = append(variants, strings.TrimRight(strings.TrimRight(value, "0"), "."))
			}
			for _, v := range variants {
				groups = append(groups, v+" "+u.suffix, v+u.suffix)
			}
		}
	}
	return bytes, strings.Join(groups, "|"), nil
}

func hardwareReadProjection(id, path string, rows []record, aliases hardwareAliases, required, matchedUnmapped bool) (string, func(string) bool, error) {
	// If a large array would exceed the usable context, fail visibly instead
	// of presenting a truncated view as if it were the entire collection.
	if len(rows) > 100 {
		return "", nil, errors.New("read example exceeds the 100-record privacy and context budget")
	}
	safe, verify := []record{}, []answerRow{}
	if path == "/mel-events" {
		var err error
		rows, err = hardwareOrderMEL(rows)
		if err != nil {
			return "", nil, err
		}
	}
	for i, r := range rows {
		switch path {
		case "/controllers":
			ref := hardwareStr(r, "controllerRef")
			if ref == "" {
				ref = hardwareStr(r, "id")
			}
			alias, err := hardwareAlias(aliases.controllers, ref, "controller")
			if err != nil {
				return "", nil, err
			}
			status, err := hardwareStatus(hardwareStr(r, "status"))
			if err != nil {
				return "", nil, err
			}
			safe = append(safe, rec("controllerRef", alias, "status", status))
			verify = append(verify, answerRow{alias, []string{status}})
		case "/mel-events":
			alias := fmt.Sprintf("critical-event-%02d", i+1)
			safe = append(safe, rec("event", alias, "newest_first_rank", i+1, "critical", true))
			verify = append(verify, answerRow{alias, nil})
		case "/volumes":
			label, err := hardwareAlias(aliases.volumes, hardwareStr(r, "label"), "volume")
			if err != nil {
				return "", nil, err
			}
			row := rec("label", label)
			fact := answerRow{key: label}
			if required && id == "unmapped-volumes" {
				mapped, ok := r["mapped"].(bool)
				if !ok || matchedUnmapped && mapped {
					return "", nil, errors.New("independent volume result did not substantiate the mapping state")
				}
				if !matchedUnmapped {
					// The canonical contract also permits enumerating
					// the complete collection with mapping state.
					row["mapped"] = mapped
				}
				if mapped {
					safe = append(safe, row)
					continue // The model must exclude this alias.
				}
			}
			if id == "volume-fields" {
				capacity, factCapacity, err := hardwareCapacity(r, "capacity")
				if err != nil {
					return "", nil, err
				}
				pool, err := hardwareAlias(aliases.pools, hardwareStr(r, "volumeGroupRef"), "pool")
				if err != nil {
					return "", nil, err
				}
				row["capacity"], row["volumeGroupRef"] = capacity, pool
				fact.values = []string{factCapacity, pool}
			}
			safe, verify = append(safe, row), append(verify, fact)
		case "/storage-pools":
			label, err := hardwareAlias(aliases.pools, hardwareStr(r, "id"), "pool")
			if err != nil {
				return "", nil, err
			}
			free, freeFact, err := hardwareCapacity(r, "freeSpace")
			if err != nil {
				return "", nil, err
			}
			total, totalFact, err := hardwareCapacity(r, "totalRaidedSpace")
			if err != nil {
				return "", nil, err
			}
			safe = append(safe, rec("label", label, "freeSpace", free, "totalRaidedSpace", total))
			verify = append(verify, answerRow{label, []string{freeFact, totalFact}})
		default:
			return "", nil, errors.New("no public projection for that SANtricity collection")
		}
	}
	seen := map[string]bool{}
	for _, row := range verify {
		if seen[row.key] {
			return "", nil, errors.New("SANtricity returned duplicate identities for the required read")
		}
		seen[row.key] = true
	}
	body, err := hardwareEncode(safe)
	if err != nil {
		return "", nil, err
	}
	return body, hardwareReadAnswer(id, safe, verify), nil
}

func hardwareOrderMEL(rows []record) ([]record, error) {
	if len(rows) > 10 {
		return nil, errors.New("SANtricity exceeded the critical MEL limit")
	}
	type event struct {
		sequence uint64
		row      record
	}
	events := make([]event, 0, len(rows))
	seen := map[uint64]bool{}
	for _, row := range rows {
		seq, ok := hardwareNaturalNumber(row["sequenceNumber"])
		if !ok || seen[seq] {
			return nil, errors.New("SANtricity did not expose distinct MEL sequence numbers")
		}
		if row["critical"] != true {
			return nil, errors.New("SANtricity did not substantiate the critical MEL filter")
		}
		seen[seq] = true
		events = append(events, event{seq, row})
	}
	slices.SortFunc(events, func(a, b event) int { return cmp.Compare(b.sequence, a.sequence) })
	ordered := make([]record, 0, len(events))
	for _, e := range events {
		ordered = append(ordered, e.row)
	}
	return ordered, nil
}

var hardwareAnswerAlias = regexp.MustCompile(`\b(?:volume|pool|controller|critical-event)-[0-9]+\b`)
var hardwareContradictUnmapped = regexp.MustCompile(`\b(?:is|are|were)\s+(?:currently\s+)?mapped\b`)
var hardwareGroupedNumber = regexp.MustCompile(`\b[0-9]{1,3}(?:,[0-9]{3})+\b`)

func hardwareReadAnswer(id string, safe []record, rows []answerRow) func(string) bool {
	if len(rows) == 0 {
		targets := map[string]string{
			"controllers": "controllers", "critical-mel": "events|critical events|mel events",
			"unmapped-volumes": "volumes|unmapped volumes", "volume-fields": "volumes",
			"pool-fields": "pools|storage pools",
		}
		return func(answer string) bool {
			answer = normalizedAnswer(answer)
			return !hardwareAnswerAlias.MatchString(answer) &&
				(facts("none|empty")(answer) || facts("no|zero|0", targets[id])(answer))
		}
	}
	allowed := map[string]bool{}
	for _, row := range rows {
		allowed[row.key] = true
	}
	if id == "volume-fields" {
		for _, row := range safe {
			allowed[hardwareStr(row, "volumeGroupRef")] = true
		}
	}
	check := answerRows(rows...)
	if id == "unmapped-volumes" || id == "critical-mel" {
		check = facts(slices.Collect(maps.Keys(allowed))...)
	}
	return func(answer string) bool {
		normalized := normalizedAnswer(answer)
		for _, name := range hardwareAnswerAlias.FindAllString(normalized, -1) {
			if !allowed[name] {
				return false
			}
		}
		// answerRows can associate values preceding the label when it
		// receives the original table lines. Do not flatten their layout.
		if id == "volume-fields" || id == "pool-fields" {
			answer = hardwareGroupedNumber.ReplaceAllStringFunc(answer, func(number string) string {
				return strings.ReplaceAll(number, ",", "")
			})
		}
		// The strict volume projection must not report extra status fields.
		return check(answer) && (id != "volume-fields" || !facts("optimal|offline|mapped")(answer)) &&
			(id != "unmapped-volumes" || !hardwareContradictUnmapped.MatchString(normalized))
	}
}
