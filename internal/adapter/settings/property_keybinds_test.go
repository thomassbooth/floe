package settings

import (
	"math/rand/v2"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/input"
)

// keysAsWritten are ways to write a key in keybinds.conf, by the way floe writes it.
var keysAsWritten = map[string][]string{
	"a": {"a"}, "H": {"H", "shift+h", "Shift+H"}, "|": {"|"}, "%": {"%"}, "+": {"+"}, "é": {"é"}, "#": {"#"},
	"ctrl+a": {"ctrl+a", "CTRL+a"}, "ctrl+b": {"ctrl+b"}, "ctrl++": {"ctrl++"}, "ctrl+shift+a": {"ctrl+shift+a", "shift+ctrl+a", "ctrl+A"},
	"alt+x": {"alt+x"}, "alt+X": {"alt+X", "alt+shift+x"}, "ctrl+alt+x": {"alt+ctrl+x"},
	"shift+left": {"shift+left", "SHIFT+Left"}, "left": {"left"}, "space": {"space"}, "tab": {"tab", "Tab"}, "enter": {"enter"}, "esc": {"esc"}, "f12": {"f12", "F12"}, "pgup": {"pgup", "PgUp"}, "super+a": {"super+a"},
}

// boundTo is what each key does in a table, by the names of both.
func boundTo(table []input.Binding) map[string]string {
	out := map[string]string{}
	for _, b := range table {
		for _, k := range b.Keys {
			out[k.String()] = b.Name
		}
	}
	return out
}

// The rules are those of the table of commands in docs/configuration.md, on a map from
// keys to actions, which is all that they speak of.
func TestAnyKeybindsFileBindsWhatItSays(t *testing.T) {
	t.Parallel()
	names := make([]string, 0, len(keysAsWritten))
	for name := range keysAsWritten {
		names = append(names, name)
	}
	slices.Sort(names)
	dir := t.TempDir()
	path := filepath.Join(dir, "keybinds.conf")
	wrong := 0
	const files = 1000
	for seed := range uint64(files) {
		r := rand.New(rand.NewPCG(seed, 1))
		pick := func(from []string) string { return from[r.IntN(len(from))] }
		def := input.DefaultKeymap()
		prefix := def.Prefix.String()
		flags := []string{"", "--arrange ", "--copy "}
		want := []map[string]string{boundTo(def.Bindings), boundTo(def.Arrange), boundTo(def.Copy)}
		mine := []map[string]bool{{}, {}, {}}
		var lines []string
		for range r.IntN(8) {
			at, key := r.IntN(3), pick(names)
			as := pick(keysAsWritten[key])
			table := [][]input.Binding{def.Bindings, def.Arrange, def.Copy}[at]
			switch r.IntN(8) {
			case 0:
				lines = append(lines, "prefix "+as)
				prefix = key
			case 1:
				lines = append(lines, "unbind "+flags[at]+"all")
				clear(want[at])
				clear(mine[at])
			case 2, 3:
				lines = append(lines, "\tunbind "+flags[at]+as+"  ")
				delete(want[at], key)
				delete(mine[at], key)
			case 4:
				lines = append(lines, pick([]string{"", "  # bind x close", "#", "\t"}))
			default:
				action := table[r.IntN(len(table))].Name
				lines = append(lines, "bind  "+flags[at]+as+"\t"+action)
				want[at][key], mine[at][key] = action, true
			}
		}
		// What the prefix and esc do is settled, so binding them is a mistake.
		mistake := mine[0][prefix] || mine[0]["esc"] || mine[2][prefix]
		delete(want[0], prefix)
		delete(want[0], "esc")
		delete(want[2], prefix)

		text := strings.Join(lines, pick([]string{"\n", "\r\n"}))
		write(t, dir, "keybinds.conf", text)
		km, errs := ReadKeybinds(path)
		if mistake != (len(errs) > 0) {
			t.Fatalf("%q: the mistakes are %v", text, errs)
		}
		if mistake {
			wrong++
			continue
		}
		if km.Prefix.String() != prefix {
			t.Fatalf("%q: the prefix is %s", text, km.Prefix)
		}
		for i, table := range [][]input.Binding{km.Bindings, km.Arrange, km.Copy} {
			got := boundTo(table)
			for _, key := range names {
				if got[key] != want[i][key] {
					t.Fatalf("%q: %s%s does %q, want %q", text, flags[i], key, got[key], want[i][key])
				}
			}
			if len(got) != len(want[i]) {
				t.Fatalf("%q: %d keys are bound, want %d", text, len(got), len(want[i]))
			}
		}
	}
	if wrong > files/2 {
		t.Errorf("%d of the files have a mistake, which leaves too few without", wrong)
	}
}

func TestAKeyReadsAsItIsWritten(t *testing.T) {
	t.Parallel()
	for name, ways := range keysAsWritten {
		for _, way := range ways {
			if k, err := domain.ParseKey(way); err != nil || k.String() != name {
				t.Errorf("%s reads as %s, %v, want %s", way, k, err, name)
			}
		}
	}
}
