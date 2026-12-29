package e2e

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
)

// makiScript does as Maki 0.8.2 with floe's plugin: it says what it is about to
// run, shows only the part of it that is not allowed yet, and takes one key, or for
// a No another one.
const makiScript = `
says() {
	FLOE_SAYS="$1" /bin/sh -c 'printf %s "$FLOE_SAYS" | "$FLOE_BIN" agent report --hook --kind maki'
}
form() {
	printf '\033[2J\033[H'
	cat <<X
╭ Permission Required ─────────────────────────────────────────────────────────╮
│                                                                              │
│  tool  bash                                                                  │
│  scope rm -rf build                                                          │
│  allow rm *                                                                  │
$1
│                                                                              │
╰──────────────────────────────────────────────────────────────────────────────╯
 ⠹ [BUILD]  ~/project:main  claude-opus  12k/200k (6%)
X
}
key() { dd bs=1 count=1 2>/dev/null; }
stty -icanon -echo
says '{"event":"TurnStart","session_id":"s"}'
for call in c1 c2; do
	says '{"event":"PermissionPrompt","session_id":"s","cwd":"/srv","tool_id":"'$call'","tool":"bash","input":{"command":"make clean && rm -rf build"},"scopes":["rm -rf build"]}'
	form '│                                                                              │
│  y Allow  a Always (project)       A Always (all projects)  s Session        │
│  n Deny   d Deny-always (project)  D Deny-always (all)                       │'
	k=$(key)
	if [ "$k" = n ]; then
		form '│  guide Do not retry. Try a different approach or ask the user for guidance.  │
│                                                                              │
│  Enter Deny  Esc Cancel                                                      │'
		[ "$(key | od -An -tx1 | tr -d ' ')" = 0a ] && k=denied
	fi
	picked="$picked $k"
	says '{"event":"ToolDone","session_id":"s","tool_id":"'$call'","tool":"bash"}'
	printf '\033[2J\033[Hpicked:%s\n\n ⠹ [BUILD]\n' "$picked"
	read -r line
done
`

func TestAnswerMakiWithTheWholeCommandInView(t *testing.T) {
	t.Parallel()
	tm := launch(t, 100, 30)
	tm.waitPrompts(1)
	script := filepath.Join(t.TempDir(), "maki")
	writeProgram(t, script, makiScript)
	tm.typeLine(script)

	question := func() *questionSeen {
		t.Helper()
		var list []struct{ Question *questionSeen }
		if err := json.Unmarshal([]byte(tm.mustFloe("agent", "list", "--json")), &list); err != nil {
			t.Fatal(err)
		}
		if len(list) == 0 {
			return nil
		}
		return list[0].Question
	}
	last := ""
	for _, step := range []struct{ answer, picked string }{{"1", "picked: y"}, {"2", "picked: y denied"}} {
		var q *questionSeen
		tm.waitUntil("a question", func(string) bool { q = question(); return q != nil && q.ID != last })
		if it := q.Items[0]; it.Text != "make clean && rm -rf build" || it.Dir != "/srv" || len(it.Options) != 2 || it.Options[0].Label != "Allow" || it.Options[1].Label != "Deny" {
			t.Fatalf("question = %+v", q)
		}
		last = q.ID
		tm.waitUntil("the typing to be long enough ago", func(string) bool {
			return tm.floe("", "agent", "answer", "--id", q.ID, "--", "1:1", step.answer).code == 0
		})
		tm.waitUntil("the answer to arrive", func(string) bool {
			return strings.Contains(tm.mustFloe("read", "-t", "1:1"), step.picked)
		})
		tm.waitUntil("maki to work on", func(string) bool { return strings.Contains(tm.mustFloe("agent", "list"), "working") })
		tm.mustFloe("send-keys", "-t", "1:1", "enter")
	}
}
