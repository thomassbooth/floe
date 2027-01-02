package service

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/gate"
)

func (h *harness) closes(pane domain.PaneID) {
	h.t.Helper()
	h.host.Kill(pane)
	eventually(h.t, func() bool {
		gone := false
		h.look(func(s *Service) { _, open := s.server.WindowOfPane(pane); gone = !open })
		return gone
	})
}

// idles has each be an agent that waits for something to do.
func idles(all ...*inmate) {
	for _, i := range all {
		i.observes(gate.Event{What: gate.Began}, gate.Event{What: gate.NowIs, State: "idle"})
	}
}

func TestAJobInASandboxGoesOnOnceAHelperHasClosed(t *testing.T) {
	t.Parallel()
	h, _, _, first, second, _ := sandboxed(t)
	gone, left := first.opens(gate.OpenWindow{Helper: true, Command: []string{"/bin/agent"}}), first.opens(gate.OpenWindow{Helper: true, Command: []string{"/bin/agent"}})
	idles(first, second, gone, left)
	for name, to := range map[string]*inmate{"a": gone, "b": left} {
		first.allowed(gate.GiveTask{Window: int(to.pane), Name: name, Prompt: "do " + name})
		h.types(to.pane, 1, "do "+name)
		to.observes(gate.Event{What: gate.PromptTaken})
	}
	gone.allowed(gate.EndTask{Report: "all of a"})
	h.closes(gone.pane)
	h, _ = h.next(Options{Sandbox: fakeSandbox{}})
	first, left = h.inside(first.pane), h.inside(left.pane)
	if got := first.allowed(gate.ShowTask{Task: "a"}).(gate.TaskReply); got.Task.Report != "all of a" {
		t.Errorf("its leader is shown %+v", got.Task)
	}
	left.allowed(gate.EndTask{Report: "all of b"})
}

// An agent can end what it was given if nobody outside is typed what it says.
func TestWhoseTaskAnAgentInASandboxCanEnd(t *testing.T) {
	t.Parallel()
	h, user, _, first, second, outside := sandboxed(t)
	h.host.setBusy(outside, true)
	h.agentIs(outside, domain.AgentIdle, "")
	idles(first, second)
	user.must(domain.GiveTask{Pane: first.pane, Name: "the user's", Prompt: "x"})
	h.types(first.pane, 1, "x")
	first.allowed(gate.EndTask{Report: "done"})

	user.must(domain.GiveTask{Pane: second.pane, Name: "from outside", Prompt: "x", From: outside})
	h.types(second.pane, 1, "x")
	user.must(domain.GiveTask{Pane: outside, Name: "another", Prompt: "x"})
	user.must(domain.GiveTask{Pane: first.pane, Name: "with another", Prompt: "y"})
	first.refused(gate.EndTask{Report: "done"}, gate.NotAllowed)

	h.closes(outside)
	second.refused(gate.EndTask{Report: "done"}, gate.NotAllowed)
}

// What is kept of a call is compared with the window over and over.
func TestACallOfASandboxIsKeptOnlyIfItIsShort(t *testing.T) {
	t.Parallel()
	h, _, _, first, _, _ := sandboxed(t)
	first.observes(gate.Event{What: gate.Began}, gate.Event{What: gate.PromptTaken})
	long := strings.Repeat("x", maxConfinedCall)
	parts := make([]string, maxConfinedParts+1)
	for n, c := range map[string]gate.Call{
		"long command": {Action: "run", New: long + "x"}, "long in all": {Action: "edit", Old: long, New: "x"},
		"long option":  {Action: "ask", Items: []gate.Item{{Text: "?", Options: []gate.Option{{Label: "a", Description: long}}}}},
		"many parts":   {Action: "run", New: "x", Parts: parts},
		"many items":   {Action: "ask", Items: make([]gate.Item, maxConfinedItems+1)},
		"many of item": {Action: "ask", Items: []gate.Item{{Text: "?", Parts: parts}}},
		"fits":         {Action: "run", New: long},
	} {
		c.ID = n
		first.allowed(gate.Observe{Agent: "claude", Call: &c, Events: []gate.Event{{What: gate.ToolBegan, Conversation: "c" + fmt.Sprint(first.pane), Call: n, Tool: "Bash"}}})
	}
	ask := choice(first)
	ask.Question.Items[0].Text = long
	replies, cancel := first.replies(ask)
	defer cancel()
	next(t, replies)
	h.look(func(s *Service) {
		kept := s.agents.show(first.pane)
		if _, fits := kept.calls["fits"]; !fits || len(kept.calls) != 1 {
			t.Errorf("%d calls are kept, and the one that fits: %v", len(kept.calls), fits)
		}
		if len(kept.requests) != 0 {
			t.Error("the long question is kept")
		}
	})
}

