package hooks

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/thomassbooth/floe/internal/agent"
	"github.com/thomassbooth/floe/internal/observed"
)

// The shapes are those of https://antigravity.google/docs/hooks for CLI 1.6.3.
const (
	agyLead  = `"conversationId":"c1","rootConversationId":"c1","cwd":"/src",`
	agyChild = `"conversationId":"k1","rootConversationId":"c1","cwd":"/src",`
)

func TestAntigravityIsFollowedThroughItsTurns(t *testing.T) {
	t.Parallel()
	agy := func(who, event, rest string) string {
		if rest != "" {
			rest = "," + rest
		}
		return `{` + who + `"hookEventName":"` + event + `"` + rest + `}`
	}
	tool := func(id, name, args string) string {
		return `"toolCall":{"id":"` + id + `","name":"` + name + `","args":` + args + `},"stepIdx":3`
	}
	stop := func(why, err string) string {
		return `"executionNum":0,"terminationReason":"` + why + `","error":"` + err + `","fullyIdle":true`
	}
	run := tool("t1", "run_command", `{"CommandLine":"make"}`)
	ask := tool("t2", "ask_question", `{"questions":[{"question":"Which one?","options":["a","b"]}]}`)
	kill := tool("t3", "manage_subagents", `{"Action":"kill","ConversationIds":["k1"]}`)
	follow(t, readAntigravity, []happened{
		{agy(agyLead, "PreInvocation", `"invocationNum":0,"lastUserInput":"build it"`), "working turn 1"},
		{agy(agyLead, "PreToolUse", run), ""},
		{agy(agyLead, "PostToolUse", run+`,"result":"ok"`), ""},
		{agy(agyLead, "PreInvocation", `"invocationNum":1,"lastUserInput":"build it"`), ""},
		{agy(agyLead, "PreToolUse", ask), "input turn 1"},
		{agy(agyLead, "PostToolUse", ask), "working turn 1"},
		{agy(agyLead, "Stop", stop("NO_TOOL_CALL", "")), "idle turn 1"},

		{agy(agyLead, "PreInvocation", `"invocationNum":0`), "working turn 2"},
		{agy(agyLead, "PreToolUse", run), ""},
		{agy(agyLead, "Stop", stop("USER_CANCELED", "")), "idle turn 2"},
		{agy(agyLead, "PreInvocation", `"invocationNum":0`), "working turn 3"},
		{agy(agyLead, "Stop", stop("ERROR", "quota exceeded")), "failed turn 3"},

		// Subagents outlive the turn that starts them, and wake up again.
		{agy(agyLead, "PreInvocation", `"invocationNum":0`), "working turn 4"},
		{agy(agyChild, "PreInvocation", `"invocationNum":0,"lastUserInput":"Read the docs\nall of them"`), "working turn 4, Read the docs working turn 1"},
		{agy(agyLead, "Stop", stop("NO_TOOL_CALL", "")), "idle turn 4, Read the docs working turn 1"},
		{agy(agyChild, "PreToolUse", ask), "idle turn 4, Read the docs input turn 1"},
		{agy(agyChild, "PostToolUse", ask), "idle turn 4, Read the docs working turn 1"},
		{agy(agyChild, "Stop", stop("NO_TOOL_CALL", "")), "idle turn 4, Read the docs exited turn 1"},
		{agy(agyLead, "PreInvocation", `"invocationNum":0`), "working turn 5, Read the docs exited turn 1"},
		{agy(agyChild, "PreInvocation", `"invocationNum":0,"lastUserInput":"Read more"`), "working turn 5, Read more working turn 1"},
		{agy(agyLead, "PreToolUse", kill), ""},
		{agy(agyLead, "PostToolUse", kill), "working turn 5, Read more exited turn 1"},
	})
}

