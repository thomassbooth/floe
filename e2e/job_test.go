package e2e

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
)

// taskAgent writes a script that plays an agent which does each task it is
// given, and says in its report what it was told of the task before.
func taskAgent(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "task-agent")
	writeProgram(t, path, `report() { "$FLOE_BIN" agent report "$@" --kind fake; }
report idle
echo "task agent ready"
while IFS= read -r line; do
	case "$line" in
	"[floe] Your task"*) report working; before="" ;;
	"> "*) before="$line" ;;
	"When it is finished"*) "$FLOE_BIN" task done "done after ($before)" ;;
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

func TestTasksFollowOnFromEachOther(t *testing.T) {
	t.Parallel()
	tm := launch(t, 100, 30)
	tm.waitPrompts(1)
	tm.typeLine(fakeAgent(t))
	tm.waitFor("fake agent ready")
	tm.mustFloe("rename-window", "-t", "1:1", "export")
	server, css := startAgent(tm, "server", fakeAgent(t)), startAgent(tm, "css", taskAgent(t))

	for _, args := range [][]string{
		{"task", "give", server, "Add the endpoint", "--name", "api"},
		{"task", "give", css, "Add the button", "--name", "button", "--after", "api"},
	} {
		if r := tm.floeIn(1, args...); r.code != 0 {
			t.Fatalf("%q: %+v", args, r)
		}
	}
	// With its history, as the rest of the task can have moved it off the screen by now.
	tm.mustFloe("wait-output", "-t", server, "--scrollback", "--match", "got: Add the endpoint", "--timeout", "10s")
	if out := tm.mustFloe("task", "list"); !strings.Contains(out, "button  css     1:3     waiting") || !strings.Contains(out, "api") {
		t.Fatalf("list:\n%s", out)
	}
	if r := tm.floeIn(2, "task", "give", css, "more", "--name", "more"); r.code != 1 || !strings.Contains(r.stderr, "while it works on one") {
		t.Errorf("an agent with a task gave one: %+v", r)
	}
	if r := tm.floeIn(2, "task", "done", "GET /export"); r.code != 0 {
		t.Fatalf("done: %+v", r)
	}

	if out := tm.mustFloe("task", "wait", "button", "--timeout", "20s"); out != "done after (> GET /export)\n" {
		t.Fatalf("the report: %q", out)
	}
	// Whoever gave them is told, in its own window.
	tm.waitFor(`The task "button" you gave css is done.`)
	tm.waitFor("2 of the 2 tasks you gave are done.")
	if out := tm.mustFloe("task", "show", "button"); !strings.Contains(out, "Given by: export\nAfter: api\n") {
		t.Errorf("show:\n%s", out)
	}
}

func TestAStuckOrDroppedTaskEndsTheWaitForIt(t *testing.T) {
	t.Parallel()
	tm := launch(t, 100, 30)
	tm.waitPrompts(1)
	tm.expectExit(1, "no agent is running", "task", "give", "1:1", "x", "--name", "x")
	tm.expectExit(2, "--name", "task", "give", "1:1", "x")
	tm.expectExit(1, `no task "x"`, "task", "wait", "x")
	tm.typeLine(fakeAgent(t))
	tm.waitFor("fake agent ready")
	tm.giveTo("1:1", "api", "Add the endpoint", 1)
	tm.expectExit(124, "timed out", "task", "wait", "api", "--timeout", "100ms")
	if r := tm.floeIn(1, "task", "stuck", "which port?"); r.code != 0 {
		t.Fatalf("stuck: %+v", r)
	}
	tm.expectExit(4, "which port?", "task", "wait", "api")
	tm.mustFloe("task", "drop", "api")
	if out := tm.mustFloe("task", "list"); strings.Contains(out, "api") {
		t.Errorf("still listed:\n%s", out)
	}
}

func TestTasksAreKeptWhenFloeRestarts(t *testing.T) {
	t.Parallel()
	state, runtime := t.TempDir(), runtimeDir(t)
	tm := launchWith(t, options{w: 100, h: 30, state: state, runtime: runtime})
	tm.waitPrompts(1)
	tm.typeLine(fakeAgent(t))
	tm.waitFor("fake agent ready")
	tm.mustFloe("task", "give", "1:1", "Add the endpoint", "--name", "api")
	tm.waitFor("got: Add the endpoint")
	tm.killServer()
	tm.waitExit()

	again := launchWith(t, options{w: 100, h: 30, state: state, runtime: runtime})
	again.waitPrompts(1)
	again.expectExit(5, "floe was restarted", "task", "wait", "api")
	if r := again.floeIn(1, "task", "done", "it was finished"); r.code != 0 {
		t.Fatalf("done: %+v", r)
	}
	if out := again.mustFloe("task", "wait", "api"); out != "it was finished\n" {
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
	// They belong together before there is any task.
	tm.waitFor("├ ○ server")
	tm.waitFor("└ ○ css")
	for _, args := range [][]string{
		{"task", "give", server, "Add the endpoint", "--name", "api"},
		{"task", "give", css, "Add the button", "--name", "button", "--after", "api"},
	} {
		if r := tm.floeIn(1, args...); r.code != 0 {
			t.Fatalf("%q: %+v", args, r)
		}
	}
	tm.waitFor(" 0/2")
	// Each is named after its task now, and the second says which it waits for.
	tm.waitUntil("the tasks in the sidebar", func(s string) bool {
		return strings.Contains(s, " api ") && strings.Contains(s, "└ ○ button") && strings.Contains(s, "← api")
	})

	// The fake agent rests after every line, and one that works on after it is
	// stuck was helped, so it has to have read all of its task.
	tm.mustFloe("wait-output", "-t", server, "--match", "got: If you cannot", "--timeout", "10s")
	if r := tm.floeIn(2, "task", "stuck", "Which port?"); r.code != 0 {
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

	if r := tm.floeIn(2, "task", "done", "On 8080"); r.code != 0 {
		t.Fatalf("done: %+v", r)
	}
	tm.waitFor("├ ✓ api")
	tm.waitFor(" 1/2")
	tm.waitUntil("nothing to be stuck", func(s string) bool { return !strings.Contains(s, "1 stuck") })
	tm.mustFloe("wait-output", "-t", css, "--match", "got: If you cannot", "--timeout", "10s")
	if r := tm.floeIn(3, "task", "done", "Added"); r.code != 0 {
		t.Fatalf("done: %+v", r)
	}
	// They stay together until a window closes.
	tm.waitFor("2 of the 2 tasks you gave are done.")
	tm.waitFor(" 2/2")
	tm.waitFor("└ ✓ button")
	tm.mustFloe("kill-window", "-t", css)
	tm.waitFor("└ ✓ api")
}

// A leader closes the windows of agents that are done while others still work. What
// is left of them must not look like windows that would not close.
func TestADoneTaskWhoseWindowClosedLeavesTheSidebar(t *testing.T) {
	t.Parallel()
	tm := launchWith(t, options{w: 140, h: 30, sidebar: true})
	tm.waitPrompts(1)
	tm.typeLine(fakeAgent(t))
	tm.waitFor("fake agent ready")
	tm.mustFloe("rename-window", "-t", "1:1", "export")
	server, css, writer := startAgent(tm, "server", fakeAgent(t)), startAgent(tm, "css", fakeAgent(t)), startAgent(tm, "writer", fakeAgent(t))
	for _, args := range [][]string{
		{"task", "give", server, "Add the endpoint", "--name", "api"},
		{"task", "give", css, "Add the button", "--name", "button"},
		{"task", "give", writer, "Write the docs", "--name", "docs"},
	} {
		if r := tm.floeIn(1, args...); r.code != 0 {
			t.Fatalf("%q: %+v", args, r)
		}
	}
	for i, target := range []string{server, css, writer} {
		tm.mustFloe("wait-output", "-t", target, "--match", "got: If you cannot", "--timeout", "10s")
		if i == 2 {
			break // the job is not over
		}
		if r := tm.floeIn(i+2, "task", "done", "Added"); r.code != 0 {
			t.Fatalf("done: %+v", r)
		}
	}
	tree := func() string {
		lines := tm.sidebar()
		i := slices.IndexFunc(lines, func(l string) bool { return strings.Contains(l, " export ") })
		if i < 0 {
			return ""
		}
		return strings.Join(lines[i:], "\n")
	}
	age := regexp.MustCompile(` +(now|\d+[sm])$`)
	shape := func() string {
		var out []string
		for _, l := range strings.Split(strings.TrimRight(tree(), "\n"), "\n") {
			out = append(out, age.ReplaceAllString(l, ""))
		}
		return strings.Join(out, "\n")
	}
	tm.waitUntil("all three below the leader", func(string) bool {
		return shape() == " ▌○ export                 2/3\n  ├ ✓ api\n  ├ ✓ button\n  └ ○ docs"
	})

	tm.mustFloe("kill-window", "-t", css)
	tm.waitUntil("the row of the closed window to go, and nothing of it to stay", func(string) bool {
		return shape() == " ▌○ export                 2/3\n  ├ ✓ api\n  └ ○ docs"
	})

	// Nothing is forgotten: the task is still in the Jobs tab and in floe job show.
	if out := tm.mustFloe("job", "show", "export"); !regexp.MustCompile(`(?m)^button +css +\S+ +done`).MatchString(out) {
		t.Errorf("show:\n%s", out)
	}
	tm.send("\x02w")
	tm.waitFor("Agents   Jobs")
	tm.send("\t")
	tm.waitFor("2 of 3 done")
	for _, name := range []string{"api", "button", "docs"} {
		if !regexp.MustCompile(`(?m)[✓•○] ` + name + ` `).MatchString(tm.screen()) {
			t.Errorf("the Jobs tab has no %s:\n%s", name, tm.screen())
		}
	}
	tm.send("\x1b")

}

func TestHelpersStartMinimized(t *testing.T) {
	t.Parallel()
	tm := twoWindows(t)
	var helpers []string
	for _, name := range []string{"server", "css"} {
		r := tm.floeIn(1, "agent", "start", "--helper", "--name", name, "--", fakeAgent(t))
		if r.code != 0 {
			t.Fatalf("start %s: %+v", name, r)
		}
		target := strings.TrimSpace(r.stdout)
		tm.mustFloe("agent", "wait", target, "--until", "idle", "--timeout", "10s")
		helpers = append(helpers, target)
	}
	tm.waitFor("4 css")
	if s := tm.screen(); strings.Contains(s, "fake agent ready") {
		t.Fatalf("the helpers should be minimized:\n%s", s)
	}
	// Focus stays, and the two windows shown share the screen between them.
	tm.prefix("=")
	tm.typeLine("echo still-$((1+1))")
	tm.waitFor("still-2")
	tm.waitCell(50, 0, "┬")
	tm.waitCell(50, 15, "│")

	// A helper works while it is minimized, and shows what it did once it is back.
	tm.mustFloe("agent", "prompt", helpers[0], "Add the endpoint", "--wait")
	tm.mustFloe("focus-window", "-t", helpers[0])
	tm.waitFor("got: Add the endpoint")
	tm.mustFloe("focus-window", "-t", helpers[1])
	tm.waitUntil("neither helper to hide the other", func(s string) bool {
		return regexp.MustCompile(`─ \d+ server `).MatchString(s) && regexp.MustCompile(`─ \d+ css `).MatchString(s)
	})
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

	// Its agents are below it once they have tasks, and one waits for the other two.
	worker := taskAgent(t)
	var targets []string
	for _, name := range []string{"api", "button", "review"} {
		target := from(3, "agent", "start", "--no-focus", "--name", name, "--", worker)
		tm.mustFloe("agent", "wait", target, "--until", "idle", "--timeout", "10s")
		targets = append(targets, target)
	}
	from(3, "task", "give", targets[2], "Hold on", "--name", "first")
	from(3, "task", "wait", "first", "--timeout", "20s")
	from(3, "task", "give", targets[0], "Add the endpoint", "--name", "api")
	from(3, "task", "give", targets[1], "Add the button", "--name", "button")
	from(3, "task", "give", targets[2], "Review both", "--name", "review", "--after", "api", "--after", "button")
	if out := from(3, "task", "wait", "review", "--timeout", "20s"); !strings.HasPrefix(out, "done after") {
		t.Errorf("the review reported %q", out)
	}
	if out := tm.mustFloe("task", "show", "review"); !strings.Contains(out, "After: api, button") {
		t.Errorf("task show:\n%s", out)
	}
	// In any order: a task done before the next was given is no part of its count.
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

// giveTo gives the agent in a window a task and waits until it has read all of it.
func (tm *term) giveTo(target, name, task string, nth int) {
	tm.t.Helper()
	tm.mustFloe("task", "give", target, task, "--name", name)
	tm.waitUntil("the whole task "+name, func(string) bool {
		return strings.Count(tm.mustFloe("read", "-t", target, "--scrollback"), "got: If you cannot") == nth
	})
}

func TestAnAgentEndsTheTaskItWasLastGiven(t *testing.T) {
	t.Parallel()
	tm := launch(t, 100, 40)
	tm.waitPrompts(1)
	helper := startAgent(tm, "server", fakeAgent(t))
	status := func(task string) string { return strings.SplitN(tm.mustFloe("task", "show", task), " for ", 2)[0] }

	tm.giveTo(helper, "api", "Add the endpoint", 1)
	if r := tm.floeIn(2, "task", "stuck", "which port?"); r.code != 0 {
		t.Fatalf("stuck: %+v", r)
	}
	tm.giveTo(helper, "docs", "Write the docs", 2)
	if got := status("api"); got != "api: stuck" {
		t.Errorf("after its agent was given another task: %q", got)
	}
	if r := tm.floeIn(2, "task", "done", "Wrote them"); r.code != 0 || r.stdout != "The task \"docs\" is done.\n" {
		t.Errorf("done: %+v", r)
	}
	// It says so again, which is not about the older one.
	if r := tm.floeIn(2, "task", "done", "Wrote them"); r.code != 1 || !strings.Contains(r.stderr, "--task api") {
		t.Errorf("done again: %+v", r)
	}
	if got := status("api"); got != "api: stuck" {
		t.Errorf("after the other was done: %q", got)
	}
	if r := tm.floeIn(2, "task", "done", "--task", "api", "On 8080"); r.code != 0 || r.stdout != "The task \"api\" is done.\n" {
		t.Errorf("done by name: %+v", r)
	}
}

func TestAStuckTaskStaysStuckWhenFloeRestarts(t *testing.T) {
	t.Parallel()
	state, runtime := t.TempDir(), runtimeDir(t)
	tm := launchWith(t, options{w: 100, h: 30, state: state, runtime: runtime})
	tm.waitPrompts(1)
	tm.typeLine(fakeAgent(t))
	tm.waitFor("fake agent ready")
	tm.giveTo("1:1", "api", "Add the endpoint", 1)
	if r := tm.floeIn(1, "task", "stuck", "which port?"); r.code != 0 {
		t.Fatalf("stuck: %+v", r)
	}
	tm.killServer()
	tm.waitExit()

	again := launchWith(t, options{w: 100, h: 30, state: state, runtime: runtime})
	again.waitPrompts(1)
	again.typeLine(fakeAgent(t))
	again.waitFor("fake agent ready")
	again.mustFloe("agent", "prompt", "1:1", "something else", "--wait")
	again.expectExit(4, "which port?", "task", "wait", "api", "--timeout", "1s")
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
	if r := tm.floeIn(1, "task", "give", helper, "Add the endpoint", "--name", "api"); r.code != 0 {
		t.Fatalf("give: %+v", r)
	}
	tm.mustFloe("wait-output", "-t", helper, "--match", "got: If you cannot", "--timeout", "10s")
	tm.send("and then ")
	tm.waitFor("and then")
	if r := tm.floeIn(2, "task", "done", "Added"); r.code != 0 {
		t.Fatalf("done: %+v", r)
	}
	if r := tm.floeIn(1, "agent", "report", "idle", "--kind", "fake"); r.code != 0 {
		t.Fatalf("report: %+v", r)
	}
	tm.staysFor(time.Second, "the draft to be left alone", func() bool { return !strings.Contains(tm.screen(), "[floe]") })
	// It tells the news once the draft is sent.
	tm.send("stop\r")
	tm.waitFor("got: and then stop")
	tm.waitFor(`The task "api" you gave server is done.`)
}

func TestATaskThatStopsWithItsLeadGoneLeavesTheSidebar(t *testing.T) {
	t.Parallel()
	tm := launchWith(t, options{w: 140, h: 30, sidebar: true})
	tm.waitPrompts(1)
	lead, helper := startAgent(tm, "export", fakeAgent(t)), startAgent(tm, "server", fakeAgent(t))
	if r := tm.floeIn(2, "task", "give", helper, "Add the endpoint", "--name", "api"); r.code != 0 {
		t.Fatalf("give: %+v", r)
	}
	tm.mustFloe("wait-output", "-t", helper, "--match", "got: If you cannot", "--timeout", "10s")
	tm.waitFor(" 0/1")
	tm.mustFloe("kill-window", "-t", lead)
	tm.waitUntil("the lead to be kept while there is a task", func(s string) bool {
		return strings.Contains(s, " 0/1") && !strings.Contains(s, "2 export")
	})
	// It rests, is reminded, and rests again.
	tm.expectExit(124, "timed out", "task", "wait", "api", "--timeout", "15s")
	tm.expectExit(5, "came to rest", "task", "wait", "api", "--timeout", "15s")
	tm.waitUntil("the lead to be gone", func(s string) bool { return !strings.Contains(s, " 0/1") })
	tm.waitFor("server")
}

// Claude Code says at the end of a turn what it left running in the background.
// One that waits for its tests is not done with its task, and has not given it up.
func TestATaskGoesOnWhileItsAgentWaitsForACommandInTheBackground(t *testing.T) {
	t.Parallel()
	tm := startClaude(t)
	tm.mustFloe("task", "give", "1:1", "Run the checks", "--name", "checks")
	rests := func() {
		tm.hook(1, `{"hook_event_name":"UserPromptSubmit"}`)
		tm.does(1, "draw work")
		tm.hook(1, `{"hook_event_name":"Stop","background_tasks":[{"id":"b1","type":"shell","status":"running","description":"make check"}]}`)
		tm.does(1, "draw rest")
	}
	tm.waitUntil("the task to be handed over", func(string) bool { return strings.Contains(tm.mustFloe("task", "list"), "working") })
	rests()
	tm.waitUntil("the reminder", func(string) bool {
		return strings.Contains(tm.mustFloe("read", "-t", "1:1", "--scrollback"), "is still open")
	})
	rests()
	tm.expectExit(124, "timed out", "task", "wait", "checks", "--timeout", "15s")
	if strings.Contains(strings.Join(tm.sidebar(), "\n"), "✗") {
		t.Errorf("the sidebar marks it as stopped:\n%s", tm.screen())
	}
	if r := tm.floeIn(1, "task", "done", "They pass"); r.code != 0 {
		t.Fatalf("done: %+v", r)
	}
}

func TestAWholeJobIsShownWaitedForAndDropped(t *testing.T) {
	t.Parallel()
	tm := launch(t, 100, 30)
	tm.waitPrompts(1)
	tm.typeLine(fakeAgent(t))
	tm.waitFor("fake agent ready")
	tm.mustFloe("rename-window", "-t", "1:1", "export")
	server, css := startAgent(tm, "server", fakeAgent(t)), startAgent(tm, "css", taskAgent(t))
	for _, args := range [][]string{
		{"task", "give", server, "Add the endpoint", "--name", "api"},
		{"task", "give", css, "Add the button", "--name", "button", "--after", "api"},
	} {
		if r := tm.floeIn(1, args...); r.code != 0 {
			t.Fatalf("%q: %+v", args, r)
		}
	}
	tm.mustFloe("wait-output", "-t", server, "--match", "got: If you cannot", "--timeout", "10s")
	if out := tm.mustFloe("job", "list"); !regexp.MustCompile(`(?m)^export +export +1:1 +0 of 2 +working +-$`).MatchString(out) {
		t.Errorf("list:\n%s", out)
	}
	out := tm.mustFloe("job", "show", "export")
	if !strings.HasPrefix(out, "export: working, 0 of 2 tasks done\nLeader: export (1:1)\n") || !strings.Contains(out, "button  css     1:3     waiting") {
		t.Errorf("show:\n%s", out)
	}
	tm.expectExit(124, "timed out", "job", "wait", "export", "--timeout", "100ms")

	if r := tm.floeIn(2, "task", "stuck", "which port?"); r.code != 0 {
		t.Fatalf("stuck: %+v", r)
	}
	tm.expectExit(4, `the task "api" is stuck: which port?`, "job", "wait", "export", "--timeout", "10s")
	if r := tm.floeIn(2, "task", "done", "GET /export"); r.code != 0 {
		t.Fatalf("done: %+v", r)
	}
	if out, want := tm.mustFloe("job", "wait", "export", "--timeout", "20s"), "api: done\nGET /export\n\nbutton: done\ndone after (> GET /export)\n\n"; out != want {
		t.Errorf("the reports: %q, want %q", out, want)
	}

	if r := tm.floeIn(2, "job", "drop", "export"); r.code != 1 || !strings.Contains(r.stderr, "only its leader or the user") {
		t.Errorf("a helper dropped it: %+v", r)
	}
	tm.mustFloe("job", "drop", "export")
	if out := tm.mustFloe("task", "list"); strings.Contains(out, "api") || strings.Contains(out, "button") {
		t.Errorf("still listed:\n%s", out)
	}
	tm.expectExit(1, `no job "export"`, "job", "show", "export")
}

// An agent that learnt floe from an older skill calls a task a job.
func TestTheCommandsOfWhenATaskWasAJobStillWork(t *testing.T) {
	t.Parallel()
	tm := launch(t, 100, 40)
	tm.waitPrompts(1)
	helper := startAgent(tm, "server", fakeAgent(t))
	read := func(nth int) {
		t.Helper()
		tm.waitUntil("the whole task", func(string) bool {
			return strings.Count(tm.mustFloe("read", "-t", helper, "--scrollback"), "got: If you cannot") == nth
		})
	}
	if out := tm.mustFloe("job", "give", helper, "Add the endpoint", "--name", "api"); out != "api\n" {
		t.Errorf("give printed %q", out)
	}
	read(1)
	if r := tm.floeIn(2, "job", "stuck", "which port?"); r.code != 0 || r.stdout != "The job \"api\" is stuck.\n" {
		t.Errorf("stuck: %+v", r)
	}
	tm.expectExit(4, `the job "api" is stuck: which port?`, "job", "wait", "api")
	tm.mustFloe("job", "give", helper, "Write the docs", "--name", "docs", "--after", "api")
	if r := tm.floeIn(2, "job", "done", "--job", "api", "On 8080"); r.code != 0 || r.stdout != "The job \"api\" is done.\n" {
		t.Errorf("done: %+v", r)
	}
	if out := tm.mustFloe("job", "wait", "api"); out != "On 8080\n" {
		t.Errorf("wait printed %q", out)
	}
	if out := tm.mustFloe("job", "show", "api"); !strings.HasPrefix(out, "api: done for ") || !strings.Contains(out, "\nTask:\nAdd the endpoint\n\nReport:\nOn 8080\n") {
		t.Errorf("show:\n%s", out)
	}
	if out := tm.mustFloe("job", "show", "api", "--json"); !strings.Contains(out, `"task": "Add the endpoint"`) {
		t.Errorf("show --json:\n%s", out)
	}
	read(2)
	if r := tm.floe("", "job", "drop", "docs"); r.code != 0 || !strings.Contains(r.stderr, "server was not told") {
		t.Errorf("drop: %+v", r)
	}
	if out := tm.mustFloe("task", "list"); strings.Contains(out, "docs") || !strings.Contains(out, "api") {
		t.Errorf("left:\n%s", out)
	}
}

func TestTasksOfAnOlderFloeAreStillThere(t *testing.T) {
	t.Parallel()
	state := t.TempDir()
	saved := `{"version": 1, "jobs": [{"id": 1, "name": "api", "task": "Add the endpoint", "state": "done", "giver": {"name": "export"}, "agent": {"name": "server"},
		"since": "2026-01-01T00:05:00Z", "given": "2026-01-01T00:02:00Z", "begun": "2026-01-01T00:02:00Z", "report": "GET /export"}]}`
	dir := filepath.Join(state, "floe")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "jobs.json"), []byte(saved), 0o600); err != nil {
		t.Fatal(err)
	}
	tm := launchWith(t, options{w: 100, h: 30, state: state})
	tm.waitPrompts(1)
	if out := tm.mustFloe("task", "wait", "api"); out != "GET /export\n" {
		t.Errorf("the report: %q", out)
	}
	if out := tm.mustFloe("job", "list"); !strings.Contains(out, "export  export  -       1 of 1  done") {
		t.Errorf("list:\n%s", out)
	}
}
