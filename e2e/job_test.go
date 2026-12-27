package e2e

import (
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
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
		r := tm.floeIn(1, "agent", "start", "--helper", "--no-focus", "--name", name, "--", fakeAgent(t))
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
	// Each is named after its job now, and the second says which it waits for.
	tm.waitUntil("the jobs in the sidebar", func(s string) bool {
		return strings.Contains(s, " api ") && strings.Contains(s, "└ ○ button") && strings.Contains(s, "← api")
	})

	// The fake agent rests after every line, and one that works on after it is
	// stuck was helped, so it has to have read all of its job.
	tm.mustFloe("wait-output", "-t", server, "--match", "got: If you cannot", "--timeout", "10s")
	if r := tm.floeIn(2, "job", "stuck", "Which port?"); r.code != 0 {
		t.Fatalf("stuck: %+v", r)
	}
	tm.waitFor("├ ! api")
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
	tm.waitFor("├ ✓ api")
	tm.waitFor("1 of 2")
	tm.waitUntil("nothing to be stuck", func(s string) bool { return !strings.Contains(s, "1 stuck") })
	tm.mustFloe("wait-output", "-t", css, "--match", "got: If you cannot", "--timeout", "10s")
	if r := tm.floeIn(3, "job", "done", "Added"); r.code != 0 {
		t.Fatalf("done: %+v", r)
	}
	// They stay together until a window closes.
	tm.waitFor("2 of the 2 jobs you gave are done.")
	tm.waitFor("2 of 2")
	tm.waitFor("└ ✓ button")
	tm.mustFloe("kill-window", "-t", css)
	tm.waitFor("└ ✓ api")
}

func TestAnAgentIsOnItsOwnUntilItIsAssignedALeader(t *testing.T) {
	t.Parallel()
	tm := launchWith(t, options{w: 140, h: 30, sidebar: true})
	tm.waitPrompts(1)
	tm.typeLine(fakeAgent(t))
	tm.waitFor("fake agent ready")
	tm.mustFloe("rename-window", "-t", "1:1", "export")
	from := func(window int, args ...string) string {
		t.Helper()
		r := tm.floeIn(window, args...)
		if r.code != 0 {
			t.Fatalf("%q: %+v", args, r)
		}
		return strings.TrimSpace(r.stdout)
	}
	from(1, "agent", "start", "--helper", "--no-focus", "--name", "server", "--", fakeAgent(t))
	lead := from(1, "agent", "start", "--no-focus", "--name", "orchestrate", "--prompt", "lead the review", "--", fakeAgent(t))
	tm.mustFloe("wait-output", "-t", lead, "--match", "got: lead the review", "--timeout", "10s")
	tm.waitFor("└ ○ server")
	nested := regexp.MustCompile(`[├└] \S orchestrate`)
	tm.waitUntil("the orchestrator on its own", func(s string) bool {
		return strings.Contains(s, " orchestrate ") && !nested.MatchString(s)
	})

	// Its agents are below it once they have jobs, and one waits for the other two.
	worker := jobAgent(t)
	var targets []string
	for _, name := range []string{"api", "button", "review"} {
		target := from(3, "agent", "start", "--no-focus", "--name", name, "--", worker)
		tm.mustFloe("agent", "wait", target, "--until", "idle", "--timeout", "10s")
		targets = append(targets, target)
	}
	from(3, "job", "give", targets[2], "Hold on", "--name", "first")
	from(3, "job", "wait", "first", "--timeout", "30s")
	from(3, "job", "give", targets[0], "Add the endpoint", "--name", "api")
	from(3, "job", "give", targets[1], "Add the button", "--name", "button")
	from(3, "job", "give", targets[2], "Review both", "--name", "review", "--after", "api", "--after", "button")
	if out := from(3, "job", "wait", "review", "--timeout", "60s"); !strings.HasPrefix(out, "done after") {
		t.Errorf("the review reported %q", out)
	}
	if out := tm.mustFloe("job", "show", "review"); !strings.Contains(out, "After: api, button") {
		t.Errorf("job show:\n%s", out)
	}
	// In any order: a job done before the next was given is no part of its count.
	below := regexp.MustCompile(` orchestrate .*\n +├ ✓ (\w+) .*\n +├ ✓ (\w+) .*\n +└ ✓ (\w+) `)
	tm.waitUntil("its agents below it", func(s string) bool {
		names := below.FindStringSubmatch(s)
		if names == nil || nested.MatchString(s) || !strings.Contains(s, "└ ○ server") {
			return false
		}
		slices.Sort(names[1:])
		return slices.Equal(names[1:], []string{"api", "button", "review"})
	})
}

