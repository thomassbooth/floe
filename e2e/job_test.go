package e2e

import (
	"path/filepath"
	"strings"
	"testing"
)

// jobAgent writes a script that plays an agent which does each job it is
// given, and says in its report what it was told of the job before.
func jobAgent(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "job-agent")
	writeProgram(t, path, `report() { "$FLOE_BIN" agent report "$@" --kind fake; }
report idle
echo "job agent ready"
while IFS= read -r line; do
	case "$line" in
	"[floe] Your job"*) report working; before="" ;;
	"> "*) before="$line" ;;
	"When it is finished"*) "$FLOE_BIN" job done "done after ($before)" ;;
	"If you cannot"*) report idle ;;
	esac
done
`)
	return path
}

func startAgent(tm *term, name, program string) string {
	tm.t.Helper()
	target := strings.TrimSpace(tm.mustFloe("agent", "start", "--no-focus", "--name", name, "--", program))
	tm.mustFloe("agent", "wait", target, "--until", "idle", "--timeout", "10s")
	return target
}

func TestJobsFollowOnFromEachOther(t *testing.T) {
	t.Parallel()
	tm := launch(t, 100, 30)
	tm.waitPrompts(1)
	tm.typeLine(fakeAgent(t))
	tm.waitFor("fake agent ready")
	tm.mustFloe("rename-window", "-t", "1:1", "export")
	server, css := startAgent(tm, "server", fakeAgent(t)), startAgent(tm, "css", jobAgent(t))

	for _, args := range [][]string{
		{"job", "give", server, "Add the endpoint", "--name", "api"},
		{"job", "give", css, "Add the button", "--name", "button", "--after", "api"},
	} {
		if r := tm.floeIn(1, args...); r.code != 0 {
			t.Fatalf("%q: %+v", args, r)
		}
	}
	tm.mustFloe("wait-output", "-t", server, "--match", "got: Add the endpoint", "--timeout", "10s")
	if out := tm.mustFloe("job", "list"); !strings.Contains(out, "button  css     1:3     waiting") || !strings.Contains(out, "api") {
		t.Fatalf("list:\n%s", out)
	}
	if r := tm.floeIn(2, "job", "give", css, "more", "--name", "more"); r.code != 1 || !strings.Contains(r.stderr, "while it works on one") {
		t.Errorf("an agent with a job gave one: %+v", r)
	}
	if r := tm.floeIn(2, "job", "done", "GET /export"); r.code != 0 {
		t.Fatalf("done: %+v", r)
	}

	if out := tm.mustFloe("job", "wait", "button", "--timeout", "30s"); out != "done after (> GET /export)\n" {
		t.Fatalf("the report: %q", out)
	}
	// Whoever gave them is told, in its own window.
	tm.waitFor(`The job "button" you gave css is done.`)
	tm.waitFor("2 of the 2 jobs you gave are done.")
	if out := tm.mustFloe("job", "show", "button"); !strings.Contains(out, "Given by: export\nAfter: api\n") {
		t.Errorf("show:\n%s", out)
	}
}

func TestAStuckOrDroppedJobEndsTheWaitForIt(t *testing.T) {
	t.Parallel()
	tm := launch(t, 100, 30)
	tm.waitPrompts(1)
	tm.expectExit(1, "no agent is running", "job", "give", "1:1", "x", "--name", "x")
	tm.expectExit(2, "--name", "job", "give", "1:1", "x")
	tm.expectExit(1, `no job "x"`, "job", "wait", "x")
	tm.typeLine(fakeAgent(t))
	tm.waitFor("fake agent ready")
	tm.mustFloe("job", "give", "1:1", "Add the endpoint", "--name", "api")
	tm.waitFor("got: Add the endpoint")
	tm.expectExit(124, "timed out", "job", "wait", "api", "--timeout", "100ms")
	if r := tm.floeIn(1, "job", "stuck", "which port?"); r.code != 0 {
		t.Fatalf("stuck: %+v", r)
	}
	tm.expectExit(4, "which port?", "job", "wait", "api")
	tm.mustFloe("job", "drop", "api")
	if out := tm.mustFloe("job", "list"); strings.Contains(out, "api") {
		t.Errorf("still listed:\n%s", out)
	}
}

