package service

import (
	"context"
	"errors"
	"maps"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/thomassbooth/floe/internal/agent"
	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/observed"
	"github.com/thomassbooth/floe/internal/queue"
)

var errNotTaken = errors.New("the new floe cannot take over")

// handOver runs pass within the service, and returns what is handed over.
func (h *harness) handOver(pass func(endWork func()) error) (domain.Handover, error) {
	h.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var got domain.Handover
	err := h.svc.HandOver(ctx, func(over domain.Handover, endWork func()) error {
		got = over
		return pass(endWork)
	})
	return got, err
}

func TestTheNextServerGoesOnWithTheSamePanes(t *testing.T) {
	t.Parallel()
	conversation := domain.Conversation{Kind: "claude", ID: "c1"}
	window := func(id domain.WindowID, c domain.Conversation) domain.SavedWindow {
		return domain.SavedWindow{ID: id, Frame: domain.Rect{X: int(id) * 5, Y: 2, W: 30, H: 10}, Conversation: c}
	}
	area := domain.Rect{W: 80, H: 24}
	h := startWith(t, newFakeHost(), Options{Store: &fakeStore{loaded: []domain.SavedSession{
		{Name: "used last", Area: area, Windows: []domain.SavedWindow{window(1, domain.Conversation{}), window(2, conversation)}},
		{Name: "other", Area: area, Windows: []domain.SavedWindow{window(1, domain.Conversation{})}},
	}}})
	c := h.connect()
	c.apply(domain.AttachSession{Name: "used last"})
	before := c.layoutUntil(func(s domain.Snapshot) bool { return len(s.Windows) == 2 })
	// A pane that has closed since: its number is not to be given again.
	c.apply(domain.NewWindow{})
	c.layoutUntil(func(s domain.Snapshot) bool { return len(s.Windows) == 3 })
	h.host.Kill(4)
	c.layoutUntil(func(s domain.Snapshot) bool { return len(s.Windows) == 2 })
	over, _ := h.handOver(func(func()) error { return errNotTaken })
	if over.LastPane != 4 || len(over.Panes) != 3 {
		t.Fatalf("handed over %+v", over)
	}

	if err := CanTakeOver(over); err != nil {
		t.Fatal(err)
	}
	next := startWith(t, newFakeHost(), Options{From: &over, Store: &fakeStore{loadErr: errors.New("it is not to be read")}})
	d := next.connect()
	d.apply(domain.SetArea{Size: area.Size()})
	d.apply(domain.AttachSession{})
	after := d.layoutUntil(func(s domain.Snapshot) bool { return len(s.Windows) == 2 })
	if after.Name != "used last" {
		t.Errorf("it shows %q", after.Name)
	}
	for i, w := range after.Windows {
		if was := before.Windows[i]; w.ID != was.ID || w.Pane != was.Pane || w.Frame != was.Frame {
			t.Errorf("window %+v was %+v", w, was)
		}
		if next.host.size(w.Pane) != w.Content.Size() {
			t.Errorf("pane %d is %+v in a window of %+v", w.Pane, next.host.size(w.Pane), w.Content)
		}
	}
	next.host.mu.Lock()
	if len(next.host.programs)+len(next.host.resumed) != 0 {
		t.Errorf("it started %v and brought back %v", next.host.programs, next.host.resumed)
	}
	next.host.mu.Unlock()
	d.apply(domain.NewWindow{})
	snap := d.layoutUntil(func(s domain.Snapshot) bool { return len(s.Windows) == 3 })
	if !slices.ContainsFunc(snap.Windows, func(w domain.WindowView) bool { return w.Pane == 5 }) {
		t.Errorf("the new window has none of the numbers that were free: %+v", snap.Windows)
	}
}

// What ends between the two servers has nobody to tell of it.
func TestTheNextServerClosesWindowsWhoseProgramsAreGone(t *testing.T) {
	t.Parallel()
	saved := domain.SavedSession{Name: "work", Area: domain.Rect{W: 80, H: 24}, Windows: []domain.SavedWindow{
		{ID: 1, Pane: 1, Frame: domain.Rect{W: 30, H: 10}}, {ID: 2, Pane: 2, Frame: domain.Rect{W: 30, H: 10}},
	}}
	orders := map[string]domain.HeldSession{"work": {Focused: []domain.WindowID{1, 2}, LastWindow: 2, LastPage: 1}}
	stray := domain.HeldPane{ID: 3, State: []byte("5x5")}
	h := startWith(t, newFakeHost(), Options{From: &domain.Handover{
		Sessions: []domain.SavedSession{saved}, Orders: orders, LastPane: 3, Panes: []domain.HeldPane{{ID: 2, State: []byte("28x8")}, stray},
	}})
	c := h.connect()
	c.apply(domain.AttachSession{})
	if s := c.layoutUntil(func(domain.Snapshot) bool { return true }); len(s.Windows) != 1 || s.Windows[0].Pane != 2 {
		t.Errorf("it shows %+v", s.Windows)
	}
	if h.host.running(3) {
		t.Error("a program that has no window runs on")
	}

	// With the last window gone there is nothing left to serve.
	h = startWith(t, newFakeHost(), Options{From: &domain.Handover{Sessions: []domain.SavedSession{saved}, Orders: orders, LastPane: 2}})
	if err := h.stopped(); err != nil {
		t.Error(err)
	}
}

