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
	return agentOf(a.t, a.viewer, 1, func(ag domain.Agent) bool { return ag.State == domain.AgentBlocked }).Question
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
	agentOf(t, a.viewer, 1, func(ag domain.Agent) bool { return ag.Question == nil })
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
	agentOf(t, a.viewer, 1, func(ag domain.Agent) bool { return ag.State == domain.AgentBlocked && ag.Question == nil })
	// Once the subagent is through, the dialog can only be the agent's.
	sub.says(observed.Ended{Reason: agent.Finished})
	agentOf(t, a.viewer, 1, func(ag domain.Agent) bool { return ag.Question != nil && ag.Question.ID == q.ID })
}

func TestAChangeOfQuestionAloneReachesClients(t *testing.T) {
	t.Parallel()
	a, q := asks(t)
	a.agent.says(observed.Asked{Kind: agent.Permission, Call: "c1", Text: "Allow?"})
	a.script.agentsUntil(func(l []domain.WindowInfo) bool {
		return len(l) == 1 && l[0].Agent.Question != nil && l[0].Agent.Message == "Allow?"
	})
	// The next call makes it another question.
	a.agent.calls(touchCall("c2"))
	a.script.agentsUntil(func(l []domain.WindowInfo) bool {
		ag := l[0].Agent
		return ag.State == domain.AgentBlocked && ag.Message == "Allow?" && ag.Question != nil && ag.Question.ID != q.ID
	})
	// Nor does an unread screen leave it standing.
	a.host.notify(domain.PaneNotice{Pane: 1, Kind: domain.NoticeAgent, Text: "claude", Agent: domain.AgentBlocked, Sure: true})
	a.script.agentsUntil(func(l []domain.WindowInfo) bool {
		return l[0].Agent.State == domain.AgentBlocked && l[0].Agent.Question == nil
	})
}

func TestAnAgentThatAsksIsBlockedWhateverItsHooksSay(t *testing.T) {
	t.Parallel()
	a, q := asks(t)
	a.agent.says(observed.NobodyWaits{})
	a.agent.calls(touchCall("c2"))
	agentOf(t, a.viewer, 1, func(ag domain.Agent) bool {
		return ag.State == domain.AgentBlocked && ag.Question != nil && ag.Question.ID != q.ID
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
	return a, agentOf(t, a.viewer, 1, func(ag domain.Agent) bool { return ag.State == domain.AgentBlocked }).Question
}

func TestCallsThatADialogCannotTellApartAreNotAnswered(t *testing.T) {
	t.Parallel()
	elsewhere := touchCall("c2")
	elsewhere.Dir = "/srv"
	if a, q := asksAsGemini(t, touchCall("c1"), elsewhere); q != nil {
		t.Errorf("with both open it asks %+v", q)
	} else {
		a.agent.says(observed.ToolEnded{Call: "c1"})
		if q := agentOf(t, a.viewer, 1, func(ag domain.Agent) bool { return ag.Question != nil }).Question; q.Items[0].Dir != "/srv" {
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
