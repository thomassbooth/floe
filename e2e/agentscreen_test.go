package e2e

import (
	"strings"
	"testing"
	"time"
)

func (tm *term) waitTitle(prefix string) {
	tm.t.Helper()
	tm.waitUntil("the title "+prefix, func(string) bool {
		return strings.HasPrefix(tm.lines()[0], prefix)
	})
}

// waitTab waits for a tab, with its marker or with two spaces for none.
func (tm *term) waitTab(tab string) {
	tm.t.Helper()
	tm.waitUntil("the tab "+tab, func(string) bool { return strings.Contains(tm.statusLine(), " "+tab) })
}

// waitAsks waits for an agent to ask text.
func (tm *term) waitAsks(text string) {
	tm.t.Helper()
	tm.waitUntil("an agent to ask "+text, func(string) bool { return strings.Contains(tm.mustFloe("agent", "list"), text) })
}

// Escape interrupts Claude Code without running a hook, so the screen has
// to tell floe that the turn is over.
func TestAnInterruptedAgentIsNotLeftWorking(t *testing.T) {
	t.Parallel()
	tm := launch(t, 100, 30)
	tm.waitFor(" 1 sh ")
	tm.waitPrompts(1)
	tm.typeLine(fakeClaude(t))
	tm.waitTab("1 claude  ")

	tm.typeLine("work")
	tm.waitTab("1 claude •")

	tm.typeLine("esc")
	tm.waitFor("Interrupted")
	tm.waitTab("1 claude  ")
	if out := tm.mustFloe("agent", "list"); !strings.Contains(out, "claude  idle") {
		t.Fatalf("list:\n%s", out)
	}
}

// Saying no to a question with escape runs no hook either.
func TestAnAgentToldNoStopsAsking(t *testing.T) {
	t.Parallel()
	tm := launch(t, 100, 30)
	tm.waitFor(" 1 sh ")
	tm.waitPrompts(1)
	tm.typeLine(fakeClaude(t))
	tm.waitTab("1 claude  ")

	tm.typeLine("ask")
	tm.waitTab("1 claude ?")

	tm.typeLine("esc")
	tm.waitFor("Interrupted")
	tm.waitTab("1 claude  ")
	out := tm.mustFloe("agent", "list")
	if !strings.Contains(out, "claude  idle") || strings.Contains(out, "permission") {
		t.Fatalf("list:\n%s", out)
	}
}

const subagentAsks = `{"hook_event_name":"Notification","notification_type":"permission_prompt","message":"Allow it?","agent_id":"a1","agent_type":"Explore"}`

func (tm *term) waitAgent(want string) {
	tm.t.Helper()
	var out string
	tm.waitUntil("the agent to be "+want, func(string) bool {
		out = tm.mustFloe("agent", "list")
		return strings.Contains(out, "claude  "+want)
	})
}

// Nor does any hook say that the subagents it waited for are interrupted too,
// while those in the background go on.
func TestInterruptingAnAgentInterruptsItsSubagents(t *testing.T) {
	t.Parallel()
	tm := launch(t, 100, 30)
	tm.waitFor(" 1 sh ")
	tm.waitPrompts(1)
	tm.typeLine(fakeClaude(t))
	tm.waitTab("1 claude  ")

	tm.typeLine("work")
	tm.waitTab("1 claude •")
	tm.hook(1, `{"hook_event_name":"PreToolUse","tool_name":"Agent","tool_input":{"description":"Map it","subagent_type":"Explore"}}`)
	tm.hook(1, `{"hook_event_name":"PreToolUse","tool_name":"Read","tool_use_id":"t3","agent_id":"a1","agent_type":"Explore"}`)
	time.Sleep(time.Second) // for floe to have seen it at work
	tm.typeLine("esc")
	tm.waitFor("Interrupted")
	tm.waitAgent("idle")

	tm.typeLine("work")
	tm.hook(1, `{"hook_event_name":"PreToolUse","tool_name":"Agent","tool_use_id":"t2","tool_input":{"description":"Survey","subagent_type":"Plan","run_in_background":true}}`)
	tm.hook(1, `{"hook_event_name":"PostToolUse","tool_name":"Agent","tool_use_id":"t2","tool_input":{"description":"Survey","subagent_type":"Plan","run_in_background":true},"tool_response":{"status":"async_launched","agentId":"b1"}}`)
	time.Sleep(time.Second)
	tm.typeLine("esc")
	tm.waitFor("Interrupted")
	time.Sleep(time.Second)
	tm.waitAgent("working")
}

// The hook that says a subagent's call is over runs only once the command it
// was allowed has finished, which can take long.
func TestAnAnsweredSubagentStopsAsking(t *testing.T) {
	t.Parallel()
	tm := launch(t, 100, 30)
	tm.waitFor(" 1 sh ")
	tm.waitPrompts(1)
	tm.typeLine(fakeClaude(t))
	tm.waitTab("1 claude  ")

	tm.typeLine("ask")
	tm.waitTab("1 claude ?")
	tm.hook(1, subagentAsks)
	time.Sleep(time.Second) // for floe to have seen it ask
	tm.typeLine("work")
	tm.waitAgent("working")
}
