package e2e

import (
	"encoding/json"
	"strings"
	"testing"
)

// Grok Build's numbers have gaps, and the option without one approves everything
// from then on.
func TestAnswerGrokByTheNumberItShows(t *testing.T) {
	t.Parallel()
	tm := startPlayer(t, "grok", "HOOKING "+plainPlayer, "ready")
	question := func() *questionSeen {
		t.Helper()
		var list []struct{ Question *questionSeen }
		if err := json.Unmarshal([]byte(tm.mustFloe("agent", "list", "--json")), &list); err != nil {
			t.Fatal(err)
		}
		if len(list) != 1 {
			return nil
		}
		return list[0].Question
	}
	says := func(input string) {
		t.Helper()
		tm.play("1", playerRequest{Kind: "grok", Input: `{"sessionId":"s1","cwd":"/srv/app",` + strings.TrimPrefix(input, "{")})
	}
	answer := func(id, pick string) ran {
		t.Helper()
		var r ran
		tm.waitUntil("the typing to be long enough ago", func(string) bool {
			r = tm.floe("", "agent", "answer", "--id", id, "--", "1:1", pick)
			return !strings.Contains(r.stderr, "someone is typing")
		})
		return r
	}

	says(`{"hook_event_name":"UserPromptSubmit","promptId":"p1"}`)
	says(`{"hook_event_name":"PreToolUse","toolName":"run_terminal_command","toolUseId":"c1","toolInput":{"command":"touch a.txt","description":"Make an empty file","block_until_ms":0},"toolInputTruncated":false}`)
	tm.does(1, "permit touch a.txt")
	tm.waitUntil("the question", func(string) bool { return question() != nil })
	q := question()
	it := q.Items[0]
	if it.Text != "Make an empty file\n\n$ touch a.txt" || it.Dir != "/srv/app" || len(it.Options) != 5 {
		t.Fatalf("question = %+v", q)
	}
	if yes, no := it.Options[2], it.Options[3]; yes.Label != "Yes, proceed" || yes.Description != "It runs in the background." || no.Label != "No, reject" || no.Description == "" {
		t.Fatalf("options = %+v", it.Options)
	}
	for _, pick := range []string{"1", "2", "5"} {
		if r := answer(q.ID, pick); r.code == 0 || !strings.Contains(r.stderr, "only be picked in the agent's window") {
			t.Fatalf("option %s: %+v", pick, r)
		}
	}
	if r := answer(q.ID, "3"); r.code != 0 {
		t.Fatalf("%+v", r)
	}
	tm.waitUntil("the key to arrive", func(string) bool {
		return strings.Contains(tm.mustFloe("read", "-t", "1:1"), `picked "3"`)
	})
	if question() != nil {
		t.Fatal("an answered question should be gone")
	}
}
