package e2e

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// startPlayer runs a player in window 1. HOOKING stands for it in command.
func startPlayer(t *testing.T, kind, command, ready string) *term {
	t.Helper()
	tm := launchWith(t, options{w: 120, h: 30, sidebar: true})
	tm.waitFor(" 1 sh ")
	tm.waitPrompts(1)
	tm.typeLine(strings.Replace(command, "HOOKING", playerProgram(t, kind), 1))
	tm.waitFor(ready)
	return tm
}

func startClaude(t *testing.T) *term {
	tm := startPlayer(t, "claude", "HOOKING", "manual mode on")
	tm.waitSidebar(" ▌○ claude")
	return tm
}

// leaveWindow opens and focuses window 2, so that what the agent in window 1
// comes to is for floe to tell.
func (tm *term) leaveWindow() {
	tm.t.Helper()
	tm.prefix("|")
	tm.waitFor(" 2 sh ")
}

func (tm *term) waitStatusOf(target, want string) {
	tm.t.Helper()
	tm.waitUntil(target+" to be "+want, func(string) bool { return strings.Contains(tm.agentStatus(target), want) })
}

// staysFor checks that ok holds for a while.
func (tm *term) staysFor(d time.Duration, what string, ok func() bool) {
	tm.t.Helper()
	for end := time.Now().Add(d); time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
		if !ok() {
			tm.t.Fatalf("%s did not last:\n%s\n%s", what, tm.mustFloe("agent", "list"), tm.screen())
		}
	}
}

const (
	surveyLaunched = `{"hook_event_name":"PostToolUse","tool_name":"Agent","tool_use_id":"t1","tool_input":{"description":"Survey the tests","subagent_type":"Explore","run_in_background":true},"tool_response":{"isAsync":true,"status":"async_launched","agentId":"a1","description":"Survey the tests"}}`
	surveyRunning  = `{"hook_event_name":"Stop","background_tasks":[{"id":"a1","type":"subagent","status":"running","description":"Survey the tests","agent_type":"Explore"}]}`
)

// Claude Code runs no hook when it is given permission, only once the call it
// was for is over, which can take long.
func TestTheScreenTellsThatPermissionWasGiven(t *testing.T) {
	t.Parallel()
	tm := startClaude(t)
	tm.does(1, "draw work")
	tm.hook(1, `{"hook_event_name":"UserPromptSubmit","prompt_id":"p1"}`)
	tm.hook(1, `{"hook_event_name":"PreToolUse","prompt_id":"p1","tool_name":"Bash","tool_use_id":"t1","tool_input":{}}`)
	tm.hook(1, `{"hook_event_name":"PermissionRequest","prompt_id":"p1","tool_name":"Bash","tool_input":{}}`)
	tm.waitSidebar(" ▌? claude")
	tm.does(1, "draw ask")
	tm.staysFor(time.Second, "asking", func() bool { return tm.sidebarRow(" ▌? claude") >= 0 })
	tm.does(1, "draw work")
	tm.waitSidebar(" ▌• claude")
}

// Its title says that it rests as soon as it is about to ask, before there is
// any dialog, and its hook can take a moment to say so. That has to come within the
// two seconds that floe gives it, so no other test may hold it up.
func TestAnAgentAboutToAskIsNotDone(t *testing.T) {
	tm := startClaude(t)
	tm.leaveWindow()
	tm.does(1, "work")
	tm.waitSidebar("  • claude")
	time.Sleep(time.Second) // for floe to have seen it at work
	tm.does(1, "draw rest")
	tm.staysFor(1200*time.Millisecond, "working", func() bool { return strings.Contains(tm.agentStatus("1:1"), "working") })
	tm.hook(1, `{"hook_event_name":"PermissionRequest","tool_name":"Bash","tool_input":{}}`)
	tm.does(1, "draw ask")
	tm.waitNotification("floe: claude in 1:1 needs you")
	tm.waitSidebar("  ? claude")
	if got := tm.shownNotifications(); len(got) != 1 {
		t.Errorf("want one notification, that it needs someone: %q", got)
	}
}

