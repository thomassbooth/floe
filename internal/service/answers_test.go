package service

import (
	"strings"
	"testing"

	"github.com/thomassbooth/floe/internal/agent"
	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/observed"
)

func touchCall(id string) *domain.ToolCall {
	return &domain.ToolCall{ID: id, Action: domain.CallRun, Dir: "/tmp", New: "touch a"}
}

func touchDialog() *domain.Dialog {
	return &domain.Dialog{Action: domain.CallRun, Text: "touch a\nProceed?", New: "touch a", Cursor: 1, Rows: []domain.DialogRow{
		{Number: 1, Text: "Yes"}, {Number: 2, Text: "No"},
	}}
}

type asker struct {
	*harness
	viewer, script *testClient
	agent          *paneAgent
}

// asks starts a service whose pane 1 asks to run a command.
func asks(t *testing.T) (*asker, *domain.Question) {
	h := start(t, newFakeHost())
	a := &asker{harness: h, viewer: twoWindows(h), script: h.connect(), agent: h.agentIn(1, "c")}
	h.host.setBusy(1, true)
	a.agent.says(observed.PromptTaken{})
	a.agent.calls(touchCall("c1"))
	return a, a.ask(touchDialog())
}

func (a *asker) see(d *domain.Dialog, st domain.AgentState) {
	a.host.show(1, d)
	a.host.notify(domain.PaneNotice{Pane: 1, Kind: domain.NoticeAgent, Text: "claude", Agent: st, Sure: true, Dialog: d})
}

func (a *asker) ask(d *domain.Dialog) *domain.Question {
	a.t.Helper()
	a.see(nil, domain.AgentWorking)
	agentOf(a.t, a.viewer, 1, func(ag domain.Agent) bool { return ag.State == domain.AgentWorking })
	a.see(d, domain.AgentBlocked)
	return agentOf(a.t, a.viewer, 1, func(ag domain.Agent) bool { return ag.State == domain.AgentBlocked }).Question.ForUser()
}

func (a *asker) answer(id string, picks ...int) <-chan domain.Result {
	return a.script.c.Request(domain.AnswerAgent{Pane: 1, Question: id, Answers: []domain.Answer{{Picks: picks}}})
}

// sync waits until the service has handled what came before.
func (a *asker) sync() {
	a.t.Helper()
	result(a.t, a.script.c.Request(domain.ListWindows{}))
}

func (a *asker) refused(reply <-chan domain.Result, says string) {
	a.t.Helper()
	if r := result(a.t, reply); r.Err == nil || !strings.Contains(r.Err.Error(), says) {
		a.t.Fatalf("got %v, want an error saying %q", r.Err, says)
	}
}

func TestAnAnswerIsTypedOnceTheDialogHasSettled(t *testing.T) {
	t.Parallel()
	a, q := asks(t)
	if q == nil || q.Kind != domain.QuestionPermission {
		t.Fatalf("question = %+v", q)
	}
	reply := a.answer(q.ID, 2)
	a.sync()
	if got := a.host.typed(1); got != "" {
		t.Fatalf("typed %q before the dialog settled", got)
	}
	a.refused(a.answer(q.ID, 1), "already")

	a.clock.advance(answerSettle)
	eventually(t, func() bool { return a.host.typed(1) == "2" })
	select {
	case r := <-reply:
		t.Fatalf("answered before the dialog went: %+v", r)
	default:
	}
	a.see(nil, domain.AgentWorking)
	if r := result(t, reply); r.Err != nil {
		t.Fatal(r.Err)
	}
	agentOf(t, a.viewer, 1, func(ag domain.Agent) bool { return !ag.Question.Any() })
}

func TestAnAnswerIsDroppedWhenTheScreenOrTheAgentMovesOn(t *testing.T) {
	t.Parallel()
	other := touchDialog()
	other.Text, other.New = "rm a\nProceed?", "rm a"
	for name, tc := range map[string]struct {
		change func(*asker)
		says   string
	}{
		"another dialog": {func(a *asker) { a.host.show(1, other) }, "does not show"},
		"no dialog":      {func(a *asker) { a.host.show(1, nil) }, "does not show"},
		"the call ended": {func(a *asker) {
			a.agent.says(observed.ToolEnded{Call: "c1"})
		}, "no longer asks"},
		"at the shell": {func(a *asker) { a.host.setBusy(1, false) }, "shell is at its prompt"},
		"typing": {func(a *asker) {
			a.script.apply(domain.Scripted{Pane: 1, Command: domain.SendKeys{Keys: []domain.Key{{Code: domain.KeyDown}}}})
			a.sync()
		}, "someone is typing"},
	} {
		t.Run(name, func(t *testing.T) {
			a, q := asks(t)
			reply := a.answer(q.ID, 1)
			a.sync()
			tc.change(a)
			a.sync()
			a.clock.advance(answerStart)
			a.refused(reply, tc.says)
			if got := a.host.typed(1); strings.Contains(got, "1") {
				t.Fatalf("typed %q", got)
			}
		})
	}
}

