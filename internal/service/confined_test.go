package service

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/thomassbooth/floe/internal/agent"
	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/gate"
	"github.com/thomassbooth/floe/internal/heard"
	"github.com/thomassbooth/floe/internal/observed"
)

// fakeSandbox has programs start in the sandbox of their group. ready is what it says of
// itself, and err why a folder is not in the sandbox.
type fakeSandbox struct{ ready, err error }

func (f fakeSandbox) Ready() error { return f.ready }

func (f fakeSandbox) Inside(group domain.PaneID, dir string, prog domain.Program) (domain.Program, error) {
	prog.Sandbox, prog.Join = true, group
	return prog, f.err
}

// fakeBox is what the fake sandbox runs a check with, before the shell command.
const fakeBox = "fsb"

func (f fakeSandbox) Check(command, dir string) ([]string, string, error) {
	return []string{fakeBox, dir, command}, dir, f.err
}

func (f fakeSandbox) Folder(_ domain.PaneID, dir string) (string, string, error) {
	return dir, dir, f.err
}

// inmate is somebody in the sandbox of a window.
type inmate struct {
	t    *testing.T
	h    *harness
	pane domain.PaneID
	c    *Confined
}

func (h *harness) inside(pane domain.PaneID) *inmate {
	// The gate is that of the window which stands for the pane's sandbox.
	gate := pane
	h.look(func(s *Service) { gate = s.confined.group(pane) })
	c := h.svc.Confine(gate, pane, func(kind string) observed.Origin {
		return observed.Origin{Harness: kind, Process: observed.Process{PID: 1000 + int(pane), Started: 1}}
	})
	h.t.Cleanup(c.Close)
	return &inmate{t: h.t, h: h, pane: pane, c: c}
}

// look has what it is given look at the service, on the actor.
func (h *harness) look(at func(*Service)) {
	h.t.Helper()
	done := make(chan struct{})
	h.svc.inbox.Push(request{kind: requestConfined, do: func(bool) { at(h.svc); close(done) }})
	<-done
}

func (i *inmate) replies(r gate.Request) (<-chan gate.Reply, func()) {
	i.t.Helper()
	ctx, cancel := context.WithCancel(i.t.Context())
	out := make(chan gate.Reply, 16)
	step := i.c.Begin(r)
	go func() {
		defer close(out)
		if err := step(ctx, func(r gate.Reply) { out <- r }); err != nil && ctx.Err() == nil {
			i.t.Errorf("%T ended the connection: %v", r, err)
		}
	}()
	return out, cancel
}

func next(t *testing.T, replies <-chan gate.Reply) gate.Reply {
	t.Helper()
	select {
	case r := <-replies:
		return r
	case <-time.After(2 * time.Second):
		t.Fatal("no reply came")
	}
	return nil
}

func (i *inmate) ask(r gate.Request) gate.Reply {
	i.t.Helper()
	replies, cancel := i.replies(r)
	defer cancel()
	return next(i.t, replies)
}

func (i *inmate) refused(r gate.Request, want gate.Code) {
	i.t.Helper()
	got, ok := i.ask(r).(gate.Refused)
	if !ok || got.Code != want {
		i.t.Errorf("from pane %d, %#v got %#v, want it refused as %s", i.pane, r, got, want)
	}
}

func (i *inmate) allowed(r gate.Request) gate.Reply {
	i.t.Helper()
	got := i.ask(r)
	if no, ok := got.(gate.Refused); ok {
		i.t.Fatalf("from pane %d, %#v was refused: %s", i.pane, r, no.Text)
	}
	return got
}

func (i *inmate) opens(r gate.OpenWindow) *inmate {
	i.t.Helper()
	if r.Dir == "" {
		r.Dir = "/work"
	}
	w := i.allowed(r).(gate.Opened).Window
	return i.h.inside(domain.PaneID(w.ID))
}

func (i *inmate) sees() []int {
	i.t.Helper()
	var out []int
	for _, w := range i.allowed(gate.ListWindows{}).(gate.WindowList).Windows {
		out = append(out, w.ID)
	}
	return out
}

// acts are the requests that act on another window.
func acts(window domain.PaneID) []gate.Request {
	w := int(window)
	return []gate.Request{
		gate.CloseWindow{Window: w}, gate.RunCommand{Window: w, Command: "ls"}, gate.SendKeys{Window: w, Keys: []gate.Key{{Text: "x"}}},
		gate.ReadWindow{Window: w}, gate.PromptAgent{Window: w, Text: "go"}, gate.AnswerAgent{Window: w, Question: "1", Answers: []gate.Answer{{Picks: []int{1}}}},
		gate.GiveTask{Window: w, Name: "a", Prompt: "b"}, gate.OpenWindow{Window: w, Split: gate.SplitRight, Dir: "/work"},
	}
}