func TestAnAgentNeedsSomeoneOnceItsSubagentDoes(t *testing.T) {
	t.Parallel()
	tm := startClaude(t)
	tm.leaveWindow()
	tm.hook(1, `{"hook_event_name":"UserPromptSubmit"}`)
	tm.hook(1, surveyLaunched)
	tm.hook(1, surveyRunning)
	tm.waitSidebar("      Survey the tests")
	if got := tm.agentStatus("1:1"); !strings.Contains(got, "working") {
		t.Fatalf("while a subagent works: %q", got)
	}
	tm.hook(1, `{"hook_event_name":"PermissionRequest","agent_id":"a1","agent_type":"Explore","tool_name":"Bash","tool_input":{"command":"make"}}`)
	tm.does(1, "draw ask")
	tm.waitSidebar("  ? claude")
	tm.waitSidebar("    ? Survey the tests")
	t.Logf("asking:\n%s", tm.screen())
	tm.waitNotification("floe: claude in 1:1 needs you")
	if got := tm.shownNotifications(); len(got) != 1 {
		t.Errorf("want one notification: %q", got)
	}
}

// Its end wakes Claude Code a moment later.
func TestAnAgentIsDoneOnceForItsLastSubagent(t *testing.T) {
	t.Parallel()
	tm := startClaude(t)
	tm.leaveWindow()
	tm.hook(1, `{"hook_event_name":"UserPromptSubmit"}`)
	tm.hook(1, surveyLaunched)
	tm.hook(1, surveyRunning)
	tm.hook(1, `{"hook_event_name":"SubagentStop","agent_id":"a1","agent_type":"Explore"}`)
	tm.waitSidebar("    ✓ Survey the tests")
	tm.does(1, "work")
	tm.staysFor(2500*time.Millisecond, "working", func() bool { return strings.Contains(tm.agentStatus("1:1"), "working") })
	tm.hook(1, `{"hook_event_name":"Stop","background_tasks":[]}`)
	tm.does(1, "draw rest")
	tm.waitNotification("floe: claude in 1:1 is done")
	if got := tm.shownNotifications(); len(got) != 1 {
		t.Errorf("want one notification: %q", got)
	}
}

// What it waited for goes with its turn, and no hook tells of each.
func TestSubagentsThatAnInterruptStopsAreNotLeftRunning(t *testing.T) {
	t.Parallel()
	tm := startClaude(t)
	tm.hook(1, `{"hook_event_name":"UserPromptSubmit"}`)
	tm.hook(1, `{"hook_event_name":"PreToolUse","tool_name":"Agent","tool_use_id":"t2","tool_input":{"description":"Map it","subagent_type":"Plan"}}`)
	tm.hook(1, `{"hook_event_name":"SubagentStart","agent_id":"a2","agent_type":"Plan"}`)
	tm.waitSidebar("      Map it")
	tm.hook(1, `{"hook_event_name":"Interrupt","source":"user"}`)
	tm.waitSidebar("    ✓ Map it")
	tm.waitSidebar(" ▌○ claude")
}

// Claude Code says nothing of what became of the inner one.
func TestASubagentThatIsStoppedTakesItsOwnSubagentWithIt(t *testing.T) {
	t.Parallel()
	tm := startClaude(t)
	tm.hook(1, `{"hook_event_name":"UserPromptSubmit"}`)
	tm.hook(1, surveyLaunched)
	tm.hook(1, `{"hook_event_name":"PreToolUse","agent_id":"a1","tool_name":"Agent","tool_use_id":"t3","tool_input":{"description":"Map it","subagent_type":"Plan"}}`)
	tm.hook(1, `{"hook_event_name":"SubagentStart","agent_id":"a3","agent_type":"Plan"}`)
	tm.waitSidebar("      Survey the tests")
	tm.waitSidebar("      Map it")
	t.Logf("at work:\n%s", tm.screen())
	tm.hook(1, `{"hook_event_name":"PostToolUse","tool_name":"TaskStop","tool_use_id":"t4","tool_response":{"task_id":"a1","task_type":"local_agent"}}`)
	tm.waitSidebar("    ✓ Survey the tests")
	tm.waitSidebar("    ✓ Map it")
}

