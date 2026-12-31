package input

import (
	"cmp"
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"

	"github.com/thomassbooth/floe/internal/domain"
)

var keymapTables = []struct {
	flag string
	of   func(Keymap) []Binding
}{
	{"", func(km Keymap) []Binding { return km.Bindings }},
	{"--arrange ", func(km Keymap) []Binding { return km.Arrange }},
	{"--copy ", func(km Keymap) []Binding { return km.Copy }},
}

// keymapKeys are few, so that lines meet: keys of the defaults, new ones, and the same key
// written in two ways.
var keymapKeys = []string{"h", "H", "shift+h", "%", "#", "+", "space", "ctrl+a", "Ctrl+A", "ctrl+left", "alt+x", "tab", "enter", "f5", "é", "ctrl+u"}

// randomKeymapLines is a file without mistakes. prefix is the key it sets, or "".
func randomKeymapLines(r *rand.Rand) (lines []string, prefix string) {
	defaults := DefaultKeymap()
	if r.IntN(2) == 0 {
		prefix = keymapKeys[r.IntN(len(keymapKeys))]
	}
	p, _ := domain.ParseKey(prefix)
	for range r.IntN(12) {
		table := keymapTables[r.IntN(3)]
		names := table.of(defaults)
		key := keymapKeys[r.IntN(len(keymapKeys))]
		switch r.IntN(8) {
		case 0:
			lines = append(lines, "unbind "+table.flag+"all")
		case 1:
			lines = append(lines, "  # bind h nothing")
		case 2, 3:
			lines = append(lines, "unbind "+table.flag+key)
		default:
			if k, _ := domain.ParseKey(key); prefix != "" && k.Matches(p) {
				continue // binding the prefix is a mistake
			}
			lines = append(lines, "bind "+table.flag+key+" "+names[r.IntN(len(names))].Name)
		}
	}
	if r.IntN(3) == 0 {
		// Binding what cannot be bound is no mistake once a later line takes it back.
		table, key := keymapTables[r.IntN(3)], []string{"esc", "ctrl+b", cmp.Or(prefix, "h")}[r.IntN(3)]
		names := table.of(defaults)
		lines = append(lines, "bind "+table.flag+key+" "+names[r.IntN(len(names))].Name, "unbind "+table.flag+key)
	}
	if prefix != "" {
		lines = slices.Insert(lines, r.IntN(len(lines)+1), "prefix "+prefix)
	}
	return lines, prefix
}

// Read line by line, a file leaves each key with what the last line about it says, and
// all others with what they had.
func TestPropertyLaterLinesOfAKeymapWin(t *testing.T) {
	for seed := range uint64(600) {
		r := rand.New(rand.NewPCG(seed, 1))
		lines, prefix := randomKeymapLines(r)
		km, errs := ParseConfig(strings.Join(lines, []string{"\n", "\r\n", " \n\t"}[r.IntN(3)]), DefaultKeymap())
		if len(errs) > 0 {
			t.Fatalf("seed %d: %q: %v", seed, lines, errs)
		}
		if prefix == "" {
			prefix = "ctrl+b"
		}
		if p, _ := domain.ParseKey(prefix); km.Prefix != p {
			t.Fatalf("seed %d: %q: the prefix is %v", seed, lines, km.Prefix)
		}
		for _, table := range keymapTables {
			want := map[string]string{}
			for _, b := range table.of(DefaultKeymap()) {
				for _, k := range b.Keys {
					want[k.String()] = b.Name
				}
			}
			for _, line := range lines {
				var key, name string
				rest, isBind := strings.CutPrefix(line, "bind "+table.flag)
				if !isBind {
					var isUnbind bool
					if rest, isUnbind = strings.CutPrefix(line, "unbind "+table.flag); !isUnbind {
						continue
					}
				}
				if strings.HasPrefix(rest, "--") {
					continue
				}
				if rest == "all" {
					clear(want)
					continue
				}
				key, name, _ = strings.Cut(rest, " ")
				k, _ := domain.ParseKey(key)
				if want[k.String()] = name; !isBind {
					delete(want, k.String())
				}
			}
			if table.flag != "--arrange " {
				delete(want, km.Prefix.String())
			}
			got := map[string]string{}
			for _, b := range table.of(km) {
				for _, k := range b.Keys {
					if other, twice := got[k.String()]; twice {
						t.Fatalf("seed %d: %q: %s%v is bound to %s and %s", seed, lines, table.flag, k, other, b.Name)
					}
					got[k.String()] = b.Name
				}
			}
			if fmt.Sprint(got) != fmt.Sprint(want) {
				t.Fatalf("seed %d: %q: %skeys\n%v\nwant\n%v", seed, lines, table.flag, got, want)
			}
		}
	}
}