func TestAnAnswerTheAgentIgnoresFails(t *testing.T) {
	t.Parallel()
	a, q := asks(t)
	reply := a.answer(q.ID, 1)
	a.sync()
	a.clock.advance(answerSettle)
	eventually(t, func() bool { return a.host.typed(1) == "1" })
	a.clock.advance(answerStep)
	a.refused(reply, "still shows the question")
	if got := a.host.typed(1); got != "1" {
		t.Fatalf("typed %q, want the answer once", got)
	}
}

// An agent that hangs reads all keys once it goes on, and the second would allow
// what it asks next.
func TestNoAnswerFollowsAKeyThatMayBeUnread(t *testing.T) {
	t.Parallel()
	again := func(a *asker, q *domain.Question) <-chan domain.Result {
		a.clock.advance(answerStep)
		reply := a.answer(q.ID, 1)
		a.sync()
		a.clock.advance(answerSettle)
		return reply
	}
	ignored := func(a *asker, q *domain.Question) {
		reply := again(a, q)
		eventually(a.t, func() bool { return a.host.typed(1) == "1" })
		a.clock.advance(answerStep)
		a.refused(reply, "in its window")
	}
	described := touchDialog()
	described.Text = "What it is for\ntouch a\nProceed?"
	resized := touchDialog()
	resized.Text = "What it\nis for\ntouch a\nProceed?"
	cut := touchDialog()
	cut.Text = "What it is\ntouch a\nProceed?"
	moved := touchDialog()
	moved.Text, moved.Cursor = described.Text, 2
	for name, tc := range map[string]struct {
		first func(*asker, *domain.Question)
		then  *domain.Dialog
		typed string // after the first key, if the second answer may be
	}{
		"floe's":                               {first: ignored},
		"floe's, in a window of new size":      {first: ignored, then: resized},
		"floe's, in a window that cuts a line": {first: ignored, then: cut},
		"someone's":                            {first: func(a *asker, _ *domain.Question) { a.press() }},
		"someone's that moved the cursor":      {first: func(a *asker, _ *domain.Question) { a.press() }, then: moved, typed: "1"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			a, _ := asks(t)
			a.see(described, domain.AgentBlocked)
			q := agentOf(t, a.viewer, 1, func(ag domain.Agent) bool {
				return ag.Question.Any() && ag.Question.ForUser().Items[0].Text == described.Text
			}).Question
			tc.first(a, q.ForUser())
			first := a.host.typed(1)
			if tc.then != nil {
				a.host.show(1, tc.then)
			}
			if tc.then == cut { // which floe takes for another question
				a.see(cut, domain.AgentBlocked)
				q = agentOf(t, a.viewer, 1, func(ag domain.Agent) bool {
					return ag.Question.Any() && ag.Question.ForUser().Items[0].Text == cut.Text
				}).Question
			}
			reply := again(a, q.ForUser())
			if tc.typed == "" {
				a.refused(reply, "earlier key")
			}
			eventually(t, func() bool { return a.host.typed(1) == first+tc.typed })
		})
	}
}

// press has someone type in the agent's window.
func (a *asker) press() {
	a.t.Helper()
	a.script.apply(domain.Scripted{Pane: 1, Command: domain.SendKeys{Keys: []domain.Key{{Code: 'x', Text: "x"}}}})
	a.sync()
}

func TestAnAnswerEndsWithItsWindow(t *testing.T) {
	t.Parallel()
	a, q := asks(t)
	reply := a.answer(q.ID, 1)
	a.sync()
	a.host.Kill(1)
	a.refused(reply, "window has closed")
}

func TestAnAnswerEndsWithTheServer(t *testing.T) {
	t.Parallel()
	a, q := asks(t)
	reply := a.answer(q.ID, 1)
	a.sync()
	a.cancel()
	a.refused(reply, "stopped")
}

func TestQuestionsOfSubagentsAreLeftOut(t *testing.T) {
	t.Parallel()
	a, q := asks(t)
	if q == nil {
		t.Fatal("no question")
	}
	sub := a.agent.child("sub")
	sub.says(observed.Began{})
	sub.calls(touchCall("c2"))
	agentOf(t, a.viewer, 1, func(ag domain.Agent) bool { return ag.State == domain.AgentBlocked && !ag.Question.Any() })
	// Once the subagent is through, the dialog can only be the agent's.
	sub.says(observed.Ended{Reason: agent.Finished})
	agentOf(t, a.viewer, 1, func(ag domain.Agent) bool { return ag.Question.Any() && ag.Question.ForUser().ID == q.ID })
}