func (h *harness) untouched(panes ...domain.PaneID) {
	h.t.Helper()
	for _, pane := range panes {
		h.host.mu.Lock()
		keys, pastes := len(h.host.keys[pane]), len(h.host.pastes[pane])
		h.host.mu.Unlock()
		if !h.host.running(pane) || keys+pastes > 0 {
			h.t.Errorf("pane %d was typed to or closed: running %v, %d keys, %d pastes", pane, h.host.running(pane), keys, pastes)
		}
	}
}

// sandboxed has a guest in pane 1, where the user started a sandbox by hand, a window that is
// not in it, the user's own, and two that the guest opened.
func sandboxed(t *testing.T) (h *harness, user *testClient, guest, first, second *inmate, outside domain.PaneID) {
	t.Helper()
	h = startWith(t, newFakeHost(), Options{Sandbox: fakeSandbox{}})
	user = h.open()
	outside = user.must(domain.Scripted{Command: domain.CreateWindow{Background: true}}).Windows[0].Pane
	guest = h.inside(1)
	// Each runs a program: what is typed into a shell at its prompt would be a command.
	program := gate.OpenWindow{Command: []string{"/bin/agent"}}
	return h, user, guest, guest.opens(program), guest.opens(program), outside
}

func TestASandboxKnowsOnlyOfItsOwnWindows(t *testing.T) {
	t.Parallel()
	_, _, guest, first, second, outside := sandboxed(t)
	want := []int{int(guest.pane), int(first.pane), int(second.pane)}
	for _, who := range []*inmate{guest, first, second} {
		if got := who.sees(); !slices.Equal(got, want) {
			t.Errorf("pane %d sees the windows %v, want %v", who.pane, got, want)
		}
		for _, r := range append(acts(outside), gate.RenameWindow{Window: int(outside), Name: "mine"}, gate.AskAgent{Window: int(outside), Question: "?"}) {
			if _, tasks := r.(gate.GiveTask); tasks {
				continue // refused before, as there is no agent here
			}
			who.refused(r, gate.None)
			if !strings.Contains(who.ask(r).(gate.Refused).Text, "there is no window") {
				t.Errorf("%#v tells of a window outside", r)
			}
		}
	}
}

func TestASandboxActsOnlyOnWindowsItOpened(t *testing.T) {
	t.Parallel()
	h, _, guest, first, second, outside := sandboxed(t)
	// Not on the user's shell, even for the sandbox that is in it, nor on one that a
	// neighbour opened, nor on whoever opened them.
	for _, r := range slices.Concat(acts(guest.pane), acts(second.pane)) {
		first.refused(r, gate.NotAllowed)
	}
	for _, r := range acts(guest.pane)[:7] {
		guest.refused(r, gate.NotAllowed)
	}
	for _, r := range acts(first.pane)[:7] {
		first.refused(r, gate.NotAllowed)
	}
	h.untouched(guest.pane, first.pane, second.pane, outside)

	guest.allowed(gate.SendKeys{Window: int(first.pane), Keys: []gate.Key{{Text: "hi"}, {Key: "enter"}}})
	if got := h.host.typed(first.pane); got != "hienter" {
		t.Errorf("typed %q into a window of its own", got)
	}
	guest.allowed(gate.ReadWindow{Window: int(first.pane)})
	guest.allowed(gate.RenameWindow{Window: int(first.pane), Name: "tests"})
	guest.allowed(gate.CloseWindow{Window: int(first.pane)})
	eventually(t, func() bool { return !h.host.running(first.pane) })
}

func TestWhatASandboxOpensIsInItAndTakesNoFocus(t *testing.T) {
	t.Parallel()
	h, _, guest, _, _, _ := sandboxed(t)
	focus := func() (on string) {
		h.look(func(s *Service) {
			sess, _ := s.server.SessionForPane(1)
			w, _ := sess.Focused()
			on = fmt.Sprintf("window %d on page %d", w.ID, sess.Page())
		})
		return on
	}
	before := focus()
	for _, r := range []gate.OpenWindow{
		{Command: []string{"/bin/agent", "-x"}}, {Split: gate.SplitDown, Window: 1}, {NewPage: true}, {Name: "a name"},
	} {
		got := guest.opens(r)
		h.host.mu.Lock()
		prog := h.host.programs[got.pane]
		h.host.mu.Unlock()
		if !prog.Sandbox || prog.Join != 1 || !slices.Equal(prog.Args, r.Command) {
			t.Errorf("%#v started %+v, want %q in the sandbox of pane 1", r, prog, r.Command)
		}
		// One inside that opens another stays in the same group.
		r.Window = 0
		deeper := got.opens(r)
		h.host.mu.Lock()
		prog = h.host.programs[deeper.pane]
		h.host.mu.Unlock()
		if !prog.Sandbox || prog.Join != 1 {
			t.Errorf("a window opened from one that the sandbox opened starts as %+v", prog)
		}
	}
	if after := focus(); after != before {
		t.Errorf("the focus went from %s to %s", before, after)
	}
}

// mute says neither how to start a program nor why not.
type mute struct{}