// What floe keys lists can be written down as a file that gives the same keys in the same
// order, starting from nothing.
func TestPropertyAKeymapCanBeWrittenDown(t *testing.T) {
	for seed := range uint64(200) {
		lines, _ := randomKeymapLines(rand.New(rand.NewPCG(seed, 2)))
		km, errs := ParseConfig(strings.Join(lines, "\n"), DefaultKeymap())
		if len(errs) > 0 {
			t.Fatalf("seed %d: %v", seed, errs)
		}
		var b strings.Builder
		fmt.Fprintf(&b, "prefix %s\n", km.Prefix)
		for _, table := range keymapTables {
			fmt.Fprintf(&b, "unbind %sall\n", table.flag)
			for _, binding := range table.of(km) {
				for _, k := range slices.Backward(binding.Keys) {
					fmt.Fprintf(&b, "bind %s%s %s\n", table.flag, k, binding.Name)
				}
			}
		}
		again, errs := ParseConfig(b.String(), DefaultKeymap())
		if len(errs) > 0 || fmt.Sprintf("%+v", again) != fmt.Sprintf("%+v", km) {
			t.Fatalf("seed %d: %q was written as\n%s\nwhich gives %v\n%+v\nwant\n%+v", seed, lines, b.String(), errs, again, km)
		}
	}
}

// A file with a mistake changes nothing, and the mistake is on the line that has it.
func TestPropertyAMistakeInAKeymapIsFoundOnItsLine(t *testing.T) {
	mistakes := []string{"bind", "bind h", "bind h nope", "bind nope tidy", "bind h tidy now", "unbind", "unbind a b", "prefix", "prefix nope", "bnd h tidy", "bind esc tidy", "bind --copy h tidy", "bind h top"}
	for seed := range uint64(400) {
		r := rand.New(rand.NewPCG(seed, 3))
		lines, _ := randomKeymapLines(r)
		at := r.IntN(len(lines) + 1)
		if lines = slices.Insert(lines, at, mistakes[r.IntN(len(mistakes))]); lines[at] == "bind esc tidy" {
			lines = lines[:at+1] // a later "unbind all" puts that one right
		}
		km, errs := ParseConfig(strings.Join(lines, "\n"), DefaultKeymap())
		if fmt.Sprintf("%+v", km) != fmt.Sprintf("%+v", DefaultKeymap()) {
			t.Fatalf("seed %d: %q changed the keys", seed, lines)
		}
		if len(errs) == 0 || !slices.ContainsFunc(errs, func(e ConfigError) bool { return e.Line == at+1 }) {
			t.Fatalf("seed %d: %q: want a mistake on line %d, got %v", seed, lines, at+1, errs)
		}
	}
}

// In arrange and copy mode no key reaches the program, in any other all do but the prefix,
// the one after it, and repeats. Whatever comes before, pressing the prefix twice sends it,
// and esc after the prefix does nothing.
func TestPropertyKeysReachTheProgramOnlyWhenNoModeHasThem(t *testing.T) {
	keys := []domain.Key{prefix, prefix, char('H'), char('j'), char('A'), char('z'), char('x'), special(domain.KeyEscape, 0), char('w')}
	for seed := range uint64(2000) {
		r := rand.New(rand.NewPCG(seed, 4))
		m := NewMachine(DefaultKeymap())
		copying := false
		var pressed []string
		fail := func(format string, args ...any) {
			t.Helper()
			t.Fatalf("seed %d: after %v in mode %d: %s", seed, pressed, m.Mode(), fmt.Sprintf(format, args...))
		}
		for range r.IntN(25) {
			if r.IntN(12) == 0 {
				copying = !copying
				m.SetCopy(copying)
				pressed = append(pressed, fmt.Sprintf("copy=%v", copying))
			}
			k := keys[r.IntN(len(keys))]
			mode := m.Mode()
			res, ok := m.Handle(k)
			pressed = append(pressed, k.String())
			if m.Mode() == Arrange {
				copying = false
			}
			sent := ok && res.Command == domain.Command(domain.SendKey{Key: k})
			switch {
			case mode == Arrange || mode == Copy || copying:
				if sent {
					fail("%v went to the program from mode %d", k, mode)
				}
			case mode == Normal:
				if sent == k.Matches(prefix) {
					fail("%v sent is %v", k, sent)
				}
			case mode == Prefix:
				if sent != k.Matches(prefix) {
					fail("%v after the prefix sent is %v", k, sent)
				}
				if k.Code == domain.KeyEscape && ok {
					fail("esc after the prefix did %+v", res)
				}
			}
		}
		m.Reset()
		if m.Mode() == Prefix || m.Mode() == Repeat {
			fail("reset left a prefix pending")
		}
		if m.Mode() != Normal {
			continue
		}
		m.Handle(prefix)
		if res, ok := m.Handle(prefix); !ok || res.Command != domain.Command(domain.SendKey{Key: prefix}) {
			fail("the prefix twice gave %+v", res)
		}
	}
}