// Codex runs floe's hooks only once they are installed and trusted, so until
// then its screen has to do.
func TestCodexGoesByItsScreenAlone(t *testing.T) {
	t.Parallel()
	tm := startPlayer(t, "codex", "HOOKING "+plainPlayer, "ready")
	tm.leaveWindow()
	for _, look := range []struct{ draw, shows string }{{"rest", "○"}, {"work", "•"}, {"ask", "?"}, {"work", "•"}, {"rest", "✓"}} {
		tm.does(1, "draw "+look.draw)
		tm.waitSidebar("  " + look.shows + " codex")
	}
	tm.waitNotification("floe: codex in 1:1 is done")
	if got := tm.shownNotifications(); len(got) != 2 {
		t.Errorf("want two notifications, that it asked and that it is done: %q", got)
	}
	tm.does(1, "draw rest")
	tm.waitStatusOf("1:1", "codex  done")
}

func TestCodexThatOnlyStartsIsNotDone(t *testing.T) {
	t.Parallel()
	tm := startPlayer(t, "codex", "HOOKING "+plainPlayer, "ready")
	tm.leaveWindow()
	tm.does(1, "draw rest")
	tm.waitStatusOf("1:1", "codex  idle")
	tm.does(1, "start")
	tm.staysFor(1500*time.Millisecond, "idle", func() bool { return strings.Contains(tm.agentStatus("1:1"), "codex  idle") })
	if got := tm.shownNotifications(); len(got) > 0 {
		t.Errorf("notified: %q", got)
	}
}

func TestCodexsHooksShowOnItsWindow(t *testing.T) {
	t.Parallel()
	tm := startPlayer(t, "codex", "HOOKING "+plainPlayer, "ready")
	tm.does(1, "draw rest")
	tm.waitSidebar(" ▌○ codex")
	tm.leaveWindow()
	tm.codexHook(1, `{"hook_event_name":"SessionStart","source":"startup"}`)
	tm.codexHook(1, `{"hook_event_name":"UserPromptSubmit","turn_id":"t1"}`)
	tm.waitSidebar("  • codex")
	tm.does(1, "draw work")
	tm.codexHook(1, `{"hook_event_name":"PreToolUse","turn_id":"t1","tool_name":"Bash","tool_use_id":"c1","tool_input":{"command":"make"}}`)
	tm.codexHook(1, `{"hook_event_name":"PermissionRequest","turn_id":"t1","tool_name":"Bash","tool_input":{"command":"make","description":"Build"}}`)
	tm.waitSidebar("  ? codex")
	tm.codexHook(1, `{"hook_event_name":"PostToolUse","turn_id":"t1","tool_name":"Bash","tool_use_id":"c1","tool_input":{"command":"make"},"tool_response":""}`)
	tm.waitSidebar("  • codex")

	// It rests while a subagent goes on, which its screen does not show.
	tm.codexHook(1, `{"hook_event_name":"PreToolUse","turn_id":"t1","tool_name":"spawn_agent","tool_use_id":"c2","tool_input":{"message":"Survey the tests"}}`)
	tm.codexHook(1, `{"hook_event_name":"PostToolUse","turn_id":"t1","tool_name":"spawn_agent","tool_use_id":"c2","tool_input":{"message":"Survey the tests"},"tool_response":"{\"agent_id\":\"k1\",\"nickname\":\"Archimedes\"}"}`)
	tm.codexHook(1, `{"hook_event_name":"SubagentStart","turn_id":"k-t1","agent_id":"k1","agent_type":"default"}`)
	tm.codexHook(1, `{"hook_event_name":"Stop","turn_id":"t1"}`)
	tm.does(1, "draw rest")
	tm.waitSidebar("      Survey the tests")
	tm.staysFor(3*time.Second, "working", func() bool { return strings.Contains(tm.agentStatus("1:1"), "codex  working") })
	t.Logf("a subagent goes on:\n%s", tm.screen())
	tm.codexHook(1, `{"hook_event_name":"SubagentStop","turn_id":"k-t1","agent_id":"k1","agent_type":"default"}`)
	tm.waitSidebar("  ✓ codex")
	tm.waitNotification("floe: codex in 1:1 is done")
	if got := tm.shownNotifications(); len(got) != 2 {
		t.Errorf("want two notifications, that it asked and that it is done: %q", got)
	}
}

