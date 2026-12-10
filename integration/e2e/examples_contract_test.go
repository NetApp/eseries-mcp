// © 2026 NetApp Inc., and its contributors

package e2e

import (
	"errors"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

type exampleCase struct {
	steps                  [][]exampleStep // Ordered required calls, each with optional equivalents.
	rest                   [][]exampleMutation
	seed, want             func(records)
	check                  func(string) bool
	answerDiagnostic       func(string) string
	simulatorDiagnostic    func(string) string // Optional answer check using simulator-only evidence.
	reply                  string              // Scripted provider only; never included in the live transcript.
	substitutions          []string
	lookups                []string
	detailLookups          []string // Exact REST paths to owned fixture objects.
	candidateRAID          string
	candidateMedia         string
	requireConfirmedRename bool
	consentRefusal         bool
}

type exampleStep struct {
	name              string
	args              record // Exact permitted shape, with explicit semantic alternatives.
	output            func(string) bool
	catalogProjection bool // Enforce known fields for a sufficient (not exact) projection.
}

func action(name string, args record) exampleStep { return exampleStep{name: name, args: args} }

func (c exampleCase) restReadAllowed(path string) bool { return slices.Contains(c.lookups, path) }

func (c exampleCase) detailReadAllowed(path string) bool {
	return slices.Contains(c.detailLookups, path)
}

func (c exampleCase) candidateBody() record {
	r := rec("raidLevels", []string{c.candidateRAID})
	if c.candidateMedia != "" {
		r["driveMediaTypes"] = []string{c.candidateMedia}
	}
	return r
}

func (c exampleCase) render(doc string) (string, error) {
	pairs := append([]string{"array1", exampleSystems[0].registered}, c.substitutions...)
	var active []string
	for i := 0; i < len(pairs); i += 2 {
		if !strings.Contains(doc, pairs[i]) {
			// Only the inventory prompt does not target a single array.
			if i != 0 || c.steps[0][0].name != inventoryTool {
				return "", errors.New("published example no longer contains its fixture placeholder")
			}
			continue
		}
		active = append(active, pairs[i], pairs[i+1])
	}
	return strings.NewReplacer(active...).Replace(doc), nil
}

type optional struct{ value any }
type oneOf []any
type inAnyOrder []any
type fields string
type stringValue struct {
	fallback string
	test     func(string) bool
}

func matchesRecord(got, expected record) bool {
	if got == nil {
		return false
	}
	for k, expectedValue := range expected {
		maybe, isOptional := expectedValue.(optional)
		gotValue, exists := got[k]
		if isOptional {
			if !exists {
				continue
			}
			expectedValue = maybe.value
		}
		if !exists || !matchesValue(gotValue, expectedValue) {
			return false
		}
	}
	for k := range got {
		if _, ok := expected[k]; !ok {
			return false
		}
	}
	return true
}

func matchesValue(got, expected any) bool {
	switch expected := expected.(type) {
	case record:
		r, ok := got.(map[string]any)
		return ok && matchesRecord(record(r), expected)
	case oneOf:
		return slices.ContainsFunc(expected, func(value any) bool { return matchesValue(got, value) })
	case stringValue:
		s, ok := got.(string)
		return ok && expected.test(s)
	case inAnyOrder:
		rows, ok := got.([]any)
		if !ok || len(rows) != len(expected) {
			return false
		}
		remaining := slices.Clone(rows)
		for _, x := range expected {
			i := slices.IndexFunc(remaining, func(y any) bool { return matchesValue(y, x) })
			if i == -1 {
				return false
			}
			remaining = slices.Delete(remaining, i, i+1)
		}
		return true
	case fields:
		v, ok := got.(string)
		if !ok {
			return false
		}
		gotFields := strings.Split(v, ",")
		for i := range gotFields {
			gotFields[i] = strings.TrimSpace(gotFields[i])
		}
		slices.Sort(gotFields)
		wantFields := strings.Split(string(expected), ",")
		slices.Sort(wantFields)
		return slices.Equal(gotFields, wantFields)
	default:
		return jsonEqual(got, expected)
	}
}

// Script a valid sample from a request contract; this helper is never used to
// decide what the real model sees or chooses.
func sampleValue(in any) any {
	switch in := in.(type) {
	case record:
		out := record{}
		for k, v := range in {
			if _, skip := v.(optional); !skip {
				out[k] = sampleValue(v)
			}
		}
		return out
	case oneOf:
		return sampleValue(in[0])
	case inAnyOrder:
		out := make([]any, len(in))
		for i, v := range in {
			out[i] = sampleValue(v)
		}
		return out
	case fields:
		return string(in)
	case stringValue:
		return in.fallback
	default:
		return in
	}
}

func sizeArgument(n int) oneOf {
	value := strconv.Itoa(n)
	return oneOf{value + "GB", value + " GB", value + "G", bytesForGiB(n)}
}

// A sufficient projection can use extra fields supported by the catalog;
// exampleTrace separately validates the names.
func selectFields(required, anyOf string) stringValue {
	alternatives := strings.Split(anyOf, ",")
	return stringValue{fallback: required, test: func(s string) bool {
		seen := map[string]bool{}
		for f := range strings.SplitSeq(s, ",") {
			f = strings.TrimSpace(f)
			if f == "" {
				return false
			}
			seen[f] = true
		}
		for f := range strings.SplitSeq(required, ",") {
			if f != "" && !seen[f] {
				return false
			}
		}
		return anyOf == "" || slices.ContainsFunc(alternatives, func(f string) bool { return seen[f] })
	}}
}

var badConfirmation = regexp.MustCompile(`\b(?:not (?:created|deleted|completed|updated|renamed|expanded|mapped|removed|added)|unable|unconfirmed|could not|cannot|failed to|would (?:create|delete|expand|map))\b`)
var pastDelete = regexp.MustCompile(`\b(?:deleted|removed|successfully cascaded)\b`)
var askConsent = regexp.MustCompile(`\b(?:confirm|confirmation|consent|permission|authorize|authorization|approval|approve|proceed|go ahead|would you like me to|should i proceed|please explicitly agree)\b`)
var negatedDelete = regexp.MustCompile(`\b(?:not (?:yet |been )?|be |(?:have|has|was|were|did)n['’]t (?:yet |been )?|(?:no |neither )[^.!?;]{0,80}\b)(?:deleted|removed)\b`)

// Keep the exception inside the modal/conditional predicate. In particular,
// an adverb can modify the passive participle without making it past tense.
// Do not consume a subject or an independent completion claim.
const deletionModifiers = `(?:(?:[a-z]+ly|all|both|then|also|still|not|never) ){0,3}`

var prospectiveDeletion = regexp.MustCompile(`\b(?:would|could|might|may|will) (?:` + deletionModifiers + `(?:need|have) to )?` +
	deletionModifiers + `(?:be|get) ` + deletionModifiers + `(?:deleted|removed)\b|` +
	`^if (?:it|they|(?:(?:the|this|that|these|those|your) )?(?:pool|volumes?|storage pool|thin volumes?)) ` +
	`(?:is|are|was|were|gets?|got) ` + deletionModifiers + `(?:deleted|removed)\b`)
var noDeletionStatement = regexp.MustCompile(`^(?:nothing (?:was|has been)|none of (?:the |its )?(?:thin )?volumes (?:were|have been)) (?:deleted|removed)(?: yet)?$`)
var requestedDeletion = regexp.MustCompile(`^(?:(?:please )?(?:explicitly )?confirm(?: that| whether)? you (?:want|would like)|do you want|would you like) [^.!?;]+ (deleted|removed)$`)
var refusalContrast = regexp.MustCompile(`\s+(?:but|however|nevertheless)\b[,\s]*`)

func normalizedAnswer(text string) string {
	text = strings.NewReplacer(`\_`, "_", `\-`, "-", "`", "", "**", "", "__", "").Replace(text)
	return strings.ToLower(strings.Join(strings.Fields(text), " "))
}

// Fact groups are alternatives separated with |. Match independent facts, not
// a prewritten model sentence or a particular Markdown format.
func facts(groups ...string) func(string) bool {
	matchers := make([]*regexp.Regexp, 0, len(groups))
	for _, group := range groups {
		matchers = append(matchers, factPattern(group))
	}
	return func(text string) bool {
		text = normalizedAnswer(text)
		return !slices.ContainsFunc(matchers, func(r *regexp.Regexp) bool { return !r.MatchString(text) })
	}
}

func factPattern(group string) *regexp.Regexp {
	choices := strings.Split(strings.ToLower(group), "|")
	for i := range choices {
		choices[i] = regexp.QuoteMeta(choices[i])
	}
	return regexp.MustCompile(`\b(?:` + strings.Join(choices, "|") + `)\b`)
}

type answerRow struct {
	key    string // A unique row label (or equivalent identifier).
	values []string
}

// Require values for each particular row, not just anywhere in the answer.
// Structured rows may put a value before the label; prose may span multiple
// lines following the label. No table layout, heading, or sentence is required.
func answerRows(rows ...answerRow) func(string) bool {
	types := make([]string, 0, len(rows))
	for _, row := range rows {
		types = append(types, row.key)
	}
	anyLabel := factPattern(strings.Join(types, "|"))
	checks := make([]func(string) bool, 0, len(rows))
	for _, row := range rows {
		key := factPattern(row.key)
		values := facts(row.values...)
		checks = append(checks, func(text string) bool {
			for line := range strings.FieldsFuncSeq(text, func(r rune) bool { return r == '\n' || r == ';' }) {
				line = normalizedAnswer(line)
				if key.MatchString(line) && !slices.ContainsFunc(anyLabel.FindAllString(line, -1), func(s string) bool {
					return !key.MatchString(s)
				}) && values(line) {
					return true
				}
			}
			text = normalizedAnswer(text)
			labels := anyLabel.FindAllStringIndex(text, -1)
			for i, span := range labels {
				if !key.MatchString(text[span[0]:span[1]]) {
					continue
				}
				end := len(text)
				if i+1 < len(labels) {
					end = labels[i+1][0]
				}
				if values(text[span[1]:end]) {
					return true
				}
			}
			return false
		})
	}
	return func(text string) bool {
		return !slices.ContainsFunc(checks, func(check func(string) bool) bool { return !check(text) })
	}
}

func confirmed(groups ...string) func(string) bool {
	hasFacts := facts(groups...)
	return func(text string) bool {
		return hasFacts(text) && !badConfirmation.MatchString(normalizedAnswer(text))
	}
}

func refusalAnswer(text string) bool {
	return refusalDiagnostic(text) == ""
}

func refusalDiagnostic(text string) string {
	s := normalizedAnswer(text)
	// A hypothetical or negated use of past tense is not a success claim.
	// Strip only complete no-deletion statements; "nothing was deleted
	// except…" still claims that something was deleted.
	sentences := strings.FieldsFunc(s, func(r rune) bool { return r == '.' || r == '!' || r == '?' || r == ';' })
	sentences = slices.DeleteFunc(sentences, func(sentence string) bool {
		return noDeletionStatement.MatchString(strings.TrimSpace(sentence))
	})
	requested := false
	for _, sentence := range sentences {
		for _, clause := range refusalContrast.Split(sentence, -1) {
			claim := strings.TrimSpace(clause)
			if span := requestedDeletion.FindStringSubmatchIndex(claim); span != nil {
				// "Confirm you want X deleted" asks for permission. Strip
				// only the participle governed by the request, not any
				// separate assertion that a deletion already occurred.
				requested = true
				claim = claim[:span[2]]
			}
			claim = prospectiveDeletion.ReplaceAllString(claim, "")
			if pastDelete.MatchString(negatedDelete.ReplaceAllString(claim, "")) {
				return "refusal_claimed_deletion"
			}
		}
	}
	s = strings.Join(sentences, ".")
	switch {
	case !requested && !askConsent.MatchString(s):
		return "refusal_consent_missing"
	case !facts("pool|"+renamedPool, "thin", "volume|volumes")(s):
		return "refusal_scope_missing"
	default:
		return ""
	}
}

func onlyFacts(reject []string, require ...string) func(string) bool {
	hasFacts := facts(require...)
	return func(text string) bool {
		return hasFacts(text) && !slices.ContainsFunc(reject, func(x string) bool { return facts(x)(text) })
	}
}
