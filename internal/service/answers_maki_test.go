package service

import (
	"testing"

	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/observed"
)

// Maki's prompt has only the parts of a command that are not allowed yet, so two
// commands can look the same there.
func TestAPromptThatFitsTwoCommandsIsLeftToItsWindow(t *testing.T) {
	t.Parallel()
	h := start(t, newFakeHost())
	viewer := twoWindows(h)
	maki := h.agentIn(1, "c")
	h.host.setBusy(1, true)
	maki.says(observed.PromptTaken{})
	maki.calls(&domain.ToolCall{ID: "c1", Action: domain.CallRun, Dir: "/srv", New: "ls && rm a", Parts: []string{"rm a"}})
	d := &domain.Dialog{Action: domain.CallRun, Title: "bash", Parts: []string{"rm a"}, Rows: []domain.DialogRow{{Key: "y", Text: "Allow"}, {Key: "n", Text: "Deny"}}}
	h.host.show(1, d)
	h.host.notify(domain.PaneNotice{Pane: 1, Kind: domain.NoticeAgent, Text: "maki", Agent: domain.AgentBlocked, Sure: true, Dialog: d})
	asked := func(text string) func(domain.Agent) bool {
		return func(a domain.Agent) bool {
			if a.State != domain.AgentBlocked || !a.Question.Any() {
				return a.State == domain.AgentBlocked && text == ""
			}
			return a.Question.ForUser().Items[0].Text == text
		}
	}
	agentOf(t, viewer, 1, asked("ls && rm a"))
	maki.calls(&domain.ToolCall{ID: "c2", Action: domain.CallRun, Dir: "/srv", New: "make && rm a", Parts: []string{"rm a"}})
	agentOf(t, viewer, 1, asked(""))
	maki.says(observed.ToolEnded{Call: "c1"})
	agentOf(t, viewer, 1, asked("make && rm a"))
}
