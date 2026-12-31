package e2e

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// checkedAgent writes a script that plays an agent which says that its task is done
// each time floe tells it of it, and adds a line to the file "tries" first.
func checkedAgent(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "checked-agent")
	writeProgram(t, path, `report() { "$FLOE_BIN" agent report "$@" --kind fake; }
report idle
while IFS= read -r line; do
	case "$line" in
	"[floe] Your task"*) report working; echo "told: $line" ;;
	"> "*) echo "$line" ;;
	"When it is finished"*) echo try >> tries; "$FLOE_BIN" task done "tried $(grep -c try tries)" ;;
	"If you cannot"*) report idle ;;
	esac
done
`)
	return path
}

// checkedJob writes the file of a job with one task, and returns it and its folder.
func checkedJob(t *testing.T, jobCheck, taskCheck, more string) (file, dir string) {
	t.Helper()
	text := "job: export\ngoal: People can download any report\n"
	if jobCheck != "" {
		text += "check: " + strconv.Quote(jobCheck) + "\n"
	}
	text += "tasks:\n  api:\n    agent: WORKER\n    prompt: Add the endpoint\n"
	if taskCheck != "" {
		text += "    check: " + strconv.Quote(taskCheck) + "\n"
	}
	return jobFile(t, text+more, "WORKER", checkedAgent(t)), t.TempDir()
}

// applyIn applies a job in a folder, as whoever has these variables too.
func (tm *term) applyIn(dir, file string, env ...string) ran {
	tm.t.Helper()
	r := tm.floeAt(dir, append(append([]string{}, tm.env...), env...), "", "job", "apply", file)
	if r.code != 0 {
		tm.t.Fatalf("apply: %+v", r)
	}
	return r
}

func waitWritten(t *testing.T, path string) string {
	t.Helper()
	for deadline := time.Now().Add(patience); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		if text, err := os.ReadFile(path); err == nil && strings.HasSuffix(string(text), "\n") {
			return string(text)
		}
	}
	t.Fatalf("there is no %s", path)
	return ""
}

