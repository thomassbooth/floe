package hooks

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"reflect"
	"slices"
	"strings"
	"testing"
)

// settingsKind is a file of settings that floe puts something of its own in.
type settingsKind struct {
	name string
	// comments is set if floe takes a file with comments.
	comments bool
	events   []string
	// flat has the hooks of an event in one list, not in groups of them, and plugin
	// has a list of plugins instead of hooks.
	flat, atTheTop, plugin bool

	add    func(data []byte) ([]byte, error)
	remove func(data, before []byte) ([]byte, int, error)
	status func(data []byte) (Status, error)
}

func settingsKinds(home Home) []settingsKind {
	version := release(9, 0, 0)
	var claude []string
	for _, e := range claudeEvents {
		claude = append(claude, e.name)
	}
	kinds := []settingsKind{
		{
			name: "claude", events: claude, remove: removeHooks,
			add:    func(data []byte) ([]byte, error) { return AddClaude(home, data, version) },
			status: func(data []byte) (Status, error) { return ClaudeStatus(home, data, version) },
		},
		{
			name: "codex", events: codexEvents, remove: removeHooks,
			add:    func(data []byte) ([]byte, error) { return AddCodex(home, data) },
			status: func(data []byte) (Status, error) { return CodexStatus(home, data) },
		},
		{
			name: "antigravity", events: claude, remove: removeAntigravity,
			add:    func(data []byte) ([]byte, error) { return addAntigravity(home, data) },
			status: func(data []byte) (Status, error) { return antigravityStatus(home, data) },
		},
	}
	for name, f := range map[string]hookFile{"cursor": cursorHooks, "droid": droidHooks, "gemini": geminiHooks, "qoder": qoderHooks, "qwen": qwenHooks} {
		f = f.in(home)
		kinds = append(kinds, settingsKind{
			name: name, comments: true, events: f.events, flat: f.flat, remove: f.restore, status: f.statusOf,
			add: func(data []byte) ([]byte, error) { return f.add(data, data) },
		})
	}
	for name, p := range map[string]windowPlugins{"opencode": opencodePlugins, "kilo": kiloPlugins} {
		kinds = append(kinds, settingsKind{
			name: name, comments: true, plugin: true,
			add:    func(data []byte) ([]byte, error) { out, _, err := p.name(data); return out, err },
			remove: func(data, _ []byte) ([]byte, int, error) { return p.unname(data) },
			status: func(data []byte) (st Status, err error) {
				_, at, err := p.named(data)
				if at < 0 {
					st.Missing = []string{"plugin"}
				}
				return st, err
			},
		})
	}
	return kinds
}

// settingsWriter writes settings as a user may have laid them out: with space, new
// lines and comments between any two tokens, and brackets and quotes in the comments.
type settingsWriter struct {
	r        *rand.Rand
	comments bool
	n        int
}

func (w *settingsWriter) pick(from ...string) string { return from[w.r.IntN(len(from))] }

func (w *settingsWriter) gap() string {
	if w.r.IntN(3) > 0 {
		return ""
	}
	if w.comments && w.r.IntN(3) == 0 {
		w.n++
		return fmt.Sprintf(w.pick("/* c%d. ], \" */", "// c%d. } \" , \n", " // c%d.\n\t", "/**//*c%d.*/"), w.n)
	}
	return w.pick(" ", "\n", "\n  ", "\t", "\r\n    ", "\n\n")
}

func (w *settingsWriter) scalar() string {
	return w.pick(`1`, `"x"`, `true`, `null`, `1.0`, `1e5`, `-0`, `12345678901234567890`, `"// no"`, `"/*"`, `"a\"b\\"`, `"é<&>"`, `"\u00e9"`)
}

func (w *settingsWriter) join(open string, items []string, end string) string {
	return open + w.gap() + strings.Join(items, w.gap()+","+w.gap()) + w.gap() + end
}

func (w *settingsWriter) list(least int, item func() string) string {
	var items []string
	for range least + w.r.IntN(3) {
		items = append(items, item())
	}
	return w.join("[", items, "]")
}

func (w *settingsWriter) member(key, value string) string {
	return `"` + key + `"` + w.gap() + ":" + w.gap() + value
}

func (w *settingsWriter) hook() string {
	return w.join("{", []string{w.member("type", `"command"`), w.member("command", w.pick(`"mine"`, `"say \"// no\""`))}, "}")
}

func (w *settingsWriter) group() string {
	members := []string{w.member("hooks", w.list(0, w.hook))}
	if w.r.IntN(2) == 0 {
		members = append([]string{w.member("matcher", `"Bash"`)}, members...)
	}
	return w.join("{", members, "}")
}

func (w *settingsWriter) events(k settingsKind) []string {
	entry := w.group
	if k.flat {
		entry = w.hook
	}
	var out []string
	seen := map[string]bool{}
	for range w.r.IntN(4) {
		event := w.pick(append([]string{"Mine", "stop"}, k.events...)...)
		if !seen[event] {
			seen[event] = true
			out = append(out, w.member(event, w.list(0, entry)))
		}
	}
	return out
}