func TestAServerThatIsNotReplacedGoesOn(t *testing.T) {
	t.Parallel()
	store := &fakeStore{}
	h := startWith(t, newFakeHost(), Options{Store: store})
	c := h.open()
	h.host.mu.Lock()
	h.host.stuck = errors.New("a program is still starting")
	h.host.mu.Unlock()
	if _, err := h.handOver(func(func()) error { t.Error("it got nothing to pass"); return nil }); err == nil {
		t.Error("it was handed over")
	}
	h.host.mu.Lock()
	h.host.stuck = nil
	h.host.mu.Unlock()
	if _, err := h.handOver(func(func()) error {
		if _, saves := store.last(); saves != 2 {
			t.Errorf("it was saved %d times in two tries", saves)
		}
		return errNotTaken
	}); !errors.Is(err, errNotTaken) {
		t.Errorf("got %v", err)
	}
	h.host.mu.Lock()
	held := h.host.held
	h.host.mu.Unlock()
	if held {
		t.Error("the panes were not taken back")
	}
	c.apply(domain.NewWindow{})
	c.layoutUntil(func(s domain.Snapshot) bool { return len(s.Windows) == 2 })
	eventually(t, func() bool { saved, _ := store.last(); return len(saved[0].Windows) == 2 })
}

func TestAnInterruptedCheckRunsAgain(t *testing.T) {
	t.Parallel()
	h, c, checks, pane := checkedJob(t, nil)
	c.must(domain.EndTask{From: pane, State: domain.TaskDone, Report: "GET /export"})
	first, _ := checks.nth(t, 1)
	if _, err := h.handOver(func(endWork func()) error { endWork(); return errNotTaken }); !errors.Is(err, errNotTaken) {
		t.Fatal(err)
	}
	if again, _ := checks.nth(t, 2); again.Command != first.Command || checks.interrupted != 1 {
		t.Errorf("%+v runs after %+v", again, first)
	}
}

// next has another server go on with the same programs.
func (h *harness) next(o Options) (*harness, *testClient) {
	h.t.Helper()
	over, _ := h.handOver(func(func()) error { return errNotTaken })
	if err := CanTakeOver(over); err != nil {
		h.t.Fatal(err)
	}
	host := newFakeHost()
	h.host.mu.Lock()
	host.programs, host.busy, host.pastes = maps.Clone(h.host.programs), maps.Clone(h.host.busy), maps.Clone(h.host.pastes)
	h.host.mu.Unlock()
	next := &harness{t: h.t, host: host, clock: h.clock, errc: make(chan error, 1), agents: h.agents, pids: h.pids}
	o.Title, o.Now, o.After, o.Roll, o.From = "sh", h.clock.Now, h.clock.After, func() float64 { return 0 }, &over
	next.svc = New(host, o)
	go func() { next.errc <- next.svc.Run(h.t.Context()) }()
	for _, a := range next.agents {
		a.h, a.c = next, next.connect()
	}
	return next, next.connect()
}

