package e2e

import (
	"path/filepath"
	"strings"
	"testing"
)

// tellingAgent writes a script that plays an agent which says at the end of each turn what
// it has to say: mid after news of a job that goes on, and otherwise that all is well.
func tellingAgent(t *testing.T, mid string) string {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "telling-agent")
	writeProgram(t, path, `d=$(mktemp -d "`+dir+`/run.XXXXXX")
mkfifo "$d/in"
"$FLOE_BIN" agent observe --kind teller --pid $$ --conversation c$$ <"$d/in" >/dev/null &
exec 3>"$d/in"
say() { echo "$1" >&3; }
ends() { say "{\"event\":\"turn_ended\",\"how\":\"completed\",\"said\":\"$1\"}"; echo "turn over"; }
say '{"event":"started"}'
echo "telling agent ready"
while IFS= read -r line; do
	case "$line" in
	"[floe] "*) say '{"event":"turn_started"}' ;;
	*" are done."|*"of a question once.") ends "`+mid+`" ;;
	*"stays done.") ends "All is well." ;;
	"hello") say '{"event":"turn_started"}'; ends "Hello." ;;
	esac
done
`)
	return path
}

// leads has a telling agent in window 1 lead a job of api and button, whose agents are
// worker, while the user is in another window.
func leads(t *testing.T, o options, mid, worker string) *term {
	t.Helper()
	o.w, o.h, o.sidebar = 150, 45, !o.animate
	tm := launchWith(t, o)
	tm.waitPrompts(1)
	tm.typeLine(tellingAgent(t, mid))
	tm.waitFor("telling agent ready")
	tm.mustFloe("rename-window", "-t", "1:1", "export")
	tm.mustFloe("new-window")
	file := jobFile(t, exportJob, "WORKER", worker)
	if r := tm.floeIn(1, "job", "apply", "--lead", file); r.code != 0 {
		t.Fatalf("apply: %+v", r)
	}
	return tm
}

// notified waits until what was sent so far has come, and fails unless the notifications are
// those that have the texts wanted.
func (tm *term) notified(want ...string) {
	tm.t.Helper()
	for _, text := range want {
		tm.waitNotification(text)
	}
	// Anything written after a notification comes after it.
	tm.mustFloe("new-window", "--name", "marker")
	tm.waitFor("─ marker ")
	if got := tm.shownNotifications(); len(got) != len(want) {
		tm.t.Errorf("notified of %q, want %q", got, want)
	}
}

func (tm *term) hearsThatAllIsDone(target string) {
	tm.t.Helper()
	tm.mustFloe("wait-output", "-t", target, "--scrollback", "--match", "are done, 2 of 2.", "--timeout", "19s")
	tm.mustFloe("agent", "wait", target, "--until", "idle", "--timeout", "10s")
}

func TestAJobCallsTheUserOnceAllOfItIsDone(t *testing.T) {
	t.Parallel()
	tm := leads(t, options{}, "One is done.", taskAgent(t))
	tm.hearsThatAllIsDone("1:1")
	tm.notified(`floe: the job "csv-export" is done (teller in 1:1)`)
	if got := tm.agentStatus("1:1"); !strings.Contains(got, "done") {
		t.Errorf("the leader is no longer marked as done: %q", got)
	}
	tm.waitFor("✓ export ")
}

func TestALeaderThatAsksInItsMessageCallsTheUser(t *testing.T) {
	t.Parallel()
	// The other task goes on for good.
	tm := leads(t, options{}, "One is done. CSV or JSON?", busyAgent(t))
	if r := tm.floeIn(3, "task", "done", "ok"); r.code != 0 {
		// Which window has which task is up to the file.
		if r = tm.floeIn(4, "task", "done", "ok"); r.code != 0 {
			t.Fatalf("done: %+v", r)
		}
	}
	tm.notified("floe: teller in 1:1 asks you something")
}

func TestTheUsersOwnTurnOfALeaderCallsThem(t *testing.T) {
	t.Parallel()
	tm := leads(t, options{}, "One is done.", busyAgent(t))
	tm.mustFloe("send-keys", "-t", "1:1", "hello", "enter")
	tm.notified("floe: teller in 1:1 is done")
}

func TestAQuestionThatItsLeaderLeavesCallsTheUserOnce(t *testing.T) {
	t.Parallel()
	tm := launchWith(t, options{w: 150, h: 45, sidebar: true})
	tm.waitPrompts(1)
	tm.typeLine(tellingAgent(t, "I shall look at it."))
	tm.waitFor("telling agent ready")
	file := jobFile(t, "job: csv\ngoal: Export any report\ntasks:\n  api:\n    agent: WORKER\n    prompt: Add the endpoint\n", "WORKER", askingAgent(t, "input"))
	if r := tm.floeIn(1, "job", "apply", "--lead", file); r.code != 0 {
		t.Fatalf("apply: %+v", r)
	}
	tm.toldQuestion()
	tm.notified("floe: teller in 1:2 needs you")
	tm.waitSidebar("  └ ? api")
}

func TestAJobWithoutALeaderCallsTheUserAsItIsDone(t *testing.T) {
	t.Parallel()
	tm := launchWith(t, options{w: 150, h: 45, sidebar: true})
	tm.waitPrompts(1)
	if r := tm.floe("", "job", "apply", jobFile(t, exportJob, "WORKER", taskAgent(t))); r.code != 0 {
		t.Fatalf("apply: %+v", r)
	}
	tm.mustFloe("job", "wait", "csv-export", "--timeout", "19s")
	tm.notified(`floe: the job "csv-export" is done`)
}

func TestNotifyOffHoldsForJobsToo(t *testing.T) {
	t.Parallel()
	config := t.TempDir()
	writeConfigAsIs(t, config, "animations off\nnotify off\nsidebar off\n")
	tm := leads(t, options{config: config, animate: true}, "One is done.", taskAgent(t))
	tm.hearsThatAllIsDone("1:1")
	tm.notified()
}