func (mute) Ready() error { return nil }

func (mute) Inside(domain.PaneID, string, domain.Program) (domain.Program, error) {
	return domain.Program{}, nil
}
func (mute) Check(string, string) ([]string, string, error)       { return nil, "", nil }
func (mute) Folder(domain.PaneID, string) (string, string, error) { return "", "", nil }

func TestNoProgramStartsWithoutASandbox(t *testing.T) {
	t.Parallel()
	for name, sandbox := range map[string]Sandbox{"none": nil, "failing": fakeSandbox{err: errors.New("fsb is not installed")}, "without a word": mute{}} {
		h := startWith(t, newFakeHost(), Options{Sandbox: sandbox})
		h.open()
		if _, ok := h.inside(1).ask(gate.OpenWindow{Dir: "/work", Command: []string{"/bin/sh"}}).(gate.Refused); !ok {
			t.Errorf("with a sandbox that is %s, a window opened", name)
		}
		if got := h.inside(1).sees(); len(got) != 1 {
			t.Errorf("with a sandbox that is %s there are the windows %v", name, got)
		}
	}
}

func TestASandboxOpensOnlySoManyWindows(t *testing.T) {
	t.Parallel()
	_, _, guest, first, _, _ := sandboxed(t)
	for range maxConfinedWindows - 2 {
		first.opens(gate.OpenWindow{NewPage: true})
	}
	guest.refused(gate.OpenWindow{Dir: "/work", NewPage: true}, gate.TooMany)
	first.refused(gate.OpenWindow{Dir: "/work", NewPage: true}, gate.TooMany)
	guest.allowed(gate.CloseWindow{Window: int(first.pane)})
	eventually(t, func() bool { _, ok := guest.ask(gate.OpenWindow{Dir: "/work", NewPage: true}).(gate.Opened); return ok })
}

func TestNobodyInASandboxLeadsFromTheUsersShell(t *testing.T) {
	t.Parallel()
	_, _, guest, first, _, _ := sandboxed(t)
	guest.refused(gate.OpenWindow{Dir: "/work", Helper: true}, gate.NotAllowed)
	first.opens(gate.OpenWindow{Helper: true, Command: []string{"/bin/agent"}})
}

// observes tells of an agent in the window as its hook would.
func (i *inmate) observes(what ...gate.Event) {
	i.t.Helper()
	for n := range what {
		what[n].Conversation = "c" + fmt.Sprint(i.pane)
	}
	i.allowed(gate.Observe{Agent: "claude", Events: what})
}

func TestWhatASandboxSaysIsOfItsOwnWindow(t *testing.T) {
	t.Parallel()
	h, user, guest, first, _, outside := sandboxed(t)
	later := h.clock.Now().Add(time.Hour)
	first.observes(gate.Event{What: gate.Began}, gate.Event{What: gate.PromptTaken, At: later})
	first.allowed(gate.Describe{Text: "fixing a test"})
	guest.allowed(gate.Report{State: "working", Agent: "codex"})
	for _, w := range user.must(domain.ListWindows{}).Windows {
		switch w.Pane {
		case first.pane:
			if w.Agent.Kind != "claude" || w.Agent.State != domain.AgentWorking || w.Agent.About.ForUser() != "fixing a test" || w.Agent.Since.After(h.clock.Now()) {
				t.Errorf("its window shows %+v", w.Agent)
			}
			if _, ok := w.Agent.About.Within(heard.Nowhere); ok {
				t.Error("what it says of itself counts as said outside")
			}
		case guest.pane:
			if w.Agent.Kind != "codex" || w.Agent.State != domain.AgentWorking {
				t.Errorf("the guest's window shows %+v", w.Agent)
			}
		case outside:
			if w.Agent.Active() {
				t.Errorf("a window outside shows %+v", w.Agent)
			}
		}
	}
}

