package service

import (
	"slices"
	"testing"

	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/lifecycle"
	"github.com/thomassbooth/floe/internal/queue"
)

// brokenProcesses stands for a bug anywhere in following agents: it is
// called from the middle of taking in what one said.
type brokenProcesses struct{ fakeProcesses }

func (*brokenProcesses) Watch(lifecycle.Process) { panic("a bug in following agents") }

// The programs in the windows are worth more than knowing what an agent is
// doing: a bug in working that out must not end the server that runs them.
func TestABugInFollowingAgentsLeavesTheServerRunning(t *testing.T) {
	h := startWatched(t, &brokenProcesses{fakeProcesses{over: queue.New[lifecycle.Process]()}})
	viewer := twoWindows(h)
	a := h.agentIn(1, "c1")

	if r := a.send(domain.ObserveAgent{}, lifecycle.Began{}); r.Err == nil {
		t.Fatal("the one who told of the agent was not told it failed")
	}

	viewer.apply(domain.RenameWindow{Name: "still here"})
	viewer.layoutUntil(func(s domain.Snapshot) bool {
		return slices.ContainsFunc(s.Windows, func(w domain.WindowView) bool { return w.Name == "still here" })
	})
}
