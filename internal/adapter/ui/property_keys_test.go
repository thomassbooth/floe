package ui

import (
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
	// What a terminal sends without any of its extensions, as the client reads it. Alt
	// with a capital is left out: TestFoundAKeyWithAltAndShiftIsNotTheOneBoundByItsName.
	var d uv.EventDecoder
	read := func(sent string) tea.Key {
		_, ev := d.Decode([]byte(sent))
		k, ok := ev.(uv.KeyPressEvent)
		if !ok {
			t.Fatalf("%q is %T", sent, ev)
		}
		return tea.Key(k)
	}
	for r := '!'; r <= '~'; r++ {
		check(string(r), read(string(r)))
		if (r < 'A' || r > 'Z') && r != '[' && r != ']' {
			check("alt+"+string(r), read("\x1b"+string(r)))
		}
		if r >= 'a' && r <= 'z' && r != 'i' && r != 'm' {
			check("ctrl+"+string(r), read(string(r-'a'+1)))
		}
	}
	check("space", read(" "))
	check("é", read("é"))
}
