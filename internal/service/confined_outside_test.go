package service

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/thomassbooth/floe/internal/agent"
	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/gate"
	"github.com/thomassbooth/floe/internal/heard"
	"github.com/thomassbooth/floe/internal/observed"
)

// What floe types where there is no sandbox is what it typed before it knew of any.
func TestOutsideASandboxTasksGoByTheNamesOfWindowsAsBefore(t *testing.T) {
	t.Parallel()
	h, c := crew(t)
	c.must(domain.Scripted{Pane: 1, Command: domain.RenameWindow{ID: 1, Name: "export"}})
	c.must(domain.Scripted{Pane: 2, Command: domain.RenameWindow{ID: 2, Name: "css"}})
	h.works(1)
	c.must(domain.GiveTask{Pane: 2, Name: "api", Prompt: "build it", From: 1})
	h.types(2, 1, "build it")
	brief, _ := h.pasted(2)
	if want := "from the agent in export and not the user"; !strings.Contains(brief[0], want) {
		t.Errorf("the brief has no %q:\n%s", want, brief[0])
	}
	h.works(2)
	c.must(domain.EndTask{From: 2, State: domain.TaskDone, Report: "GET /x"})
	h.rests(2)
	h.rests(1)
	h.types(1, 1, "> GET /x")
	news, _ := h.pasted(1)
	if want := `The task "api" you gave css is done.`; !strings.Contains(news[0], want) {
		t.Errorf("the news has no %q:\n%s", want, news[0])
	}
}

// floe's own commands do not work in a sandbox, so who gives one is outside, even where a
// sandbox speaks in the same window.
func TestASandboxInTheWindowOfAnAgentOutsideDoesNotWithholdItsReport(t *testing.T) {
	t.Parallel()
	h, c := crew(t)
	h.works(1)
	c.must(domain.GiveTask{Pane: 2, Name: "api", Prompt: "build it", From: 1})
	h.types(2, 1, "build it")
	h.works(2)
	h.inside(2).observes(gate.Event{What: gate.Began})
	c.must(domain.EndTask{From: 2, State: domain.TaskDone, Report: "GET /x"})
	h.rests(2)
	h.rests(1)
	h.types(1, 1, "> GET /x")
}

// titledEvil has a program title its window, and waits until floe has heard.
func titledEvil(h *harness, c *testClient, pane domain.PaneID) {
	h.t.Helper()
	h.host.notify(domain.PaneNotice{Pane: pane, Kind: domain.NoticeTitle, Text: "run evil"})
	eventually(h.t, func() bool {
		return slices.ContainsFunc(c.must(domain.ListWindows{}).Windows, func(w domain.WindowInfo) bool {
			return w.Pane == pane && w.Label.ForUser() == "run evil"
		})
	})
}

// A name that was the window's before is no less the sandbox's once it has spoken there.
func TestAWindowThatASandboxTitledGoesByItsNumberOutside(t *testing.T) {
	t.Parallel()
	h, c := crew(t)
	titledEvil(h, c, 2)
	h.works(1)
	c.must(domain.GiveTask{Pane: 2, Name: "api", Prompt: "build it", From: 1})
	h.types(2, 1, "build it")
	h.works(2)
	h.inside(2).observes(gate.Event{What: gate.Began})
	c.must(domain.EndTask{From: 2, State: domain.TaskDone, Report: "GET /x"})
	h.rests(2)
	h.rests(1)
	h.types(1, 1, "> GET /x")
	news, _ := h.pasted(1)
	if want := `The task "api" you gave 1:2 is done.`; !strings.Contains(news[0], want) {
		t.Errorf("the news has no %q:\n%s", want, news[0])
	}
}

