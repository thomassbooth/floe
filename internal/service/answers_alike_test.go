package service

import (
	"testing"

	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/observed"
)

// Two calls of an agent's own can look the same in its dialog and still differ,
// and then an answer could be to the wrong one.
func TestAQuestionThatCouldBeEitherOfTwoCallsIsLeftOut(t *testing.T) {
	t.Parallel()
	h := start(t, newFakeHost())
	viewer, kimi := twoWindows(h), h.agentIn(1, "c")
	kimi.who.Harness = "kimi"
	h.host.setBusy(1, true)
	d := &domain.Dialog{Action: domain.CallRun, Title: "Run this command?", Path: "/srv", Text: "$ make", New: "make", Cursor: 1}
	for i, label := range []string{"Approve once", "Approve for this session", "Reject", "Reject with feedback"} {
		d.Rows = append(d.Rows, domain.DialogRow{Number: i + 1, Text: label})
	}
	call := func(id, note string) *domain.ToolCall {
		return &domain.ToolCall{ID: id, Action: domain.CallRun, Dir: "/srv", New: "make", Note: note}
	}
	asks := func(note string) func(domain.Agent) bool {
		return func(a domain.Agent) bool {
			return a.State == domain.AgentBlocked && a.Question.Any() && a.Question.ForUser().Items[0].Header == "Run this command?"+note
		}
	}
	kimi.says(observed.PromptTaken{})
	kimi.calls(call("c1", ""))
	h.host.show(1, d)
	h.host.notify(domain.PaneNotice{Pane: 1, Kind: domain.NoticeAgent, Text: "kimi", Agent: domain.AgentBlocked, Dialog: d})
	agentOf(t, viewer, 1, asks(""))

	kimi.calls(call("c2", "It runs in the background."))
	agentOf(t, viewer, 1, func(a domain.Agent) bool { return a.State == domain.AgentBlocked && !a.Question.Any() })

	// Once the first is allowed it asks nothing, although it still runs.
	if r := kimi.send(domain.ObserveAgent{Call: &domain.ToolCall{ID: "c1"}}, observed.Settled{Call: "c1"}); r.Err != nil {
		t.Fatal(r.Err)
	}
	agentOf(t, viewer, 1, asks(" It runs in the background."))
}