func TestPromptsToTheAgentsInASandboxDoNotPileUp(t *testing.T) {
	t.Parallel()
	h, _, guest, first, second, _ := sandboxed(t)
	idles(first, second)
	first.observes(gate.Event{What: gate.Prompted, Text: "hm"})
	for n := range maxConfinedPrompts {
		to := []*inmate{first, second}[n%2] // they share what there can be
		guest.allowed(gate.PromptAgent{Window: int(to.pane), Text: fmt.Sprint("number ", n)})
	}
	guest.refused(gate.PromptAgent{Window: int(first.pane), Text: "more"}, gate.TooMany)
	guest.refused(gate.AskAgent{Window: int(first.pane), Question: "more?"}, gate.TooMany)
	guest.allowed(gate.SendKeys{Window: int(first.pane), Keys: []gate.Key{{Text: "x\nx\n"}}})
	h.look(func(s *Service) {
		if n := s.promptsOpen(first.pane); n != maxConfinedPrompts {
			t.Errorf("%d are kept", n)
		}
	})
}

func TestTasksGivenInASandboxDoNotPileUp(t *testing.T) {
	t.Parallel()
	_, _, _, first, _, _ := sandboxed(t)
	helper := first.opens(gate.OpenWindow{Helper: true, Command: []string{"/bin/agent"}})
	idles(first, helper)
	give := func(n int) gate.GiveTask {
		return gate.GiveTask{Window: int(helper.pane), Name: fmt.Sprint("t", n), Prompt: "x"}
	}
	for n := range maxConfinedTasks {
		first.allowed(give(n))
	}
	first.refused(give(maxConfinedTasks), gate.TooMany)
	helper.observes(gate.Event{What: gate.PromptTaken})
	helper.allowed(gate.EndTask{Report: "done"})
	first.allowed(give(maxConfinedTasks))
}

// Each window of a sandbox makes what the others say cost more, so that they share what there
// can be. What others have takes none of it.
func TestTheWindowsOfASandboxShareWhatCanGoOnThere(t *testing.T) {
	t.Parallel()
	h, _, _, first, second, outside := sandboxed(t)
	other := h.inside(outside)
	kids := func(of *inmate, what gate.What, how string) {
		for from := 0; from < maxConfinedLive; from += 64 {
			var events []gate.Event
			for n := range 64 {
				events = append(events, gate.Event{What: what, Conversation: "c" + fmt.Sprint(of.pane), Child: fmt.Sprint("k", from+n), How: how})
			}
			of.allowed(gate.Observe{Agent: "claude", Events: events})
		}
	}
	all := []*inmate{first, second, other}
	for _, i := range all {
		i.observes(gate.Event{What: gate.Began})
	}
	count := func(over bool) map[domain.PaneID]int {
		n := make(map[domain.PaneID]int)
		h.look(func(s *Service) {
			for _, a := range s.life.life.Agents() {
				if a.Execution.Running() != over {
					n[paneOf(s.life.life.Origin(a.ID).Window)]++
				}
			}
		})
		return n
	}
	for _, i := range all {
		kids(i, gate.Began, "")
	}
	if n := count(false); n[first.pane]+n[second.pane] != maxConfinedLive || n[second.pane] != 1 || n[other.pane] != maxConfinedLive {
		t.Errorf("there run %v", n)
	}
	kids(first, gate.Ended, "finished")
	kids(second, gate.Began, "")
	kids(second, gate.Ended, "finished")
	kids(other, gate.Ended, "finished")
	for _, i := range all {
		i.observes(gate.Event{What: gate.NobodyWaits}) // which forgets what is over
	}
	if n := count(true); n[first.pane]+n[second.pane] != maxConfinedOver || n[other.pane] != maxConfinedOver {
		t.Errorf("over are %v", n)
	}
}

