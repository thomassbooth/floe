package e2e

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

// failingAgent writes a script that plays an agent which adds a line to the file "tries"
// each time floe has it work, and then runs what its case for that many tries says: fails
// takes how a turn failed, and "says" what the agent says is done.
func failingAgent(t *testing.T, cases string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "failing-agent")
	writeProgram(t, path, `observe() { echo "$1" | "$FLOE_BIN" agent observe --kind teller --pid $$ --conversation c$$; }
fails() { observe '{"event":"turn_ended","how":"failed",'"$1"'}'; }
says() { "$FLOE_BIN" task done "$1"; observe '{"event":"turn_ended","how":"completed"}'; }
overloaded='"why":"overloaded","failure":"passing"'
observe '{"event":"started"}'
while IFS= read -r line; do
	case "$line" in
	"[floe] "*|"now "*) observe '{"event":"turn_started"}'; echo "told: $line" ;;
	esac
	case "$line" in
	"If you cannot"*|"now "*)
		echo try >> tries
		case $(grep -c try tries) in
`+cases+`
		esac ;;
	esac
done
`)
	return path
}

// applyFailing applies a job whose one task, api, is for a failingAgent.
func (tm *term) applyFailing(more, cases string) (dir string) {
	tm.t.Helper()
	dir = tm.t.TempDir()
	file := jobFile(tm.t, "job: export\ngoal: People can download any report\ntasks:\n  api:\n    agent: WORKER\n    prompt: Add the endpoint\n"+more,
		"WORKER", failingAgent(tm.t, cases))
	if r := tm.applyIn(dir, file); r.stderr != "" {
		tm.t.Errorf("apply said %q", r.stderr)
	}
	return dir
}

func TestATaskIsDoneAfterTurnsThatFailed(t *testing.T) {
	t.Parallel()
	tm := launchWith(t, options{w: 140, h: 40})
	tm.waitPrompts(1)
	dir := tm.applyFailing("    check: test \"$(grep -c try tries)\" = 4\n    retry: 3\n", `
		1|3) fails "$overloaded" ;;
		*) says "tried $(grep -c try tries)" ;;`)
	if out := tm.mustFloe("job", "wait", "export", "--timeout", "19s"); !strings.Contains(out, "api: done\ntried 4\n") {
		t.Errorf("the report:\n%s", out)
	}
	seen := strings.ReplaceAll(tm.mustFloe("read", "-t", "1:2", "--scrollback"), "\n", "")
	if n := strings.Count(seen, `told: [floe] Your last turn failed before your task "api" was finished`); n != 2 {
		t.Errorf("it was asked to go on %d times:\n%s", n, seen)
	}
	if n := strings.Count(seen, `told: [floe] Your task "api", from`); n != 1 {
		t.Errorf("it was given its task %d times:\n%s", n, seen)
	}
	if out := tm.mustFloe("task", "show", "api", "--json"); !strings.Contains(out, `"tries": 3`) {
		t.Errorf("%s in %s", out, dir)
	}
}

func TestATaskWhoseTurnsKeepFailingStops(t *testing.T) {
	t.Parallel()
	tm := launchWith(t, options{w: 140, h: 40})
	tm.waitPrompts(1)
	dir := tm.applyFailing("    retry: 1\n", `
		*) fails "$overloaded" ;;`)
	r := tm.floe("", "task", "wait", "api", "--timeout", "19s")
	if r.code != 5 || !strings.Contains(r.stderr, "it was tried 2 times, and the last time its turn failed: overloaded") {
		t.Errorf("wait: %+v", r)
	}
	if tries := readFile(t, filepath.Join(dir, "tries")); strings.Count(tries, "try") != 2 {
		t.Errorf("tried: %q", tries)
	}
}