// Codex says nothing when someone answers it, and a command that it stops
// waiting for goes on without a word too.
func TestCodexAnsweredOnItsScreenNoLongerAsks(t *testing.T) {
	t.Parallel()
	tm := startPlayer(t, "codex", "HOOKING "+plainPlayer, "ready")
	tm.does(1, "draw rest")
	tm.waitSidebar(" ▌○ codex")
	tm.leaveWindow()
	tm.codexHook(1, `{"hook_event_name":"SessionStart","source":"startup"}`)
	tm.codexHook(1, `{"hook_event_name":"UserPromptSubmit","turn_id":"t1"}`)
	tm.does(1, "draw work")
	tm.codexHook(1, `{"hook_event_name":"PreToolUse","turn_id":"t1","tool_name":"Bash","tool_use_id":"c1","tool_input":{"command":"sleep 90"}}`)
	tm.does(1, "draw ask")
	tm.waitSidebar("  ? codex")
	tm.codexHook(1, `{"hook_event_name":"PermissionRequest","turn_id":"t1","tool_name":"Bash","tool_input":{"command":"sleep 90"}}`)
	tm.does(1, "draw work")
	tm.waitSidebar("  • codex")
	t.Logf("answered:\n%s", tm.screen())
}

// Codex runs no hook at the end of a turn that fails, only one after each
// request to its model, and a request that failed may be made again.
func TestCodexWhoseTurnFailsIsNoLongerAtWork(t *testing.T) {
	t.Parallel()
	tm := startPlayer(t, "codex", "HOOKING "+plainPlayer, "ready")
	tm.does(1, "draw rest")
	tm.waitSidebar(" ▌○ codex")
	tm.leaveWindow()
	failed := func(attempt int) {
		t.Helper()
		tm.codexHook(1, fmt.Sprintf(`{"hook_event_name":"PostModelRequest","kind":"sampling","request_id":"r1","attempt_number":%d,"turn_id":"t1","model":"gpt-5","status":"failed","error":"stream disconnected before completion: reset","token_usage":null,"response_id":null}`, attempt))
	}
	tm.codexHook(1, `{"hook_event_name":"SessionStart","source":"startup"}`)
	tm.codexHook(1, `{"hook_event_name":"UserPromptSubmit","turn_id":"t1"}`)
	tm.does(1, "draw work")
	tm.waitSidebar("  • codex")
	failed(1)
	tm.staysFor(3*time.Second, "working", func() bool { return strings.Contains(tm.agentStatus("1:1"), "codex  working") })
	failed(2)
	tm.does(1, "draw rest")
	tm.waitSidebar("  ✓ codex")
	t.Logf("failed:\n%s", tm.screen())

	// The next turn ends by its hook, as ever.
	tm.codexHook(1, `{"hook_event_name":"UserPromptSubmit","turn_id":"t2"}`)
	tm.waitSidebar("  • codex")
	tm.does(1, "draw work")
	tm.codexHook(1, `{"hook_event_name":"Stop","turn_id":"t2"}`)
	tm.does(1, "draw rest")
	tm.waitSidebar("  ✓ codex")
}