func TestATaskIsDoneOnceItsCheckPasses(t *testing.T) {
	t.Parallel()
	state := t.TempDir()
	tm := launchWith(t, options{w: 140, h: 40, state: state})
	tm.waitPrompts(1)
	file, dir := checkedJob(t, `env > env.txt; test "$(grep -c try tries)" = 2`,
		`printf '\033[31mtry %s is not enough\033[0m\n' "$(grep -c try tries)"; test "$(grep -c try tries)" -ge 2`, "")
	// The check gets what whoever applied the job has, but for what says who it is.
	if r := tm.applyIn(dir, file, "SECRET=hunter2", "FLOE_PANE=1", "FLOE_AGENT=claude"); r.stderr != "" {
		t.Errorf("apply said %q", r.stderr)
	}
	if out := tm.mustFloe("job", "wait", "export", "--timeout", patienceFlag); !strings.Contains(out, "api: done\ntried 2\n") {
		t.Errorf("the report:\n%s", out)
	}
	// Its window is narrow, and wraps them.
	seen := strings.ReplaceAll(tm.mustFloe("read", "-t", "1:2", "--scrollback"), "\n", "")
	for _, want := range []string{
		`told: [floe] Your task "api" is not done yet: its check failed, with exit code 1. The check is:`,
		"> try 1 is not enough", `floe runs the check of the task "api" now, or once the checks before it have ended. End your turn`,
	} {
		if !strings.Contains(seen, want) {
			t.Errorf("no %q in its window:\n%s", want, seen)
		}
	}
	env := readFile(t, filepath.Join(dir, "env.txt"))
	if !strings.Contains(env, "SECRET=hunter2\n") || regexp.MustCompile(`(?m)^(FLOE|FLOE_PANE|FLOE_BIN|FLOE_AGENT|OSC7577_TOKEN)=`).MatchString(env) {
		t.Errorf("the check's environment:\n%s", env)
	}

	tm.killServer()
	err := filepath.WalkDir(state, func(path string, d fs.DirEntry, err error) error {
		if err == nil && d.Type().IsRegular() && strings.Contains(readFile(t, path), "hunter2") {
			t.Errorf("%s has the environment", path)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestATaskWhoseCheckFailsStops(t *testing.T) {
	t.Parallel()
	tm := launchWith(t, options{w: 140, h: 40, sidebar: true})
	tm.waitPrompts(1)
	file, dir := checkedJob(t, "", `yes "a line of it" | head -n 200000; echo the very end; exit 3`, "    retry: 0\n")
	tm.applyIn(dir, file)
	r := tm.floe("", "task", "wait", "api", "--timeout", patienceFlag)
	if r.code != 5 || !strings.Contains(r.stderr, "stopped: its check failed, with exit code 3") || !strings.HasSuffix(r.stderr, "a line of it\nthe very end\n") || len(r.stderr) > 5000 {
		t.Errorf("exit %d, %d bytes:\n%.300s", r.code, len(r.stderr), r.stderr)
	}
	if tries := readFile(t, filepath.Join(dir, "tries")); tries != "try\n" {
		t.Errorf("it was tried again: %q", tries)
	}
	if out := tm.mustFloe("task", "show", "api"); !strings.Contains(out, "Why it is stopped:\nits check failed") || !strings.Contains(out, "\nthe very end\n") {
		t.Errorf("show:\n%s", out)
	}
	tm.prefix("w")
	tm.waitFor("Agents   Jobs")
	tm.send("\t")
	tm.waitFor("stopped, and may not be done")
}

func TestAnAgentThatDoesAsFloeTellsItEndsTheTaskWhoseCheckFailed(t *testing.T) {
	t.Parallel()
	tm := launch(t, 140, 40)
	tm.waitPrompts(1)
	tm.applyIn(t.TempDir(), jobFile(t, `job: export
goal: People can download any report
tasks:
  api:
    agent: WORKER
    prompt: Add the endpoint
    check: test -e checked || ! touch checked
`, "WORKER", fakeAgent(t)))
	// told is the command by which the message that begins so tells the agent to end its task.
	told := func(message, word, report string) []string {
		t.Helper()
		var m []string
		tm.waitUntil("all of the message: "+message, func(string) bool {
			_, text, _ := strings.Cut(tm.mustFloe("read", "-t", "api", "--scrollback"), message)
			m = regexp.MustCompile(`run: floe task ` + word + `(.*) "`).FindStringSubmatch(text)
			return m != nil && strings.Contains(text, "got: If you cannot go on")
		})
		return append(append([]string{"task", word}, strings.Fields(strings.ReplaceAll(m[1], "'", ""))...), report)
	}
	says := func(args ...string) {
		t.Helper()
		if r := tm.floeIn(2, args...); r.code != 0 {
			t.Fatalf("%q: %+v", args, r)
		}
	}
	says(told(`Your task "api"`, "stuck", "which port?")...)
	tm.giveTo("api", "docs", "Write the docs", 2)
	docs := told(`Your task "docs"`, "done", "wrote the docs")
	says("task", "done", "--task", "api", "on 8080")
	says(told("its check failed", "done", "on 8080, and tested")...)
	if show := tm.mustFloe("task", "show", "docs"); !strings.HasPrefix(show, "docs: working") {
		t.Errorf("that was about api, and now:\n%s", show)
	}
	if out := tm.mustFloe("task", "wait", "api", "--timeout", patienceFlag); !strings.Contains(out, "on 8080, and tested") {
		t.Errorf("api ended with:\n%s", out)
	}
	says(docs...)
	if out := tm.mustFloe("task", "wait", "docs", "--timeout", patienceFlag); !strings.Contains(out, "wrote the docs") {
		t.Errorf("docs ended with:\n%s", out)
	}
}

func TestDroppingATaskEndsItsCheck(t *testing.T) {
	t.Parallel()
	tm := launchWith(t, options{w: 140, h: 40, sidebar: true})
	tm.waitPrompts(1)
	file, dir := checkedJob(t, "", `trap "" TERM; sleep 600 & echo $$ $! > pids; wait; sleep 600`, "")
	tm.applyIn(dir, file)
	pids := strings.Fields(waitWritten(t, filepath.Join(dir, "pids")))
	if out := tm.mustFloe("task", "list"); !regexp.MustCompile(`(?m)^api .* checking `).MatchString(out) {
		t.Errorf("list:\n%s", out)
	}
	if out := tm.mustFloe("job", "list", "--json"); strings.Count(out, `"status": "checking"`) != 2 {
		t.Errorf("list:\n%s", out)
	}
	// Its agent rests, and shows as at work all the same.
	tm.waitUntil("the agent at work", regexp.MustCompile(` • api `).MatchString)
	tm.mustFloe("task", "drop", "api")
	for _, f := range pids {
		pid, err := strconv.Atoi(f)
		if err != nil {
			t.Fatal(err)
		}
		for deadline := time.Now().Add(15 * time.Second); syscall.Kill(pid, 0) == nil; time.Sleep(20 * time.Millisecond) {
			if time.Now().After(deadline) {
				t.Fatalf("process %d of the check is still there", pid)
			}
		}
	}
}

func TestACheckRunsAgainAfterARestart(t *testing.T) {
	t.Parallel()
	state, runtime := t.TempDir(), runtimeDir(t)
	tm := launchWith(t, options{w: 100, h: 30, state: state, runtime: runtime})
	tm.waitPrompts(1)
	// Each hangs the first time.
	hangs := func(name string) string {
		return "echo $$ >> " + name + "; test $(grep -c . " + name + ") -ge 2 || sleep 600"
	}
	file, dir := checkedJob(t, hangs("job"), hangs("task"), "")
	tm.applyIn(dir, file)
	restart := func(name string) {
		t.Helper()
		pid, err := strconv.Atoi(strings.TrimSpace(waitWritten(t, filepath.Join(dir, name))))
		if err != nil {
			t.Fatal(err)
		}
		tm.killServer()
		tm.waitExit()
		if syscall.Kill(pid, 0) == nil {
			t.Errorf("the check of the %s outlived floe", name)
		}
		tm = launchWith(t, options{w: 100, h: 30, state: state, runtime: runtime})
		tm.waitPrompts(1)
	}
	restart("task")
	restart("job")
	if out := tm.mustFloe("job", "wait", "export", "--timeout", patienceFlag); !strings.Contains(out, "api: done\ntried 1\n") {
		t.Errorf("the report:\n%s", out)
	}
}

func TestTheCheckOfAJobWithoutALeader(t *testing.T) {
	t.Parallel()
	opts := options{w: 140, h: 40, sidebar: true, state: t.TempDir(), runtime: runtimeDir(t)}
	tm := launchWith(t, opts)
	tm.waitPrompts(1)
	file, dir := checkedJob(t, "echo not yet; test -e fixed", "", "")
	tm.applyIn(dir, file)
	r := tm.floe("", "job", "wait", "export", "--timeout", patienceFlag)
	if r.code != 5 || !strings.Contains(r.stdout, "api: done\n") || !strings.Contains(r.stderr, `the check of the job "export" failed, with exit code 1`) || !strings.Contains(r.stderr, "> not yet") {
		t.Fatalf("wait: %+v", r)
	}
	tm.waitFor("1 check failed")
	tm.killServer()
	tm.waitExit()
	tm = launchWith(t, opts)
	tm.waitPrompts(1)
	tm.waitFor("1 check failed")
	tm.prefix("w")
	tm.waitFor("Agents   Jobs")
	tm.send("\t")
	tm.waitFor("The check of export failed, with exit code 1")
	tm.waitFor("not yet")
	if out := tm.mustFloe("job", "show", "export"); !strings.HasPrefix(out, "export: failed, 1 of 1 tasks done\n") {
		t.Errorf("show:\n%s", out)
	}

	if err := os.WriteFile(filepath.Join(dir, "fixed"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if r := tm.applyIn(dir, file); !strings.Contains(r.stdout, "floe runs the job's check again") {
		t.Errorf("apply: %+v", r)
	}
	if r := tm.floe("", "job", "wait", "export", "--timeout", patienceFlag); r.code != 0 {
		t.Errorf("wait: %+v", r)
	}
	if out := tm.mustFloe("job", "list"); !regexp.MustCompile(`(?m)^export .* 1 of 1 +done `).MatchString(out) {
		t.Errorf("list:\n%s", out)
	}
}

func TestALeaderHearsThatTheCheckOfItsJobFailed(t *testing.T) {
	t.Parallel()
	tm := launch(t, 140, 40)
	tm.waitPrompts(1)
	tm.typeLine(fakeAgent(t))
	tm.waitFor("fake agent ready")
	file, dir := checkedJob(t, "echo not yet; test -e fixed", "", "")
	lead := func() {
		t.Helper()
		if r := tm.floeAt(dir, append(append([]string{}, tm.env...), "FLOE_PANE=1"), "", "job", "apply", file, "--lead"); r.code != 0 {
			t.Fatalf("apply: %+v", r)
		}
	}
	lead()
	hears := func(want string) {
		t.Helper()
		tm.mustFloe("wait-output", "-t", "1:1", "--scrollback", "--match", want, "--timeout", patienceFlag)
	}
	hears(`are done, but the check of the job "export" failed`)
	hears("got: > not yet")
	if err := os.WriteFile(filepath.Join(dir, "fixed"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	lead()
	hears("1 of 1, and its check passed")
}

func TestALeaderHearsOfAFailedCheckAfterARestart(t *testing.T) {
	t.Parallel()
	state, runtime := t.TempDir(), runtimeDir(t)
	tm := launchWith(t, options{w: 140, h: 40, state: state, runtime: runtime})
	tm.waitPrompts(1)
	agent := fakeAgent(t)
	tm.typeLine(agent)
	tm.waitFor("fake agent ready")
	// It is at work all the while, so that floe tells it nothing.
	tm.report(1, "working", "--kind", "fake")
	file, dir := checkedJob(t, "echo not yet; false", "", "")
	if r := tm.floeAt(dir, append(append([]string{}, tm.env...), "FLOE_PANE=1"), "", "job", "apply", file, "--lead"); r.code != 0 {
		t.Fatalf("apply: %+v", r)
	}
	if r := tm.floe("", "job", "wait", "export", "--timeout", patienceFlag); r.code != 5 {
		t.Fatalf("wait: %+v", r)
	}
	if s := tm.mustFloe("read", "-t", "1:1", "--scrollback"); strings.Contains(s, "[floe]") {
		t.Fatalf("it was told already:\n%s", s)
	}
	tm.killServer()
	tm.waitExit()

	tm = launchWith(t, options{w: 140, h: 40, state: state, runtime: runtime})
	tm.waitPrompts(1)
	tm.typeLine(agent)
	tm.mustFloe("wait-output", "-t", "1:1", "--scrollback", "--match", `are done, but the check of the job "export" failed`, "--timeout", patienceFlag)
}

func TestACheckWaitsForItsTurn(t *testing.T) {
	t.Parallel()
	config := t.TempDir()
	writeConfig(t, config, "animations off\nchecks 1\n")
	tm := launchWith(t, options{w: 140, h: 40, config: config, animate: true})
	tm.waitPrompts(1)
	text := "job: export\ngoal: People can download any report\ntasks:\n"
	for _, name := range []string{"api", "site"} {
		text += "  " + name + ":\n    agent: WORKER\n    prompt: Build it\n    check: echo " + name + " >> began; while ! test -e go; do sleep 0.05; done\n"
	}
	dir := t.TempDir()
	tm.applyIn(dir, jobFile(t, text, "WORKER", checkedAgent(t)))
	list := func() string { return tm.mustFloe("task", "list") }
	tm.waitUntil("one check to run and one to wait", func(string) bool {
		out := list()
		return regexp.MustCompile(`(?m)^(api|site) .* checking `).MatchString(out) && regexp.MustCompile(`(?m)^(api|site) .* check queued `).MatchString(out)
	})
	first := strings.TrimSpace(waitWritten(t, filepath.Join(dir, "began")))
	waits := map[string]string{"api": "site", "site": "api"}[first]
	if out := tm.mustFloe("task", "show", waits); !strings.HasPrefix(out, waits+": check queued for ") {
		t.Errorf("show:\n%s", out)
	}
	if out := tm.mustFloe("job", "show", "export"); !strings.Contains(out, `"`+waits+`": check queued`) {
		t.Errorf("show:\n%s", out)
	}
	tm.prefix("w")
	tm.waitFor("Agents   Jobs")
	tm.send("\t")
	tm.waitFor("check queued, ")

	writeConfig(t, config, "animations off\nchecks 2\n")
	tm.waitUntil("both checks to run", func(string) bool { return !strings.Contains(list(), "queued") })
	if err := os.WriteFile(filepath.Join(dir, "go"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	tm.mustFloe("job", "wait", "export", "--timeout", patienceFlag)
	if got := readFile(t, filepath.Join(dir, "began")); got != first+"\n"+waits+"\n" {
		t.Errorf("the checks that ran:\n%s", got)
	}
}
