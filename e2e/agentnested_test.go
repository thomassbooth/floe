package e2e

import (
	"fmt"
	"strings"
	"testing"
)

// session runs a hook of the Claude Code conversation id in the player called
// name, and returns what it adds to that conversation's context.
func (tm *term) session(name, id, event, rest string) string {
	tm.t.Helper()
	return tm.play(name, playerRequest{Kind: "claude", Input: fmt.Sprintf(`{"session_id":%q,"hook_event_name":%q%s}`, id, event, rest)})
}

// An agent that another one runs, as claude -p from a script, inherits its
// window's environment, and so runs floe's hooks for the same window.
func TestAnAgentRunByAnotherLeavesItsWindowAlone(t *testing.T) {
	t.Parallel()
	tm := launch(t, 100, 30)
	tm.waitFor(" 1 sh ")
	tm.waitPrompts(1)
	// The agents here report from outside the window. floe hides them if it only
	// then finds the shell at its prompt, so have it look before they start.
	tm.typeLine("cat")
	tm.waitFor(" 1 cat ")
	tm.send("\x04")
	tm.waitFor(" 1 sh ")
	list := func(when string, want ...string) {
		t.Helper()
		out := tm.mustFloe("agent", "list", "--json")
		for _, w := range want {
			if !strings.Contains(out, w) {
				t.Fatalf("%s: want %s in\n%s", when, w, out)
			}
		}
	}

	tm.session("1", "outer", "SessionStart", `,"source":"startup"`)
	tm.session("1", "outer", "UserPromptSubmit", `,"prompt":"review it"`)
	tm.floePane("agent", "describe", "Reviewing the parser")
	tm.session("1", "outer", "PreToolUse", `,"tool_name":"Agent","tool_input":{"description":"Map it","subagent_type":"Explore","run_in_background":true}`)
	tm.session("1", "outer", "SubagentStart", `,"agent_id":"a1","agent_type":"Explore"`)
	tm.session("1", "outer", "PreToolUse", `,"tool_name":"Bash","tool_use_id":"t1","tool_input":{"command":"claude -p hello"}`)
	whole := []string{`"state": "working"`, "Reviewing the parser", "Map it"}
	list("before", whole...)

	tm.play("1", playerRequest{Run: "inner"})
	tm.session("inner", "inner", "SessionStart", `,"source":"startup"`)
	list("the other starts", whole...)
	if out := tm.session("inner", "inner", "UserPromptSubmit", `,"prompt":"hello"`); out != "" {
		t.Errorf("the other was told about a window that is not its own: %s", out)
	}
	tm.session("inner", "inner", "Stop", "")
	list("the other stops", whole...)
	tm.session("inner", "inner", "SessionEnd", `,"reason":"other"`)
	list("the other ends", whole...)

	tm.session("1", "outer", "Stop", `,"background_tasks":[]`)
	list("the window's own stops", `"state": "idle"`)
	// The same program goes on in another conversation.
	tm.session("1", "outer", "SessionEnd", `,"reason":"clear"`)
	tm.session("1", "next", "SessionStart", `,"source":"clear"`)
	tm.session("1", "next", "UserPromptSubmit", `,"prompt":"now this"`)
	list("after /clear", `"state": "working"`)
	tm.session("1", "next", "SessionEnd", `,"reason":"prompt_input_exit"`)
	if out := tm.mustFloe("agent", "list", "--json"); strings.Contains(out, "claude") {
		t.Fatalf("the agent should have gone:\n%s", out)
	}
	tm.play("1", playerRequest{Run: "second"})
	tm.session("second", "new", "SessionStart", `,"source":"startup"`)
	list("another in its place", `"state": "idle"`)
}

func (tm *term) floePane(args ...string) {
	tm.t.Helper()
	tm.play("1", playerRequest{Args: args})
}
