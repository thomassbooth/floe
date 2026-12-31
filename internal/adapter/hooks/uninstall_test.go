package hooks

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Settings that had places for hooks before floe, with nothing in them.
var emptySettings = map[string]string{
	"hooks":            `{"a":1,"hooks":{}}`,
	"spaced hooks":     "{\n    \"a\": 1,\n    \"hooks\": {\n    }\n}\n",
	"events":           `{"hooks":{"Stop":[],"stop":[ ],"Mine":[]},"z":2}`,
	"a group":          `{"hooks": {"Stop": [{"hooks": []}]}}`,
	"another's":        `{"floe": {}, "lint": {"Stop": []}}`,
	"nothing at all":   `{ }`,
	"a hook of theirs": `{"hooks":{"Stop":[{"hooks":[{"type":"command","command":"mine"}]}],"SessionStart":[]}}`,
}

// jsonHarnesses are those whose hooks floe adds to a JSON file of the user's.
// MastraCode's hooks have tests of their own.
func jsonHarnesses(t *testing.T) []Harness {
	t.Helper()
	var out []Harness
	for _, name := range []string{"claude", "codex", "antigravity", "cursor", "droid", "qwen", "qoder"} {
		h, ok := HarnessNamed(name)
		if !ok {
			t.Fatalf("there is no %s", name)
		}
		out = append(out, h)
	}
	return out
}

func writeSettings(t *testing.T, path, text string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestUninstallingGivesBackWhatWasThere(t *testing.T) {
	t.Parallel()
	for _, h := range jsonHarnesses(t) {
		for name, text := range emptySettings {
			t.Run(h.Name+", "+name, func(t *testing.T) { comesAndGoes(t, h, text) })
		}
	}
}

// MastraCode's events are at the top of its file, each a list of handlers.
func TestUninstallingGivesBackMastraCodesFile(t *testing.T) {
	t.Parallel()
	h, ok := HarnessNamed("mastracode")
	if !ok {
		t.Fatal("there is no mastracode")
	}
	for name, text := range map[string]string{
		"events with nothing in them": `{"AgentEnd":[],"Mine":[ ]}`,
		"spaced":                      "{\n    \"AgentEnd\": [\n    ]\n}\n",
		"a hook of theirs":            `{"AgentEnd":[{"type":"command","command":"mine"}],"SessionStart":[]}`,
		"nothing at all":              `{ }`,
	} {
		t.Run(name, func(t *testing.T) { comesAndGoes(t, h, text) })
	}
}

// Then the file is not as it was, but the places in it still were not floe's.
func TestUninstallingKeepsWhatWasThereInSettingsThatChanged(t *testing.T) {
	t.Parallel()
	for _, h := range jsonHarnesses(t) {
		if h.Name == "antigravity" {
			continue // its hooks have a place of their own
		}
		t.Run(h.Name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "settings.json")
			writeSettings(t, path, `{"a": 1, "hooks": {"Stop": [], "stop": []}}`)
			if _, err := h.Install(path); err != nil {
				t.Fatal(err)
			}
			writeSettings(t, path, strings.Replace(string(read(t, path)), `"a": 1`, `"a": 2`, 1))
			if _, err := h.Uninstall(path); err != nil {
				t.Fatal(err)
			}
			root, hooks, err := parseSettings(read(t, path))
			if err != nil {
				t.Fatal(err)
			}
			hooks.remove("version")
			root.remove("version")
			if got := string(root.encode()); got != "{\n  \"a\": 2,\n  \"hooks\": {\n    \"Stop\": [],\n    \"stop\": []\n  }\n}\n" {
				t.Errorf("left\n%s", got)
			}
		})
	}
}

// An update of floe can change its hooks, and what the user had before the first
// ones must outlive that.
func TestUpdatingHooksKeepsTheFileFromBeforeThem(t *testing.T) {
	t.Parallel()
	const before = `{"b":1,"hooks":{}}`
	for _, h := range jsonHarnesses(t) {
		t.Run(h.Name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "settings.json")
			writeSettings(t, path, before)
			first, err := h.Install(path)
			if err != nil {
				t.Fatal(err)
			}
			old := strings.Replace(string(read(t, path)), "|| true", "|| :", 1)
			writeSettings(t, path, old)
			second, err := h.Install(path)
			if err != nil || !second.Changed {
				t.Fatalf("update: %+v, %v", second, err)
			}
			if got := string(read(t, first.Backup)); got != before {
				t.Errorf("%s now has\n%s", first.Backup, got)
			}
			if got := string(read(t, second.Backup)); got != old {
				t.Errorf("%s has\n%s", second.Backup, got)
			}
			if _, err := h.Uninstall(path); err != nil {
				t.Fatal(err)
			}
			if got := string(read(t, path)); got != before {
				t.Errorf("uninstall left\n%s", got)
			}

			// What the user has when they install again is what counts then.
			writeSettings(t, path, `{"c":1}`)
			if ch, err := h.Install(path); err != nil || string(read(t, ch.Backup)) != `{"c":1}` {
				t.Errorf("a later install: %+v, %v", ch, err)
			}
			if _, err := h.Uninstall(path); err != nil || string(read(t, path)) != `{"c":1}` {
				t.Errorf("a later uninstall: %v, left\n%s", err, read(t, path))
			}
		})
	}
}

// Such a backup says nothing of what the user had before floe came.
func TestABackupWithFloesHooksIsNotTheFileFromBeforeThem(t *testing.T) {
	t.Parallel()
	for _, h := range jsonHarnesses(t) {
		t.Run(h.Name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "settings.json")
			writeSettings(t, path, `{"b":1}`)
			first, err := h.Install(path)
			if err != nil {
				t.Fatal(err)
			}
			writeSettings(t, first.Backup, string(read(t, path)))
			if _, err := h.Uninstall(path); err != nil {
				t.Fatal(err)
			}
			if got := read(t, path); hasOurs(got) || !strings.Contains(string(got), `"b"`) {
				t.Errorf("uninstall left\n%s", got)
			}
		})
	}
}
