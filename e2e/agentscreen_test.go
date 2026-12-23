package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// fakeClaude writes a script named claude that draws and runs hooks as
// Claude Code 2.1.332 does. It reads "work" (send a prompt), "ask" (ask to
// run a command) or "esc", which interrupts or says no without any hook.
func fakeClaude(t *testing.T) string {
	t.Helper()
	// A short path, so the command fits on one line.
	dir, err := os.MkdirTemp("/tmp", "mx")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	script := filepath.Join(dir, "claude")
	body := `#!/bin/sh
hook() { printf '%s' "$1" | "$FLOE_BIN" agent report --hook --kind claude >/dev/null; }
title() { printf '\033]0;%s\007' "$1"; }
promptbox() { printf '%s\n' '────────────────' '❯ ' '────────────────' '  ⏸ manual mode on'; }
hook '{"hook_event_name":"SessionStart","source":"startup"}'
title '✳ Claude Code'
promptbox
while read -r line; do
	clear
	case "$line" in
	work)
		hook '{"hook_event_name":"UserPromptSubmit","prompt":"count"}'
		title '◐ Counting'
		printf '%s\n' 'one' 'two' '✻ Counting… (3s)' ''
		promptbox
		printf '%s\n' '  ⏸ manual mode on · esc to interrupt'
		;;
	ask)
		hook '{"hook_event_name":"UserPromptSubmit","prompt":"rm"}'
		hook '{"hook_event_name":"PreToolUse","tool_name":"Bash","tool_input":{"command":"rm -rf build"}}'
		title '✳ Counting'
		printf '%s\n' ' Bash command' '   rm -rf build' ' Do you want to proceed?' ' ❯ 1. Yes' '   2. No' ' Esc to cancel · Tab to amend'
		hook '{"hook_event_name":"Notification","notification_type":"permission_prompt","message":"Claude needs your permission to use Bash"}'
		;;
	esc)
		title '✳ Counting'
		printf '%s\n' '  ⎿  Interrupted · What should Claude do instead?'
		promptbox
		;;
	esac
done
`
	if err := os.WriteFile(script, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	return script
}

func (tm *term) waitTitle(prefix string) {
	tm.t.Helper()
	tm.waitUntil("the title "+prefix, func(string) bool {
		return strings.HasPrefix(tm.lines()[0], prefix)
	})
}

// Escape interrupts Claude Code without running a hook, so the screen has
// to tell floe that the turn is over.
func TestAnInterruptedAgentIsNotLeftWorking(t *testing.T) {
	tm := launch(t, 100, 30)
	tm.waitFor(" 1 sh ")
	tm.waitPrompts(1)
	tm.typeLine(fakeClaude(t))
	tm.waitTitle("╭─ 1 claude ─")

	tm.typeLine("work")
	tm.waitTitle("╭─ 1 claude • ─")

	tm.typeLine("esc")
	tm.waitFor("Interrupted")
	tm.waitTitle("╭─ 1 claude ─")
	if out := tm.mustFloe("agent", "list"); !strings.Contains(out, "claude  idle") {
		t.Fatalf("list:\n%s", out)
	}
}

// Saying no to a question with escape runs no hook either.
func TestAnAgentToldNoStopsAsking(t *testing.T) {
	tm := launch(t, 100, 30)
	tm.waitFor(" 1 sh ")
	tm.waitPrompts(1)
	tm.typeLine(fakeClaude(t))
	tm.waitTitle("╭─ 1 claude ─")

	tm.typeLine("ask")
	tm.waitTitle("╭─ 1 claude ? ─")

	tm.typeLine("esc")
	tm.waitFor("Interrupted")
	tm.waitTitle("╭─ 1 claude ─")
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
	tm := launch(t, 100, 30)
	tm.waitFor(" 1 sh ")
	tm.waitPrompts(1)
	tm.typeLine(fakeClaude(t))
	tm.waitTitle("╭─ 1 claude ─")

	tm.typeLine("work")
	tm.waitTitle("╭─ 1 claude • ─")
	tm.hook(1, `{"hook_event_name":"PreToolUse","tool_name":"Agent","tool_input":{"description":"Map it","subagent_type":"Explore"}}`)
	tm.hook(1, `{"hook_event_name":"PreToolUse","tool_name":"Read","agent_id":"a1","agent_type":"Explore"}`)
	time.Sleep(time.Second) // for floe to have seen it at work
	tm.typeLine("esc")
	tm.waitFor("Interrupted")
	tm.waitAgent("idle")

	tm.typeLine("work")
	tm.hook(1, `{"hook_event_name":"PreToolUse","tool_name":"Agent","tool_input":{"description":"Survey","subagent_type":"Plan","run_in_background":true}}`)
	tm.hook(1, `{"hook_event_name":"PostToolUse","tool_name":"Agent","tool_input":{"description":"Survey","subagent_type":"Plan","run_in_background":true},"tool_response":{"status":"async_launched","agentId":"b1"}}`)
	time.Sleep(time.Second)
	tm.typeLine("esc")
	tm.waitFor("Interrupted")
	time.Sleep(time.Second)
	tm.waitAgent("working")
}

// The hook that says a subagent's call is over runs only once the command it
// was allowed has finished, which can take long.
func TestAnAnsweredSubagentStopsAsking(t *testing.T) {
	tm := launch(t, 100, 30)
	tm.waitFor(" 1 sh ")
	tm.waitPrompts(1)
	tm.typeLine(fakeClaude(t))
	tm.waitTitle("╭─ 1 claude ─")

	tm.typeLine("ask")
	tm.waitTitle("╭─ 1 claude ? ─")
	tm.hook(1, subagentAsks)
	time.Sleep(time.Second) // for floe to have seen it ask
	tm.typeLine("work")
	tm.waitAgent("working")
}