func TestTheNextServerShowsEveryAgentAsItWas(t *testing.T) {
	t.Parallel()
	for name, is := range map[string]func(h *harness, a *paneAgent){
		"at rest": func(h *harness, a *paneAgent) { a.is(domain.AgentIdle, "") },
		"at work": func(h *harness, a *paneAgent) {
			a.says(observed.PromptTaken{}, observed.Prompted{Text: "fix it"})
		},
		"at work with a subagent": func(h *harness, a *paneAgent) {
			a.says(observed.PromptTaken{}, observed.ChildAnnounced{Details: observed.Details{Call: "x", Kind: "critic", About: "Looking"}})
			a.child("k").says(observed.Began{Kind: "critic"})
			a.child("done").says(observed.Began{Kind: "critic"}, observed.Ended{Reason: agent.Finished})
		},
		"failed": func(h *harness, a *paneAgent) {
			a.says(observed.PromptTaken{}, observed.TurnEnded{How: agent.Failed, Why: "overloaded", Kind: agent.Passing})
		},
		"asking": func(h *harness, a *paneAgent) {
			a.says(observed.PromptTaken{})
			h.asks(a.pane, "r", agent.Input, pickOne("Which format?"))
		},
		"only seen on its screen": func(h *harness, a *paneAgent) {
			h.host.notify(domain.PaneNotice{
				Pane: 1, Kind: domain.NoticeAgent, Text: "robot", Agent: domain.AgentQuiet, Branch: "main", Path: "/src",
				Process: a.who.Process,
			})
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			h := start(t, newFakeHost())
			c := h.open()
			h.host.setBusy(1, true)
			h.agents[1] = h.agentIn(1, "c1")
			is(h, h.agents[1])
			before := c.agentUntil(1, func(a domain.Agent) bool { return a.State != domain.AgentNone })
			next, d := h.next(Options{})
			if after := d.agentIn(1); !reflect.DeepEqual(after, before) {
				t.Errorf("it shows\n%+v\nand was\n%+v", after, before)
			}
			// Nothing comes of time alone.
			next.pass(d, 5*time.Second)
			if after := d.agentIn(1); after.State != before.State {
				t.Errorf("it is %v after a while, and was %v", after.State, before.State)
			}
		})
	}
}

// Its hook found no server, so only its screen tells.
func TestAnAgentThatEndedItsTurnDuringAnUpgradeComesToRest(t *testing.T) {
	t.Parallel()
	h := start(t, newFakeHost())
	viewer := h.open()
	h.host.setBusy(1, true)
	h.works(1)
	h.agents[1].says(observed.TurnEnded{How: agent.Completed}) // as it always tells
	h.works(1)
	h.seeAgent(1, domain.AgentWorking, true)
	viewer.stateAfter(h, 1, "seen")
	next, c := h.next(Options{})
	next.seeAgent(1, domain.AgentIdle, false)
	eventually(t, func() bool { next.pass(c, time.Second); return c.agentIn(1).State == domain.AgentIdle })
}

func TestTheProcessesOfAgentsAreWatchedByTheNextServer(t *testing.T) {
	t.Parallel()
	h := startWatched(t, &fakeProcesses{over: queue.New[observed.Process]()})
	h.open()
	h.host.setBusy(1, true)
	h.works(1)
	processes := &fakeProcesses{over: queue.New[observed.Process]()}
	next, c := h.next(Options{Processes: processes})
	who := next.agents[1].who.Process
	c.must(domain.ListSessions{})
	if got := processes.watches(); !slices.Equal(got, []observed.Process{who}) {
		t.Fatalf("it watches %v", got)
	}
	processes.over.Push(who)
	c.agentUntil(1, func(a domain.Agent) bool { return a.State == domain.AgentNone })
}

// Whoever passes an answer on has to find the next server first.
func TestAQuestionFromBeforeAnUpgradeIsAnswered(t *testing.T) {
	t.Parallel()
	h := start(t, newFakeHost())
	h.open()
	h.host.setBusy(1, true)
	h.works(1)
	who := h.agents[1].who
	h.clock.advance(time.Millisecond)
	asked := domain.ObserveAgent{Pane: 1, Question: pickOne("Which format?"), Observations: []observed.Observation{
		{Who: observed.Origin{Harness: who.Harness, Window: who.Window, Conversation: who.Conversation}, At: h.clock.Now(), What: observed.Began{}},
		{Who: who, At: h.clock.Now(), What: observed.Asked{Request: "r", Kind: agent.Input, Text: "Which format?"}},
	}}
	h.agents[1].c.must(asked)
	next, c := h.next(Options{})
	id := c.agentIn(1).Question.ForUser().ID
	answer := domain.AnswerAgent{Pane: 1, Question: id, Answers: []domain.Answer{{Picks: []int{1}}}}
	reply := c.c.Request(answer)
	c.must(domain.ListSessions{}) // which has it be waited for
	next.clock.advance(time.Second)
	next.agents[1].c.must(asked) // as its stream says it again, word for word
	if got := c.agentIn(1).Question.ForUser().ID; got != id {
		t.Errorf("the question is %s now, and was %s", got, id)
	}
	hears := next.agents[1].c
	var pass domain.PassAnswer
	for pass.ID == "" {
		pass, _ = hears.next().(domain.PassAnswer)
	}
	hears.must(domain.AnswerPassed{ID: pass.ID, How: domain.AnswerAccepted})
	if r := result(t, reply); r.Err != nil || pass.Request != "r" {
		t.Errorf("%+v was passed on: %v", pass, r.Err)
	}
	c.agentUntil(1, func(a domain.Agent) bool { return a.State == domain.AgentWorking })
}

