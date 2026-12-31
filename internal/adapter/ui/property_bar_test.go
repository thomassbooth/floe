package ui

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"strconv"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/input"
)

// propBar has windows on up to four pages, agents, and at times a message or a mode.
func propBar(t *testing.T, r *rand.Rand) *client {
	t.Helper()
	c := openClient(t, Config{Keymap: input.DefaultKeymap()}, 12+r.IntN(190), 10)
	s := domain.Snapshot{Session: 1, Name: propName(r, 12), Page: domain.PageID(1 + r.IntN(3)), Area: domain.Rect{W: c.m.width, H: 9}}
	id := 0
	for page := 1; page <= 4; page++ {
		for range r.IntN(5) {
			id += 1 + r.IntN(3)
			w := domain.WindowView{
				ID: domain.WindowID(id), Pane: domain.PaneID(id), Page: domain.PageID(page), Title: "sh",
				Frame: domain.Rect{W: 20, H: 9}, Bell: r.IntN(6) == 0, Busy: r.IntN(4) == 0, Minimized: r.IntN(3) == 0,
			}
			if r.IntN(3) == 0 {
				w.Name = propName(r, 20)
			}
			if r.IntN(3) == 0 {
				w.Agent = propAgent(r)
				c.m.agents = append(c.m.agents, agentIn(1, s.Name, w.ID, w.Pane, w.Agent))
			}
			if w.Page == s.Page && !w.Minimized && s.Focused == 0 {
				w.Focused, s.Focused = true, w.ID
			}
			s.Windows = append(s.Windows, w)
		}
	}
	c.show(s)
	if r.IntN(3) == 0 {
		c.m.machine.Name = propName(r, 10)
	}
	if c.m.width >= sidebarMinScreen && r.IntN(3) == 0 {
		c.m.sessionX = sidebarSpace
	}
	switch r.IntN(8) {
	case 0:
		c.m.notice = propName(r, 60)
	case 1:
		c.m.info = propName(r, 20)
	case 2:
		c.key(tea.Key{Code: 'b', Mod: tea.ModCtrl})
	case 3:
		c.m.keys.ToggleArrange()
	}
	return c
}

// The bar is as wide as the screen, and what can be clicked on it is what is drawn
// there, with nothing under two of them but numbers on their page.
func TestPropertyAClickOnTheBarIsOnWhatIsDrawnThere(t *testing.T) {
	t.Parallel()
	fails, n := propFails{t: t}, 0
	for seed := range propSeeds(250) {
		r := rand.New(rand.NewPCG(seed, 8))
		c := propBar(t, r)
		n++
		line, spots := c.m.statusBar(c.m.width)
		text := ansi.Strip(line)
		if got := ansi.StringWidth(text); got != c.m.width {
			fails.add("seed %d: %d wide on a screen of %d: %q", seed, got, c.m.width, text)
			continue
		}
		at := func(s span) string { return ansi.Cut(text, s.x0, s.x1) }
		is := func(what string, s span, want string) {
			if got := strings.TrimSpace(at(s)); s != (span{}) && got != want && !strings.Contains(got, "…") {
				fails.add("seed %d, %d wide: %s is on %q, not %q: %q", seed, c.m.width, what, got, want, text)
			}
		}
		if machine := c.m.machine.Name; machine != "" {
			is("the machine", spots.machine, machine)
		}
		is("the badge", spots.badge, c.m.sessionLabel())
		if got := at(spots.answer); got != "" && !strings.HasSuffix(got, "ctrl+b a answer") && !strings.Contains(got, "…") {
			fails.add("seed %d, %d wide: the answer key is on %q: %q", seed, c.m.width, got, text)
		}
		if got := at(spots.agents); got != "" && !strings.Contains(got, "need") && !strings.Contains(got, "…") {
			fails.add("seed %d, %d wide: the count is on %q: %q", seed, c.m.width, got, text)
		}
		if got := strings.TrimSpace(at(spots.toggle)); got != "" && got != "arrange" && got != "ARRANGE" && got != "COPY" && !strings.Contains(got, "…") {
			fails.add("seed %d, %d wide: the toggle is on %q: %q", seed, c.m.width, got, text)
		}
		for _, tab := range spots.tabs {
			got := strings.TrimSpace(at(tab.span))
			number := strconv.Itoa(int(tab.window.ID))
			if !strings.HasPrefix(got, number) && got != windowDot && got != noticedDot && !strings.Contains(got, "…") {
				fails.add("seed %d, %d wide: window %s is on %q: %q", seed, c.m.width, number, got, text)
			}
		}
		taken := make([]string, c.m.width)
		claim := func(what string, s span) {
			for x := s.x0; x < min(s.x1, c.m.width); x++ {
				if taken[x] != "" {
					fails.add("seed %d, %d wide: column %d is of %s and %s: %q", seed, c.m.width, x, taken[x], what, text)
					return
				}
				taken[x] = what
			}
		}
		claim("machine", spots.machine)
		claim("badge", spots.badge)
		claim("toggle", spots.toggle)
		claim("agents", spots.agents)
		claim("missed", spots.missed)
		claim("answer", spots.answer)
		for _, page := range spots.pages {
			claim(fmt.Sprint("page ", page.page), page.span)
		}
		for _, tab := range spots.tabs {
			if tab.window.Page == c.m.snap.Page {
				claim(fmt.Sprint("window ", tab.window.ID), tab.span)
			}
		}
		if !slices.ContainsFunc(spots.tabs, func(b barTab) bool { return b.window.Focused }) && c.m.snap.Focused != 0 && c.m.width >= 40 && c.m.notice == "" && c.m.info == "" {
			fails.add("seed %d, %d wide: the focused window is not on the bar: %q", seed, c.m.width, text)
		}
	}
	fails.done(n)
}
