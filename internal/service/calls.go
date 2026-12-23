package service

import (
	"slices"

	"github.com/thomassbooth/floe/internal/agentdialog"
	"github.com/thomassbooth/floe/internal/domain"
)

// maxCalls bounds the calls kept for a pane, as not every one is reported
// over: Claude Code runs no hook for a call that was declined.
const maxCalls = 32

// openCall is a tool call that may be what the agent's window asks about.
type openCall struct {
	domain.ToolCall
	// task is the ID of the subagent making it, or "" for the agent itself.
	task string
}

// noteCall keeps track of the calls an agent and its subagents have open.
func (a *agentService) noteCall(r domain.ReportAgent) {
	task := ""
	if r.Task != nil {
		task = r.Task.ID
	}
	if r.Call != nil {
		calls := append(slices.Clone(a.calls[r.Pane]), openCall{ToolCall: *r.Call, task: task})
		a.calls[r.Pane] = calls[max(0, len(calls)-maxCalls):]
	}
	if r.CallEnded != "" {
		a.endCalls(r.Pane, func(c openCall) bool { return c.ID == r.CallEnded })
	}
}

func (a *agentService) endCalls(pane domain.PaneID, ended func(openCall) bool) {
	a.calls[pane] = slices.DeleteFunc(slices.Clone(a.calls[pane]), ended)
}

// driver goes by the kind seen on the screen, as the dialog was read for that.
func (a *agentService) driver(pane domain.PaneID) (agentdialog.Driver, bool) {
	return agentdialog.For(a.seen[pane].kind)
}

// question returns what the agent in the pane asks, if its window shows a
// dialog that fits a call of its own. One that fits a subagent's as well could
// be either's, so it counts as neither.
func (a *agentService) question(pane domain.PaneID) (q *domain.Question, call string) {
	d := a.seen[pane].dialog
	driver, ok := a.driver(pane)
	if d == nil || !ok {
		return nil, ""
	}
	for _, c := range slices.Backward(a.calls[pane]) {
		asked, ok := driver.Question(c.ToolCall, *d)
		switch {
		case !ok:
		case c.task != "":
			return nil, ""
		case q == nil:
			q, call = asked, c.ID
		}
	}
	return q, call
}

func (a *agentService) hasCall(pane domain.PaneID, call string) bool {
	return slices.ContainsFunc(a.calls[pane], func(c openCall) bool { return c.ID == call })
}

// answered forgets the call behind a question, before a hook says it is over.
func (a *agentService) answered(pane domain.PaneID, call string) (*domain.Session, bool) {
	a.endCalls(pane, func(c openCall) bool { return c.ID == call })
	sess, ok := a.server.SessionForPane(pane)
	return sess, ok && a.update(sess, pane)
}
