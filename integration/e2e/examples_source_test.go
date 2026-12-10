// © 2026 NetApp Inc., and its contributors

package e2e

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"regexp"
	"strings"
	"testing"
	"testing/fstest"
)

type publishedPrompt struct{ id, text string }

const (
	examplePage    = "docs/examples.md"
	promptHeading  = "## Reference Questions"
	responseLabel  = `<span class="key">Expected Response</span>`
	responseBullet = "- " + responseLabel + ": "
)

var (
	exampleMarker    = regexp.MustCompile(`^<!-- e2e: ([a-z0-9]+(?:-[a-z0-9]+)*) -->$`)
	exampleLayout    = regexp.MustCompile(`^(### \S.*|\*\*[^*]+\*\*|---)$`)
	exampleFence     = regexp.MustCompile(`^(?:\x60{3,}|~{3,})`)
	examplePromptCue = regexp.MustCompile(`(?i)\bprompts?\s*:|\b(?:try(?: asking)?|ask(?: (?:an?|your) MCP client)?|enter)\s*:?\s+["“]|^#{1,6}\s+(?:(?:sample|example) prompts?|reference questions)\s*$`)
)

// Reference Questions runs to the end of the page. Unrecognized content (even
// a new section or a different bullet style) must not silently skip a prompt.
func parsePublishedPrompts(doc string) ([]publishedPrompt, error) {
	var prompts []publishedPrompt
	seenID, seenText := map[string]bool{}, map[string]bool{}
	var current publishedPrompt
	foundSection := false
	for i, raw := range strings.Split(doc, "\n") {
		line := strings.TrimSpace(raw)
		if !foundSection {
			foundSection = line == promptHeading
			continue
		}
		switch {
		case strings.HasPrefix(line, "<!-- e2e"):
			match := exampleMarker.FindStringSubmatch(line)
			if match == nil || current.id != "" || seenID[match[1]] {
				return nil, fmt.Errorf("invalid, duplicate, or orphaned prompt marker at line %d", i+1)
			}
			current.id = match[1]
			seenID[current.id] = true
		case strings.HasPrefix(line, responseBullet):
			if current.text == "" || strings.TrimSpace(strings.TrimPrefix(line, responseBullet)) == "" {
				return nil, fmt.Errorf("expected response without a complete prompt at line %d", i+1)
			}
			prompts = append(prompts, current)
			current = publishedPrompt{}
		case strings.HasPrefix(line, "- "):
			text := strings.TrimPrefix(line, "- ")
			if current.id == "" || current.text != "" || text == "" || seenText[text] {
				return nil, fmt.Errorf("unmarked, duplicate, or misplaced prompt at line %d", i+1)
			}
			current.text = text
			seenText[text] = true
		case line == "" || current.id == "" && exampleLayout.MatchString(line):
			// Space and structural headings/captions are not examples.
		default:
			return nil, fmt.Errorf("unrecognized example content at line %d; each prompt needs an e2e marker and Expected Response", i+1)
		}
	}
	if len(prompts) == 0 || current.id != "" {
		return nil, errors.New("missing Reference Questions or incomplete example")
	}
	return prompts, nil
}

// Other pages should link to the canonical prompts. This recognizes explicit
// prompt cues and example markup, not arbitrary prose or fenced tool snippets.
func checkPublishedPromptPlacement(site fs.FS) error {
	checkPage := func(path string) error {
		doc, err := fs.ReadFile(site, path)
		if err != nil {
			return err
		}
		var fence string
		for i, raw := range strings.Split(string(doc), "\n") {
			line := strings.TrimSpace(raw)
			if fence != "" {
				if strings.HasPrefix(line, fence) && strings.Trim(line, fence[:1]) == "" {
					fence = ""
				}
				continue
			}
			if fence = exampleFence.FindString(line); fence != "" {
				continue
			}
			if path == examplePage && line == promptHeading {
				break // The canonical parser checks the rest of the page.
			}
			if strings.Contains(line, "<!-- e2e:") || strings.Contains(line, responseLabel) || examplePromptCue.MatchString(line) {
				return fmt.Errorf("%s:%d: put copyable prompts under Reference Questions in %s and link to them here", path, i+1, examplePage)
			}
		}
		return nil
	}
	if err := checkPage("README.md"); err != nil {
		return err
	}
	// MkDocs can build pages not listed in nav, including new subdirectories.
	return fs.WalkDir(site, "docs", func(name string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		switch strings.ToLower(path.Ext(name)) {
		case ".md", ".markdown", ".mdown", ".mkdn", ".mkd": // MkDocs 1.6 Markdown extensions.
			return checkPage(name)
		}
		return nil
	})
}