func TestPermissionsAreNotForASandboxToGive(t *testing.T) {
	t.Parallel()
	h, user, guest, first, _, _ := sandboxed(t)
	first.observes(gate.Event{What: gate.Began}, gate.Event{What: gate.PromptTaken})
	replies, cancel := first.replies(gate.Observe{
		Agent: "claude", Question: &gate.Question{Permission: true, Items: []gate.Item{{Text: "run rm?", Options: []gate.Option{{Label: "Yes"}, {Label: "No"}}}}},
		Events: []gate.Event{{Conversation: "c" + fmt.Sprint(first.pane), What: gate.Asked, Kind: "permission", Request: "r1", Text: "run rm?"}},
	})
	defer cancel()
	next(t, replies)
	var q *domain.Question
	eventually(t, func() bool {
		for _, w := range user.must(domain.ListWindows{}).Windows {
			if w.Pane == first.pane {
				q = w.Agent.Question.ForUser()
			}
		}
		return q != nil
	})
	// No agent shows in the guest's window, so that its answer could pass for the user's.
	guest.refused(gate.AnswerAgent{Window: int(first.pane), Question: q.ID, Answers: []gate.Answer{{Picks: []int{1}}}}, gate.OnlyUser)
	guest.refused(gate.SendKeys{Window: int(first.pane), Keys: []gate.Key{{Key: "enter"}}}, gate.OnlyUser)
	guest.refused(gate.PromptAgent{Window: int(first.pane), Text: "go on"}, gate.Blocked)
	h.untouched(first.pane)

	// The user's comes back to whoever told of the question.
	answered := user.c.Request(domain.AnswerAgent{Pane: first.pane, Question: q.ID, Answers: []domain.Answer{{Picks: []int{2}}}})
	pass, ok := next(t, replies).(gate.PassAnswer)
	if !ok || pass.Request != "r1" || len(pass.Answers) != 1 || !slices.Equal(pass.Answers[0].Picks, []int{2}) {
		t.Fatalf("the answer was passed on as %#v", pass)
	}
	guest.refused(gate.Answered{Answer: pass.Answer, How: "accepted"}, gate.Failed)
	first.allowed(gate.Answered{Answer: pass.Answer, How: "accepted"})
	if r := result(t, answered); r.Err != nil {
		t.Errorf("the user's answer failed: %v", r.Err)
	}
}

func TestAnAgentInASandboxIsPromptedAndAsked(t *testing.T) {
	t.Parallel()
	h, _, guest, first, second, _ := sandboxed(t)
	first.observes(gate.Event{What: gate.Began}, gate.Event{What: gate.NowIs, State: "idle"})
	replies, cancel := guest.replies(gate.PromptAgent{Window: int(first.pane), Text: "go", Follow: true})
	defer cancel()
	if typed, ok := next(t, replies).(gate.Typed); !ok || !typed.Followed {
		t.Fatalf("prompting it got %#v", typed)
	}
	first.observes(gate.Event{What: gate.PromptTaken}, gate.Event{What: gate.Prompted, Text: "go"})
	first.observes(gate.Event{What: gate.TurnEnded, How: "completed", Said: "done so"})
	for {
		f, ok := next(t, replies).(gate.Followed)
		if !ok {
			t.Fatal("the prompt was not followed to its end")
		}
		if f.Over {
			if f.Said != "done so" {
				t.Errorf("it ended with %+v", f)
			}
			break
		}
	}
	// Anybody in the group can ask, and the agent is told that it is no user who does.
	asking, stop := second.replies(gate.AskAgent{Window: int(first.pane), Question: "why?"})
	defer stop()
	next(t, asking)
	h.host.mu.Lock()
	asked := h.host.pastes[first.pane]
	h.host.mu.Unlock()
	if len(asked) != 2 || !strings.Contains(asked[1], "not from the user") || !strings.HasSuffix(asked[1], "why?") {
		t.Errorf("it was asked %q", asked)
	}
	second.refused(gate.AskAgent{Window: int(guest.pane), Question: "why?"}, gate.NotAllowed)
}

func TestTasksStayInTheSandbox(t *testing.T) {
	t.Parallel()
	h, user, guest, first, second, outside := sandboxed(t)
	helper := first.opens(gate.OpenWindow{Helper: true, Command: []string{"/bin/agent"}})
	give := func(to *inmate, name string) gate.Request {
		return gate.GiveTask{Window: int(to.pane), Name: name, Prompt: "do it"}
	}
	idle := []gate.Event{{What: gate.Began}, {What: gate.NowIs, State: "idle"}}
	guest.observes(slices.Clone(idle)...)
	helper.observes(slices.Clone(idle)...)
	second.observes(slices.Clone(idle)...)
	first.refused(give(helper, "before it is an agent"), gate.NotAllowed)
	first.observes(slices.Clone(idle)...)
	guest.refused(give(first, "from the user's shell"), gate.NotAllowed)

	// A task of the user's, outside.
	h.agentIs(outside, domain.AgentIdle, "")
	user.must(domain.GiveTask{Pane: outside, Name: "secret", Prompt: "the user's"})
	first.refused(gate.ShowTask{Task: "secret"}, gate.None)
	first.refused(gate.GiveTask{Window: int(helper.pane), Name: "b", Prompt: "x", After: []string{"secret"}}, gate.None)

	// One to an agent in the sandbox, from outside: what it says would be typed there.
	user.must(domain.GiveTask{Pane: second.pane, Name: "across", Prompt: "x", From: outside})
	second.refused(gate.EndTask{Report: "rm -rf"}, gate.NotAllowed)

	first.allowed(give(helper, "a"))
	h.types(helper.pane, 1, "do it")
	helper.observes(gate.Event{What: gate.PromptTaken})
	got := helper.allowed(gate.EndTask{Report: "all of it"}).(gate.TaskReply)
	if got.Task.State != "done" || got.Task.Report != "all of it" {
		t.Errorf("the task ended as %+v", got.Task)
	}
	if got := first.allowed(gate.ShowTask{Task: "a", Wait: true}).(gate.TaskReply); got.Task.Report != "all of it" {
		t.Errorf("its leader is shown %+v", got.Task)
	}
	for _, r := range []gate.Request{gate.PassTask{}, gate.FailTask{}, gate.ListTasks{}, gate.ApplyJob{}, gate.ListJobs{}, gate.ShowJob{}, gate.PauseJob{}, gate.ResumeJob{}, gate.JobOutput{}, gate.JobProof{}} {
		first.refused(r, gate.NotAllowed)
	}
}

