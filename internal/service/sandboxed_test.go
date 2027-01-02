package service

import (
	"errors"
	"strings"
	"testing"

	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/gate"
	"github.com/thomassbooth/floe/internal/heard"
	"github.com/thomassbooth/floe/internal/observed"
)

// opened is the program of the window that a command opens, or why it did not open.
func (h *harness) opened(c *testClient, create domain.CreateWindow) (domain.Program, domain.PaneID, error) {
	h.t.Helper()
	create.Background = true
	r := result(h.t, c.c.Request(domain.Scripted{Command: create}))
	if r.Err != nil {
		return domain.Program{}, 0, r.Err
	}
	pane := r.Windows[0].Pane
	h.host.mu.Lock()
	defer h.host.mu.Unlock()
	return h.host.programs[pane], pane, nil
}

func TestTheSettingSaysWhichWindowsStartInASandbox(t *testing.T) {
	t.Parallel()
	agent, on, off := domain.CreateWindow{Agent: true}, domain.CreateWindow{Sandbox: domain.SandboxOn}, domain.CreateWindow{Agent: true, Sandbox: domain.SandboxOff}
	for _, c := range []struct {
		set    domain.Sandboxing
		create domain.CreateWindow
		want   bool
	}{
		{domain.SandboxingOff, domain.CreateWindow{}, false}, {domain.SandboxingOff, agent, false}, {domain.SandboxingOff, on, true},
		{domain.SandboxingAgents, domain.CreateWindow{}, false}, {domain.SandboxingAgents, agent, true}, {domain.SandboxingAgents, off, false},
		{domain.SandboxingAll, domain.CreateWindow{}, true}, {domain.SandboxingAll, agent, true}, {domain.SandboxingAll, off, false},
	} {
		h := startWith(t, newFakeHost(), Options{Sandbox: fakeSandbox{}})
		user := h.open()
		h.svc.SetSandboxing(c.set, false)
		prog, pane, err := h.opened(user, c.create)
		if err != nil || prog.Sandbox != c.want {
			t.Errorf("with the setting %d, %+v starts in a sandbox: %v, %v", c.set, c.create, prog.Sandbox, err)
		}
		var mark domain.SandboxMark
		h.look(func(s *Service) {
			w, _ := s.server.WindowOfPane(pane)
			mark = w.Mark
		})
		if (mark == domain.MarkSandboxed) != c.want {
			t.Errorf("with the setting %d, %+v is marked %d", c.set, c.create, mark)
		}
	}
}

// Never in a plain window instead: that would be a program outside which its user takes to be inside.
func TestAWindowForASandboxDoesNotOpenWithoutOne(t *testing.T) {
	t.Parallel()
	for name, sandbox := range map[string]Sandbox{"none": nil, "not installed": fakeSandbox{ready: errors.New("install fsb")}} {
		h := startWith(t, newFakeHost(), Options{Sandbox: sandbox})
		user := h.open()
		before := len(user.must(domain.ListWindows{}).Windows)
		if _, _, err := h.opened(user, domain.CreateWindow{Sandbox: domain.SandboxOn}); err == nil {
			t.Errorf("with a sandbox that is %s, the window opened", name)
		} else if name == "not installed" && !strings.Contains(err.Error(), "install fsb") {
			t.Errorf("it does not say what to install: %v", err)
		}
		h.svc.SetSandboxing(domain.SandboxingAll, false)
		if r := result(t, user.c.Request(domain.NewWindow{})); r.Err == nil {
			t.Errorf("with a sandbox that is %s and the setting all, the key opened a window", name)
		}
		if after := len(user.must(domain.ListWindows{}).Windows); after != before {
			t.Errorf("with a sandbox that is %s there are %d windows, not %d", name, after, before)
		}
	}
}

// Two runs, each of a window that the user opened in a sandbox, a third window that joined the
// first, and one in no sandbox.
func TestWhoeverSpeaksAtAGateIsAWindowOfItsRun(t *testing.T) {
	t.Parallel()
	h := startWith(t, newFakeHost(), Options{Sandbox: fakeSandbox{}})
	user := h.open()
	_, first, _ := h.opened(user, domain.CreateWindow{Sandbox: domain.SandboxOn})
	_, joined, _ := h.opened(user, domain.CreateWindow{Sandbox: domain.SandboxOn})
	_, other, _ := h.opened(user, domain.CreateWindow{Sandbox: domain.SandboxOn})
	_, plain, _ := h.opened(user, domain.CreateWindow{})
	h.svc.Sandboxed(first, first, first, "floe-a")
	h.svc.Sandboxed(joined, first, first, "floe-a")
	h.svc.Sandboxed(other, other, other, "floe-b")
	speak := func(seen, named domain.PaneID) domain.PaneID {
		c := h.svc.Confine(first, seen, func(kind string) observed.Origin { return observed.Origin{Harness: kind} })
		t.Cleanup(c.Close)
		in := &inmate{t: t, h: h, pane: first, c: c}
		if named != 0 {
			in.allowed(gate.FromWindow{Window: int(named)})
		}
		return domain.PaneID(in.itself().ID)
	}
	for _, c := range []struct {
		name        string
		seen, named domain.PaneID
		want        domain.PaneID
	}{
		{"nobody in particular", 0, 0, first},
		{"one that the system saw in the window that joined", joined, 0, joined},
		{"one that names the window that joined", 0, joined, joined},
		{"one that was seen in one window and names another", joined, first, joined},
		{"one that names a window of another run", 0, other, first},
		{"one that names a window in no sandbox", 0, plain, first},
		{"one that names the user's first window", 0, 1, first},
		{"one that was seen in another run", other, 0, first},
	} {
		if got := speak(c.seen, c.named); got != c.want {
			t.Errorf("%s speaks as window %d, want %d", c.name, got, c.want)
		}
	}
	// And sees no window of the other run, whatever it names.
	c := h.svc.Confine(first, 0, func(kind string) observed.Origin { return observed.Origin{Harness: kind} })
	t.Cleanup(c.Close)
	in := &inmate{t: t, h: h, pane: first, c: c}
	in.allowed(gate.FromWindow{Window: int(other)})
	in.refused(gate.ReadWindow{Window: int(other)}, gate.None)
	in.refused(gate.ReadWindow{Window: int(plain)}, gate.None)
}