func TestAChangeOfQuestionAloneReachesClients(t *testing.T) {
	t.Parallel()
	a, q := asks(t)
	a.agent.says(observed.Asked{Kind: agent.Permission, Call: "c1", Text: "Allow?"})
	a.script.agentsUntil(func(l []domain.WindowInfo) bool {
		return len(l) == 1 && l[0].Agent.Question.Any() && l[0].Agent.Message.ForUser() == "Allow?"
	})
	// The next call makes it another question.
	a.agent.calls(touchCall("c2"))
	a.script.agentsUntil(func(l []domain.WindowInfo) bool {
		ag := l[0].Agent
		return ag.State == domain.AgentBlocked && ag.Message.ForUser() == "Allow?" && ag.Question.Any() && ag.Question.ForUser().ID != q.ID
	})
	// Nor does an unread screen leave it standing.
	a.host.notify(domain.PaneNotice{Pane: 1, Kind: domain.NoticeAgent, Text: "claude", Agent: domain.AgentBlocked, Sure: true})
	a.script.agentsUntil(func(l []domain.WindowInfo) bool {
		return l[0].Agent.State == domain.AgentBlocked && !l[0].Agent.Question.Any()
	})
}

func TestAnAgentThatAsksIsBlockedWhateverItsHooksSay(t *testing.T) {
	t.Parallel()
	a, q := asks(t)
	a.agent.says(observed.NobodyWaits{})
	a.agent.calls(touchCall("c2"))
	agentOf(t, a.viewer, 1, func(ag domain.Agent) bool {
		return ag.State == domain.AgentBlocked && ag.Question.Any() && ag.Question.ForUser().ID != q.ID
	})
}

func geminiDialog() *domain.Dialog {
	return &domain.Dialog{Action: domain.CallRun, Title: "Shell", Text: "touch a\n\nAllow?", New: "touch a", Cursor: 1, Rows: []domain.DialogRow{
		{Number: 1, Text: "Allow once"}, {Number: 2, Text: "No, suggest changes (esc)"},
	}}
}

// asksAsGemini starts a service whose pane 1 runs an agent whose dialog does not
// say where a command runs, and asks about one of the calls.
func asksAsGemini(t *testing.T, calls ...*domain.ToolCall) (*asker, *domain.Question) {
	h := start(t, newFakeHost())
	a := &asker{harness: h, viewer: twoWindows(h), script: h.connect(), agent: h.agentIn(1, "c")}
	a.agent.who.Harness = "gemini"
	h.host.setBusy(1, true)
	a.agent.says(observed.PromptTaken{})
	for _, c := range calls {
		a.agent.calls(c)
	}
	d := geminiDialog()
	h.host.show(1, d)
	h.host.notify(domain.PaneNotice{Pane: 1, Kind: domain.NoticeAgent, Text: "gemini", Agent: domain.AgentBlocked, Sure: true, Dialog: d})
	return a, agentOf(t, a.viewer, 1, func(ag domain.Agent) bool { return ag.State == domain.AgentBlocked }).Question.ForUser()
}

func TestCallsThatADialogCannotTellApartAreNotAnswered(t *testing.T) {
	t.Parallel()
	elsewhere := touchCall("c2")
	elsewhere.Dir = "/srv"
	if a, q := asksAsGemini(t, touchCall("c1"), elsewhere); q != nil {
		t.Errorf("with both open it asks %+v", q)
	} else {
		a.agent.says(observed.ToolEnded{Call: "c1"})
		if q := agentOf(t, a.viewer, 1, func(ag domain.Agent) bool { return ag.Question.Any() }).Question; q.ForUser().Items[0].Dir != "/srv" {
			t.Errorf("once the first is over it asks %+v", q)
		}
	}
	if _, q := asksAsGemini(t, touchCall("c1"), touchCall("c2")); q == nil {
		t.Error("two that are the same are not asked about")
	}
}

// A dialog can make way for another that looks the same while an answer waits for
// it to settle.
func TestAnAnswerIsDroppedOnceItsDialogCouldBeAnothers(t *testing.T) {
	t.Parallel()
	a, q := asksAsGemini(t, touchCall("c1"))
	if q == nil {
		t.Fatal("no question")
	}
	reply := a.answer(q.ID, 1)
	a.sync()
	elsewhere := touchCall("c2")
	elsewhere.Dir = "/srv"
	a.agent.calls(elsewhere)
	a.clock.advance(answerSettle)
	a.sync()
	a.clock.advance(answerStart)
	a.refused(reply, "does not show")
	if got := a.host.typed(1); got != "" {
		t.Fatalf("typed %q", got)
	}
}