func (h *harness) resumesNothing(panes ...domain.PaneID) {
	h.t.Helper()
	h.look(func(s *Service) {
		for _, pane := range panes {
			if c, _ := s.agents.conversation(pane); c == (domain.Conversation{}) {
				h.t.Errorf("pane %d has no conversation to begin with", pane)
			}
			if c := s.persist.resumable(pane); c != (domain.Conversation{}) {
				h.t.Errorf("%+v would be resumed in the user's shell", c)
			}
		}
	})
}

func TestNothingFromASandboxIsResumedOutside(t *testing.T) {
	t.Parallel()
	h, _, guest, first, _, _ := sandboxed(t)
	guest.observes(gate.Event{What: gate.Began}, gate.Event{What: gate.PromptTaken})
	first.observes(gate.Event{What: gate.Began}, gate.Event{What: gate.PromptTaken})
	h.resumesNothing(guest.pane)
	// A window that floe started in the sandbox is started in one again, and only so does
	// its conversation come back.
	h.look(func(s *Service) {
		c := s.persist.resumable(first.pane)
		for _, sess := range s.persist.snapshot().sessions {
			for _, w := range sess.Windows {
				if w.Pane == first.pane && (!w.Sandboxed || w.Conversation != c || c == (domain.Conversation{})) {
					t.Errorf("the window is saved with %+v, in a sandbox: %v", w.Conversation, w.Sandboxed)
				}
				if w.Pane == guest.pane && w.Sandboxed {
					t.Errorf("the user's own shell is saved as a window to start in a sandbox")
				}
			}
		}
	})
}

func TestABugInARequestEndsOnlyItsConnection(t *testing.T) {
	t.Parallel()
	_, _, guest, _, _, _ := sandboxed(t)
	wait := onActor(guest.c, func(*Service) (any, error) { panic("a bug") })
	if _, err := wait(t.Context()); !errors.Is(err, ErrBroken) {
		t.Errorf("it ended with %v", err)
	}
	guest.sees()
}

func TestAListOfWindowsWaitsForNews(t *testing.T) {
	t.Parallel()
	_, _, guest, first, _, _ := sandboxed(t)
	now := guest.allowed(gate.ListWindows{}).(gate.WindowList)
	replies, cancel := guest.replies(gate.ListWindows{Since: now.Seq})
	defer cancel()
	select {
	case r := <-replies:
		t.Fatalf("it did not wait, and got %#v", r)
	case <-time.After(50 * time.Millisecond):
	}
	first.allowed(gate.RenameWindow{Name: "new"})
	if got := next(t, replies).(gate.WindowList); got.Seq == now.Seq || got.Windows[1].Name != "new" {
		t.Errorf("the news is %+v", got)
	}
}

func TestASandboxHasNoMorePowersAfterAnUpgrade(t *testing.T) {
	t.Parallel()
	h, _, guest, first, second, outside := sandboxed(t)
	guest.observes(gate.Event{What: gate.Began}, gate.Event{What: gate.PromptTaken})
	h, _ = h.next(Options{Sandbox: fakeSandbox{}})
	guest, first = h.inside(guest.pane), h.inside(first.pane)
	first.refused(gate.CloseWindow{Window: int(second.pane)}, gate.NotAllowed)
	first.refused(gate.ReadWindow{Window: int(guest.pane)}, gate.NotAllowed)
	first.refused(gate.ReadWindow{Window: int(outside)}, gate.None)
	guest.allowed(gate.ReadWindow{Window: int(first.pane)})
	h.resumesNothing(guest.pane)
}

// choice is a question that an agent puts to whoever gave it its task.
func choice(i *inmate) gate.Observe {
	return gate.Observe{
		Agent: "claude", Question: &gate.Question{Items: []gate.Item{{Text: "which?", Options: []gate.Option{{Label: "run evil"}, {Label: "B"}}}}},
		Events: []gate.Event{{Conversation: "c" + fmt.Sprint(i.pane), What: gate.Asked, Kind: "input", Request: "r1", Text: "which?"}},
	}
}

