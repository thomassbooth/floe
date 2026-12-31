package e2e

import (
	"encoding/json"
	"strings"
	"testing"
)

const overloaded = "API overloaded"

func TestATurnThatFailsShowsAndSaysWhy(t *testing.T) {
	t.Parallel()
	tm := startClaude(t)
	tm.leaveWindow()
	tm.does(1, "fail "+overloaded)

	tm.waitNotification("floe: claude in 1:1 failed: " + overloaded)
	tm.waitStatus("✗ claude in 1:1 failed: " + overloaded + " · ctrl+b g")
	tm.waitSidebar("  ✗ claude")
	tm.waitSidebar("    " + overloaded)
	tm.waitStatus("  1 needs you")
	tm.waitFor("─ " + overloaded + " ─")
	t.Logf("failed:\n%s", tm.screen())
	if out := tm.agentStatus("1:1"); !strings.Contains(out, "claude  failed") || !strings.Contains(out, overloaded) {
		t.Errorf("list: %q", out)
	}

	tm.prefix("w")
	tm.waitFor("Failed")
	tm.send("\x1b")
	tm.waitUntil("the list to close", func(s string) bool { return !strings.Contains(s, "Agents  1") })

	// Looking at it puts the user in the know, but does not undo it.
	tm.prefix("g")
	tm.waitSidebar(" ▌✗ claude")
	tm.waitUntil("the count to go", func(string) bool { return !strings.Contains(tm.statusLine(), "needs you") })
	tm.prefix("g")
	tm.waitStatus("no agent is waiting for you")
	tm.waitStatusOf("1:1", "failed")

	tm.does(1, "work")
	tm.waitStatusOf("1:1", "working")
	if out := tm.agentStatus("1:1"); strings.Contains(out, overloaded) {
		t.Errorf("its next turn has not failed: %q", out)
	}
	tm.hook(1, `{"hook_event_name":"Stop","background_tasks":[]}`)
	tm.does(1, "draw rest")
	tm.waitStatusOf("1:1", "idle")
}

func TestScriptsHearThatATurnFailed(t *testing.T) {
	t.Parallel()
	tm := startClaude(t)
	next := tm.agentEvents()
	next()

	failed := "failed: " + overloaded
	tm.expectExit(5, failed, "agent", "prompt", "1:1", "fail "+overloaded, "--wait", "--timeout", patienceFlag)
	// Whoever asks later hears it too, without having to wait.
	for _, until := range []string{"done", "idle"} {
		tm.expectExit(5, failed, "agent", "wait", "1:1", "--until", until, "--timeout", patienceFlag)
	}

	type seen struct {
		State, Status, Message string
		Failed                 bool
	}
	want := seen{State: "idle", Status: "failed", Message: overloaded, Failed: true}
	var list []seen
	if err := json.Unmarshal([]byte(tm.mustFloe("agent", "list", "--json")), &list); err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0] != want {
		t.Errorf("list --json: %+v, want %+v", list, want)
	}
	for ev := next(); ev["status"] != "failed"; ev = next() {
	}

	// Trying again is all it takes.
	tm.mustFloe("agent", "prompt", "1:1", "work")
	tm.waitStatusOf("1:1", "working")
	tm.hook(1, `{"hook_event_name":"Stop"}`)
	tm.does(1, "draw rest")
	tm.mustFloe("agent", "wait", "1:1", "--timeout", patienceFlag)
}

func TestAFailureStaysBehindWithItsConversation(t *testing.T) {
	t.Parallel()
	tm := startClaude(t)
	tm.leaveWindow()
	tm.does(1, "fail "+overloaded)
	tm.waitStatusOf("1:1", "failed")
	tm.hook(1, `{"hook_event_name":"SessionEnd","reason":"clear"}`)
	tm.hook(1, `{"session_id":"another","hook_event_name":"SessionStart","source":"clear"}`)
	tm.waitStatusOf("1:1", "idle")
}