// Codex runs no hook for a subagent whose turn fails, but tells the agent that
// waits for it how it ended.
func TestCodexsSubagentThatFailsIsOver(t *testing.T) {
	t.Parallel()
	tm := startPlayer(t, "codex", "HOOKING "+plainPlayer, "ready")
	tm.does(1, "draw rest")
	tm.waitSidebar(" ▌○ codex")
	tm.leaveWindow()
	tm.codexHook(1, `{"hook_event_name":"SessionStart","source":"startup"}`)
	tm.codexHook(1, `{"hook_event_name":"UserPromptSubmit","turn_id":"t1"}`)
	tm.does(1, "draw work")
	tm.codexHook(1, `{"hook_event_name":"PreToolUse","turn_id":"t1","tool_name":"spawn_agent","tool_use_id":"c1","tool_input":{"message":"Survey the tests"}}`)
	tm.codexHook(1, `{"hook_event_name":"PostToolUse","turn_id":"t1","tool_name":"spawn_agent","tool_use_id":"c1","tool_input":{"message":"Survey the tests"},"tool_response":"{\"agent_id\":\"k1\",\"nickname\":\"Archimedes\"}"}`)
	tm.codexHook(1, `{"hook_event_name":"SubagentStart","turn_id":"k-t1","agent_id":"k1","agent_type":"default"}`)
	tm.waitSidebar("      Survey the tests")
	tm.codexHook(1, `{"hook_event_name":"PreToolUse","turn_id":"t1","tool_name":"multi_agent_v1wait_agent","tool_use_id":"c2","tool_input":{"targets":["k1"]}}`)
	tm.codexHook(1, `{"hook_event_name":"PostToolUse","turn_id":"t1","tool_name":"multi_agent_v1wait_agent","tool_use_id":"c2","tool_input":{"targets":["k1"]},"tool_response":"{\"status\":{\"k1\":{\"errored\":\"stream disconnected before completion\"}},\"timed_out\":false}"}`)
	tm.codexHook(1, `{"hook_event_name":"Stop","turn_id":"t1"}`)
	tm.does(1, "draw rest")
	tm.waitSidebar("  ✓ codex")
	tm.waitSidebar("    ✗ Survey the tests")
	t.Logf("its subagent failed:\n%s", tm.screen())
}

// Codex runs its hook for a request before its own reviewer decides, and where
// it may ask nobody, that is the only one who will.
func TestCodexThatMayAskNobodyDoesNotNeedSomeone(t *testing.T) {
	t.Parallel()
	tm := startPlayer(t, "codex", "HOOKING "+plainPlayer, "ready")
	tm.does(1, "draw rest")
	tm.waitSidebar(" ▌○ codex")
	tm.leaveWindow()
	tm.codexHook(1, `{"hook_event_name":"SessionStart","source":"startup"}`)
	tm.codexHook(1, `{"hook_event_name":"UserPromptSubmit","turn_id":"t1"}`)
	tm.does(1, "draw work")
	tm.codexHook(1, `{"hook_event_name":"PreToolUse","turn_id":"t1","permission_mode":"bypassPermissions","tool_name":"Bash","tool_use_id":"c1","tool_input":{"command":"make"}}`)
	tm.codexHook(1, `{"hook_event_name":"PermissionRequest","turn_id":"t1","permission_mode":"bypassPermissions","tool_name":"Bash","tool_input":{"command":"make","description":"Build"}}`)
	tm.staysFor(3*time.Second, "working", func() bool { return strings.Contains(tm.agentStatus("1:1"), "codex  working") })
	if got := tm.shownNotifications(); len(got) > 0 {
		t.Errorf("notified: %q", got)
	}
	// A dialog still counts, as someone is asked after all.
	tm.does(1, "draw ask")
	tm.waitSidebar("  ? codex")
}

