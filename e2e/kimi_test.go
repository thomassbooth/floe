package e2e

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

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

// Kimi Code asks about two calls that it made at once, in the same words.
func TestAnAgentThatAsksTwiceIsBlockedUntilBothAreAnswered(t *testing.T) {
	t.Parallel()
	tm := startPlayer(t, "kimi", "HOOKING "+plainPlayer, "ready")
	tm.leaveWindow()
	hook := func(event, call string) {
		t.Helper()
		tm.play("1", playerRequest{Kind: "kimi", Input: fmt.Sprintf(
			`{"hook_event_name":%q,"client_type":"kimi_code_cli","agent_id":"main","turn_id":0,"tool_name":"Bash","tool_call_id":%q,"tool_input":{"command":%q}}`,
			event, call, call)})
	}
	hook("TurnStarted", "")
	for _, call := range []string{"c1", "c2"} {
		hook("PreToolUse", call)
		hook("PermissionRequest", call)
	}
	tm.waitStatusOf("1:1", "blocked")
	// A hook has its answer only once what it said shows.
	hook("PermissionResult", "c1")
	if got := tm.agentStatus("1:1"); !strings.Contains(got, "blocked") {
		t.Fatalf("a request is still open, but floe agent list says %q", got)
	}
	hook("PermissionResult", "c2")
	tm.waitStatusOf("1:1", "working")
}
