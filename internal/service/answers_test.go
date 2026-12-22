package service

import (
	"strings"
	"testing"

	"github.com/thomassbooth/floe/internal/domain"
)

func touchCall(id string) *domain.ToolCall {
	return &domain.ToolCall{ID: id, Action: domain.CallRun, New: "touch a"}
}

func touchDialog() *domain.Dialog {
	return &domain.Dialog{Action: domain.CallRun, Text: "touch a\nProceed?", New: "touch a", Cursor: 1, Rows: []domain.DialogRow{
		{Number: 1, Text: "Yes"}, {Number: 2, Text: "No"},
	}}
}

type asker struct {
	*harness
	viewer, script *testClient
}

// asks starts a service whose pane 1 asks to run a command.
func asks(t *testing.T) (*asker, *domain.Question) {
	h := start(t, newFakeHost())
	a := &asker{harness: h, viewer: twoWindows(h), script: h.connect()}
	h.host.setBusy(1, true)
	a.report(domain.ReportAgent{State: domain.AgentWorking, Call: touchCall("c1"), Seq: 1})
	return a, a.ask(touchDialog())
}

func (a *asker) report(r domain.ReportAgent) {
	a.t.Helper()
	r.Pane, r.Kind = 1, "claude"
	if res := result(a.t, a.script.c.Request(r)); res.Err != nil {
		a.t.Fatal(res.Err)
	}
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
	other := touchDialog()
	other.Text, other.New = "rm a\nProceed?", "rm a"
	for name, tc := range map[string]struct {
		change func(*asker)
		says   string
	}{
		"another dialog": {func(a *asker) { a.host.show(1, other) }, "does not show"},
		"no dialog":      {func(a *asker) { a.host.show(1, nil) }, "does not show"},
		"the call ended": {func(a *asker) {
			a.report(domain.ReportAgent{State: domain.AgentWorking, CallEnded: "c1", Seq: 2})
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
	a, q := asks(t)
	reply := a.answer(q.ID, 1)
	a.sync()
	a.host.Kill(1)
	a.refused(reply, "window has closed")
}

func TestAnAnswerEndsWithTheServer(t *testing.T) {
	a, q := asks(t)
	reply := a.answer(q.ID, 1)
	a.sync()
	a.cancel()
	a.refused(reply, "stopped")
}

func TestQuestionsOfSubagentsAreLeftOut(t *testing.T) {
	a, q := asks(t)
	if q == nil {
		t.Fatal("no question")
	}
	task := &domain.TaskReport{ID: "sub", Kind: "Explore", State: domain.AgentWorking}
	a.report(domain.ReportAgent{Task: task, Call: touchCall("c2"), Seq: 2})
	agentOf(t, a.viewer, 1, func(ag domain.Agent) bool { return ag.State == domain.AgentBlocked && ag.Question == nil })
	// Once the subagent is through, the dialog can only be the agent's.
	task.State = domain.AgentIdle
	a.report(domain.ReportAgent{Task: task, Seq: 3})
	agentOf(t, a.viewer, 1, func(ag domain.Agent) bool { return ag.Question != nil && ag.Question.ID == q.ID })
}

func TestAChangeOfQuestionAloneReachesClients(t *testing.T) {
	a, q := asks(t)
	a.report(domain.ReportAgent{State: domain.AgentBlocked, Message: "Allow?", Seq: 2})
	a.script.agentsUntil(func(l []domain.WindowInfo) bool {
		return len(l) == 1 && l[0].Agent.Question != nil && l[0].Agent.Message == "Allow?"
	})
	// The next call makes it another question, in a report that came late.
	a.report(domain.ReportAgent{State: domain.AgentWorking, Call: touchCall("c2"), Seq: 1})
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
	a, q := asks(t)
	a.report(domain.ReportAgent{State: domain.AgentWorking, CallEnded: "made alongside", Seq: 2})
	a.report(domain.ReportAgent{State: domain.AgentWorking, Call: touchCall("c2"), Seq: 3})
	agentOf(t, a.viewer, 1, func(ag domain.Agent) bool {
		return ag.State == domain.AgentBlocked && ag.Question != nil && ag.Question.ID != q.ID
	})
}
