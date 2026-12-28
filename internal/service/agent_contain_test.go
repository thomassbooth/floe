package service

import (
	"slices"
	"testing"

	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/observed"
	"github.com/thomassbooth/floe/internal/queue"
)

// brokenProcesses stands for a bug anywhere in following agents: it is
// called from the middle of taking in what one said.
type brokenProcesses struct{ fakeProcesses }

func (*brokenProcesses) Watch(observed.Process) { panic("a bug in following agents") }

// The programs in the windows are worth more than knowing what an agent is
// doing: a bug in working that out must not end the server that runs them.
func TestABugInFollowingAgentsLeavesTheServerRunning(t *testing.T) {
	h := startWatched(t, &brokenProcesses{fakeProcesses{over: queue.New[observed.Process]()}})
	viewer := twoWindows(h)
	a := h.agentIn(1, "c1")

	if r := a.send(domain.ObserveAgent{}, observed.Began{}); r.Err == nil {
		t.Fatal("the one who told of the agent was not told it failed")
	}

	viewer.apply(domain.RenameWindow{Name: "still here"})
	viewer.layoutUntil(func(s domain.Snapshot) bool {
		return slices.ContainsFunc(s.Windows, func(w domain.WindowView) bool { return w.Name == "still here" })
	})
}

func TestABugInPromptingAnAgentLeavesTheServerRunning(t *testing.T) {
	t.Parallel()
	host := newFakeHost()
	host.promptBug = true
	h := start(t, host)
	viewer := twoWindows(h)
	h.host.setBusy(1, true)

	if r := result(t, h.connect().c.Request(domain.PromptAgent{Pane: 1, Text: "fix the tests"})); r.Err == nil {
		t.Fatal("the one who sent the prompt was not told it failed")
	}

	viewer.apply(domain.RenameWindow{Name: "still here"})
	viewer.layoutUntil(func(s domain.Snapshot) bool {
		return slices.ContainsFunc(s.Windows, func(w domain.WindowView) bool { return w.Name == "still here" })
	})
}