func TestATaskThatWaitsForALimitShowsUntilItsAgentIsToldToGoOn(t *testing.T) {
	t.Parallel()
	opts := options{w: 140, h: 40, sidebar: true, state: t.TempDir(), runtime: runtimeDir(t)}
	tm := launchWith(t, opts)
	tm.waitPrompts(1)
	resets := time.Now().UTC().Add(5 * 24 * time.Hour)
	limit := `fails '"why":"Used up","failure":"limited","resets":"` + resets.Format(time.RFC3339) + `"'`
	tm.applyFailing("", `
		1|2) `+limit+` ;;
		*) says "went on" ;;`)
	retrying := func() {
		t.Helper()
		tm.waitUntil("the task to wait", func(string) bool {
			return regexp.MustCompile(`(?m)^api .* retrying in \d+d `).MatchString(tm.mustFloe("task", "list"))
		})
	}
	retrying()
	if out := tm.mustFloe("job", "list"); !regexp.MustCompile(`(?m)^export .* 0 of 1 +retrying in \d+d `).MatchString(out) {
		t.Errorf("list:\n%s", out)
	}
	if out := tm.mustFloe("task", "show", "api"); !regexp.MustCompile(`^api: retrying in \d+d, as its turn failed: Used up\n`).MatchString(out) {
		t.Errorf("show:\n%s", out)
	}
	if out := tm.mustFloe("task", "list", "--json"); !strings.Contains(out, `"status": "retrying"`) || !strings.Contains(out, `"retry_at": "`+resets.Format("2006-01-02T")) || !strings.Contains(out, `"turn_failure": "Used up"`) {
		t.Errorf("list:\n%s", out)
	}
	// Its agent calls nobody.
	tm.waitStatusOf("1:2", "working")
	if s := tm.screen(); strings.Contains(s, "✗") || strings.Contains(s, "needs you") || strings.Contains(s, "Used up") {
		t.Errorf("the failure shows:\n%s", s)
	}
	tm.prefix("w")
	tm.waitFor("Agents   Jobs")
	tm.send("\t")
	tm.waitUntil("the Jobs tab to say so", regexp.MustCompile(`api is retrying in \d+d`).MatchString)
	tm.waitFor("Its turn failed: Used up")
	t.Logf("the Jobs tab:\n%s", tm.screen())
	tm.send("\x1b")

	// Told to go on now, it fails again, and that is still the first try.
	tm.mustFloe("agent", "prompt", "1:2", "now go on")
	tm.waitUntil("its second try", func(string) bool {
		return strings.Contains(tm.mustFloe("read", "-t", "1:2", "--scrollback"), "told: now go on")
	})
	retrying()
	if out := tm.mustFloe("task", "show", "api", "--json"); !strings.Contains(out, `"tries": 1`) {
		t.Errorf("show:\n%s", out)
	}

	tm.killServer()
	tm.waitExit()
	tm = launchWith(t, opts)
	tm.waitPrompts(1)
	if out := tm.mustFloe("task", "show", "api"); !strings.HasPrefix(out, "api: stopped ") || !strings.Contains(out, "floe was restarted") {
		t.Errorf("after a restart:\n%s", out)
	}
}

func TestDroppingATaskCallsOffItsRetry(t *testing.T) {
	t.Parallel()
	tm := launchWith(t, options{w: 140, h: 40})
	tm.waitPrompts(1)
	dir := tm.applyFailing("    retry: 9\n", `
		*) fails "$overloaded" ;;`)
	tries := func() int {
		text, _ := os.ReadFile(filepath.Join(dir, "tries"))
		return strings.Count(string(text), "try")
	}
	// The third time it waits for two seconds, which is long enough to drop it.
	tm.waitUntil("its third try", func(string) bool { return tries() == 3 })
	tm.waitUntil("the task to wait", func(string) bool { return strings.Contains(tm.mustFloe("task", "list"), "retrying") })
	if r := tm.floe("", "task", "drop", "api"); r.code != 0 || r.stderr != "" {
		t.Errorf("drop: %+v", r)
	}
	at := tries()
	tm.staysFor(4*time.Second, "the agent left alone", func() bool { return tries() == at })
}

// Hooks are processes of their own, so the end of a turn can be heard before its start.
func TestATurnWhoseEndIsHeardFirstCountsAsFailed(t *testing.T) {
	t.Parallel()
	tm := launchWith(t, options{w: 140, h: 40})
	tm.waitPrompts(1)
	path := filepath.Join(t.TempDir(), "agent")
	writeProgram(t, path, `observe() { echo "$1" | "$FLOE_BIN" agent observe --kind teller --pid $$ --conversation c$$; }
now() { date -u +%Y-%m-%dT%H:%M:%SZ; }
observe '{"event":"started"}'
while IFS= read -r line; do
	case "$line" in
	"If you cannot"*)
		echo try >> tries
		sleep 1; began=$(now); sleep 1
		observe '{"event":"turn_ended","how":"failed","why":"overloaded","failure":"passing","at":"'$(now)'"}'
		observe '{"event":"turn_started","at":"'$began'"}' ;;
	esac
done
`)
	dir := t.TempDir()
	tm.applyIn(dir, jobFile(t, "job: export\ngoal: g\ntasks:\n  api:\n    agent: WORKER\n    prompt: Add it\n    retry: 1\n", "WORKER", path))
	r := tm.floe("", "task", "wait", "api", "--timeout", "19s")
	if r.code != 5 || !strings.Contains(r.stderr, "it was tried 2 times, and the last time its turn failed: overloaded") {
		t.Errorf("wait: %+v", r)
	}
	if tries := readFile(t, filepath.Join(dir, "tries")); strings.Count(tries, "try") != 2 {
		t.Errorf("tried: %q", tries)
	}
}
