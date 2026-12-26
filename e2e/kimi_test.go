package e2e

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestAgentInstallKimiHooks(t *testing.T) {
	t.Parallel()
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
	says("floe goes by the screen of these", "agent", "status")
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
	says("Removed floe's hooks from "+file, "agent", "uninstall", "kimi")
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
	t.Parallel()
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
	tm.waitAsks("Kimi needs your permission to use Bash")
	hook(`{"hook_event_name":"PermissionResult","agent_id":"main","turn_id":0,"tool_name":"Bash","tool_call_id":"c1","decision":"approved"}`)
	tm.waitStatusOf("1:1", "working")
	hook(`{"hook_event_name":"PreToolUse","agent_id":"main","tool_name":"Agent","tool_call_id":"c2","tool_input":{"description":"Survey the tests","subagent_type":"explore","run_in_background":true}}`)
	hook(`{"hook_event_name":"TurnStarted","agent_id":"agent-0","turn_id":0,"origin_kind":"system_trigger"}`)
	tm.waitSidebar("      Survey the tests")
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

// Kimi Code tells of what goes on in the background, and of each subagent of a
// swarm, by TaskStarted alone.
func TestKimisSwarmAndBackgroundQuestionShow(t *testing.T) {
	t.Parallel()
	tm := startPlayer(t, "kimi", "HOOKING "+plainPlayer, "ready")
	tm.leaveWindow()
	hook := func(input string) {
		t.Helper()
		tm.play("1", playerRequest{Kind: "kimi", Input: input})
	}
	hook(`{"hook_event_name":"TurnStarted","agent_id":"main","turn_id":0,"origin_kind":"user"}`)
	tm.waitStatusOf("1:1", "working")
	hook(`{"hook_event_name":"PreToolUse","agent_id":"main","tool_name":"AgentSwarm","tool_call_id":"c1","tool_input":{"description":"Review the packages","prompt_template":"Review {{item}}","items":["a","b"]}}`)
	hook(`{"hook_event_name":"TurnStarted","agent_id":"agent-0","turn_id":0,"origin_kind":"system_trigger"}`)
	hook(`{"hook_event_name":"TaskStarted","agent_id":"main","task_id":"agent-0","kind":"agent","description":"Review the packages #1 (coder)","status":"running","detached":false}`)
	hook(`{"hook_event_name":"TaskStarted","agent_id":"main","task_id":"agent-1","kind":"agent","description":"Review the packages #2 (coder)","status":"running","detached":false}`)
	hook(`{"hook_event_name":"TurnStarted","agent_id":"agent-1","turn_id":0,"origin_kind":"system_trigger"}`)
	tm.waitSidebar("      Review the packages #1")
	tm.waitSidebar("      Review the packages #2")
	hook(`{"hook_event_name":"Stop","agent_id":"agent-0","turn_id":0}`)
	hook(`{"hook_event_name":"Interrupt","agent_id":"agent-1","turn_id":0,"reason":"cancelled"}`)
	hook(`{"hook_event_name":"PostToolUse","agent_id":"main","tool_name":"AgentSwarm","tool_call_id":"c1","tool_output":"<agent_swarm_result>"}`)

	hook(`{"hook_event_name":"PreToolUse","agent_id":"main","tool_name":"AskUserQuestion","tool_call_id":"c2","tool_input":{"background":true,"questions":[{"question":"Which database?"}]}}`)
	hook(`{"hook_event_name":"PostToolUse","agent_id":"main","tool_name":"AskUserQuestion","tool_call_id":"c2","tool_output":"task_id: task-7\nstatus: running"}`)
	hook(`{"hook_event_name":"TaskStarted","agent_id":"main","task_id":"task-7","kind":"question","description":"Which database?","status":"running","detached":true}`)
	tm.waitStatusOf("1:1", "blocked")
	tm.waitAsks("Which database?")
	hook(`{"hook_event_name":"Stop","agent_id":"main","turn_id":0}`)
	// The end of the turn takes back what was asked in it.
	tm.waitStatusOf("1:1", "idle")
}

// kimiPermission is the prompt of Kimi Code 2.11.0, captured in a floe window.
const kimiPermission = kimiRule +
	"   ▶ Run this command?\r\n\r\n   cwd: /srv/repo\r\n   $ %s\r\n\r\n" +
	"   ▶ 1. Approve once\r\n     2. Approve for this session\r\n     3. Reject\r\n     4. Reject with feedback\r\n\r\n" +
	"   ↑/↓ select · 1/2/3/4 choose · ↵ confirm\r\n" + kimiRule

const kimiRule = " ──────────────────────────────────────\r\n"

// Kimi Code reads one key for each dialog and shows the next at once, so what is
// typed too much would answer that one.
func TestAnswerKimiOneRequestAtATime(t *testing.T) {
	t.Parallel()
	a := &asking{term: startPlayer(t, "kimi", "HOOKING "+plainPlayer, "ready")}
	a.leaveWindow()
	hook := func(event, call, rest string) {
		t.Helper()
		a.play("1", playerRequest{Kind: "kimi", Input: fmt.Sprintf(
			`{"hook_event_name":%q,"client_type":"kimi_code_cli","agent_id":"main","turn_id":0,"tool_name":"Bash","tool_call_id":%q%s}`, event, call, rest)})
	}
	asks := func(call, command, more string) {
		t.Helper()
		input := fmt.Sprintf(`,"tool_input":{"command":%q%s}`, command, more)
		hook("PreToolUse", call, input)
		hook("PermissionRequest", call, `,"display":{"cwd":"/srv/repo"}`+input)
	}
	picked := func(key string) {
		t.Helper()
		a.waitUntil("the key to arrive", func(string) bool {
			return strings.Contains(a.mustFloe("read", "-t", "1:1"), fmt.Sprintf("picked %q", key))
		})
	}
	hook("TurnStarted", "", `,"origin_kind":"user"`)
	asks("c1", "make", "")
	asks("c2", "rm -rf precious", `,"run_in_background":true`)
	a.does(1, "permit make")
	first := a.waitQuestion(asked)
	if it := first.Items[0]; it.Header != "Run this command?" || it.Text != "$ make" || it.Dir != "/srv/repo" || len(it.Options) != 4 {
		t.Fatalf("question: %+v", first)
	}
	if r := a.answer(first.ID, "2"); r.code != 2 {
		t.Fatalf("approving more than what shows: %+v", r)
	}
	if r := a.answer(first.ID, "1"); r.code != 0 {
		t.Fatalf("%+v", r)
	}
	picked("1")
	hook("PermissionResult", "c1", `,"decision":"approved"`)
	a.does(1, "permit rm -rf precious")
	second := a.waitQuestion(func(q *questionSeen) bool { return q != nil && q.ID != first.ID })
	if it := second.Items[0]; it.Header != "Run this command? It runs in the background." || it.Text != "$ rm -rf precious" {
		t.Fatalf("question: %+v", second)
	}
	a.refused(a.answer(first.ID, "1"), "no longer asks")
	a.staysFor(time.Second, "asked", func() bool {
		return strings.Contains(a.mustFloe("read", "-t", "1:1"), "4. Reject with feedback")
	})
	if r := a.answer(second.ID, "3"); r.code != 0 {
		t.Fatalf("%+v", r)
	}
	picked("3")
}
