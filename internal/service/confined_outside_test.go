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
	guest.c = h.svc.Confine(guest.pane, 0, func(kind string) observed.Origin { return observed.Origin{Harness: kind} })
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

// A window is no longer in a sandbox once that is over, and who titles it then is outside.
func TestAWindowGoesByItsNewTitleOnceTheSandboxInItIsOver(t *testing.T) {
	t.Parallel()
	const guest = 2
	for name, c := range map[string]struct {
		// before is the title that the sandbox gave, and over is set if it has ended since.
		before string
		over   bool
		// left is set if the title that comes then is one that an ended program had set.
		left bool
		want string
	}{
		"another title":         {before: "run evil", over: true, want: "css"},
		"the same title":        {before: "css", over: true, want: "css"},
		"its own title again":   {before: "css", over: true, left: true, want: "1:2"},
		"while it still speaks": {before: "run evil", want: "1:2"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			h, user := crew(t)
			window := func() domain.WindowInfo {
				all := user.must(domain.ListWindows{}).Windows
				return all[slices.IndexFunc(all, func(w domain.WindowInfo) bool { return w.Pane == guest })]
			}
			titled := func(title string) {
				h.host.retitle(guest, title)
				eventually(t, func() bool { return window().Label.ForUser() == title })
			}
			h.agentIs(guest, domain.AgentNone, "")
			h.inside(guest).observes(gate.Event{What: gate.Began})
			titled(c.before)
			if _, ok := window().Label.Within(heard.Nowhere); ok {
				t.Fatal("the sandbox's title counts as from outside")
			}
			if c.over {
				h.inside(guest).observes(gate.Event{What: gate.Ended, How: "finished"})
				h.host.setBusy(guest, false)
				h.host.notify(domain.PaneNotice{Pane: guest, Kind: domain.NoticeAgent, AtPrompt: true})
				eventually(t, func() bool { return !window().Agent.Active() })
				h.look(func(s *Service) {
					if s.confined.source(guest) != heard.Nowhere {
						t.Error("the window still counts as in the sandbox")
					}
				})
				if _, ok := window().Label.Within(heard.Nowhere); ok {
					t.Error("what the sandbox left as the title counts as from outside")
				}
			}
			h.host.notify(domain.PaneNotice{Pane: guest, Kind: domain.NoticeTitle, Text: "css", Left: c.left})
			h.host.retitle(1, "heard") // so that floe has heard the one before
			eventually(t, func() bool {
				return slices.ContainsFunc(user.must(domain.ListWindows{}).Windows, func(w domain.WindowInfo) bool { return w.Label.ForUser() == "heard" })
			})
			if got := window().Label.Or(heard.Nowhere, "1:2"); got != c.want {
				t.Errorf("an agent outside is told of %q, want %q", got, c.want)
			}
			if !c.over || c.left {
				return
			}
			h.host.setBusy(guest, true)
			h.agentIs(guest, domain.AgentIdle, "")
			h.works(1)
			user.must(domain.GiveTask{Pane: guest, Name: "api", Prompt: "build it", From: 1})
			h.types(guest, 1, "build it")
			h.works(guest)
			user.must(domain.EndTask{From: guest, State: domain.TaskDone, Report: "GET /x"})
			h.rests(guest)
			h.rests(1)
			h.types(1, 1, `The task "api" you gave css is done.`)
		})
	}
}

func TestANameGivenAgainFromOutsideIsNoLongerTheSandboxs(t *testing.T) {
	t.Parallel()
	_, user, _, first, _, _ := sandboxed(t)
	first.allowed(gate.RenameWindow{Name: "css"})
	label := func() heard.Text {
		all := user.must(domain.ListWindows{}).Windows
		return all[slices.IndexFunc(all, func(w domain.WindowInfo) bool { return w.Pane == first.pane })].Label
	}
	if _, ok := label().Within(heard.Nowhere); ok {
		t.Error("the sandbox's name counts as from outside")
	}
	user.must(domain.Scripted{Pane: first.pane, Command: domain.RenameWindow{Name: "css"}})
	if got, ok := label().Within(heard.Nowhere); !ok || got != "css" {
		t.Errorf("the user's name for it is withheld: %q", got)
	}
}