// A dialog that is drawn anew is compared with all of them.
func TestTheWindowsOfASandboxShareHowMuchIsHeldOfTheirCalls(t *testing.T) {
	t.Parallel()
	h, _, _, first, second, outside := sandboxed(t)
	other := h.inside(outside)
	for _, i := range []*inmate{first, second, other} {
		i.observes(gate.Event{What: gate.Began}, gate.Event{What: gate.PromptTaken})
	}
	long := strings.Repeat("x", maxConfinedCall)
	calls := func(of *inmate, what gate.What, id, text string) {
		of.allowed(gate.Observe{Agent: "claude", Call: &gate.Call{ID: id, Action: "run", New: text}, Events: []gate.Event{{What: what, Conversation: "c" + fmt.Sprint(of.pane), Call: id, Tool: "Bash"}}})
	}
	holds := func(of *inmate, want ...string) {
		t.Helper()
		h.look(func(s *Service) {
			if got := slices.Sorted(maps.Keys(s.agents.show(of.pane).calls)); !slices.Equal(got, want) {
				t.Errorf("pane %d holds %q, want %q", of.pane, got, want)
			}
		})
	}
	for n := range maxHeldOpen - 1 {
		calls(first, gate.ToolBegan, fmt.Sprint("a", n), long)
	}
	calls(second, gate.ToolBegan, "b", long)
	holds(second, "b")
	calls(second, gate.ToolBegan, "c", "ls")
	holds(second, "c") // the last one matters most
	calls(other, gate.ToolBegan, "d", long)
	holds(other, "d")
	first.observes(gate.Event{What: gate.TurnEnded, How: "completed"})
	calls(second, gate.ToolBegan, "e", long)
	holds(second, "c", "e")
}

// It is asked for after each bit of news, and one in a sandbox can make the answer slow to find.
func TestACallIsComparedOnceWithADialog(t *testing.T) {
	t.Parallel()
	a, _ := asks(t)
	a.look(func(s *Service) {
		show, known := s.agents.show(1), &domain.Question{ID: "known"}
		asks := func(what string, again bool) {
			t.Helper()
			q, _, _ := show.question()
			if q == nil || (q != known) != again {
				t.Errorf("%s it asks %+v", what, q)
			}
			show.fits["c1"] = fit{question: known, ok: true}
		}
		asks("at first", true)
		show.seen.dialog = touchDialog()
		asks("with the same dialog", false)
		show.seen.dialog = &domain.Dialog{Action: domain.CallRun, Text: "touch a\nProceed?", New: "touch a", Cursor: 2, Rows: touchDialog().Rows}
		asks("with another dialog", true)
		show.noteCall(*touchCall("c1"), 0)
		asks("told of the call again", true)
	})
}

func TestTheMessageOfAReportFromASandboxIsCut(t *testing.T) {
	t.Parallel()
	h, _, _, first, _, _ := sandboxed(t)
	first.allowed(gate.Report{Agent: "claude", State: "blocked", Message: strings.Repeat("x", 2*maxConfinedText)})
	h.look(func(s *Service) {
		needs := s.life.life.TeamStatus(s.agents.lead(first.pane)).Needs
		if len(needs) != 1 || len(needs[0].Request.Text) > maxConfinedText {
			t.Errorf("it keeps %d messages, or too much of one", len(needs))
		}
	})
}
