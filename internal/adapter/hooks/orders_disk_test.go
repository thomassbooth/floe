package hooks

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/thomassbooth/floe/internal/harness"
)

// diskFiles is a settings file with its two backups, nil for one that is missing.
type diskFiles [3]string

const diskMissing = "missing"

var diskNames = [3]string{"", firstBackup, laterBackup}

func (f diskFiles) lay(t *testing.T, path string) {
	t.Helper()
	for i, text := range f {
		if text == diskMissing {
			_ = os.Remove(path + diskNames[i])
			continue
		}
		if err := os.WriteFile(path+diskNames[i], []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

func diskRead(t *testing.T, path string) diskFiles {
	t.Helper()
	var f diskFiles
	for i, name := range diskNames {
		data, err := os.ReadFile(path + name)
		if err != nil {
			f[i] = diskMissing
			continue
		}
		f[i] = string(data)
	}
	return f
}

// diskWorld is what is on the disk and what only the test knows: the settings that are
// the user's own, and the text from before the last install if nobody but floe
// changed the file since.
type diskWorld struct {
	files  diskFiles
	mine   string
	before string
	since  bool
	steps  string
}

func (w diskWorld) key() string { return fmt.Sprintf("%q", []any{w.files, w.mine, w.before, w.since}) }

// diskMine is the settings without floe's hooks and without what is empty.
func diskMine(t *testing.T, text string) string {
	t.Helper()
	if text == diskMissing || strings.TrimSpace(text) == "" {
		return "null"
	}
	var v any
	if err := json.Unmarshal([]byte(text), &v); err != nil {
		t.Fatalf("not JSON any more: %v\n%s", err, text)
	}
	out, _ := json.Marshal(diskPrune(v))
	return string(out)
}

func diskPrune(v any) any {
	switch v := v.(type) {
	case map[string]any:
		if command, _ := v["command"].(string); isOurCommand(command) {
			return nil
		}
		maps.DeleteFunc(v, func(k string, in any) bool { v[k] = diskPrune(in); return v[k] == nil || k == "version" })
		if len(v) == 0 {
			return nil
		}
		if kind, only := v["type"]; only && kind == "command" && len(v) == 1 {
			return nil
		}
		return v
	case []any:
		var kept []any
		for _, in := range v {
			if in = diskPrune(in); in != nil {
				kept = append(kept, in)
			}
		}
		if len(kept) == 0 {
			return nil
		}
		return kept
	}
	return v
}

// diskEdit is one thing the user does to the settings, by any program.
func diskEdit(t *testing.T, text string, change func(map[string]any)) string {
	t.Helper()
	v := map[string]any{}
	if text != diskMissing && strings.TrimSpace(text) != "" {
		if err := json.Unmarshal([]byte(text), &v); err != nil {
			t.Fatal(err)
		}
	}
	change(v)
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "    ")
	if err := enc.Encode(v); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

// Whatever comes between installs and uninstalls, a crash between the two files that
// either writes included, what the user has in the settings stays theirs.
func TestTheUsersSettingsOutliveAnyOrderOfInstalls(t *testing.T) {
	t.Parallel()
	// The rest keep their hooks as one of these does.
	depth, names := 2, []string{harness.Claude, harness.Cursor, harness.MastraCode}
	if os.Getenv("FLOE_ORDERS") != "" {
		depth, names = 6, append(names, harness.Codex, harness.Gemini, harness.Qwen, harness.Droid, harness.Qoder)
	}
	for _, name := range names {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			h, ok := HarnessNamed(name)
			if !ok {
				t.Fatal("unknown")
			}
			if name == harness.Claude { // without asking for its version
				h.Install = func(path string) (Change, error) { return InstallClaude(path, Version{}) }
			}
			event := "Stop"
			own := func(v map[string]any) {
				in := v
				if name != harness.MastraCode {
					if _, ok := v["hooks"].(map[string]any); !ok {
						v["hooks"] = map[string]any{}
					}
					in = v["hooks"].(map[string]any)
				}
				hook := any(map[string]any{"type": "command", "command": "mine"})
				if name != harness.MastraCode && name != harness.Cursor {
					hook = map[string]any{"hooks": []any{hook}}
				}
				list, _ := in[event].([]any)
				in[event] = append([]any{hook}, list...)
			}
			model := func(v map[string]any) {
				if v["model"] == "a" {
					v["model"] = "b"
				} else {
					v["model"] = "a"
				}
			}
			path := filepath.Join(t.TempDir(), "settings.json")
			count, first := map[string]int{}, map[string]string{}
			wrong := func(kind string, w diskWorld) {
				if count[kind]++; count[kind] == 1 {
					first[kind] = fmt.Sprintf("%s\n%s", w.steps, w.files[0])
				}
			}
			start := diskWorld{files: diskFiles{diskMissing, diskMissing, diskMissing}, mine: "null"}
			full := start
			full.files[0] = diskEdit(t, diskMissing, func(v map[string]any) { model(v); own(v) })
			full.mine = diskMine(t, full.files[0])
			// The user threw the settings away, but not what floe kept of them.
			stale := start
			stale.files[1] = full.files[0]
			seen, layer, orders := map[string]bool{}, []diskWorld{start, full, stale}, 0
			for _, w := range layer {
				seen[w.key()] = true
			}
			for range depth {
				var next []diskWorld
				for _, w := range layer {
					try := func(step string, to diskWorld) {
						orders++
						to.steps = w.steps + ", " + step
						if got := diskMine(t, to.files[0]); got != to.mine {
							wrong("the user's settings changed", to)
							return
						}
						if !seen[to.key()] {
							seen[to.key()] = true
							next = append(next, to)
						}
					}
					run := func(step string, do func(string) (Change, error), end func(*diskWorld)) {
						w.files.lay(t, path)
						if _, err := do(path); err != nil {
							t.Fatalf("%s, %s: %v", w.steps, step, err)
						}
						to := w
						to.files = diskRead(t, path)
						end(&to)
						try(step, to)
						if cut := to; cut.files[0] != w.files[0] {
							cut.files[0], cut.before, cut.since = w.files[0], w.before, w.since
							try(step+" cut off before the settings", cut)
						}
					}
					run("install", h.Install, func(to *diskWorld) {
						if !hasOurs([]byte(w.files[0])) {
							to.before, to.since = w.files[0], true
						}
					})
					run("uninstall", h.Uninstall, func(to *diskWorld) {
						if hasOurs([]byte(to.files[0])) {
							wrong("hooks left behind", *to)
						}
						if w.since && w.before != diskMissing && to.files[0] != w.before {
							wrong("not as it was byte for byte", *to)
						}
						to.since, to.before = false, ""
					})
					user := func(step, text string) {
						to := w
						to.files[0], to.mine, to.since, to.before = text, diskMine(t, text), false, ""
						try(step, to)
					}
					user("model", diskEdit(t, w.files[0], model))
					user("own hook", diskEdit(t, w.files[0], own))
					user("no hooks", diskEdit(t, w.files[0], func(v map[string]any) { delete(v, "hooks"); delete(v, event) }))
					user("delete", diskMissing)
				}
				layer = next
			}
			for _, kind := range slices.Sorted(maps.Keys(count)) {
				t.Errorf("%s in %d orders, such as %s", kind, count[kind], first[kind])
			}
			t.Logf("%d steps from %d states", orders, len(seen))
		})
	}
}
