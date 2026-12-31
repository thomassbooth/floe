package ui

import (
	"fmt"
	"testing"

	tea "charm.land/bubbletea/v2"
	uv "github.com/charmbracelet/ultraviolet"

	"github.com/thomassbooth/floe/internal/domain"
)

// A key that keybinds.conf can name is the one that arrives when it is pressed.
func TestPropertyAPressedKeyIsTheOneOfItsName(t *testing.T) {
	t.Parallel()
	check := func(name string, k tea.Key) {
		t.Helper()
		want, err := domain.ParseKey(name)
		if err != nil {
			t.Fatal(err)
		}
		if got, ok := toDomainKey(k); !ok || !got.Matches(want) {
			t.Errorf("%s arrives as %+v, bound is %+v", name, got, want)
		}
	}
	mods := []struct {
		name string
		mod  tea.KeyMod
	}{{"", 0}, {"shift+", tea.ModShift}, {"alt+", tea.ModAlt}, {"ctrl+", tea.ModCtrl}, {"ctrl+shift+", tea.ModCtrl | tea.ModShift}, {"ctrl+alt+", tea.ModCtrl | tea.ModAlt}, {"super+", tea.ModSuper}, {"alt+shift+", tea.ModAlt | tea.ModShift}}
	special := map[string]rune{
		"tab": tea.KeyTab, "enter": tea.KeyEnter, "esc": tea.KeyEscape, "backspace": tea.KeyBackspace,
		"up": tea.KeyUp, "down": tea.KeyDown, "left": tea.KeyLeft, "right": tea.KeyRight, "home": tea.KeyHome, "end": tea.KeyEnd,
		"pgup": tea.KeyPgUp, "pgdown": tea.KeyPgDown, "insert": tea.KeyInsert, "delete": tea.KeyDelete,
		"f1": tea.KeyF1, "f2": tea.KeyF2, "f3": tea.KeyF3, "f4": tea.KeyF4, "f5": tea.KeyF5, "f6": tea.KeyF6,
		"f7": tea.KeyF7, "f8": tea.KeyF8, "f9": tea.KeyF9, "f10": tea.KeyF10, "f11": tea.KeyF11, "f12": tea.KeyF12,
	}
	for name, code := range special {
		for _, m := range mods {
			check(m.name+name, tea.Key{Code: code, Mod: m.mod})
		}
	}
	// What a terminal sends without any of its extensions, as the client reads it.
	var d uv.EventDecoder
	var layouts layoutFilter
	read := func(sent string) tea.Key {
		_, ev := d.Decode(layouts.filter([]byte(sent)))
		k, ok := ev.(uv.KeyPressEvent)
		if !ok {
			t.Fatalf("%q is %T", sent, ev)
		}
		return tea.Key(k)
	}
	for r := '!'; r <= '~'; r++ {
		check(string(r), read(string(r)))
		if r != '[' && r != ']' {
			check("alt+"+string(r), read("\x1b"+string(r)))
		}
		if r >= 'a' && r <= 'z' && r != 'i' && r != 'm' {
			check("ctrl+"+string(r), read(string(r-'a'+1)))
		}
	}
	check("space", read(" "))
	check("é", read("é"))
	check("alt+É", read("\x1bÉ"))

	// With modifyOtherKeys, and with kitty's keyboard protocol on several keyboards.
	if !New(&fakeBackend{}, Options{}).View().KeyboardEnhancements.ReportAlternateKeys {
		t.Error("floe does not ask the terminal what shift makes of a key")
	}
	const base, typed = "`1234567890-=[]\\;',./abcdefghijklmnopqrstuvwxyz", "~!@#$%^&*()_+{}|:\"<>?ABCDEFGHIJKLMNOPQRSTUVWXYZ"
	for i, r := range typed {
		check("alt+"+string(r), read(fmt.Sprintf("\x1b[27;4;%d~", r)))
		check("alt+"+string(r), read(fmt.Sprintf("\x1b[%d:%d;4u", base[i], r)))
		check("super+"+string(r), read(fmt.Sprintf("\x1b[%d:%d;10u", base[i], r)))
		check("alt+"+string(base[i]), read(fmt.Sprintf("\x1b[%d;3u", base[i])))
	}
	check("alt+X", read("\x1b[120;4u"))
	check("alt+.", read("\x1b[59:46:44;4u"))      // French
	check("alt+1", read("\x1b[38:49:49;4u"))      // French
	check("alt+?", read("\x1b[223:63:45;4u"))     // German
	check("alt+Ф", read("\x1b[1092:1060:97;4u"))  // Russian
	check("alt+ф", read("\x1b[1092::97;3u"))      // Russian
	check("ctrl+shift+x", read("\x1b[120:88;6u")) // still by the key without shift
}

// Only the third code of a key is left out, and nothing of what is pasted or typed.
func TestOnlyTheKeyOfAUSKeyboardIsLeftOut(t *testing.T) {
	t.Parallel()
	for sent, want := range map[string]string{
		"a\x1b[59:46:44;4ub":      "a\x1b[59:46;4ub",
		"\x1b[1092::97;5:1u":      "\x1b[1092:;5:1u",
		"\x1b[97;3:2:1u":          "\x1b[97;3:2:1u",
		"\x1b[1;2A\x1b[<0;10;20M": "\x1b[1;2A\x1b[<0;10;20M",
		"\x1b[10:20:30]":          "\x1b[10:20:30]",
		"1:2:3\x1b1:2:3é":         "1:2:3\x1b1:2:3é",
	} {
		var f layoutFilter
		if got := string(f.filter([]byte(sent))); got != want {
			t.Errorf("%q is read as %q, want %q", sent, got, want)
		}
		// Typed one after another, escape and what follows are keys of their own.
		var typed string
		for i := range len(sent) {
			typed += string(f.filter([]byte{sent[i]}))
		}
		if typed != sent {
			t.Errorf("%q typed is read as %q", sent, typed)
		}
	}

	const key, start, pasted = "\x1b[59:46:44;4u", "\x1b[200~", "\x1b[59:46:44;4u\x1b[20\x1b[201~"
	for cut := range len(pasted) + 1 {
		var f layoutFilter
		got := string(f.filter([]byte(start+pasted[:cut]))) + string(f.filter([]byte(pasted[cut:]+key)))
		if want := start + pasted + "\x1b[59:46;4u"; got != want {
			t.Errorf("a paste cut at %d is read as %q, want %q", cut, got, want)
		}
	}
}