// An agent that floe does not know reports no more than what state it is in.
func TestAnAgentThatReportsItsStateAloneShowsIt(t *testing.T) {
	t.Parallel()
	tm := startPlayer(t, "teller", "HOOKING "+plainPlayer, "ready")
	says := func(shell bool, state, message, want string) {
		t.Helper()
		tm.play("1", playerRequest{Args: reportArgs(state, "teller", message), Shell: shell})
		if got := tm.agentStatus("1:1"); !strings.Contains(got, want) || (want == "") != (got == "") {
			t.Fatalf("after %s: %q, want %q", state, got, want)
		}
	}
	says(false, "working", "", "teller  working")
	says(false, "blocked", "Allow it?", "teller  blocked")
	if out := tm.mustFloe("agent", "list"); !strings.Contains(out, "Allow it?") {
		t.Errorf("want what it asks in\n%s", out)
	}
	// The shell it reports by is gone at once, and the agent is not.
	says(true, "working", "", "teller  working")
	says(true, "idle", "", "teller  idle")
	tm.staysFor(time.Second, "idle", func() bool { return strings.Contains(tm.agentStatus("1:1"), "idle") })
	says(false, "working", "", "teller  working")
	says(false, "none", "", "")

	// It goes on after all, and then exits without a word.
	says(true, "working", "", "teller  working")
	tm.typeLine("exit")
	tm.waitUntil("it to be gone", func(string) bool { return tm.agentStatus("1:1") == "" })
}

// The events of an agent whose hooks floe does not know are not Claude Code's,
// whatever they are called.
func TestTheHooksOfAnUnknownAgentAreNotReadAsClaudes(t *testing.T) {
	t.Parallel()
	tm := startPlayer(t, "aider", "HOOKING "+plainPlayer, "ready")
	tm.does(1, "draw rest")
	tm.waitStatusOf("1:1", "aider  idle")
	hook := func(kind, input string) {
		t.Helper()
		if said := tm.play("1", playerRequest{Kind: kind, Input: input}); said != "" {
			t.Errorf("the hook printed %q, which the agent would read", said)
		}
	}
	stays := func(want string) {
		t.Helper()
		tm.staysFor(time.Second, want, func() bool {
			return strings.Contains(tm.agentStatus("1:1"), want) && !strings.Contains(tm.mustFloe("agent", "list"), "claude")
		})
	}
	hook("aider", `{"hook_event_name":"SessionStart","session_id":"s"}`)
	hook("aider", `{"hook_event_name":"UserPromptSubmit","session_id":"s"}`)
	stays("aider  idle")

	hook("aider blocked", `{"hook_event_name":"UserPromptSubmit","session_id":"s","message":"Allow it?"}`)
	stays("aider  blocked")
	if out := tm.mustFloe("agent", "list"); !strings.Contains(out, "Allow it?") {
		t.Errorf("want what it asks in\n%s", out)
	}
}

// Aider can run a command each time it is done and at no other time, and its
// screen has no sure sign of work.
func TestAnAgentThatOnlyReportsItsRestIsSeenToWork(t *testing.T) {
	t.Parallel()
	tm := startPlayer(t, "aider", "HOOKING "+plainPlayer, "ready")
	tm.leaveWindow()
	tm.does(1, "draw rest")
	tm.waitStatusOf("1:1", "aider  idle")
	for range 2 {
		tm.does(1, "draw work")
		tm.waitStatusOf("1:1", "aider  working")
		tm.does(1, "draw ask")
		tm.waitStatusOf("1:1", "aider  blocked")
		tm.does(1, "draw work")
		tm.waitStatusOf("1:1", "aider  working")
		tm.does(1, "draw rest")
		tm.reportFrom(1, "idle", "aider", "")
		tm.waitStatusOf("1:1", "aider  done")
	}
}