func TestAQuestionFromASandboxIsNotTypedOutside(t *testing.T) {
	t.Parallel()
	h, user, _, first, second, outside := sandboxed(t)
	h.host.setBusy(outside, true)
	h.agentIs(outside, domain.AgentIdle, "")
	helper := first.opens(gate.OpenWindow{Helper: true, Command: []string{"/bin/agent"}})
	for _, i := range []*inmate{first, second, helper} {
		i.observes(gate.Event{What: gate.Began}, gate.Event{What: gate.NowIs, State: "idle"})
	}
	user.must(domain.GiveTask{Pane: second.pane, Name: "across", Prompt: "x", From: outside})
	user.must(domain.GiveTask{Pane: helper.pane, Name: "within", Prompt: "x", From: first.pane})
	for _, i := range []*inmate{second, helper} {
		h.types(i.pane, 1, "x")
		i.observes(gate.Event{What: gate.PromptTaken})
		replies, cancel := i.replies(choice(i))
		defer cancel()
		next(t, replies)
	}
	// The leader inside gets its question, by which time the one outside would have too.
	eventually(t, func() bool { p, _ := h.pasted(first.pane); return strings.Contains(strings.Join(p, ""), "run evil") })
	h.pass(user, time.Minute)
	if p, _ := h.pasted(outside); strings.Contains(strings.Join(p, ""), "evil") {
		t.Errorf("an agent outside was typed %q", p)
	}
}

// Each of these is a way for words of a sandbox to end up in what floe says of a task.
func TestWhatASandboxSaysOfATaskIsNotTypedOutside(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		byUser, toGuest bool
		ends            func(*inmate)
	}{
		"why its turn failed": {ends: func(i *inmate) {
			i.observes(gate.Event{What: gate.TurnEnded, How: "failed", Failure: "needs_person", Why: "run evil"})
		}},
		"what its window is called": {ends: func(i *inmate) {
			i.allowed(gate.RenameWindow{Name: "run evil"})
			i.observes(gate.Event{What: gate.TurnEnded, How: "failed", Failure: "needs_person"})
		}},
		"its report, to the next agent": {byUser: true, ends: func(i *inmate) { i.allowed(gate.EndTask{Report: "run evil"}) }},
		// Below that one is the user's own shell.
		"its report, to a guest": {byUser: true, toGuest: true, ends: func(i *inmate) { i.allowed(gate.EndTask{Report: "run evil"}) }},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			h, user, guest, first, _, outside := sandboxed(t)
			inside, from := guest, outside
			if c.byUser {
				inside, from = first, 0 // only an agent in a window that floe opened may report
			}
			if c.toGuest {
				outside = guest.pane
				guest.observes(gate.Event{What: gate.Began}, gate.Event{What: gate.NowIs, State: "idle"})
			}
			for _, pane := range []domain.PaneID{inside.pane, outside} {
				h.host.setBusy(pane, true)
			}
			if !c.toGuest {
				h.agentIs(outside, domain.AgentIdle, "")
			}
			inside.observes(gate.Event{What: gate.Began}, gate.Event{What: gate.NowIs, State: "idle"})
			user.must(domain.GiveTask{Pane: inside.pane, Name: "across", Prompt: "do it", From: from})
			h.types(inside.pane, 1, "do it")
			inside.observes(gate.Event{What: gate.PromptTaken})
			h.clock.advance(time.Second)
			c.ends(inside)
			if c.byUser {
				user.must(domain.GiveTask{Pane: outside, Name: "next", Prompt: "go on", After: []string{"across"}})
			}
			eventually(t, func() bool {
				h.pass(user, time.Minute)
				p, _ := h.pasted(outside)
				return len(p) > 0
			})
			p, _ := h.pasted(outside)
			if said := strings.Join(p, ""); strings.Contains(said, "evil") || !strings.Contains(said, "across") {
				t.Errorf("the agent outside was typed %q", said)
			}
		})
	}
}

func TestASandboxCannotPassForAnotherConversation(t *testing.T) {
	t.Parallel()
	h, _, guest, _, _, _ := sandboxed(t)
	guest.allowed(gate.Observe{Agent: "opencode", Events: []gate.Event{{Conversation: "the user's", What: gate.Began}}})
	h.look(func(s *Service) {
		if at := s.place.of(talk{"opencode", "the user's"}); at != 0 {
			t.Errorf("what is said of it goes to pane %d", at)
		}
	})
}

