package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// fakeClaude writes a script named claude that draws what Claude Code
// 2.1.332 draws and runs the hooks it runs, as seen from a real one. It
// reads a line for each thing the user does: "work" sends a prompt,
// "ask" has it ask to run a command, and "esc" is the escape key, which
// interrupts a turn or says no to a question without any hook running.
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
hook() { printf '%s' "$1" | "$FLOE_BIN" agent report --hook --kind claude; }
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

// waitTitle waits for the first window's title bar to start with prefix.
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

// Saying no to a question with escape runs no hook either: the agent is
// back at its prompt and no longer needs anyone.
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