func TestASandboxSetsTheClipboardOnlyIfTheSettingAllowsIt(t *testing.T) {
	t.Parallel()
	h := startWith(t, newFakeHost(), Options{Sandbox: fakeSandbox{}})
	user := h.open()
	_, boxed, _ := h.opened(user, domain.CreateWindow{Sandbox: domain.SandboxOn})
	copied := func(pane domain.PaneID, text string) bool {
		h.host.notify(domain.PaneNotice{Pane: pane, Kind: domain.NoticeClipboard, Text: text})
		h.host.notify(domain.PaneNotice{Pane: 1, Kind: domain.NoticeClipboard, Text: "after " + text})
		for {
			if ev, ok := user.next().(domain.ClipboardSet); ok {
				return ev.Text == text
			}
		}
	}
	if copied(boxed, "from inside") {
		t.Error("a program in a sandbox set the clipboard")
	}
	h.svc.SetSandboxing(domain.SandboxingOff, true)
	if !copied(boxed, "allowed") {
		t.Error("with the setting on, a program in a sandbox could not set the clipboard")
	}
}

// The programs run on over an upgrade, and so does the sandbox that each is in.
func TestAWindowIsInTheSameRunAfterAnUpgrade(t *testing.T) {
	t.Parallel()
	h := startWith(t, newFakeHost(), Options{Sandbox: fakeSandbox{}})
	user := h.open()
	_, first, _ := h.opened(user, domain.CreateWindow{Sandbox: domain.SandboxOn})
	_, joined, _ := h.opened(user, domain.CreateWindow{Sandbox: domain.SandboxOn})
	h.svc.Sandboxed(first, first, first, "floe-a")
	h.svc.Sandboxed(joined, first, first, "floe-a")
	next, _ := h.next(Options{Sandbox: fakeSandbox{}})
	next.look(func(s *Service) {
		for _, pane := range []domain.PaneID{first, joined} {
			if got, want := s.server.SandboxOf(pane), (domain.Sandbox{Kind: domain.SandboxBorn, Group: first, Run: "floe-a"}); got != want {
				t.Errorf("after the upgrade pane %d is in %+v, want %+v", pane, got, want)
			}
		}
		if got := s.server.SandboxOf(1); got != (domain.Sandbox{}) {
			t.Errorf("after the upgrade the user's own window is in %+v", got)
		}
	})
	c := next.svc.Confine(first, joined, func(kind string) observed.Origin { return observed.Origin{Harness: kind} })
	t.Cleanup(c.Close)
	if got := (&inmate{t: t, h: next, pane: joined, c: c}).sees(); len(got) != 2 {
		t.Errorf("from inside the run there are the windows %v", got)
	}
}

// floe is never without a window. The first of a session is asked for also when no sandbox
// is to be had: the host then shows why in place of a program, and the window is marked as in
// none, and is tried in a sandbox again when floe opens it anew.
func TestTheFirstWindowOpensAlsoWhereThereIsNoSandbox(t *testing.T) {
	t.Parallel()
	for name, sandbox := range map[string]Sandbox{"none": nil, "not installed": fakeSandbox{ready: errors.New("install fsb")}} {
		h := startWith(t, newFakeHost(), Options{Sandbox: sandbox, StartedIn: "/started/in"})
		h.svc.SetSandboxing(domain.SandboxingAll, false)
		user := h.open()
		windows := user.must(domain.ListWindows{}).Windows
		if len(windows) != 1 {
			t.Fatalf("with a sandbox that is %s, floe starts with %d windows", name, len(windows))
		}
		pane := windows[0].Pane
		h.host.mu.Lock()
		prog, dir := h.host.programs[pane], h.host.spawnDirs[pane]
		h.host.mu.Unlock()
		if !prog.Sandbox || dir != "/started/in" {
			t.Errorf("with a sandbox that is %s, it starts in %q, in a sandbox: %v", name, dir, prog.Sandbox)
		}
		h.host.notify(domain.PaneNotice{Pane: pane, Kind: domain.NoticeNoSandbox, Text: "install fsb"})
		eventually(t, func() bool { return user.must(domain.ListWindows{}).Windows[0].Mark == domain.MarkBare })
		h.look(func(s *Service) {
			if in := s.server.SandboxOf(pane); in.Born() || !in.Wanted() || s.confined.source(pane) != heard.Nowhere {
				t.Errorf("with a sandbox that is %s, the window is %+v", name, in)
			}
		})
	}
}

