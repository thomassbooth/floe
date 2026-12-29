package e2e

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// killOutright ends the server as a crash does, so that it saves nothing on the way out.
func (tm *term) killOutright(runtime string) {
	tm.t.Helper()
	if err := syscall.Kill(serverPID(tm.t, runtime), syscall.SIGKILL); err != nil {
		tm.t.Fatal(err)
	}
	tm.waitExit()
}

// waitLines waits until a file has a line with each of these, and returns all of it.
func waitLines(t *testing.T, path string, want ...string) string {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for {
		raw, _ := os.ReadFile(path)
		missing := ""
		for _, w := range want {
			if !strings.Contains(string(raw), w) {
				missing = w
			}
		}
		if missing == "" {
			return string(raw)
		}
		if time.Now().After(deadline) {
			t.Fatalf("%s never had %q:\n%s", path, missing, raw)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// toldOnce fails unless a log has each of these exactly once.
func toldOnce(t *testing.T, log string, want ...string) {
	t.Helper()
	for _, w := range want {
		if n := strings.Count(log, w); n != 1 {
			t.Errorf("%q was typed %d times:\n%s", w, n, log)
		}
	}
}

func TestAJobCarriesOnAfterTheServerIsKilled(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	log := filepath.Join(dir, "log")
	// It plays Claude Code, whose conversations floe can bring back. It does not get done
	// with the task of the endpoint until it is told to carry on. Like Claude Code it runs its
	// hooks by a shell, above which floe looks for the agent.
	claude := filepath.Join(dir, "claude")
	writeProgram(t, claude, `conversation=c$$
[ "$1" != --resume ] || conversation=$2
echo "started $*" >> `+log+`
hook() { echo '{"hook_event_name":"'$1'","session_id":"'$conversation'"'"$2"'}' | sh -c '"$FLOE_BIN" agent report --hook --kind claude > /dev/null || true'; }
hook SessionStart
printf '\033[?2004h'
finish=yes
while IFS= read -r line; do
	case "$line" in
	*"[floe] "*) hook UserPromptSubmit ',"prompt":"go"'; echo "$conversation: $line" >> `+log+` ;;
	"Add the endpoint"*) finish=no ;;
	esac
	case "$line" in
	"If you cannot"*)
		if [ $finish = yes ]; then
			"$FLOE_BIN" task done "GET /export"
			hook Stop
		fi
		finish=yes ;;
	esac
done
`)
	profile := filepath.Join(dir, "profile.sh")
	if err := os.WriteFile(profile, []byte(shellProfile()+"PATH="+dir+":$PATH\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	o := options{w: 140, h: 40, state: t.TempDir(), runtime: runtimeDir(t), env: []string{"ENV=" + profile}}
	tm := launchWith(t, o)
	tm.waitPrompts(1)
	tm.applyIn(dir, jobFile(t, twoInOrder, "WORKER", claude))
	before := waitLines(t, log, `[floe] Your task "api"`)
	conversation := ""
	for _, line := range strings.Split(before, "\n") {
		if who, what, ok := strings.Cut(line, ": "); ok && strings.Contains(what, "Your task") {
			conversation = who
		}
	}
	waitLines(t, filepath.Join(o.state, "floe", "sessions.json"), `"`+conversation+`"`)
	waitLines(t, filepath.Join(o.state, "floe", "jobs.json"), `"state": "working"`)
	tm.killOutright(o.runtime)

	tm = launchWith(t, o)
	tm.waitPrompts(1)
	waitLines(t, log, "started --resume "+conversation, conversation+": ", "[floe] floe was restarted while you worked on your task")
	if out := tm.mustFloe("job", "wait", "export", "--timeout", "40s"); strings.Count(out, ": done\nGET /export\n") != 2 {
		t.Errorf("the reports:\n%s", out)
	}
	t.Logf("the screen:\n%s", tm.screen())
	toldOnce(t, readFile(t, log), `Your task "api"`, `Your task "button"`, "floe was restarted while you worked")
	if out := tm.mustFloe("task", "show", "api", "--json"); strings.Contains(out, "given_again") {
		t.Errorf("it was given again:\n%s", out)
	}
}

func TestATaskWhoseAgentIsNotBackBeginsAgainAfterARestart(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	log := filepath.Join(dir, "log")
	worker := filepath.Join(dir, "worker")
	// It gets done with the task of the endpoint only once it finds what was done before.
	writeProgram(t, worker, `report() { "$FLOE_BIN" agent report "$@" --kind fake; }
echo "started $* in $(pwd -P)" >> `+log+`
report idle
finish=yes
while IFS= read -r line; do
	case "$line" in
	"[floe] "*) report working; echo "$line" >> `+log+` ;;
	"Add the endpoint"*) [ -e begun ] || finish=no; echo half > begun ;;
	"If you cannot"*)
		[ $finish = no ] || { "$FLOE_BIN" task done "GET /export"; report idle; }
		finish=yes ;;
	"An agent was at work"*) echo "note: $line" >> `+log+` ;;
	esac
done
`)
	o := options{w: 140, h: 40, state: t.TempDir(), runtime: runtimeDir(t)}
	tm := launchWith(t, o)
	tm.waitPrompts(1)
	tm.applyIn(dir, jobFile(t, strings.ReplaceAll(twoInOrder, "WORKER", "WORKER --name 'the worker'"), "WORKER", worker))
	waitLines(t, log, `[floe] Your task "api"`)
	waitSaved(t, o.state, 3)
	waitLines(t, filepath.Join(o.state, "floe", "jobs.json"), `"state": "working"`)
	tm.killOutright(o.runtime)

	tm = launchWith(t, o)
	tm.waitPrompts(1)
	if out := tm.mustFloe("job", "wait", "export", "--timeout", "40s"); strings.Count(out, ": done\nGET /export\n") != 2 {
		t.Errorf("the reports:\n%s", out)
	}
	t.Logf("the screen:\n%s", tm.screen())
	told := readFile(t, log)
	toldOnce(t, told, `Your task "button"`, "note: An agent was at work on this task")
	real, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(told, `Your task "api"`); n != 2 {
		t.Errorf("the task was handed over %d times:\n%s", n, told)
	}
	// Both agents, before and after.
	if n := strings.Count(told, "started --name the worker in "+real+"\n"); n != 4 {
		t.Errorf("its agents were started otherwise:\n%s", told)
	}
	if out := tm.mustFloe("task", "show", "api", "--json"); strings.Contains(out, "given_again") {
		t.Errorf("it was given again:\n%s", out)
	}
}

// Someone who quits an agent while floe runs meant it, whether or not its job is paused.
func TestAnAgentThatWasQuitWhileItsJobWasPausedIsNotStartedAgain(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	log := filepath.Join(dir, "log")
	worker := filepath.Join(dir, "worker")
	writeProgram(t, worker, `echo started >> `+log+`
"$FLOE_BIN" agent report idle --kind fake
echo ready
while IFS= read -r line; do
	case "$line" in
	"[floe] "*) echo "$line" >> `+log+` ;;
	quit) exit ;;
	esac
done
`)
	o := options{w: 140, h: 40, state: t.TempDir(), runtime: runtimeDir(t)}
	tm := launchWith(t, o)
	tm.waitPrompts(1)
	tm.applyIn(dir, jobFile(t, "job: export\ngoal: x\ntasks:\n  api:\n    agent: WORKER\n    prompt: Add the endpoint\n", "WORKER", worker))
	waitLines(t, log, `[floe] Your task "api"`)
	waitSaved(t, o.state, 2)
	tm.mustFloe("job", "pause", "export")
	waitLines(t, filepath.Join(o.state, "floe", "jobs.json"), `"state": "working"`, "paused by you")
	tm.killOutright(o.runtime)

	tm = launchWith(t, o)
	tm.waitPrompts(1)
	tm.mustFloe("run", "-t", "1:2", worker)
	tm.mustFloe("agent", "wait", "1:2", "--until", "idle", "--timeout", "10s")
	tm.mustFloe("send-keys", "-t", "1:2", "quit", "enter")
	tm.waitUntil("the agent to be gone", func(string) bool {
		return !strings.Contains(tm.mustFloe("agent", "list", "--json"), `"1:2"`)
	})
	tm.mustFloe("job", "resume", "export")
	tm.expectExit(5, "agent", "task", "wait", "api", "--timeout", "19s")
	told := readFile(t, log)
	toldOnce(t, told, `Your task "api"`)
	if n := strings.Count(told, "started\n"); n != 2 {
		t.Errorf("agents were started %d times:\n%s", n, told)
	}
}

// A task that floe brings back again and again may be what ends floe.
func TestATaskThatRestartsKeepCuttingOffStopsAndItsJobIsNotPaused(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	log := filepath.Join(dir, "log")
	worker := filepath.Join(dir, "worker")
	writeProgram(t, worker, `echo started >> `+log+`
"$FLOE_BIN" agent report idle --kind fake
while IFS= read -r line; do
	case "$line" in "[floe] "*) "$FLOE_BIN" agent report working --kind fake; echo "$line" >> `+log+` ;; esac
done
`)
	o := options{w: 140, h: 40, state: t.TempDir(), runtime: runtimeDir(t)}
	tm := launchWith(t, o)
	tm.waitPrompts(1)
	tm.applyIn(dir, jobFile(t, twoInOrder, "WORKER", worker))
	waitSaved(t, o.state, 3)
	jobs := filepath.Join(o.state, "floe", "jobs.json")
	waitLines(t, jobs, `"state": "working"`)
	for n := range 3 {
		tm.killOutright(o.runtime)
		tm = launchWith(t, o)
		tm.waitPrompts(1)
		waitLines(t, jobs, fmt.Sprintf(`"revivals": %d`, n+1))
	}
	tm.killOutright(o.runtime)

	tm = launchWith(t, o)
	tm.waitPrompts(1)
	const why = "floe brought it back 3 times after a restart, and it got no further"
	tm.expectExit(5, why, "job", "wait", "export", "--timeout", "19s")
	tm.expectExit(5, why, "task", "wait", "api")
	for _, args := range [][]string{{"task", "show", "api"}, {"job", "show", "export"}} {
		if out := tm.mustFloe(args...); !strings.Contains(out, why) || strings.Contains(out, "paused") {
			t.Errorf("%s:\n%s", args, out)
		}
	}
	if out := tm.mustFloe("task", "list", "--json"); !strings.Contains(out, `"status": "stopped"`) || !strings.Contains(out, `"status": "waiting"`) {
		t.Errorf("the tasks:\n%s", out)
	}
	if told := readFile(t, log); strings.Contains(told, `Your task "button"`) {
		t.Errorf("what comes after it began:\n%s", told)
	}
}
