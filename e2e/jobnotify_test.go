package e2e

import (
	"strings"
	"testing"
)

func TestOnlyTheLeaderCallsTheUserAsATaskIsDone(t *testing.T) {
	t.Parallel()
	tm := launchWith(t, options{w: 150, h: 45, sidebar: true})
	tm.waitPrompts(1)
	tm.typeLine(fakeAgent(t))
	tm.waitFor("fake agent ready")
	tm.mustFloe("rename-window", "-t", "1:1", "export")
	file := jobFile(t, "job: csv\ngoal: Export any report\ntasks:\n  api:\n    agent: WORKER\n    prompt: Add the endpoint\n", "WORKER", taskAgent(t))
	if r := tm.floeIn(1, "job", "apply", "--lead", file); r.code != 0 {
		t.Fatalf("apply: %+v", r)
	}
	// The user is elsewhere.
	tm.mustFloe("new-window", "-t", "1")
	tm.mustFloe("task", "wait", "api", "--timeout", patienceFlag)
	tm.waitUntil("the leader to hear of it", func(string) bool { return strings.Contains(tm.read("1:1"), "are done, 1 of 1") })
	tm.waitUntil("the leader to call the user", func(string) bool { return tm.countNotifications("in 1:1 is done") > 0 })
	if n := tm.countNotifications("in 1:2"); n != 0 {
		t.Errorf("the task's agent called too: %q", tm.shownNotifications())
	}
}
