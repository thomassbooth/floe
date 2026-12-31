package ui

import (
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/input"
)

// farClient shows sidebarSession, from a machine called name.
func farClient(t *testing.T, name string, w, h int) *client {
	t.Helper()
	b := &fakeBackend{states: map[domain.PaneID]domain.PaneState{}}
	m := New(b, Options{Config: Config{Keymap: input.DefaultKeymap(), Sidebar: true}, Machine: Machine{Name: name, Elsewhere: true}})
	m.now = func() time.Time { return sidebarNow }
	c := &client{t: t, m: m, backend: b}
	c.send(tea.WindowSizeMsg{Width: w, Height: h})
	c.relayout(sidebarSession)
	c.relayout(sidebarSession)
	return c
}

func (c *client) bar() string {
	line, _ := c.m.statusBar(c.m.width)
	return ansi.Strip(line)
}

func (c *client) disconnect(away bool) {
	c.t.Helper()
	c.backend.away = away
	c.send(changedMsg{})
}

func TestTheMachineIsNamedOnTheBarAndTheSidebar(t *testing.T) {
	t.Parallel()
	c := farClient(t, "workbox", 120, 30)
	if got := c.bar(); !strings.HasPrefix(got, "  workbox  work                   1  2  ") {
		t.Errorf("bar = %q", got)
	}
	got := c.sidebarText()
	if want := "  work              on workbox"; got[0] != "" || got[1] != want {
		t.Errorf("the sidebar starts with %q, want %q", got[:2], want)
	}

	c.disconnect(true)
	if got := c.bar(); !strings.HasPrefix(got, "  workbox disconnected  work ") {
		t.Errorf("bar = %q", got)
	}
	c.disconnect(false)
	if got := c.bar(); strings.Contains(got, disconnected) {
		t.Errorf("still disconnected: %q", got)
	}
}

// Everything but the name takes what it says of windows from the same layout.
func TestWithoutAMachineToNameTheScreenIsAsItWas(t *testing.T) {
	t.Parallel()
	c := sidebarClient(t, 120, 30)
	if got := c.bar(); !strings.HasPrefix(got, "  work                            1  2  ") {
		t.Errorf("bar = %q", got)
	}
	if got := c.sidebarText()[sidebarPadTop]; !strings.HasPrefix(got, "  work") {
		t.Errorf("first heading = %q", got)
	}
	if got := c.m.View().WindowTitle; got != "floe" {
		t.Errorf("title = %q", got)
	}
}

func TestADisconnectedMachineShowsHoweverNarrowTheBar(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"workbox", "thomas@build-server-17.example.com"} {
		for _, message := range []string{"", "something long to say about a window"} {
			c := farClient(t, name, 120, 30)
			c.disconnect(true)
			for w := 120; w >= 20; w-- {
				c.send(tea.WindowSizeMsg{Width: w, Height: 30})
				c.m.info = message
				got := c.bar()
				if ansi.StringWidth(got) != w {
					t.Fatalf("at %d columns the bar takes %d: %q", w, ansi.StringWidth(got), got)
				}
				if !strings.Contains(got, " "+disconnected) {
					t.Fatalf("at %d columns: %q", w, got)
				}
				if name == "workbox" && w >= 28 && !strings.HasPrefix(got, "  workbox ") {
					t.Fatalf("at %d columns: %q", w, got)
				}
			}
		}
	}
}

func TestALongMachineNameLosesTheUserFirst(t *testing.T) {
	t.Parallel()
	const name = "thomas@build-server-17.example.com"
	for width, want := range map[int]string{40: name, 27: "build-server-17.example.com", 12: "build-serve…", 0: ""} {
		if got := fitMachine(name, width); got != want {
			t.Errorf("in %d: %q, want %q", width, got, want)
		}
	}
}

func TestClicksOnTheBarLandPastTheMachine(t *testing.T) {
	t.Parallel()
	c := farClient(t, "workbox", 120, 30)
	y := c.m.statusBarRow()
	c.press(3, y, 0)
	if c.m.overlay != nil {
		t.Fatal("a click on the machine opened something")
	}
	tab := strings.Index(c.bar(), " 1  2 ") + 1
	c.press(tab, y, 0)
	if got := sent[domain.FocusWindow](c.backend); len(got) != 1 || got[0].ID != 1 {
		t.Fatalf("focused %v, want window 1", got)
	}
	c.press(strings.Index(c.bar(), "work "), y, 0)
	if _, ok := c.m.overlay.(*switcher); !ok {
		t.Fatalf("a click on the session opened %T", c.m.overlay)
	}
}