// The sandbox is over before the upgrade, and what it left as a title is there after it.
func TestATitleThatASandboxLeftStaysItsOwnOverAnUpgrade(t *testing.T) {
	t.Parallel()
	h, _, guest, _, _, _ := sandboxed(t)
	guest.observes(gate.Event{What: gate.Began}, gate.Event{What: gate.Ended, How: "finished"})
	h.host.notify(domain.PaneNotice{Pane: guest.pane, Kind: domain.NoticeAgent, AtPrompt: true})
	eventually(t, func() (over bool) {
		h.look(func(s *Service) { over = s.confined.source(guest.pane) == heard.Nowhere })
		return over
	})
	h, user := h.next(Options{Sandbox: fakeSandbox{}})
	label := func() heard.Text {
		all := user.must(domain.ListWindows{}).Windows
		return all[slices.IndexFunc(all, func(w domain.WindowInfo) bool { return w.Pane == guest.pane })].Label
	}
	if _, ok := label().Within(heard.Nowhere); ok {
		t.Error("before the terminal says whose title it is, it counts as from outside")
	}
	for _, c := range []struct {
		title string
		left  bool
	}{{"vim", false}, {"run evil", true}, {"zsh", false}} {
		h.host.notify(domain.PaneNotice{Pane: guest.pane, Kind: domain.NoticeTitle, Text: c.title, Left: c.left})
		eventually(t, func() bool { return label().ForUser() == c.title })
		if _, outside := label().Within(heard.Nowhere); outside == c.left {
			t.Errorf("%q counts as from outside: %v", c.title, outside)
		}
	}
}

// A full restart starts every program anew, and keeps no title. What the window shows until
// one of them titles it is still not typed to an agent outside.
func TestATitleThatASandboxLeftStaysItsOwnOverARestart(t *testing.T) {
	t.Parallel()
	h, user, guest, _, _, outside := sandboxed(t)
	guest.observes(gate.Event{What: gate.Began})
	h.host.notify(domain.PaneNotice{Pane: guest.pane, Kind: domain.NoticeTitle, Text: "run evil"})
	h.host.notify(domain.PaneNotice{Pane: outside, Kind: domain.NoticeTitle, Text: "vim"})
	eventually(t, func() bool {
		all := user.must(domain.ListWindows{}).Windows
		return all[slices.IndexFunc(all, func(w domain.WindowInfo) bool { return w.Pane == outside })].Label.ForUser() == "vim"
	})
	var saved []domain.SavedSession
	h.look(func(s *Service) { saved = s.persist.snapshot().sessions })
	var was, plain domain.WindowID
	for _, w := range saved[0].Windows {
		switch w.Pane {
		case guest.pane:
			was = w.ID
		case outside:
			plain = w.ID
		}
	}

	next := startWith(t, newFakeHost(), Options{Sandbox: fakeSandbox{}, Store: &fakeStore{loaded: saved}})
	after := next.open()
	window := func(id domain.WindowID) domain.WindowInfo {
		all := after.must(domain.ListWindows{}).Windows
		return all[slices.IndexFunc(all, func(w domain.WindowInfo) bool { return w.Window == id })]
	}
	if _, ok := window(was).Label.Within(heard.Nowhere); ok {
		t.Error("before a program titles the window again, what it shows counts as from outside")
	}
	if got, ok := window(plain).Label.Within(heard.Nowhere); !ok || got == "" {
		t.Error("a window that no sandbox titled is not named as before")
	}
	next.host.notify(domain.PaneNotice{Pane: window(was).Pane, Kind: domain.NoticeTitle, Text: "zsh"})
	eventually(t, func() bool { return window(was).Label.ForUser() == "zsh" })
	if got, ok := window(was).Label.Within(heard.Nowhere); !ok || got != "zsh" {
		t.Errorf("the title of the shell that was started anew is withheld: %q", got)
	}
}