// giveTo gives the agent in a window a job and waits until it has read all of it.
func (tm *term) giveTo(target, name, task string, nth int) {
	tm.t.Helper()
	tm.mustFloe("job", "give", target, task, "--name", name)
	tm.waitUntil("the whole job "+name, func(string) bool {
		return strings.Count(tm.mustFloe("read", "-t", target, "--scrollback"), "got: If you cannot") == nth
	})
}

func TestAnAgentEndsTheJobItWasLastGiven(t *testing.T) {
	t.Parallel()
	tm := launch(t, 100, 40)
	tm.waitPrompts(1)
	helper := startAgent(tm, "server", fakeAgent(t))
	status := func(job string) string { return strings.SplitN(tm.mustFloe("job", "show", job), " for ", 2)[0] }

	tm.giveTo(helper, "api", "Add the endpoint", 1)
	if r := tm.floeIn(2, "job", "stuck", "which port?"); r.code != 0 {
		t.Fatalf("stuck: %+v", r)
	}
	tm.giveTo(helper, "docs", "Write the docs", 2)
	if got := status("api"); got != "api: stuck" {
		t.Errorf("after its agent was given another job: %q", got)
	}
	if r := tm.floeIn(2, "job", "done", "Wrote them"); r.code != 0 || r.stdout != "The job \"docs\" is done.\n" {
		t.Errorf("done: %+v", r)
	}
	// It says so again, which is not about the older one.
	if r := tm.floeIn(2, "job", "done", "Wrote them"); r.code != 1 || !strings.Contains(r.stderr, "--job api") {
		t.Errorf("done again: %+v", r)
	}
	if got := status("api"); got != "api: stuck" {
		t.Errorf("after the other was done: %q", got)
	}
	if r := tm.floeIn(2, "job", "done", "--job", "api", "On 8080"); r.code != 0 || r.stdout != "The job \"api\" is done.\n" {
		t.Errorf("done by name: %+v", r)
	}
}

func TestAStuckJobStopsWhenFloeRestarts(t *testing.T) {
	t.Parallel()
	state, runtime := t.TempDir(), runtimeDir(t)
	tm := launchWith(t, options{w: 100, h: 30, state: state, runtime: runtime})
	tm.waitPrompts(1)
	tm.typeLine(fakeAgent(t))
	tm.waitFor("fake agent ready")
	tm.giveTo("1:1", "api", "Add the endpoint", 1)
	if r := tm.floeIn(1, "job", "stuck", "which port?"); r.code != 0 {
		t.Fatalf("stuck: %+v", r)
	}
	tm.killServer()
	tm.waitExit()

	again := launchWith(t, options{w: 100, h: 30, state: state, runtime: runtime})
	again.waitPrompts(1)
	again.typeLine(fakeAgent(t))
	again.waitFor("fake agent ready")
	again.mustFloe("agent", "prompt", "1:1", "something else", "--wait")
	again.expectExit(5, "which port?", "job", "wait", "api", "--timeout", "1s")
}