func TestTheSidebarKeepsToItsHeightUnderAMachine(t *testing.T) {
	t.Parallel()
	c := farClient(t, "workbox", 120, 40)
	for h := 40; h >= 2; h-- {
		c.send(tea.WindowSizeMsg{Width: 120, Height: h})
		v := c.m.sidebarLayout()
		if len(v.lines) != c.m.statusBarRow() {
			t.Fatalf("at height %d the sidebar has %d lines", h, len(v.lines))
		}
		for y := range v.rows {
			if y >= len(v.lines) {
				t.Fatalf("at height %d a row past the end leads somewhere", h)
			}
		}
	}
}

func TestNothingScrollsWhileDisconnected(t *testing.T) {
	t.Parallel()
	c := newClient(t)
	c.backend.states[1] = domain.PaneState{Scrollback: 100}
	at := tea.Mouse{X: testWindow.X + 2, Y: testWindow.Y + 2, Button: tea.MouseWheelUp}
	c.send(tea.MouseWheelMsg(at))
	if got := c.m.scrolled(1); got != wheelLines {
		t.Fatalf("scrolled to %d", got)
	}
	c.backend.away = true
	c.send(tea.MouseWheelMsg(at))
	c.send(tea.KeyPressMsg{Code: 'x', Text: "x"})
	if got := c.m.scrolled(1); got != wheelLines {
		t.Errorf("disconnected, the view went to %d", got)
	}
	if keys := sent[domain.SendKey](c.backend); len(keys) != 0 {
		t.Errorf("sent %v", keys)
	}
}

func TestLinksToAnotherMachineStayThere(t *testing.T) {
	t.Parallel()
	links := []domain.Link{{URL: "https://example.com"}, {URL: "file:///etc/hosts"}, {URL: "http://localhost:3000"}}
	urls := func(m Machine) (out []string) {
		for _, l := range uvLinks(links, m) {
			out = append(out, l.URL)
		}
		return out
	}
	if got := strings.Join(urls(Machine{Name: "workbox", Elsewhere: true}), ","); got != ",https://example.com,," {
		t.Errorf("from elsewhere: %s", got)
	}
	if got := strings.Join(urls(Machine{}), ","); got != ",https://example.com,file:///etc/hosts,http://localhost:3000" {
		t.Errorf("from here: %s", got)
	}

	c := farClient(t, "workbox", 120, 30)
	opened := ""
	c.m.openLink = func(url string) error { opened = url; return nil }
	c.m.followLink(links[2])
	if opened != "" || !strings.Contains(c.m.info, "on workbox: http://localhost:3000") {
		t.Errorf("opened %q and said %q", opened, c.m.info)
	}
	if cmd := c.m.followLink(links[0]); cmd() == nil || opened != links[0].URL {
		t.Errorf("a web link opened %q", opened)
	}
}

// Opening a file can run it, and the text of a link need not say where it goes.
func TestAFileLinkIsCopiedAndNeverOpened(t *testing.T) {
	t.Parallel()
	c := newClient(t)
	opened := ""
	c.m.openLink = func(url string) error { opened = url; return nil }
	for _, url := range []string{"file:///tmp/run.command", "FILE:///tmp/run.command"} {
		if cmd := c.m.followLink(domain.Link{URL: url}); cmd != nil {
			cmd()
		}
		if opened != "" || c.m.info != "copied link "+url {
			t.Errorf("%s: opened %q and said %q", url, opened, c.m.info)
		}
	}
}

func TestANotificationNamesTheMachine(t *testing.T) {
	t.Parallel()
	w := agentIn(1, "work", 2, 2, domain.Agent{Kind: "claude", State: domain.AgentBlocked})
	if got, want := alertText(w, "workbox", true), "claude in work:2 on workbox needs you"; got != want {
		t.Errorf("%q, want %q", got, want)
	}
}
