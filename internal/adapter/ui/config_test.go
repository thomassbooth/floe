package ui

import (
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/input"
	"github.com/thomassbooth/floe/internal/theme"
)

// fakeSource is config files that say whatever the test sets.
type fakeSource struct {
	config Config
	loads  int
}

func (f *fakeSource) Load() Config {
	f.loads++
	return f.config
}

func (f *fakeSource) Changed() <-chan struct{} { return nil }

// withSource gives the client config files that start out as it has them.
func withSource(c *client) *fakeSource {
	src := &fakeSource{config: Config{
		Keymap:       c.m.keys.Keymap(),
		Animations:   c.m.animate,
		DimUnfocused: c.m.dim,
		FPS:          DefaultFPS,
	}}
	c.m.source = src
	return src
}

// noticed delivers a config as if the files were seen to change. The model
// then waits for the next change, which never comes, so that is dropped.
func (c *client) noticed(cfg Config) {
	c.t.Helper()
	c.send(configLoadedMsg{config: cfg})
	c.waiting = nil
}

func (c *client) prefix(r rune) {
	c.t.Helper()
	c.key(tea.Key{Code: 'b', Mod: tea.ModCtrl})
	c.key(tea.Key{Code: r, Text: string(r)})
}

func TestAChangedKeyWorksAtOnce(t *testing.T) {
	c := newClient(t)
	src := withSource(c)
	km, errs := input.ParseConfig("bind v split-right\n", input.DefaultKeymap())
	if len(errs) > 0 {
		t.Fatal(errs)
	}
	src.config.Keymap = km
	c.noticed(src.config)
	if c.m.info != configReloaded {
		t.Fatalf("status = %q, want %q", c.m.info, configReloaded)
	}

	c.prefix('v')
	got := sent[domain.SplitWindow](c.backend)
	if len(got) != 1 || got[0].Dir != domain.Right {
		t.Fatalf("the new key should split right, sent %v", c.backend.applied)
	}
}

func TestAReloadKeepsArrangeMode(t *testing.T) {
	c := newClient(t)
	src := withSource(c)
	c.prefix('a')
	if c.m.keys.Mode() != input.Arrange {
		t.Fatal("ctrl+b a should enter arrange mode")
	}
	src.config.DimUnfocused = !src.config.DimUnfocused
	c.noticed(src.config)
	if c.m.keys.Mode() != input.Arrange {
		t.Fatal("a reload should not leave arrange mode")
	}
}

func TestABrokenFileIsReportedUntilFixed(t *testing.T) {
	c := newClient(t)
	src := withSource(c)
	broken := src.config
	broken.Notice = "keybinds.conf line 1: nope"
	c.noticed(broken)
	if c.m.notice != broken.Notice {
		t.Fatalf("notice = %q", c.m.notice)
	}

	// Fixed by putting back what was there, so nothing else changed.
	c.noticed(src.config)
	if c.m.notice != "" || c.m.info != configReloaded {
		t.Fatalf("a fix should clear the problem: notice %q, info %q", c.m.notice, c.m.info)
	}
}

func TestAFixDoesNotClearOtherNotices(t *testing.T) {
	c := newClient(t)
	src := withSource(c)
	broken := src.config
	broken.Notice = "floe.conf line 1: nope"
	c.noticed(broken)
	c.send(eventMsg{event: domain.CommandFailed{Err: errTest("no such window")}})
	c.noticed(src.config)
	if c.m.notice != "no such window" {
		t.Fatalf("notice = %q, the failure should stay", c.m.notice)
	}
}

type errTest string

func (e errTest) Error() string { return string(e) }

func TestAnUnchangedReloadIsQuietUnlessAskedFor(t *testing.T) {
	c := newClient(t)
	src := withSource(c)
	c.noticed(src.config)
	if c.m.info != "" {
		t.Fatalf("nothing changed, but the status says %q", c.m.info)
	}

	c.prefix('r')
	c.settle()
	if src.loads != 1 || c.m.info != configReloaded {
		t.Fatalf("ctrl+b r should read the files and say so: %d loads, info %q", src.loads, c.m.info)
	}
}

func TestAThemeSavedElsewhereIsTaken(t *testing.T) {
	c := newClient(t)
	src := withSource(c)
	src.config.Theme = "nord"
	c.noticed(src.config)
	if c.m.theme.Name != "nord" || !c.m.themeChosen {
		t.Fatalf("theme = %s, want nord", c.m.theme.Name)
	}
	if c.m.info != "" {
		t.Fatalf("a theme shows for itself, but the status says %q", c.m.info)
	}

	// Picking one here saves it, and reading that back changes nothing.
	c.m.keepTheme(theme.MustLookup("dracula"))
	src.config.Theme = "dracula"
	c.noticed(src.config)
	if c.m.theme.Name != "dracula" || c.m.info != "" {
		t.Fatalf("theme %s, info %q", c.m.theme.Name, c.m.info)
	}
}

func TestAReloadChangesHowOftenTheScreenIsDrawn(t *testing.T) {
	c := newClient(t)
	src := withSource(c)
	src.config.FPS = 30
	c.noticed(src.config)
	if c.m.frameInterval != time.Second/30 {
		t.Fatalf("draws every %v", c.m.frameInterval)
	}
}
