package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAgentInstallKimiHooks(t *testing.T) {
	tm := launch(t, 100, 30)
	tm.waitFor(" 1 sh ")
	home := t.TempDir()
	tm.env = append(tm.env, "KIMI_CODE_HOME="+home, "CODEX_HOME="+t.TempDir(), "CLAUDE_CONFIG_DIR="+t.TempDir(), "PATH=/usr/bin:/bin")
	file := filepath.Join(home, "config.toml")
	const mine = "# mine\ndefault_model = \"k3\"\n\n[[hooks]] # my own\nevent = \"Stop\"\ncommand = \"say 'done'\""
	if err := os.WriteFile(file, []byte(mine), 0o600); err != nil {
		t.Fatal(err)
	}
	says := func(want string, args ...string) {
		t.Helper()
		if out := tm.mustFloe(args...); !strings.Contains(out, want) {
			t.Fatalf("%q does not say %q:\n%s", args, want, out)
		}
	}
	says("not installed; floe agent install kimi adds them to "+file, "agent", "status")
	says("Added floe's hooks to "+file, "agent", "install", "kimi")
	installed, err := os.ReadFile(file)
	if err != nil || !strings.HasPrefix(string(installed), mine) {
		t.Fatalf("%v:\n%s", err, installed)
	}
	if backup, _ := os.ReadFile(file + ".floe-backup"); string(backup) != mine {
		t.Errorf("the backup is:\n%s", backup)
	}
	says("installed in "+file, "agent", "status")
	says("already in "+file, "agent", "install", "kimi")
	says("Removed 10 hooks of floe's from "+file, "agent", "uninstall", "kimi")
	if after, _ := os.ReadFile(file); string(after) != mine {
		t.Fatalf("after uninstall:\n%s", after)
	}
	says("floe has no hooks in "+file, "agent", "uninstall", "kimi")

	const inline = "hooks = []\n"
	if err := os.WriteFile(file, []byte(inline), 0o600); err != nil {
		t.Fatal(err)
	}
	tm.expectExit(1, "not written as [[hooks]] tables", "agent", "install", "kimi")
	if after, _ := os.ReadFile(file); string(after) != inline {
		t.Fatalf("a file floe cannot add to was changed: %q", after)
	}
}

func TestKimiIsFollowedByItsHooks(t *testing.T) {
	tm := startPlayer(t, "kimi", "HOOKING "+plainPlayer, "ready")
	tm.leaveWindow()
	hook := func(input string) {
		t.Helper()
		tm.play("1", playerRequest{Kind: "kimi", Input: input})
	}
	hook(`{"hook_event_name":"TurnStarted","agent_id":"main","turn_id":0,"origin_kind":"user"}`)
	tm.waitStatusOf("1:1", "working")
	hook(`{"hook_event_name":"PreToolUse","agent_id":"main","tool_name":"Bash","tool_call_id":"c1","tool_input":{"command":"make"}}`)
	hook(`{"hook_event_name":"PermissionRequest","agent_id":"main","turn_id":0,"tool_name":"Bash","tool_call_id":"c1","tool_input":{"command":"make"}}`)
	tm.waitStatusOf("1:1", "blocked")
	tm.waitFor("─ Kimi needs your permission to use Bash ─")
	hook(`{"hook_event_name":"PermissionResult","agent_id":"main","turn_id":0,"tool_name":"Bash","tool_call_id":"c1","decision":"approved"}`)
	tm.waitStatusOf("1:1", "working")
	hook(`{"hook_event_name":"PreToolUse","agent_id":"main","tool_name":"Agent","tool_call_id":"c2","tool_input":{"description":"Survey the tests","subagent_type":"explore","run_in_background":true}}`)
	hook(`{"hook_event_name":"TurnStarted","agent_id":"agent-0","turn_id":0,"origin_kind":"system_trigger"}`)
	tm.waitSidebar("   └ • Survey the tests")
	hook(`{"hook_event_name":"Stop","agent_id":"main","turn_id":0}`)
	tm.waitStatusOf("1:1", "working")
	hook(`{"hook_event_name":"Stop","agent_id":"agent-0","turn_id":0}`)
	tm.waitStatusOf("1:1", "done")
	hook(`{"hook_event_name":"TurnStarted","agent_id":"main","turn_id":1,"origin_kind":"task"}`)
	tm.waitStatusOf("1:1", "working")
	hook(`{"hook_event_name":"StopFailure","agent_id":"main","error_type":"APIStatusError","error_message":"529 overloaded"}`)
	tm.waitStatusOf("1:1", "failed")
	tm.waitFor("─ 529 overloaded ─")
}