// The agent may read that key only after the upgrade, and the next one would then allow
// what nobody was shown.
func TestNoAnswerFollowsAKeyFromBeforeAnUpgradeThatMayBeUnread(t *testing.T) {
	t.Parallel()
	a, q := asks(t)
	a.agents[1] = a.agent
	a.press()
	a.clock.advance(answerStep)
	next, c := a.next(Options{})
	next.host.show(1, touchDialog())
	reply := c.c.Request(domain.AnswerAgent{Pane: 1, Question: q.ID, Answers: []domain.Answer{{Picks: []int{1}}}})
	c.must(domain.ListSessions{})
	next.clock.advance(answerSettle)
	if r := result(t, reply); !errors.Is(r.Err, errKeyUnread) {
		t.Errorf("got %v", r.Err)
	}
	if got := next.host.typed(1); got != "" {
		t.Errorf("it typed %q", got)
	}
}

func TestAQuestionThatNobodyCanPassAnAnswerToIsLeftToItsWindow(t *testing.T) {
	t.Parallel()
	h := start(t, newFakeHost())
	h.open()
	h.host.setBusy(1, true)
	h.works(1)
	h.asks(1, "r", agent.Input, pickOne("Which format?"))
	next, c := h.next(Options{})
	next.pass(c, sayAgain)
	if a := c.agentIn(1); a.State != domain.AgentBlocked || a.Question.Any() {
		t.Errorf("it shows %+v", a)
	}
}

// The programs of a job's checks need what whoever applied it had.
func TestACheckThatAnUpgradeCutOffRunsAgainAsBefore(t *testing.T) {
	t.Parallel()
	h, c, checks, pane := checkedJob(t, nil)
	c.must(domain.EndTask{From: pane, State: domain.TaskDone, Report: "GET /export"})
	first, env := checks.nth(t, 1)
	again := newFakeChecks()
	_, d := h.next(Options{Checks: again})
	if got, with := again.nth(t, 1); got.Command != first.Command || got.Dir != first.Dir || !slices.Equal(with, env) {
		t.Errorf("%+v runs with %q after %+v with %q", got, with, first, env)
	}
	if task := d.task("api"); task.State != domain.TaskChecking || task.Report.ForUser() != "GET /export" {
		t.Errorf("the task is %+v", task)
	}
}

func TestATaskGoesOnOverAnUpgradeAndIsNotGivenTwice(t *testing.T) {
	t.Parallel()
	h, _ := atWork(t)
	next, c := h.next(Options{})
	next.pass(c, time.Minute)
	if task := c.task("api"); task.State != domain.TaskWorking || task.Recovery != domain.NoRecovery {
		t.Errorf("the task is %+v", task)
	}
	if typed, _ := next.pasted(2); len(typed) != 1 {
		t.Errorf("its agent was typed %q", typed)
	}
	c.must(domain.EndTask{From: 2, State: domain.TaskDone, Report: "GET /x"})
	next.rests(2)
	next.types(1, 1, "> GET /x")
}

func TestAnUpgradeWaitsUntilAPromptIsTyped(t *testing.T) {
	t.Parallel()
	h, c := crew(t)
	h.host.setDeaf(2, true)
	prompted := c.c.Request(domain.PromptAgent{Pane: 2, Text: "build it"})
	c.must(domain.ListJobs{})
	over := make(chan error, 1)
	go func() {
		over <- h.svc.HandOver(t.Context(), func(domain.Handover, func()) error {
			if p, _ := h.pasted(2); len(p) != 1 {
				t.Errorf("it is handed over with %q typed", p)
			}
			return errNotTaken
		})
	}()
	h.host.setDeaf(2, false)
	if err := <-over; !errors.Is(err, errNotTaken) {
		t.Error(err)
	}
	if r := result(t, prompted); r.Err != nil {
		t.Error(r.Err)
	}
}

// Floe would send along what someone is still writing.
func TestTheNextServerTypesNothingIntoADraft(t *testing.T) {
	t.Parallel()
	h, c := crew(t)
	person := h.open() // whose focus is on the window opened last
	h.clock.advance(time.Second)
	person.apply(domain.SendKey{Key: domain.Key{Code: 'x', Text: "x"}})
	c.must(domain.ListJobs{})
	next, d := h.next(Options{})
	d.must(domain.GiveTask{Pane: 2, Name: "api", Prompt: "build it", From: 1})
	next.pass(d, time.Minute)
	if typed, _ := next.pasted(2); len(typed) != 0 {
		t.Errorf("it typed %q into a draft", typed)
	}
}

func TestAServerThatHasEndedIsNotHandedOver(t *testing.T) {
	t.Parallel()
	h := start(t, newFakeHost())
	h.open()
	h.cancel()
	_ = h.stopped()
	if _, err := h.handOver(func(func()) error { return nil }); !errors.Is(err, errStopped) {
		t.Errorf("got %v", err)
	}
}
