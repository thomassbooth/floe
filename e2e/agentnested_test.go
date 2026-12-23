package e2e

import (
	"fmt"
	"os/exec"
	"slices"
	"strings"
	"testing"
)

// session runs a hook of the Claude Code conversation in window 1's pane, and
// returns what it adds to that conversation's context.
func (tm *term) session(id, event, rest string) string {
	tm.t.Helper()
	cmd := exec.Command(binary, "agent", "report", "--hook", "--kind", "claude")
	cmd.Env = append(slices.Clone(tm.env), "FLOE_PANE=1")
	cmd.Stdin = strings.NewReader(fmt.Sprintf(`{"session_id":%q,"hook_event_name":%q%s}`, id, event, rest))
	out, err := cmd.CombinedOutput()
	if err != nil {
		tm.t.Fatalf("hook %s of %s: %v: %s", event, id, err, out)
	}
	return string(out)
}

// An agent that another one runs, as claude -p from a script, inherits its
// window's environment, and so runs floe's hooks for the same window.
func TestAnAgentRunByAnotherLeavesItsWindowAlone(t *testing.T) {
	tm := launch(t, 100, 30)
	tm.waitFor(" 1 sh ")
	tm.waitPrompts(1)
	list := func(when string, want ...string) {
		t.Helper()
		out := tm.mustFloe("agent", "list", "--json")
		for _, w := range want {
			if !strings.Contains(out, w) {
				t.Fatalf("%s: want %s in\n%s", when, w, out)
			}
		}
	}

	tm.session("outer", "SessionStart", `,"source":"startup"`)
	tm.session("outer", "UserPromptSubmit", `,"prompt":"review it"`)
	tm.floePane("agent", "describe", "Reviewing the parser")
	tm.session("outer", "PreToolUse", `,"tool_name":"Agent","tool_input":{"description":"Map it","subagent_type":"Explore","run_in_background":true}`)
	tm.session("outer", "PreToolUse", `,"tool_name":"Bash","tool_use_id":"t1","tool_input":{"command":"claude -p hello"}`)
	whole := []string{`"state": "working"`, "Reviewing the parser", "Map it"}
	list("before", whole...)

	tm.session("inner", "SessionStart", `,"source":"startup"`)
	list("the other starts", whole...)
	if out := tm.session("inner", "UserPromptSubmit", `,"prompt":"hello"`); out != "" {
		t.Errorf("the other was told about a window that is not its own: %s", out)
	}
	tm.session("inner", "Stop", "")
	list("the other stops", whole...)
	tm.session("inner", "SessionEnd", `,"reason":"other"`)
	list("the other ends", whole...)

	tm.session("outer", "Stop", `,"background_tasks":[]`)
	list("the window's own stops", `"state": "idle"`)
	// The same program goes on in another conversation.
	tm.session("outer", "SessionEnd", `,"reason":"clear"`)
	tm.session("next", "SessionStart", `,"source":"clear"`)
	tm.session("next", "UserPromptSubmit", `,"prompt":"now this"`)
	list("after /clear", `"state": "working"`)
	tm.session("next", "SessionEnd", `,"reason":"prompt_input_exit"`)
	if out := tm.mustFloe("agent", "list", "--json"); strings.Contains(out, "claude") {
		t.Fatalf("the agent should have gone:\n%s", out)
	}
	tm.session("new", "SessionStart", `,"source":"startup"`)
	list("another in its place", `"state": "idle"`)
}

func (tm *term) floePane(args ...string) {
	tm.t.Helper()
	cmd := exec.Command(binary, args...)
	cmd.Env = append(slices.Clone(tm.env), "FLOE_PANE=1")
	if out, err := cmd.CombinedOutput(); err != nil {
		tm.t.Fatalf("floe %v: %v: %s", args, err, out)
	}
}
