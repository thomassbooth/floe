package e2e

import (
	"strings"
	"testing"
)

func TestAnActionBoundToAltAndACapitalRuns(t *testing.T) {
	t.Parallel()
	config := t.TempDir()
	writeKeybinds(t, config, "bind alt+X split-right\n")
	tm := launchWith(t, options{w: 100, h: 30, config: config})
	tm.waitFor(" 1 sh ")
	tm.waitPrompts(1)
	tm.prefix("\x1bX")
	tm.waitFor(" 2 sh ")
}

// A program that gets a lone escape instead takes it for the key: an agent stops its
// work, and vim leaves insert mode.
func TestAltArrivesWithWhatShiftMakesOfAKey(t *testing.T) {
	t.Parallel()
	tm := launch(t, 60, 20)
	tm.waitPrompts(1)
	tm.typeLine("clear; echo rea''dy; cat -v")
	tm.waitFor("ready")
	for _, key := range []struct{ sends, want string }{
		{"\x1bf", "^[f"},
		{"\x1bF", "^[F"},
		{"\x1b[27;4;33~", "^[!"},
		// With kitty's keyboard protocol, the last on a French keyboard.
		{"\x1b[102;4u", "^[F"},
		{"\x1b[49:33;4u", "^[!"},
		{"\x1b[59:46:44;4u", "^[."},
	} {
		tm.send(key.sends + "Q")
		tm.waitUntil("the key", func(s string) bool { return strings.Contains(s, "Q") })
		if s := tm.screen(); !strings.Contains(s, key.want+"Q") {
			t.Errorf("the terminal sent %q, and the program did not get %s:\n%s", key.sends, key.want, s)
		}
		tm.send("\x15")
		tm.waitUntil("an empty line", func(s string) bool { return !strings.Contains(s, "Q") })
	}
}