const editedLater = `"to be edited"`

func (w *settingsWriter) settings(k settingsKind) string {
	members := []string{w.member("edit", editedLater), w.member("a", w.list(0, w.scalar)), w.member("b", w.scalar()), w.member("c", w.join("{", []string{w.member("d", w.scalar())}, "}"))}
	if k.plugin {
		// Never an empty list, nor commas after what is last: the TestFound tests have those.
		members = append(members, w.member("plugin", w.list(1, func() string { return w.pick(`"sounds"`, `["./mine", {"x": 1}]`) })))
	} else {
		members = append(members, w.member("hooks", w.join("{", w.events(k), "}")))
	}
	w.r.Shuffle(len(members), func(i, j int) { members[i], members[j] = members[j], members[i] })
	return w.gap() + w.join("{", members[:w.r.IntN(len(members)+1)], "}") + w.gap()
}

// readLoosely reads JSON with comments, in another way than floe does.
func readLoosely(t *testing.T, text string) any {
	t.Helper()
	var plain strings.Builder
	for i := 0; i < len(text); i++ {
		switch {
		case text[i] == '"':
			from := i
			for i++; text[i] != '"'; i++ {
				if text[i] == '\\' {
					i++
				}
			}
			plain.WriteString(text[from : i+1])
		case strings.HasPrefix(text[i:], "//"):
			i += strings.Index(text[i:]+"\n", "\n")
		case strings.HasPrefix(text[i:], "/*"):
			i += 2 + strings.Index(text[i+2:], "*/") + 1
		default:
			plain.WriteByte(text[i])
		}
	}
	dec := json.NewDecoder(strings.NewReader(plain.String()))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		t.Fatalf("%v in %q", err, text)
	}
	return v
}

// "Uninstalling takes out only what floe added. If you changed nothing since, the file is
// as it was byte for byte", as docs/agents.md says.
func TestUninstallingTakesOutOnlyWhatFloeAddedToAnySettings(t *testing.T) {
	t.Parallel()
	for _, k := range slices.Concat(settingsKinds(Home{}), settingsKinds(Home{floe: testFloe})) {
		t.Run(k.name, func(t *testing.T) {
			t.Parallel()
			for seed := range uint64(60) {
				w := &settingsWriter{r: rand.New(rand.NewPCG(seed, 1)), comments: k.comments}
				mine := w.settings(k)
				installed, err := k.add([]byte(mine))
				if err != nil {
					t.Fatalf("seed %d: %q: %v", seed, mine, err)
				}
				if st, err := k.status(installed); err != nil || !st.Current() {
					t.Fatalf("seed %d: %q became %q: %+v, %v", seed, mine, installed, st, err)
				}
				if again, err := k.add(installed); err != nil || !bytes.Equal(again, installed) {
					t.Fatalf("seed %d: %q installed twice is %q, %v", seed, mine, again, err)
				}
				same := func(back []byte) bool { return string(back) == mine }
				if k.plugin {
					// It can leave a new line after a comment, for which there is a TestFound.
					same = func(back []byte) bool { return withoutSpace(string(back)) == withoutSpace(mine) }
				}
				if back, _, err := k.remove(installed, []byte(mine)); err != nil || !same(back) {
					t.Fatalf("seed %d: %q came back as %q, %v", seed, mine, back, err)
				}

				// The user changes something in between, which stays, and so does the rest.
				const edited = `"edited // , ]"`
				back, _, err := k.remove(bytes.Replace(installed, []byte(editedLater), []byte(edited), 1), []byte(mine))
				if err != nil {
					t.Fatalf("seed %d: %q: %v", seed, mine, err)
				}
				got, want := readLoosely(t, string(back)), readLoosely(t, strings.Replace(mine, editedLater, edited, 1))
				if k.name == "cursor" {
					withoutVersion(got.(map[string]any), want.(map[string]any))
				}
				if !reflect.DeepEqual(got, want) {
					t.Fatalf("seed %d: %q, edited, came back as %q", seed, mine, back)
				}
				for i := range w.n {
					if c := fmt.Sprintf("c%d.", i+1); strings.Contains(mine, c) && !bytes.Contains(back, []byte(c)) {
						t.Fatalf("seed %d: %q, edited, lost the comment %s in %q", seed, mine, c, back)
					}
				}
			}
		})
	}
}

// withoutVersion leaves out what floe does not know to be its own in Cursor's file: a
// version, and then an empty "hooks" beside it.
func withoutVersion(got, want map[string]any) {
	if _, ok := want["version"]; !ok {
		delete(got, "version")
	}
	if hooks, _ := got["hooks"].(map[string]any); len(hooks) == 0 && want["hooks"] == nil {
		delete(got, "hooks")
	}
}

func withoutSpace(text string) string { return strings.Join(strings.Fields(text), "") }
