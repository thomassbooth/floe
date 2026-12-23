package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAgentInstallMastraCodeHooks(t *testing.T) {
	tm := launch(t, 100, 30)
	tm.waitFor(" 1 sh ")
	home := t.TempDir()
	tm.env = append(tm.env, "HOME="+home, "CODEX_HOME="+t.TempDir(), "CLAUDE_CONFIG_DIR="+t.TempDir())
	file := filepath.Join(home, ".mastracode", "hooks.json")
	says := func(want string, args ...string) {
		t.Helper()
		if out := tm.mustFloe(args...); !strings.Contains(out, want) {
			t.Fatalf("%q does not say %q:\n%s", args, want, out)
		}
	}
	says("not installed; floe agent install mastracode adds them to "+file, "agent", "status")
	says("Added floe's hooks to "+file, "agent", "install", "mastracode")
	says("installed in "+file, "agent", "status")
	says("already in "+file, "agent", "install", "mastracode")
	says("Removed 10 hooks of floe's from "+file, "agent", "uninstall", "mastracode")
	if after, _ := os.ReadFile(file); string(after) != "{}\n" {
		t.Fatalf("after uninstall:\n%s", after)
	}
}

func TestMastraCodeIsFollowedByItsHooks(t *testing.T) {
	tm := startPlayer(t, "mastracode", "HOOKING "+plainPlayer, "ready")
	tm.leaveWindow()
	hook := func(input string) {
		t.Helper()
		tm.play("1", playerRequest{Kind: "mastracode", Input: input})
	}
	hook(`{"hook_event_name":"AgentStart","run_id":"r1"}`)
	tm.waitStatusOf("1:1", "working")
	hook(`{"hook_event_name":"PermissionRequest","run_id":"r1","permission_kind":"ask_question","tool_call_id":"c1","tool_name":"ask_user","tool_input":{"question":"Which store?"}}`)
	tm.waitStatusOf("1:1", "blocked")
	tm.waitFor("─ Which store? ─")
	hook(`{"hook_event_name":"AgentEnd","run_id":"r1","stop_reason":"suspended"}`)
	hook(`{"hook_event_name":"PermissionResult","run_id":"r1","permission_kind":"ask_question","tool_call_id":"c1","tool_name":"ask_user","decision":"answered"}`)
	hook(`{"hook_event_name":"AgentStart","run_id":"r2"}`)
	tm.waitStatusOf("1:1", "working")
	hook(`{"hook_event_name":"SubagentStart","run_id":"r2","tool_call_id":"a1","agent_type":"explore","task":"Survey the tests"}`)
	tm.waitSidebar("   └ • Survey the tests")
	hook(`{"hook_event_name":"SubagentEnd","run_id":"r2","tool_call_id":"a1","agent_type":"explore","result":"ok","is_error":false,"duration_ms":5}`)
	tm.waitSidebar("   └ ✓ Survey the tests")
	hook(`{"hook_event_name":"AgentEnd","run_id":"r2","stop_reason":"complete"}`)
	tm.waitStatusOf("1:1", "done")
	hook(`{"hook_event_name":"AgentStart","run_id":"r3"}`)
	hook(`{"hook_event_name":"AgentEnd","run_id":"r3","stop_reason":"error"}`)
	tm.waitStatusOf("1:1", "failed")
}