// Only a window that floe was to start in a sandbox is one that could get none.
func TestAWindowOutsideIsNotMarkedAsOneThatGotNoSandbox(t *testing.T) {
	t.Parallel()
	h := startWith(t, newFakeHost(), Options{Sandbox: fakeSandbox{}})
	user := h.open()
	pane := user.must(domain.ListWindows{}).Windows[0].Pane
	h.host.notify(domain.PaneNotice{Pane: pane, Kind: domain.NoticeNoSandbox})
	h.host.notify(domain.PaneNotice{Pane: pane, Kind: domain.NoticeTitle, Text: "later"})
	eventually(t, func() bool { return user.must(domain.ListWindows{}).Windows[0].Label.ForUser() == "later" })
	if w := user.must(domain.ListWindows{}).Windows[0]; w.Mark != domain.MarkNone {
		t.Errorf("it is marked %d", w.Mark)
	}
}

// Only enter that the user pressed is the word for a shell in a window that could get no
// sandbox. Keys that a command types, a line it runs and pasted text are not, whatever they hold.
func TestOnlyTheUsersOwnEnterAsksForAShellWithoutASandbox(t *testing.T) {
	t.Parallel()
	h := startWith(t, newFakeHost(), Options{Sandbox: fakeSandbox{}})
	user := h.open()
	pane := user.must(domain.ListWindows{}).Windows[0].Pane
	waits := func() bool {
		h.host.mu.Lock()
		defer h.host.mu.Unlock()
		return h.host.waiting[pane]
	}
	h.host.mu.Lock()
	h.host.waiting[pane] = true
	h.host.mu.Unlock()
	enter := domain.Key{Code: domain.KeyEnter}
	for _, c := range []domain.Command{
		domain.Scripted{Command: domain.SendKeys{Keys: []domain.Key{enter}}},
		domain.Scripted{Command: domain.SendKeys{Keys: []domain.Key{{Text: "a\n\nb\n"}, enter, enter}}},
		domain.Scripted{Command: domain.RunCommand{Line: "a\n\nb\n"}},
		domain.Paste{Text: "\n"}, domain.Paste{Text: "a\n\nb\n"},
		domain.SendKey{Key: domain.Key{Code: 'a', Text: "a"}},
		domain.SendKey{Key: domain.Key{Code: domain.KeyEnter, Mod: domain.ModShift}},
	} {
		user.c.Request(c)
		user.must(domain.ListWindows{})
		if !waits() {
			t.Fatalf("after %+v the window no longer waits for the user", c)
		}
	}
	h.host.mu.Lock()
	before := len(h.host.keys[pane])
	h.host.mu.Unlock()
	user.apply(domain.SendKey{Key: enter})
	user.must(domain.ListWindows{})
	h.host.mu.Lock()
	after := len(h.host.keys[pane])
	h.host.mu.Unlock()
	if waits() || after != before {
		t.Errorf("after the user's enter it still waits: %v, and %d keys more were typed", waits(), after-before)
	}
}

// An agent that is seen in a sandbox which the user started by hand is in one without having
// said a word to floe: it is shown so, what floe reads of it counts as from there, and that is
// over once the shell is back.
func TestAnAgentSeenInASandboxByHandCountsAsInOne(t *testing.T) {
	t.Parallel()
	h := startWith(t, newFakeHost(), Options{Sandbox: fakeSandbox{}})
	h.svc.SetSandboxing(domain.SandboxingAgents, false)
	user := h.open()
	pane := user.must(domain.ListWindows{}).Windows[0].Pane
	mark := func() domain.SandboxMark { return user.must(domain.ListWindows{}).Windows[0].Mark }
	h.host.notify(domain.PaneNotice{Pane: pane, Kind: domain.NoticeAgent, Text: "claude", Agent: domain.AgentIdle})
	eventually(t, func() bool { return mark() == domain.MarkBare })
	h.host.notify(domain.PaneNotice{Pane: pane, Kind: domain.NoticeAgent, Text: "claude", Agent: domain.AgentIdle, Guest: true})
	eventually(t, func() bool { return mark() == domain.MarkGuest })
	h.look(func(s *Service) {
		if s.confined.source(pane) == heard.Nowhere {
			t.Error("what it says counts as from outside of any sandbox")
		}
	})
	h.host.notify(domain.PaneNotice{Pane: pane, Kind: domain.NoticeAgent, AtPrompt: true})
	eventually(t, func() bool { return mark() == domain.MarkNone })
}
