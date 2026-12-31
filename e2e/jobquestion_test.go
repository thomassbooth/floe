package e2e

import (
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

// askingAgent writes a script that plays an agent which, given a task, first asks with
// choices, as kind says, and is done once that is answered.
func askingAgent(t *testing.T, kind string) string {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "asking-agent")
	writeProgram(t, path, `d=$(mktemp -d "`+dir+`/run.XXXXXX")
mkfifo "$d/in" "$d/out"
"$FLOE_BIN" agent observe --kind teller --pid $$ --conversation c$$ <"$d/in" >"$d/out" &
exec 3>"$d/in" 4<"$d/out"
say() { echo "$1" >&3; }
say '{"event":"started"}'
while IFS= read -r line; do
	case "$line" in
	"[floe] "*) say '{"event":"turn_started"}'; echo "told: $line" ;;
	"If you cannot"*)
		say '{"event":"asked","request":"r1","kind":"`+kind+`","text":"Which format?","answerable":true,"items":[{"text":"Which format?","options":[{"label":"CSV","description":"for sheets"},{"label":"JSON"}]}]}'
		IFS= read -r answer <&4
		id=$(echo "$answer" | sed 's/.*"answer":"\([^"]*\)".*/\1/')
		pick=$(echo "$answer" | sed 's/.*"picks":\[\([0-9]*\)\].*/\1/')
		say "{\"event\":\"answer_result\",\"answer\":\"$id\",\"how\":\"accepted\"}"
		"$FLOE_BIN" task done "went with $pick"
		say '{"event":"turn_ended","how":"completed"}' ;;
	esac
done
`)
	return path
}

// busyAgent writes a script that plays an agent which goes on working on what it is told.
func busyAgent(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "busy-agent")
	writeProgram(t, path, `"$FLOE_BIN" agent report idle --kind fake
echo "fake agent ready"
while IFS= read -r line; do
	case "$line" in
	"[floe] "*) "$FLOE_BIN" agent report working --kind fake ;;
	esac
done
`)
	return path
}

// unechoedAgent is a fakeAgent whose terminal does not show what floe types. What it says
// it got would else land in the middle of that, such as in the ID of a question.
func unechoedAgent(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "unechoed-agent")
	writeProgram(t, path, "stty -echo\nexec "+fakeAgent(t)+"\n")
	return path
}

// ledAsker is a job led by an unechoedAgent in window 1, whose task api an askingAgent has in
// window 2.
func ledAsker(t *testing.T, kind string) *term {
	t.Helper()
	return askerLedBy(t, unechoedAgent(t), kind)
}

func askerLedBy(t *testing.T, leader, kind string) *term {
	t.Helper()
	tm := launchWith(t, options{w: 150, h: 45, sidebar: true})
	tm.waitPrompts(1)
	tm.leadsAsker(leader, kind)
	return tm
}

// leadsAsker has the leader begin the job from the shell in window 1.
func (tm *term) leadsAsker(leader, kind string) {
	t := tm.t
	t.Helper()
	tm.typeLine(leader)
	tm.waitFor("fake agent ready")
	tm.mustFloe("rename-window", "-t", "1:1", "export")
	file := jobFile(t, "job: csv\ngoal: Export any report\ntasks:\n  api:\n    agent: WORKER\n    prompt: Add the endpoint\n", "WORKER", askingAgent(t, kind))
	if r := tm.floeIn(1, "job", "apply", "--lead", file); r.code != 0 {
		t.Fatalf("apply: %+v", r)
	}
}

var answerCommand = regexp.MustCompile(`floe agent answer (\S+) --id (\S+) `)

func (tm *term) read(target string) string { return tm.mustFloe("read", "-t", target, "--scrollback") }

// toldQuestion waits until the leader is told what api asks, and returns the ID.
func (tm *term) toldQuestion() string {
	tm.t.Helper()
	var id string
	tm.waitUntil("the leader to be told the question", func(string) bool {
		m := answerCommand.FindStringSubmatch(tm.read("1:1"))
		if m == nil {
			return false
		}
		if m[1] != "1:2" {
			tm.t.Fatalf("it is told to answer %s", m[1])
		}
		id = m[2]
		return true
	})
	return id
}

// answers tries again while floe's typing of the task is too recent.
func (tm *term) answers(try func() ran) ran {
	tm.t.Helper()
	var r ran
	tm.waitUntil("the typing to be long enough ago", func(string) bool {
		r = try()
		return !strings.Contains(r.stderr, "someone is typing")
	})
	return r
}

