package settings

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/thomassbooth/floe/internal/input"
)

var testDefaults = Defaults{Animations: true, DimUnfocused: true, FPS: 60, Notify: true, Sidebar: true}

// openFilesIn opens the config files in a fresh config directory and
// returns where they live.
func openFilesIn(t *testing.T) (*Files, string) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", home)
	dir := filepath.Join(home, "floe")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	f := OpenFiles(testDefaults)
	t.Cleanup(f.Close)
	return f, dir
}

func write(t *testing.T, dir, name, text string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestNoFilesMeansTheDefaults(t *testing.T) {
	f, _ := openFilesIn(t)
	c := f.Load()
	if c.Notice != "" {
		t.Fatalf("notice = %q", c.Notice)
	}
	if !c.Animations || !c.DimUnfocused || c.FPS != 60 || !c.Notify || !c.Sidebar || c.Theme != "" {
		t.Fatalf("got %+v, want the defaults", c)
	}
	if c.Keymap.Prefix != input.DefaultKeymap().Prefix {
		t.Fatal("the keymap should be the default one")
	}
}

func TestFilesOverrideTheDefaults(t *testing.T) {
	f, dir := openFilesIn(t)
	write(t, dir, "floe.conf", "animations off\nfps 30\nnotify off\n")
	write(t, dir, "keybinds.conf", "prefix ctrl+a\n")
	write(t, dir, "settings.json", `{"theme":"nord"}`)
	c := f.Load()
	if c.Animations || !c.DimUnfocused || c.FPS != 30 || c.Notify || c.Theme != "nord" {
		t.Fatalf("got %+v", c)
	}
	if c.Keymap.Prefix.String() != "ctrl+a" {
		t.Fatalf("prefix = %s", c.Keymap.Prefix)
	}
}

func TestABrokenFileUsesTheDefaultsAtFirst(t *testing.T) {
	f, dir := openFilesIn(t)
	write(t, dir, "floe.conf", "animations off\nfps fast\n")
	c := f.Load()
	if !c.Animations {
		t.Fatal("none of a broken file should apply")
	}
	want := "floe.conf line 2: fps takes a number from 1 to 120 · using the defaults until it is fixed"
	if c.Notice != want {
		t.Fatalf("notice = %q, want %q", c.Notice, want)
	}
}

func TestABrokenEditKeepsTheLastGoodCopy(t *testing.T) {
	f, dir := openFilesIn(t)
	write(t, dir, "floe.conf", "animations off\n")
	write(t, dir, "keybinds.conf", "prefix ctrl+a\n")
	f.Load()

	write(t, dir, "floe.conf", "animations sideways\n")
	write(t, dir, "keybinds.conf", "prefix ctrl+nope\n")
	c := f.Load()
	if c.Animations {
		t.Fatal("floe.conf should keep what it said before")
	}
	if c.Keymap.Prefix.String() != "ctrl+a" {
		t.Fatalf("keybinds.conf should keep what it said before, prefix %s", c.Keymap.Prefix)
	}
	if !strings.HasPrefix(c.Notice, "keybinds.conf line 1:") ||
		!strings.HasSuffix(c.Notice, " · 1 more · keeping the last good config until they are fixed") {
		t.Fatalf("notice = %q", c.Notice)
	}

	write(t, dir, "floe.conf", "dim-unfocused off\nsidebar off\n")
	write(t, dir, "keybinds.conf", "")
	c = f.Load()
	if c.Notice != "" || !c.Animations || c.DimUnfocused || c.Sidebar || c.Keymap.Prefix != input.DefaultKeymap().Prefix {
		t.Fatalf("fixed files should apply in full: %+v", c)
	}
}

func TestABrokenSettingsFileKeepsTheTheme(t *testing.T) {
	f, dir := openFilesIn(t)
	write(t, dir, "settings.json", `{"theme":"nord"}`)
	f.Load()
	write(t, dir, "settings.json", `{"theme":`)
	c := f.Load()
	if c.Theme != "nord" || !strings.HasPrefix(c.Notice, "settings.json: ") {
		t.Fatalf("theme %q, notice %q", c.Theme, c.Notice)
	}
}

func TestNoConfigDirectoryIsReported(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("HOME", "")
	f := OpenFiles(testDefaults)
	defer f.Close()
	c := f.Load()
	if c.Notice == "" || !c.Animations || f.Prefs() != nil || f.Changed() != nil {
		t.Fatalf("got %+v", c)
	}
}

func TestNotice(t *testing.T) {
	one := []error{errors.New("a")}
	two := []error{errors.New("a"), errors.New("b")}
	for _, tc := range []struct {
		errs       []error
		readBefore bool
		want       string
	}{
		{nil, false, ""},
		{one, false, "a · using the defaults until it is fixed"},
		{one, true, "a · keeping the last good config until it is fixed"},
		{two, false, "a · 1 more · using the defaults until they are fixed"},
		{two, true, "a · 1 more · keeping the last good config until they are fixed"},
	} {
		if got := notice(tc.errs, tc.readBefore); got != tc.want {
			t.Errorf("notice(%v, %v) = %q, want %q", tc.errs, tc.readBefore, got, tc.want)
		}
	}
}

func TestReadKeybinds(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "keybinds.conf")
	if km, errs := ReadKeybinds(path); len(errs) > 0 || km.Prefix != input.DefaultKeymap().Prefix {
		t.Fatalf("a missing file should give the defaults: %v", errs)
	}
	write(t, dir, "keybinds.conf", "bind v nope\n")
	if _, errs := ReadKeybinds(path); len(errs) != 1 || !strings.HasPrefix(errs[0].Error(), "keybinds.conf line 1: ") {
		t.Fatalf("errs = %v", errs)
	}
}