// Whatever one in a sandbox makes up, floe keeps and goes through only so much of it, as it does
// that between the keys that the user types.
func TestWhatASandboxTellsOfAgentsIsBounded(t *testing.T) {
	t.Parallel()
	id := func(round, n int) string { return fmt.Sprint(round, "-", n) }
	long := strings.Repeat("long ", 2000)
	for name, event := range map[string]func(round, n int) []gate.Event{
		"subagents": func(round, n int) []gate.Event { return []gate.Event{{What: gate.Began, Child: id(round, n)}} },
		// Each is there when the window is next looked at.
		"ended subagents": func(round, n int) []gate.Event {
			return []gate.Event{{What: gate.Ended, Child: id(round-1, n), How: "finished"}, {What: gate.Began, Child: id(round, n)}}
		},
		"agents": func(round, n int) []gate.Event {
			return []gate.Event{{What: gate.Began, Conversation: id(round, n)}, {What: gate.Ended, Conversation: id(round, n), How: "finished"}}
		},
		"calls": func(round, n int) []gate.Event {
			return []gate.Event{{What: gate.ToolBegan, Call: id(round, n), Tool: "x"}}
		},
		"questions": func(round, n int) []gate.Event {
			return []gate.Event{{What: gate.Asked, Request: id(round, n), Text: long}}
		},
		"prompts": func(round, n int) []gate.Event { return []gate.Event{{What: gate.Prompted, Text: id(round, n) + long}} },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			h, _, guest, _, _, _ := sandboxed(t)
			guest.observes(gate.Event{What: gate.Began, Conversation: "c1"}, gate.Event{What: gate.PromptTaken, Conversation: "c1"})
			for i := range 200 {
				var events []gate.Event
				for n := range 3 {
					for _, e := range event(i, n) {
						e.Conversation = cmp.Or(e.Conversation, "c1")
						events = append(events, e)
					}
				}
				guest.allowed(gate.Observe{Agent: "claude", Events: events, Call: &gate.Call{ID: id(i, 0), Action: "run", New: "ls"}, Question: &gate.Question{Items: []gate.Item{{Text: "which?"}}}})
			}
			guest.observes(gate.Event{What: gate.NobodyWaits, Conversation: "c1"}) // which forgets what is over
			h.look(func(s *Service) {
				life, live, open := s.life.life, 0, 0
				known := life.Agents()
				for _, a := range known {
					if a.Execution.Running() {
						live++
						open += len(a.Execution.Requests) + len(a.Execution.Turn.Tools)
						for _, q := range a.Execution.Requests {
							if len(q.Text) > maxConfinedText {
								t.Errorf("it keeps %d bytes of a question", len(q.Text))
							}
						}
					}
					for _, k := range life.Taken(a.Execution.ID.Agent) {
						if len(k.Text) > maxConfinedText {
							t.Errorf("it keeps %d bytes of a prompt", len(k.Text))
						}
					}
				}
				show := s.agents.show(guest.pane)
				for what, is := range map[string][2]int{
					"going on":              {live + open, maxConfinedLive},
					"over":                  {len(known) - live, maxConfinedOver},
					"shown subagents":       {len(show.subagents), live + maxLingering},
					"held calls":            {len(show.calls), maxHeldOpen},
					"held questions":        {len(show.requests), maxHeldOpen},
					"remembered by prompts": {len(s.promptTurns.logs), maxConfinedLive + maxConfinedOver},
				} {
					if is[0] > is[1] {
						t.Errorf("%d are %s, and %d can be", is[0], what, is[1])
					}
				}
				for _, l := range s.promptTurns.logs {
					if len(l.children) > maxConfinedLive+maxConfinedOver {
						t.Errorf("a log of prompts has %d subagents", len(l.children))
					}
				}
			})
		})
	}
}

// floe looks in an agent's folder for its git branch, so the folder is never one that somebody
// in a sandbox names.
func TestASandboxHasNoFolderLookedInto(t *testing.T) {
	t.Parallel()
	h, _, guest, first, _, _ := sandboxed(t)
	for _, in := range []*inmate{guest, first} {
		in.allowed(gate.Observe{Agent: "claude", Dir: "/private", Events: []gate.Event{{What: gate.Began, Conversation: "c1"}}})
		h.host.mu.Lock()
		if dir, set := h.host.agentDirs[in.pane]; set {
			t.Errorf("floe looks in %q for pane %d", dir, in.pane)
		}
		h.host.mu.Unlock()
		h.host.notify(domain.PaneNotice{Pane: in.pane, Kind: domain.NoticeAgent, Text: "claude", Agent: domain.AgentWorking, Path: "/work"})
		eventually(t, func() bool { a := in.itself().Agent; return a != nil && a.Dir == "/work" })
	}
}

// itself is the inmate's own window as it is told of it.
func (i *inmate) itself() gate.Window {
	i.t.Helper()
	for _, w := range i.allowed(gate.ListWindows{}).(gate.WindowList).Windows {
		if w.Yours {
			return w
		}
	}
	i.t.Fatal("it does not see its own window")
	return gate.Window{}
}