// OpenCode's screen has no sure sign of rest.
func TestAnAgentThatOnlyReportsItsWorkIsSeenToRest(t *testing.T) {
	t.Parallel()
	tm := startPlayer(t, "opencode", "HOOKING "+plainPlayer, "ready")
	tm.leaveWindow()
	tm.does(1, "draw rest")
	tm.waitStatusOf("1:1", "opencode  idle")
	for range 2 {
		tm.does(1, "draw work")
		tm.reportFrom(1, "working", "opencode", "")
		tm.waitStatusOf("1:1", "opencode  working")
		time.Sleep(time.Second) // for floe to have seen it at work
		tm.does(1, "draw rest")
		tm.waitStatusOf("1:1", "opencode  done")
	}
}

// An agent with hooks of floe's can have others of its user's.
func TestAnAgentWithHooksThatAlsoReportsItsStateIsOne(t *testing.T) {
	t.Parallel()
	// In a subshell, floe does not see that it is an agent.
	tm := startPlayer(t, "claude", "(HOOKING "+plainPlayer+"; cat)", "ready")
	tm.hook(1, `{"hook_event_name":"SessionStart","source":"startup"}`)
	tm.hook(1, `{"hook_event_name":"UserPromptSubmit","prompt_id":"p1"}`)
	tm.reportFrom(1, "working", "claude", "")
	tm.waitStatusOf("1:1", "claude  working")
	tm.hook(1, `{"hook_event_name":"Stop","prompt_id":"p1"}`)
	// A second agent would still work.
	tm.waitStatusOf("1:1", "claude  idle")
	// Late news of the turn that is over changes nothing.
	tm.hook(1, `{"hook_event_name":"PostToolUse","prompt_id":"p1","tool_name":"Bash","tool_use_id":"t1","tool_input":{}}`)
	if got := tm.agentStatus("1:1"); !strings.Contains(got, "claude  idle") {
		t.Fatalf("after late news: %q", got)
	}
}

// No hook tells that it was killed. The program that takes its place keeps the
// shell's prompt away, so the screen does not either.
func TestAnAgentThatIsKilledIsGone(t *testing.T) {
	t.Parallel()
	tm := startPlayer(t, "claude", "(HOOKING "+plainPlayer+"; cat)", "ready")
	started := regexp.MustCompile(`agent (\d+) ready`).FindStringSubmatch(tm.screen())
	tm.hook(1, `{"hook_event_name":"SessionStart","source":"startup"}`)
	tm.hook(1, `{"hook_event_name":"UserPromptSubmit"}`)
	tm.waitSidebar(" ▌• ")
	pid, err := strconv.Atoi(started[1])
	if err != nil {
		t.Fatal(err)
	}
	if err := syscall.Kill(pid, syscall.SIGKILL); err != nil {
		t.Fatal(err)
	}
	tm.waitUntil("it to be gone", func(string) bool { return tm.agentStatus("1:1") == "" })
	tm.waitCell(0, 0, "╭")
}

// An agent that says it is done for good may show on the screen for a moment.
func TestAnAgentThatSaysGoodbyeDoesNotComeBack(t *testing.T) {
	t.Parallel()
	tm := startClaude(t)
	tm.hook(1, `{"hook_event_name":"SessionEnd","reason":"prompt_input_exit"}`)
	tm.waitUntil("it to be gone", func(string) bool { return tm.agentStatus("1:1") == "" })
	tm.staysFor(500*time.Millisecond, "its absence", func() bool { return tm.agentStatus("1:1") == "" })
	// One still there after floe's two seconds of grace counts as another, which
	// a busy machine can take to get here, but only until it has left.
	tm.typeLine("exit")
	tm.waitPrompts(1)
	tm.waitUntil("nothing to be left of it", func(string) bool { return tm.agentStatus("1:1") == "" })
}