func publishedPrompts(t *testing.T, cases map[string]exampleCase) []publishedPrompt {
	t.Helper()
	doc, err := fs.ReadFile(os.DirFS("../.."), examplePage)
	if err != nil {
		t.Fatal("cannot read the published example prompts")
	}
	prompts, err := parsePublishedPrompts(string(doc))
	if err != nil {
		t.Fatal(err)
	}
	if err := matchPublishedCases(prompts, cases); err != nil {
		t.Fatal(err)
	}
	return prompts
}

func matchPublishedCases(prompts []publishedPrompt, cases map[string]exampleCase) error {
	for _, prompt := range prompts {
		c, ok := cases[prompt.id]
		if !ok || len(c.steps) == 0 || len(c.steps[0]) == 0 || c.seed == nil || c.want == nil || c.reply == "" || c.check == nil {
			return fmt.Errorf("%s has no complete fixture and assertion", prompt.id)
		}
	}
	if len(prompts) != len(cases) {
		return errors.New("the fixture manifest contains an orphaned example")
	}
	return nil
}

func TestPublishedExampleCoverage(t *testing.T) {
	if err := checkPublishedPromptPlacement(os.DirFS("../..")); err != nil {
		t.Fatal(err)
	}
	cases := publishedCases()
	for _, prompt := range publishedPrompts(t, cases) {
		t.Run(prompt.id, func(t *testing.T) {
			_, err := cases[prompt.id].render(prompt.text)
			if err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestPublishedPromptGuard(t *testing.T) {
	const heading = promptHeading + "\n"
	const marker = "<!-- e2e: demo -->\n"
	const bullet = "- Demo\n" + responseBullet + "Expected\n"
	const valid = heading + marker + bullet
	for name, bad := range map[string]string{
		"unmarked":               heading + bullet,
		"missing prompt":         heading + marker,
		"duplicate id":           valid + marker + bullet,
		"duplicate text":         valid + "<!-- e2e: again -->\n" + bullet,
		"orphaned marker":        valid + "<!-- e2e: orphan -->\n",
		"after a new section":    valid + "\n## More prompts\n\n- Show all drives\n",
		"unmarked blockquote":    valid + "\n> Show all drives\n",
		"unmarked numbered list": valid + "\n1. Show all drives\n",
		"unmarked plain text":    valid + "\nShow all drives\n",
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := parsePublishedPrompts(bad); err == nil {
				t.Fatal("guard accepted invalid published prompt source")
			}
		})
	}
	prompts, err := parsePublishedPrompts(valid + "<!-- e2e: new-example -->\n- Show all drives\n" + responseBullet + "Drives\n")
	if err != nil {
		t.Fatal(err)
	}
	if err := matchPublishedCases(prompts, map[string]exampleCase{"demo": publishedCases()["inventory"]}); err == nil ||
		!strings.Contains(err.Error(), "new-example has no complete fixture") {
		t.Fatalf("guard must reject a marked prompt without a case, got %v", err)
	}
}

func TestPublishedPromptPlacementGuard(t *testing.T) {
	const notPrompts = "Link to [Usage Examples](examples.md).\n\n```json\n{\"note\": \"Example prompt: ignored in code\"}\n```\n"
	for _, trial := range []struct{ path, text string }{
		{"README.md", "Try asking “Show all drives”."},
		{"docs/unlisted/guide.markdown", "## Example prompts\n\n> Show all drives."},
		{examplePage, "<!-- e2e: misplaced -->\n" + promptHeading},
	} {
		t.Run(trial.path, func(t *testing.T) {
			site := fstest.MapFS{
				"README.md":     {Data: []byte(notPrompts)},
				"docs/index.md": {Data: []byte(notPrompts)},
			}
			if err := checkPublishedPromptPlacement(site); err != nil {
				t.Fatal(err)
			}
			site[trial.path] = &fstest.MapFile{Data: []byte(trial.text)}
			if err := checkPublishedPromptPlacement(site); err == nil || !strings.Contains(err.Error(), trial.path+":1:") {
				t.Fatalf("guard must reject a prompt outside Reference Questions, got %v", err)
			}
		})
	}
}
