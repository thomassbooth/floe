package e2e

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

// typed is a window with a player whose dialogs floe answers by typing.
type typed struct {
	*term
	kind string
}

func startTyped(t *testing.T, kind string) *typed {
	tm := startPlayer(t, kind, "HOOKING "+plainPlayer, "ready")
	tm.does(1, "draw rest")
	tm.waitStatusOf("1:1", kind+"  idle")
	return &typed{term: tm, kind: kind}
}

func (a *typed) hook(input string) {
	a.t.Helper()
	if said := a.play("1", playerRequest{Kind: a.kind, Input: input}); said != "" {
		a.t.Fatalf("the hook printed %q, which the agent would read", said)
	}
}

func (a *typed) question() *questionSeen {
	a.t.Helper()
	var list []struct{ Question *questionSeen }
	if err := json.Unmarshal([]byte(a.mustFloe("agent", "list", "--json", "--sandbox-text")), &list); err != nil {
		a.t.Fatal(err)
	}
	if len(list) != 1 {
		a.t.Fatalf("agents: %+v", list)
	}
	return list[0].Question
}

// asksTo waits for the question whether to run a command.
func (a *typed) asksTo(command string) *questionSeen {
	a.t.Helper()
	var q *questionSeen
	a.waitUntil("the question whether to "+command, func(string) bool {
		q = a.question()
		return q != nil && strings.HasPrefix(q.Items[0].Text, command+"\n")
	})
	return q
}

func (a *typed) answers(q *questionSeen, with string) {
	a.t.Helper()
	a.waitUntil("the answer to be taken", func(string) bool {
		return a.floe("", "agent", "answer", "--id", q.ID, "--", "1:1", with).code == 0
	})
	a.waitUntil("the key to arrive", func(string) bool {
		return strings.Contains(a.mustFloe("read", "-t", "1:1"), `picked "`+with+`"`)
	})
}

// All calls of a step are told of before the first of them is asked about.
func TestAnswerQwensQueuedCallsOneByOne(t *testing.T) {
	t.Parallel()
	a := startTyped(t, "qwen")
	a.hook(`{"hook_event_name":"UserPromptSubmit","prompt":"Touch"}`)
	a.hook(`{"hook_event_name":"PreToolUse","cwd":"/srv","tool_name":"run_shell_command","tool_use_id":"t1","tool_call_id":"c1","tool_input":{"command":"touch one.txt"}}`)
	a.hook(`{"hook_event_name":"PreToolUse","cwd":"/srv","tool_name":"run_shell_command","tool_use_id":"t2","tool_call_id":"c2","tool_input":{"command":"touch two.txt"}}`)
	a.hook(`{"hook_event_name":"Notification","notification_type":"permission_prompt","message":"Qwen Code needs your permission to use run_shell_command"}`)
	a.does(1, "permit touch one.txt")
	q := a.asksTo("touch one.txt")
	if it := q.Items[0]; it.Dir != "/srv" || len(it.Options) != 3 || it.Options[0].Label != "Yes, allow once" {
		t.Fatalf("question = %+v", q)
	}
	a.answers(q, "1")
	a.does(1, "permit touch two.txt")
	next := a.asksTo("touch two.txt")
	if r := a.floe("", "agent", "answer", "--id", q.ID, "--", "1:1", "1"); r.code != 1 {
		t.Fatalf("the first question can be answered again: %+v", r)
	}
	a.answers(next, "3")
	a.waitStatusOf("1:1", "qwen  working")
}

func TestAnswerGeminiWithWhatItsDialogLeavesOut(t *testing.T) {
	t.Parallel()
	a := startTyped(t, "gemini")
	calls := func(input string) {
		t.Helper()
		a.hook(`{"hook_event_name":"BeforeTool","cwd":"/srv","tool_name":"run_shell_command","tool_input":` + input + `}`)
	}
	asks := func() {
		t.Helper()
		a.hook(`{"hook_event_name":"Notification","notification_type":"ToolPermission","details":{"type":"exec"}}`)
		a.does(1, "permit touch one.txt")
		a.waitStatusOf("1:1", "gemini  blocked")
	}
	a.hook(`{"hook_event_name":"BeforeAgent","prompt":"Touch"}`)
	calls(`{"command":"touch one.txt","dir_path":"/srv/sub","is_background":true}`)
	asks()
	q := a.asksTo("touch one.txt")
	if it := q.Items[0]; it.Dir != "/srv/sub" || !strings.Contains(it.Text, "Not in the window: is_background: true") {
		t.Fatalf("question = %+v", q)
	}
	a.answers(q, "1")
	a.waitStatusOf("1:1", "gemini  working")
	a.hook(`{"hook_event_name":"AfterTool","tool_name":"run_shell_command","tool_input":{"command":"touch one.txt","dir_path":"/srv/sub","is_background":true}}`)

	// Its dialog is the same for both.
	calls(`{"command":"touch one.txt"}`)
	calls(`{"command":"touch one.txt","dir_path":"/srv/sub"}`)
	asks()
	a.staysFor(time.Second, "without a question", func() bool { return a.question() == nil })

	// A refusal runs no hook, and shows on the screen alone.
	a.send("3")
	a.waitUntil("the key to arrive", func(string) bool {
		return strings.Contains(a.mustFloe("read", "-t", "1:1"), `picked "3"`)
	})
	a.does(1, "draw rest")
	a.waitUntil("it to be at rest", func(string) bool {
		s := a.agentStatus("1:1")
		return strings.Contains(s, "idle") || strings.Contains(s, "done")
	})
	a.hook(`{"hook_event_name":"BeforeAgent","prompt":"Again"}`)
	calls(`{"command":"touch one.txt"}`)
	asks()
	if q := a.asksTo("touch one.txt"); q.Items[0].Dir != "/srv" {
		t.Fatalf("question = %+v", q)
	}
}