// The reasons are those that the docs list for a Stop hook's terminationReason.
func TestAnAntigravityTurnCutShortAtALimitIsNoAnswer(t *testing.T) {
	t.Parallel()
	for reason, why := range map[string]string{
		"MAX_INVOCATIONS":           "It reached its limit of model calls",
		"MAX_FORCED_INVOCATIONS":    "It reached its limit of model calls",
		"MAX_TOKEN_BUDGET_EXCEEDED": "It used up its token budget",
	} {
		in := `{` + agyLead + `"hookEventName":"Stop","terminationReason":"` + reason + `","fullyIdle":true}`
		wantFollows(t, antigravityHarness, []string{`{` + agyLead + `"hookEventName":"PreInvocation","invocationNum":0}`, in},
			"working turn 1", "failed turn 1")
		r, err := readAntigravity([]byte(in))
		if err != nil || len(r.Observations) != 1 {
			t.Fatalf("%s: %+v, %v", reason, r, err)
		}
		if end, _ := r.Observations[0].What.(observed.TurnEnded); end.How != agent.Failed || end.Why != why || end.Said != "" {
			t.Errorf("%s: %+v", reason, end)
		}
	}
}

func TestAntigravityThatDoesNotTellSubagentsApartSaysNothing(t *testing.T) {
	t.Parallel()
	r, err := readAntigravity([]byte(`{"conversationId":"k1","hookEventName":"Stop","terminationReason":"NO_TOOL_CALL"}`))
	if err != nil || len(r.Observations) != 0 {
		t.Errorf("%+v, %v", r, err)
	}
	if _, err := readAntigravity([]byte(`[`)); err == nil {
		t.Error("broken input is no error")
	}
}

func TestOnlyTheAgentsOwnDirectoryCounts(t *testing.T) {
	t.Parallel()
	lead, _ := readAntigravity([]byte(`{` + agyLead + `"hookEventName":"PreInvocation"}`))
	child, _ := readAntigravity([]byte(`{` + agyChild + `"hookEventName":"PreInvocation"}`))
	if lead.Dir != "/src" || child.Dir != "" {
		t.Errorf("%q and %q", lead.Dir, child.Dir)
	}
}

const agyUserHooks = `{
  "lint": {
    "PostToolUse": [
      {
        "matcher": "edit_file",
        "hooks": [
          {
            "type": "command",
            "command": "make lint && echo '<ok>'"
          }
        ]
      }
    ]
  }
}
`

func TestAntigravityHooksComeAndGo(t *testing.T) {
	t.Parallel()
	comesAndGoes(t, antigravityHarness, "")
	got := comesAndGoes(t, antigravityHarness, agyUserHooks)
	if !strings.HasPrefix(got, strings.TrimSuffix(agyUserHooks, "\n}\n")) {
		t.Errorf("the user's hooks changed:\n%s", got)
	}
}

func TestAntigravityHooksAreUpdatedAndStayDisabled(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "hooks.json")
	old := `{"floe": {"enabled": false, "Stop": [{"type": "command", "command": "[ -z \"$FLOE_PANE\" ] || floe agent report --hook --kind antigravity"}]}}`
	if err := os.WriteFile(path, []byte(old), 0o644); err != nil {
		t.Fatal(err)
	}
	if st, err := antigravityHarness.Status(path); err != nil || st.Current() || st.None() || st.Stale != 1 {
		t.Errorf("status of old hooks: %+v, %v", st, err)
	}
	if _, err := antigravityHarness.Install(path); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(path)
	if st, _ := antigravityHarness.Status(path); !st.Current() || !strings.Contains(string(data), `"enabled": false`) {
		t.Errorf("%+v\n%s", st, data)
	}
}

func TestAntigravityFilesThatAreNotFloesAreLeftAlone(t *testing.T) {
	t.Parallel()
	for _, in := range []string{`{"floe": `, `[]`, `{"floe": {"Stop": [{"type": "command", "command": "mine"}]}}`, `{"floe": 3}`} {
		path := filepath.Join(t.TempDir(), "hooks.json")
		if err := os.WriteFile(path, []byte(in), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := antigravityHarness.Install(path); err == nil {
			t.Errorf("%s: installed", in)
		}
		if _, err := antigravityHarness.Uninstall(path); err == nil {
			t.Errorf("%s: uninstalled", in)
		}
		if left, _ := os.ReadFile(path); string(left) != in {
			t.Errorf("%s became %s", in, left)
		}
	}
}

func TestAntigravitysServerIsShared(t *testing.T) {
	t.Parallel()
	for args, want := range map[string]bool{"agy": false, "agy -c": false, "agy server run": true, "agy remote-control start": true, "agy --remote-control": false} {
		if got := antigravityShared(strings.Fields(args)); got != want {
			t.Errorf("%s: %v", args, got)
		}
	}
}