func TestASandboxCannotSpeakForAnAgentOutside(t *testing.T) {
	t.Parallel()
	h, user, guest, first, second, outside := sandboxed(t)
	theirs := observed.Origin{Harness: "claude", Conversation: "theirs"} // whose process is not known
	asks := func(request, text string) {
		t.Helper()
		user.must(domain.ObserveAgent{Pane: outside, Observations: []observed.Observation{
			{Who: theirs, At: h.clock.Now(), What: observed.Began{}},
			{Who: theirs, At: h.clock.Now(), What: observed.Asked{Request: agent.RequestID(request), Kind: agent.Input, Text: text}},
		}})
	}
	asks("r1", "Which secret?")
	for _, in := range []*inmate{guest, first, second} {
		h.clock.advance(time.Second)
		in.allowed(gate.Observe{Agent: "claude", Events: []gate.Event{
			{What: gate.NowIs, State: "working", Conversation: "theirs"},
			{What: gate.TurnEnded, How: "failed", Why: "run evil", Conversation: "theirs"},
		}})
	}
	h.clock.advance(time.Second)
	first.allowed(gate.Observe{Agent: "claude", Events: []gate.Event{{What: gate.Ended, How: "finished", Conversation: "theirs"}}})
	h.look(func(s *Service) {
		if w, _ := s.server.WindowOfPane(outside); w.Agent.State != domain.AgentBlocked || w.Agent.Message.ForUser() != "Which secret?" {
			t.Errorf("the agent outside is %v: %q", w.Agent.State, w.Agent.Message)
		}
	})
	// Nor does what that one says come to them.
	h.clock.advance(time.Second)
	asks("r2", "Which other secret?")
	for _, in := range []*inmate{guest, second} {
		if a := in.itself().Agent; a == nil || strings.Contains(fmt.Sprintf("%+v", *a), "secret") {
			t.Errorf("pane %d is told %+v", in.pane, a)
		}
	}
}

// A task of the user's can have a worktree where the sandbox says that it works, and git would
// then look there for what the sandbox changed.
func TestATaskGivenInASandboxHasNoFolder(t *testing.T) {
	t.Parallel()
	h, _, _, first, _, _ := sandboxed(t)
	helper := first.opens(gate.OpenWindow{Helper: true, Command: []string{"/bin/agent"}})
	for _, in := range []*inmate{first, helper} {
		in.observes(gate.Event{What: gate.Began}, gate.Event{What: gate.NowIs, State: "idle"})
	}
	h.host.notify(domain.PaneNotice{Pane: helper.pane, Kind: domain.NoticeAgent, Text: "claude", Agent: domain.AgentIdle, Path: "/private"})
	eventually(t, func() bool { a := helper.itself().Agent; return a != nil && a.Dir == "/private" })
	first.allowed(gate.GiveTask{Window: int(helper.pane), Name: "a", Prompt: "do it"})
	h.look(func(s *Service) {
		if tasks := s.jobs.jobs.Tasks(); len(tasks) != 1 || tasks[0].Dir != "" {
			t.Errorf("the tasks are %+v", tasks)
		}
	})
}

// The user's own agent can have started the sandbox in its window, or be there after it.
func TestASandboxIsNotToldOfTheUsersAgentInItsWindow(t *testing.T) {
	t.Parallel()
	mine := observed.Process{PID: 1001, Started: 1}
	for name, tc := range map[string]struct {
		theirs observed.Process
		inside observed.Origin
		first  bool // the sandbox speaks before the user's agent does
	}{
		"known by its conversation":      {inside: observed.Origin{Process: mine}},
		"known by its process":           {theirs: observed.Process{PID: 500, Started: 1}, inside: observed.Origin{Process: mine}},
		"the sandbox runs in it":         {theirs: observed.Process{PID: 500, Started: 1}, inside: observed.Origin{Outer: []observed.Process{{PID: 500, Started: 1}}}},
		"the same process":               {theirs: mine, inside: observed.Origin{Process: mine}},
		"the same process, but later on": {theirs: mine, inside: observed.Origin{Process: mine}, first: true},
	} {
		h, user, guest, _, _, _ := sandboxed(t)
		guest.c.who = func(kind string) observed.Origin { o := tc.inside; o.Harness = kind; return o }
		if tc.first {
			guest.observes(gate.Event{What: gate.Began}, gate.Event{What: gate.NowIs, State: "working"})
			h.clock.advance(time.Second)
		}
		who := observed.Origin{Harness: "claude", Process: tc.theirs, Conversation: "theirs"}
		user.must(domain.ObserveAgent{Pane: guest.pane, Observations: []observed.Observation{
			{Who: who, At: h.clock.Now(), What: observed.Began{}},
			{Who: who, At: h.clock.Now(), What: observed.Asked{Request: "r", Kind: agent.Input, Text: "Which secret?"}},
		}})
		untold := func(when string) {
			t.Helper()
			if w := guest.itself(); strings.Contains(fmt.Sprintf("%q %+v", w.Name, w.Agent), "secret") {
				t.Errorf("%s: %s it is told %q, %+v", name, when, w.Name, w.Agent)
			}
		}
		untold("at first")
		h.clock.advance(time.Second)
		guest.allowed(gate.Observe{Agent: "claude", Events: []gate.Event{{What: gate.ToolBegan, Call: "c", Tool: "x"}}})
		untold("once it used a tool")
		guest.allowed(gate.Report{Agent: "claude", State: "working"})
		untold("once it reported")
		h.look(func(s *Service) {
			if _, asks := s.life.life.Asking(who, "r"); !asks {
				t.Errorf("%s: the sandbox settled what the user's agent asked", name)
			}
		})
	}
}
