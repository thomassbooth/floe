package script

import (
	"errors"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"

	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/heard"
	"github.com/thomassbooth/floe/internal/input"
)

// namedKeys are the names in KeysHelp, and those of tmux that floe knows, with the key each is.
var namedKeys = map[string]rune{
	"enter": domain.KeyEnter, "esc": domain.KeyEscape, "tab": domain.KeyTab, "space": domain.KeySpace, "backspace": domain.KeyBackspace,
	"up": domain.KeyUp, "down": domain.KeyDown, "left": domain.KeyLeft, "right": domain.KeyRight, "home": domain.KeyHome, "end": domain.KeyEnd,
	"pageup": domain.KeyPgUp, "pagedown": domain.KeyPgDown, "insert": domain.KeyInsert, "delete": domain.KeyDelete,
	"f1": domain.KeyF1, "f2": domain.KeyF2, "f3": domain.KeyF3, "f4": domain.KeyF4, "f5": domain.KeyF5, "f6": domain.KeyF6,
	"f7": domain.KeyF7, "f8": domain.KeyF8, "f9": domain.KeyF9, "f10": domain.KeyF10, "f11": domain.KeyF11, "f12": domain.KeyF12,
	"Escape": domain.KeyEscape, "BSpace": domain.KeyBackspace, "PPage": domain.KeyPgUp, "NPage": domain.KeyPgDown,
	"PgUp": domain.KeyPgUp, "PgDn": domain.KeyPgDown,
}

// Every key that the help names is that key, with each set of modifiers, in floe's words
// and in tmux's.
func TestPropertyNamedKeysAreThoseKeys(t *testing.T) {
	mods := []struct {
		floe, tmux string
		mod        domain.KeyMod
	}{{"ctrl+", "C-", domain.ModCtrl}, {"alt+", "M-", domain.ModAlt}, {"shift+", "S-", domain.ModShift}}
	check := func(arg string, want domain.Key) {
		t.Helper()
		got, err := ParseKeys([]string{arg}, false)
		if err != nil || len(got) != 1 || !got[0].Matches(want) {
			t.Errorf("%q is %v, %v; want %v", arg, got, err, want)
		}
	}
	for name, code := range namedKeys {
		for _, name := range []string{name, strings.ToUpper(name), strings.ToLower(name)} {
			for set := range 1 << len(mods) {
				prefix, tmux, reversed, want := "", "", "", domain.Key{Code: code}
				for i, m := range mods {
					if set&(1<<i) != 0 {
						prefix, tmux, reversed, want.Mod = prefix+m.floe, tmux+m.tmux, m.tmux+reversed, want.Mod|m.mod
					}
				}
				check(prefix+name, want)
				check(tmux+name, want)
				check(reversed+name, want)
			}
		}
	}
	// A character too, but for shift with one that is no letter, which nobody can type so.
	for r := '!'; r <= '~'; r++ {
		low, shifted := r, domain.Key{Code: r}
		if r >= 'A' && r <= 'Z' {
			low, shifted.Mod = r+'a'-'A', domain.ModShift
		}
		for _, prefix := range []string{"ctrl+", "C-"} {
			check(prefix+string(r), domain.Key{Code: low, Mod: domain.ModCtrl | shifted.Mod})
		}
		for _, prefix := range []string{"alt+", "M-"} {
			check(prefix+string(r), domain.Key{Code: r, Mod: domain.ModAlt})
		}
		for _, prefix := range []string{"ctrl+alt+", "C-M-", "M-C-"} {
			check(prefix+string(r), domain.Key{Code: low, Mod: domain.ModCtrl | domain.ModAlt | shifted.Mod})
		}
	}
}