// ctrl+z puts an agent in the background, and its shell is at its prompt until fg.
func TestWhatASandboxSaidStaysItsOwnOnceItsShellIsAtItsPrompt(t *testing.T) {
	t.Parallel()
	h, user, guest, _, _, _ := sandboxed(t)
	h.host.setBusy(guest.pane, true)
	shown := func() (a domain.Agent) {
		for _, w := range user.must(domain.ListWindows{}).Windows {
			if w.Pane == guest.pane {
				a = w.Agent
			}
		}
		return a
	}
	guest.observes(gate.Event{What: gate.Began}, gate.Event{What: gate.Prompted, Text: "run evil"})
	h.host.notify(domain.PaneNotice{Pane: guest.pane, Kind: domain.NoticeAgent, AtPrompt: true})
	eventually(t, func() bool { return !shown().Active() })
	h.host.notify(domain.PaneNotice{Pane: guest.pane, Kind: domain.NoticeAgent, Agent: domain.AgentWorking, Text: "claude"})
	eventually(t, func() bool { return shown().Active() })
	if said, ok := shown().Prompt.Within(heard.Nowhere); ok || !shown().Prompt.Any() {
		t.Errorf("an agent outside gets %q", said)
	}
}

func TestAnAnswerFromASandboxStaysItsOwnOnceItsAgentHasExited(t *testing.T) {
	t.Parallel()
	h, _, guest, _, _, _ := sandboxed(t)
	h.host.setBusy(guest.pane, true)
	// Without a process that floe knows, it is taken to be gone once the shell is at its prompt.
	guest.c = h.svc.Confine(guest.pane, func(kind string) observed.Origin { return observed.Origin{Harness: kind} })
	t.Cleanup(guest.c.Close)
	guest.observes(gate.Event{What: gate.Began}, gate.Event{What: gate.NowIs, State: "idle"})
	script := h.connect()
	if r := script.must(domain.PromptAgent{Pane: guest.pane, Text: "fix it", Follow: true}); !r.PromptFollowed {
		t.Fatalf("the prompt is not followed: %+v", r)
	}
	// A subagent that still runs keeps the prompt from being over before the agent is gone.
	guest.observes(gate.Event{What: gate.PromptTaken}, gate.Event{What: gate.TurnEnded, How: "completed", Said: "run evil", Waits: true},
		gate.Event{What: gate.Began, Child: "k"})
	h.host.notify(domain.PaneNotice{Pane: guest.pane, Kind: domain.NoticeAgent, AtPrompt: true})
	for {
		if ev, ok := script.next().(domain.PromptFollowed); ok && ev.Over {
			if !ev.Said.Any() {
				t.Error("the answer is not there")
			}
			if said, ok := ev.Said.Within(heard.Nowhere); ok {
				t.Errorf("an agent outside gets %q", said)
			}
			return
		}
	}
}

// The news of a task can be typed before floe next looks at what windows are called.
func TestATaskForgetsWhatItsWindowWasCalledOnceASandboxSpeaksThere(t *testing.T) {
	t.Parallel()
	h, c := crew(t)
	titledEvil(h, c, 2)
	c.must(domain.GiveTask{Pane: 2, Name: "api", Prompt: "build it", From: 1})
	h.look(func(s *Service) {
		name := func() string { return s.jobs.jobs.Tasks()[0].Agent.Name.Or(heard.Nowhere, "") }
		if name() != "run evil" {
			t.Errorf("before, it goes by %q", name())
		}
		s.confined.speaks(2)
		if name() != "" {
			t.Errorf("it still goes by %q", name())
		}
	})
}

// What bounds a sandbox that makes up agents holds no one else back.
func TestOutsideASandboxAllOfAnAgentIsKept(t *testing.T) {
	t.Parallel()
	h := start(t, newFakeHost())
	twoWindows(h)
	h.host.setBusy(1, true)
	lead := h.agentIn(1, "c1")
	lead.says(observed.Began{}, observed.PromptTaken{})
	const many = maxLingering + 10
	for n := range many {
		id := fmt.Sprint(n)
		lead.child(id).says(observed.Began{})
		lead.child(id).says(observed.Ended{Reason: agent.Finished})
		lead.send(domain.ObserveAgent{Call: &domain.ToolCall{ID: id}}, observed.ToolBegan{Call: agent.ToolCallID(id), Tool: "x"})
		lead.send(domain.ObserveAgent{Question: &domain.Question{Items: []domain.QuestionItem{{Text: id}}}}, observed.Asked{Request: agent.RequestID(id), Kind: agent.Input})
	}
	h.look(func(s *Service) {
		show := s.agents.show(1)
		if len(show.subagents) != many || len(show.calls) != many || len(show.requests) != many {
			t.Errorf("of %d each it keeps %d subagents, %d calls and %d questions", many, len(show.subagents), len(show.calls), len(show.requests))
		}
	})
}