func TestFloeLeavesADraftAloneThatWasBegunWhileItsAgentWorked(t *testing.T) {
	t.Parallel()
	tm := launch(t, 100, 30)
	tm.waitPrompts(1)
	tm.typeLine(fakeAgent(t))
	tm.waitFor("fake agent ready")
	helper := startAgent(tm, "server", fakeAgent(t))
	if r := tm.floeIn(1, "agent", "report", "working", "--kind", "fake"); r.code != 0 {
		t.Fatalf("report: %+v", r)
	}
	if r := tm.floeIn(1, "job", "give", helper, "Add the endpoint", "--name", "api"); r.code != 0 {
		t.Fatalf("give: %+v", r)
	}
	tm.mustFloe("wait-output", "-t", helper, "--match", "got: If you cannot", "--timeout", "10s")
	tm.send("and then ")
	tm.waitFor("and then")
	if r := tm.floeIn(2, "job", "done", "Added"); r.code != 0 {
		t.Fatalf("done: %+v", r)
	}
	if r := tm.floeIn(1, "agent", "report", "idle", "--kind", "fake"); r.code != 0 {
		t.Fatalf("report: %+v", r)
	}
	tm.staysFor(time.Second, "the draft to be left alone", func() bool { return !strings.Contains(tm.screen(), "[floe]") })
	// It tells the news once the draft is sent.
	tm.send("stop\r")
	tm.waitFor("got: and then stop")
	tm.waitFor(`The job "api" you gave server is done.`)
}

func TestAJobThatStopsWithItsLeadGoneLeavesTheSidebar(t *testing.T) {
	t.Parallel()
	tm := launchWith(t, options{w: 140, h: 30, sidebar: true})
	tm.waitPrompts(1)
	lead, helper := startAgent(tm, "export", fakeAgent(t)), startAgent(tm, "server", fakeAgent(t))
	if r := tm.floeIn(2, "job", "give", helper, "Add the endpoint", "--name", "api"); r.code != 0 {
		t.Fatalf("give: %+v", r)
	}
	tm.mustFloe("wait-output", "-t", helper, "--match", "got: If you cannot", "--timeout", "10s")
	tm.waitFor("0 of 1")
	tm.mustFloe("kill-window", "-t", lead)
	tm.waitUntil("the lead to be kept while there is a job", func(s string) bool {
		return strings.Contains(s, "0 of 1") && !strings.Contains(s, "2 export")
	})
	// It rests, is reminded, and rests again.
	tm.expectExit(124, "timed out", "job", "wait", "api", "--timeout", "15s")
	tm.expectExit(5, "came to rest", "job", "wait", "api", "--timeout", "15s")
	tm.waitUntil("the lead to be gone", func(s string) bool { return !strings.Contains(s, "0 of 1") })
	tm.waitFor("server")
}

// Claude Code says at the end of a turn what it left running in the background.
// One that waits for its tests is not done with its job, and has not given it up.
func TestAJobGoesOnWhileItsAgentWaitsForACommandInTheBackground(t *testing.T) {
	t.Parallel()
	tm := startClaude(t)
	tm.mustFloe("job", "give", "1:1", "Run the checks", "--name", "checks")
	rests := func() {
		tm.hook(1, `{"hook_event_name":"UserPromptSubmit"}`)
		tm.does(1, "draw work")
		tm.hook(1, `{"hook_event_name":"Stop","background_tasks":[{"id":"b1","type":"shell","status":"running","description":"make check"}]}`)
		tm.does(1, "draw rest")
	}
	tm.waitUntil("the job to be handed over", func(string) bool { return strings.Contains(tm.mustFloe("job", "list"), "working") })
	rests()
	tm.waitUntil("the reminder", func(string) bool {
		return strings.Contains(tm.mustFloe("read", "-t", "1:1", "--scrollback"), "is still open")
	})
	rests()
	tm.expectExit(124, "timed out", "job", "wait", "checks", "--timeout", "15s")
	if strings.Contains(strings.Join(tm.sidebar(), "\n"), "✗") {
		t.Errorf("the sidebar marks it as stopped:\n%s", tm.screen())
	}
	if r := tm.floeIn(1, "job", "done", "They pass"); r.code != 0 {
		t.Fatalf("done: %+v", r)
	}
}