func (tm *term) callsNobody() {
	tm.t.Helper()
	if n := tm.countNotifications("needs you"); n > 0 {
		tm.t.Errorf("the user was called: %q", tm.shownNotifications())
	}
}

func TestAQuestionWithChoicesGoesToTheLeader(t *testing.T) {
	t.Parallel()
	tm := askerLedBy(t, busyAgent(t), "input")
	tm.toldQuestion()
	tm.waitSidebar("  └ • api")
	tm.callsNobody()
	if s := tm.screen(); strings.Contains(s, "needs you") {
		t.Errorf("the screen calls the user:\n%s", s)
	}
	for _, args := range [][]string{{"job", "list"}, {"task", "list", "--json"}, {"agent", "list", "--json"}} {
		if out := tm.mustFloe(args...); !strings.Contains(out, "asks leader") {
			t.Errorf("%q does not say whom it asks:\n%s", args, out)
		}
	}
}

func TestAQuestionThatTheLeaderLeavesShowsAsAsking(t *testing.T) {
	t.Parallel()
	tm := ledAsker(t, "input")
	// The leader takes in what it is told, and rests without an answer.
	id := tm.toldQuestion()
	if out := tm.read("1:1"); !strings.Contains(out, "> Which format?") || !strings.Contains(out, "> 1. CSV: for sheets") || !strings.Contains(out, "> 2. JSON") {
		t.Errorf("the leader was told:\n%s", out)
	}
	tm.waitSidebar("  └ ? api")
	tm.waitFor("1 needs you")
	tm.callsNobody()
	if r := tm.answers(func() ran { return tm.floeIn(1, "agent", "answer", "1:2", "--id", id, "2") }); r.code != 0 {
		t.Fatalf("answer: %+v", r)
	}
	if out := tm.mustFloe("task", "wait", "api", "--timeout", patienceFlag); out != "went with 2\n" {
		t.Errorf("reported %q", out)
	}
	tm.waitUntil("the leader to hear of it", func(string) bool { return strings.Contains(tm.read("1:1"), "went with 2") })
	if n := strings.Count(tm.read("1:1"), "got: To answer, run: "); n != 1 {
		t.Errorf("the leader was told the question %d times", n)
	}
	tm.callsNobody()
}

func TestAPermissionStaysTheUsers(t *testing.T) {
	t.Parallel()
	tm := ledAsker(t, "permission")
	tm.waitNotification("teller in 1:2 needs you")
	tm.waitSidebar("  └ ? api")
	id := regexp.MustCompile(`"id": "([^"]+)",\s+"kind": "permission"`).FindStringSubmatch(tm.mustFloe("agent", "list", "--json"))
	if id == nil {
		t.Fatal("no question to answer")
	}
	if r := tm.floeIn(1, "agent", "answer", "1:2", "--id", id[1], "1"); r.code != 1 || !strings.Contains(r.stderr, "only the user") {
		t.Errorf("an agent gave permission: %+v", r)
	}
	if out := tm.read("1:1"); strings.Contains(out, "Which format?") {
		t.Errorf("the leader was told:\n%s", out)
	}
	if r := tm.answers(func() ran { return tm.floe("", "agent", "answer", "1:2", "--id", id[1], "1") }); r.code != 0 {
		t.Fatalf("answer: %+v", r)
	}
	tm.mustFloe("task", "wait", "api", "--timeout", patienceFlag)
}

func TestAQuestionIsTheUsersOnceTheLeadersWindowCloses(t *testing.T) {
	t.Parallel()
	tm := ledAsker(t, "input")
	tm.toldQuestion()
	tm.mustFloe("new-window")
	tm.callsNobody()
	tm.mustFloe("kill-window", "-t", "1:1")
	tm.waitNotification("teller in 1:2 needs you")
	tm.waitSidebar("  └ ? api")
}

func TestALeaderThatWaitsForATaskHearsWhatItAsks(t *testing.T) {
	t.Parallel()
	tm := ledAsker(t, "input")
	tm.toldQuestion()
	start := time.Now()
	r := tm.floeIn(1, "task", "wait", "api", "--timeout", patienceFlag)
	if r.code != 4 || !answerCommand.MatchString(r.stderr) || time.Since(start) > patience/2 {
		t.Errorf("the wait ended after %s with %+v", time.Since(start), r)
	}
}
