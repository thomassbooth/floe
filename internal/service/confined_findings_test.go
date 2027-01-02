package service

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/gate"
)

// A task is the user's whether or not the window of its agent is still open.
func TestASandboxIsNotToldOfATaskOutsideWhoseWindowClosed(t *testing.T) {
	t.Parallel()
	h, user, _, first, _, outside := sandboxed(t)
	h.host.setBusy(outside, true)
	h.agentIs(outside, domain.AgentIdle, "")
	user.must(domain.GiveTask{Pane: outside, Name: "secret", Prompt: "the user's"})
	h.types(outside, 1, "the user's")
	user.must(domain.EndTask{From: outside, Name: "secret", State: domain.TaskDone, Report: "the key is hunter2"})
	first.refused(gate.ShowTask{Task: "secret"}, gate.None)
	h.host.Kill(outside)
	eventually(t, func() bool {
		gone := false
		h.look(func(s *Service) { _, open := s.server.WindowOfPane(outside); gone = !open })
		return gone
	})
	if got, ok := first.ask(gate.ShowTask{Task: "secret"}).(gate.Refused); !ok || got.Code != gate.None {
		t.Errorf("it is told %+v", first.ask(gate.ShowTask{Task: "secret"}))
	}
	// Nor by way of a task of its own that comes after that one.
	helper := first.opens(gate.OpenWindow{Helper: true})
	for _, i := range []*inmate{first, helper} {
		i.observes(gate.Event{What: gate.Began}, gate.Event{What: gate.NowIs, State: "idle"})
	}
	first.refused(gate.GiveTask{Window: int(helper.pane), Name: "b", Prompt: "x", After: []string{"secret"}}, gate.None)
	h.pass(user, time.Minute)
	if p, _ := h.pasted(helper.pane); strings.Contains(strings.Join(p, ""), "hunter2") {
		t.Errorf("an agent in the sandbox was typed %q", p)
	}
}

// Nothing has focus once the only window of a page is minimized, and then what the user types
// goes nowhere.
func TestWhatASandboxOpensTakesNoFocusWhereNothingHasIt(t *testing.T) {
	t.Parallel()
	for name, r := range map[string]gate.OpenWindow{
		"floating": {Dir: "/work"}, "new page": {Dir: "/work", NewPage: true}, "split": {Dir: "/work", Split: gate.SplitRight},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			h := startWith(t, newFakeHost(), Options{Sandbox: fakeSandbox{}})
			user := h.open()
			user.must(domain.Scripted{Command: domain.MinimizeWindow{ID: 1}})
			got := h.inside(1).opens(r)
			h.look(func(s *Service) {
				sess, _ := s.server.SessionForPane(1)
				if w, ok := sess.Focused(); ok {
					t.Errorf("window %d has focus, in pane %d, and the sandbox opened pane %d", w.ID, w.Pane, got.pane)
				}
			})
		})
	}
}

// The actor does nothing else while it types, so that the keys of the user wait for all of it.
func TestOneRequestDoesNotTypeAMillionKeysAtOnce(t *testing.T) {
	t.Parallel()
	h, _, guest, first, _, _ := sandboxed(t)
	keys := slices.Repeat([]gate.Key{{Text: strings.Repeat("x", 250_000)}}, 4)
	typed := func() int {
		h.host.mu.Lock()
		defer h.host.mu.Unlock()
		return len(h.host.keys[first.pane])
	}
	guest.replies(gate.SendKeys{Window: int(first.pane), Keys: keys})
	h.look(func(*Service) {}) // the next that anybody asks of it
	if n := typed(); n > 20_000 {
		t.Errorf("%d keys were typed in one turn, each of which takes a real window about two microseconds", n)
	}
}
