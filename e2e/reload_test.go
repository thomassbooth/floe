package e2e

import (
	"strings"
	"testing"
)

func TestEditedKeybindsApplyWithoutDetaching(t *testing.T) {
	config := t.TempDir()
	tm := launchWith(t, options{w: 100, h: 30, config: config})
	tm.waitFor(" 1 sh ")
	tm.waitFor("ctrl+b prefix")

	writeKeybinds(t, config, "prefix ctrl+a\nbind v split-right\n")
	tm.waitFor("config reloaded")
	t.Logf("after the edit:\n%s", tm.screen())

	tm.send("\x01")
	tm.waitFor("PREFIX")
	tm.send("v")
	tm.waitFor(" 2 sh ")
}

func TestABrokenEditKeepsTheLastGoodKeys(t *testing.T) {
	config := t.TempDir()
	writeKeybinds(t, config, "bind v split-right\n")
	tm := launchWith(t, options{w: 140, h: 30, config: config})
	tm.waitFor(" 1 sh ")

	writeKeybinds(t, config, "bind v splt-right\n")
	tm.waitFor(`keybinds.conf line 1: unknown action "splt-right"`)
	tm.waitFor("keeping the last good config until it is fixed")
	t.Logf("broken:\n%s", tm.screen())
	tm.prefix("v")
	tm.waitFor(" 2 sh ")

	writeKeybinds(t, config, "bind w split-right\n")
	tm.waitFor("config reloaded")
	if strings.Contains(tm.screen(), "splt-right") {
		t.Fatal("fixing the file should clear the problem")
	}
	tm.prefix("w")
	tm.waitFor(" 3 sh ")
}

func TestReloadKeyRereadsTheConfig(t *testing.T) {
	tm := launch(t, 100, 30)
	tm.waitFor(" 1 sh ")
	tm.prefix("r")
	tm.waitFor("config reloaded")
}

func TestAThemePickedInOneClientShowsInAnother(t *testing.T) {
	config, runtime := t.TempDir(), runtimeDir(t)
	a := launchWith(t, options{w: 100, h: 30, config: config, runtime: runtime})
	a.waitFor(" 1 sh ")
	b := launchWith(t, options{w: 100, h: 30, config: config, runtime: runtime})
	b.waitFor(" 1 sh ")
	b.accentIs("the default theme", violet)

	a.prefix("t")
	a.waitFor("enter keep")
	a.send("j") // Catppuccin Mocha
	a.send("\r")
	a.accentIs("the picked theme", mauve)
	b.accentIs("the theme picked in the other client", mauve)
}