func TestJobsAreKeptWhenFloeRestarts(t *testing.T) {
	t.Parallel()
	state, runtime := t.TempDir(), runtimeDir(t)
	tm := launchWith(t, options{w: 100, h: 30, state: state, runtime: runtime})
	tm.waitPrompts(1)
	tm.typeLine(fakeAgent(t))
	tm.waitFor("fake agent ready")
	tm.mustFloe("job", "give", "1:1", "Add the endpoint", "--name", "api")
	tm.waitFor("got: Add the endpoint")
	tm.killServer()
	tm.waitExit()

	again := launchWith(t, options{w: 100, h: 30, state: state, runtime: runtime})
	again.waitPrompts(1)
	again.expectExit(5, "floe was restarted", "job", "wait", "api")
	if r := again.floeIn(1, "job", "done", "it was finished"); r.code != 0 {
		t.Fatalf("done: %+v", r)
	}
	if out := again.mustFloe("job", "wait", "api"); out != "it was finished\n" {
		t.Errorf("the report: %q", out)
	}
}

func TestTheScreenShowsWhichAgentsWorkForWhich(t *testing.T) {
	t.Parallel()
	tm := launchWith(t, options{w: 140, h: 30, sidebar: true})
	tm.waitPrompts(1)
	tm.typeLine(fakeAgent(t))
	tm.waitFor("fake agent ready")
	tm.mustFloe("rename-window", "-t", "1:1", "export")
	open := func(name string) string {
		r := tm.floeIn(1, "agent", "start", "--no-focus", "--name", name, "--", fakeAgent(t))
		if r.code != 0 {
			t.Fatalf("start %s: %+v", name, r)
		}
		target := strings.TrimSpace(r.stdout)
		tm.mustFloe("agent", "wait", target, "--until", "idle", "--timeout", "10s")
		return target
	}
	server, css := open("server"), open("css")
	// They belong together before there is any job.
	tm.waitFor("├ ○ server")
	tm.waitFor("└ ○ css")
	for _, args := range [][]string{
		{"job", "give", server, "Add the endpoint", "--name", "api"},
		{"job", "give", css, "Add the button", "--name", "button", "--after", "api"},
	} {
		if r := tm.floeIn(1, args...); r.code != 0 {
			t.Fatalf("%q: %+v", args, r)
		}
	}
	tm.waitFor("0 of 2")
	tm.waitFor("server  api")
	tm.waitFor("└ ○ css     after api")

	// The fake agent rests after every line, and one that works on after it is
	// stuck was helped, so it has to have read all of its job.
	tm.mustFloe("wait-output", "-t", server, "--match", "got: If you cannot", "--timeout", "10s")
	if r := tm.floeIn(2, "job", "stuck", "Which port?"); r.code != 0 {
		t.Fatalf("stuck: %+v", r)
	}
	tm.waitFor("├ ! server")
	tm.waitFor("1 stuck")
	tm.send("\x02w")
	tm.waitFor("Agents   Jobs")
	tm.send("\t")
	tm.waitFor("server is stuck")
	tm.waitFor("button waits until this is done.")
	tm.send("\x1b")

	if r := tm.floeIn(2, "job", "done", "On 8080"); r.code != 0 {
		t.Fatalf("done: %+v", r)
	}
	tm.waitFor("├ ✓ server")
	tm.waitFor("1 of 2")
	tm.waitUntil("nothing to be stuck", func(s string) bool { return !strings.Contains(s, "1 stuck") })
	tm.mustFloe("wait-output", "-t", css, "--match", "got: If you cannot", "--timeout", "10s")
	if r := tm.floeIn(3, "job", "done", "Added"); r.code != 0 {
		t.Fatalf("done: %+v", r)
	}
	// They stay together until a window closes.
	tm.waitFor("2 of the 2 jobs you gave are done.")
	tm.waitFor("2 of 2")
	tm.waitFor("└ ✓ css")
	tm.mustFloe("kill-window", "-t", css)
	tm.waitFor("└ ✓ server")
}