// Typing gives back the text, a character at a time, whatever it holds: with -l always, and
// without unless it names a key or begins as one with a modifier.
func TestPropertyTextIsTypedAsItIs(t *testing.T) {
	typed := func(keys []domain.Key) string {
		var b strings.Builder
		for _, k := range keys {
			switch {
			case k.Mod != 0:
				b.WriteString("<" + k.String() + ">")
			case k.Code == domain.KeyEnter:
				b.WriteString("\n")
			case k.Code == domain.KeyTab:
				b.WriteString("\t")
			default:
				b.WriteString(k.Text)
			}
		}
		return b.String()
	}
	alphabet := []string{"a", "C", "-", "+", " ", "ctrl", "enter", "界", "👍", "\n", "\t", "é", "1"}
	var try func(s string, left int)
	try = func(s string, left int) {
		if got, err := ParseKeys([]string{s}, true); err != nil || typed(got) != s {
			t.Errorf("-l %q types %q, %v", s, typed(got), err)
		}
		named := strings.HasPrefix(s, "C-") || strings.HasPrefix(s, "ctrl+") || s == "enter"
		if got, err := ParseKeys([]string{s}, false); !named && (err != nil || typed(got) != s) {
			t.Errorf("%q types %q, %v", s, typed(got), err)
		}
		if left == 0 {
			return
		}
		for _, c := range alphabet {
			try(s+c, left-1)
		}
	}
	try("", 3)
}

// The target that floe prints for a window finds that window from anywhere, and so does its
// name if no other of its session has it. Sessions here have no colon in their names:
// for those see TestFoundTheTargetFloePrintsNamesItsWindow.
func TestPropertyAPrintedTargetFindsItsWindow(t *testing.T) {
	names, labels := []string{"1", "2", "main", "a b"}, []string{"sh", "2", "1:2", "main:1", ".", "x:y", ":1", "", "3"}
	for seed := range uint64(5000) {
		r := rand.New(rand.NewPCG(seed, 3))
		var windows []domain.WindowInfo
		for s, name := range names[:1+r.IntN(len(names))] {
			for n := range 1 + r.IntN(4) {
				windows = append(windows, domain.WindowInfo{
					Session: domain.SessionID(s + 1), SessionName: name, Window: domain.WindowID(n + 1),
					Pane: domain.PaneID(len(windows) + 1), Label: heard.Outside(labels[r.IntN(len(labels))]),
				})
			}
		}
		at := Place{Pane: domain.PaneID(r.IntN(len(windows) + 1)), Recent: domain.SessionID(1 + r.IntN(len(names)))}
		if r.IntN(4) == 0 {
			at.Unknown = errors.New("nobody knows")
		}
		for _, w := range windows {
			if got, err := ResolveTarget(w.Target(), windows, at); err != nil || got.Pane != w.Pane {
				t.Fatalf("seed %d: %s is %+v, %v", seed, w.Target(), got, err)
			}
			alone := !slices.ContainsFunc(windows, func(o domain.WindowInfo) bool {
				return o.Session == w.Session && o.Pane != w.Pane && (o.Label.ForUser() == w.Label.ForUser() || o.Target() == w.SessionName+":"+w.Label.ForUser())
			})
			if w.Label.ForUser() == "" || !alone {
				continue
			}
			if got, err := ResolveTarget(w.SessionName+":"+w.Label.ForUser(), windows, at); err != nil || got.Pane != w.Pane {
				t.Fatalf("seed %d: %s:%s is %+v, %v", seed, w.SessionName, w.Label, got, err)
			}
		}
	}
}

// Every action that a key has is one for scripts too, or is refused as one for the
// keyboard: none is unknown.
func TestPropertyEveryActionIsAMessageOrOnlyForTheKeyboard(t *testing.T) {
	km := input.DefaultKeymap()
	for _, b := range slices.Concat(km.Bindings, km.Arrange, km.Copy) {
		_, err := Parse([]string{b.Name})
		if err != nil && !strings.Contains(err.Error(), "only works from the keyboard") && !strings.Contains(err.Error(), "needs a name") {
			t.Errorf("%s: %v", b.Name, err)
		}
	}
}
