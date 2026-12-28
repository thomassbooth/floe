package e2e

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// jobFile writes a job file, with each NAME= in it replaced by a program.
func jobFile(t *testing.T, text string, programs ...string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "job.yaml")
	if err := os.WriteFile(path, []byte(strings.NewReplacer(programs...).Replace(text)), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// newRepo makes a git repository with a commit, one level down so that worktrees fit
// beside it.
func newRepo(t *testing.T) string {
	t.Helper()
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	repo := filepath.Join(base, "app")
	runGit(t, base, "init", "-q", "-b", "main", repo)
	runGit(t, repo, "-c", "user.name=t", "-c", "user.email=t@example.com", "commit", "-q", "--allow-empty", "-m", "first")
	return repo
}

func runGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v: %s", args, err, out)
	}
	return string(out)
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	text, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(text)
}

func (tm *term) windowCount() int {
	tm.t.Helper()
	return strings.Count(tm.mustFloe("agent", "list", "--all", "--json"), `"target"`)
}

const exportJob = `job: csv-export
goal: People can download any report
tasks:
  button:
    agent: WORKER
    after: [api]
    prompt: Add the button
  api:
    agent: WORKER
    prompt: Add the endpoint
`

func TestAJobFileIsDoneInOrder(t *testing.T) {
	t.Parallel()
	tm := launchWith(t, options{w: 140, h: 30, sidebar: true})
	tm.waitPrompts(1)
	file := jobFile(t, exportJob, "WORKER", taskAgent(t))
	r := tm.floe("", "job", "apply", file)
	if r.code != 0 || !strings.HasPrefix(r.stdout, "The job \"csv-export\" has begun.\n") || r.stderr != "" {
		t.Fatalf("apply: %+v", r)
	}
	if !regexp.MustCompile(`(?m)^button +button +1:\d +waiting +\S+ +api `).MatchString(r.stdout) {
		t.Errorf("apply printed:\n%s", r.stdout)
	}
	out := tm.mustFloe("job", "wait", "csv-export", "--timeout", "40s")
	if !strings.Contains(out, "api: done\ndone after ()\n") || !strings.Contains(out, "button: done\ndone after (> done after ())\n") {
		t.Errorf("the reports:\n%s", out)
	}
	if out := tm.mustFloe("job", "show", "csv-export"); !strings.Contains(out, "Leader: -\n") {
		t.Errorf("show:\n%s", out)
	}

	// What is done is not done again, and what is added follows on from it.
	r = tm.floe("", "job", "apply", file)
	if r.code != 0 || !strings.Contains(r.stdout, `is done already, and nothing in the file is new. To run it again from the start, drop it first: floe job drop "csv-export"`) {
		t.Errorf("the same again: %+v", r)
	}
	more := exportJob + "  docs:\n    agent: WORKER\n    after: [button]\n    prompt: Write them\n"
	if r := tm.floe("", "job", "apply", jobFile(t, more, "WORKER", taskAgent(t))); r.code != 1 || !strings.Contains(r.stderr, "add a task under another name") {
		t.Errorf("with another agent for what is done: %+v", r)
	}
	worker := regexp.MustCompile(`agent: (.*)`).FindStringSubmatch(readFile(t, file))[1]
	if r := tm.floe("", "job", "apply", jobFile(t, more, "WORKER", worker)); r.code != 0 || !strings.HasPrefix(r.stdout, "The job \"csv-export\" is updated: added docs.\n") {
		t.Fatalf("one more: %+v", r)
	}
	if out := tm.mustFloe("task", "wait", "docs", "--timeout", "15s"); out != "done after (> done after (> done after ()))\n" {
		t.Errorf("docs reported %q", out)
	}
	if out := tm.mustFloe("job", "list"); !strings.Contains(out, "3 of 3") || strings.Count(out, "csv-export") != 1 {
		t.Errorf("list:\n%s", out)
	}
	if n := tm.windowCount(); n != 4 {
		t.Errorf("%d windows", n)
	}

	// The shell it was run from kept the focus.
	tm.typeLine("echo still $((40+2))")
	tm.waitFor("still 42")
}

func TestAJobsAgentsStartMinimizedAndItsLeaderShows(t *testing.T) {
	t.Parallel()
	tm := launch(t, 100, 30)
	tm.waitPrompts(1)
	file := jobFile(t, strings.Replace(exportJob, "tasks:", "leader: WORKER\ntasks:", 1), "WORKER", fakeAgent(t))
	if r := tm.floe("", "job", "apply", file); r.code != 0 {
		t.Fatalf("apply: %+v", r)
	}
	tm.prefix("=")
	tm.waitFor("─ csv-export ")
	tm.waitCell(50, 0, "┬")
	tm.waitCell(50, 15, "│")
	if s := tm.screen(); strings.Contains(s, "─ api ") || strings.Contains(s, "─ button ") {
		t.Fatalf("the tasks' agents should be minimized:\n%s", s)
	}
	tm.mustFloe("focus-window", "-t", "api")
	tm.waitFor("─ api ")
}

func TestWhoeverAppliesAJobWithLeadHearsOfIt(t *testing.T) {
	t.Parallel()
	tm := launchWith(t, options{w: 140, h: 40, sidebar: true})
	tm.waitPrompts(1)
	tm.typeLine(fakeAgent(t))
	tm.waitFor("fake agent ready")
	tm.mustFloe("rename-window", "-t", "1:1", "export")
	// The one that the file names is not opened.
	file := jobFile(t, strings.Replace(exportJob, "tasks:", "leader: WORKER\ntasks:", 1), "WORKER", taskAgent(t))
	if r := tm.floeIn(1, "job", "apply", file, "--lead"); r.code != 0 || !strings.Contains(r.stdout, "Leader: export (1:1)\n") {
		t.Fatalf("apply: %+v", r)
	}
	if n := tm.windowCount(); n != 3 {
		t.Errorf("%d windows", n)
	}
	below := regexp.MustCompile(` export .*\n +├ \S button .*\n +└ \S api `)
	tm.waitUntil("its agents below it", below.MatchString)
	tm.waitFor(`of the job "csv-export", is done.`)
	tm.waitFor(`All tasks of the job "csv-export" are done, 2 of 2.`)
	tm.waitFor("got: People can download any report")
	if s := tm.mustFloe("read", "-t", "1:1", "--scrollback"); strings.Contains(s, "you gave") {
		t.Errorf("it was told:\n%s", s)
	}
}

func TestALeaderIsOpenedAndPlansTheJob(t *testing.T) {
	t.Parallel()
	tm := launchWith(t, options{w: 140, h: 40, sidebar: true})
	tm.waitPrompts(1)
	worker := taskAgent(t)
	plan := jobFile(t, exportJob, "WORKER", worker)
	leader := filepath.Join(t.TempDir(), "leader")
	writeProgram(t, leader, `report() { "$FLOE_BIN" agent report "$@" --kind fake; }
report idle
while IFS= read -r line; do
	report working
	echo "got: $line"
	case "$line" in
	"It has no tasks yet"*) "$FLOE_BIN" job apply "`+plan+`" ;;
	esac
	report idle
done
`)
	file := jobFile(t, "job: csv-export\ngoal: People can download any report\nleader: LEADER\n", "LEADER", leader)
	if r := tm.floe("", "job", "apply", file); r.code != 0 || !strings.Contains(r.stdout, "Leader: csv-export (1:2)\n") {
		t.Fatalf("apply: %+v", r)
	}
	// What it is told next can have moved either off its screen by the time that floe looks.
	tm.mustFloe("wait-output", "-t", "1:2", "--scrollback", "--match", "is updated: added button, api.", "--timeout", "15s")
	tm.mustFloe("wait-output", "-t", "1:2", "--scrollback", "--match", "are done, 2 of 2.", "--timeout", "19s")
	if out := tm.mustFloe("job", "list"); !regexp.MustCompile(`(?m)^csv-export +csv-export +1:2 +2 of 2 +done`).MatchString(out) || strings.Count(out, "\n") != 2 {
		t.Errorf("list:\n%s", out)
	}
}

func TestApplyingAChangedJobFile(t *testing.T) {
	t.Parallel()
	tm := launch(t, 140, 40)
	tm.waitPrompts(1)
	// These never say that they are done.
	worker := fakeAgent(t)
	file := jobFile(t, exportJob, "WORKER", worker)
	// The job is in this folder, and so are those piped in for it.
	dir := t.TempDir()
	if r := tm.floeAt(dir, tm.env, "", "job", "apply", file); r.code != 0 {
		t.Fatalf("apply: %+v", r)
	}
	if out := tm.mustFloe("job", "apply", file); !strings.HasPrefix(out, `The job "csv-export" is as the file says already.`) {
		t.Errorf("the same again: %s", out)
	}
	if n := tm.windowCount(); n != 3 {
		t.Errorf("%d windows", n)
	}
	tm.waitUntil("api to begin", func(string) bool { return strings.Contains(tm.mustFloe("task", "show", "api"), "api: working") })

	changed := strings.Replace(exportJob, "Add the button", "Add the button on top", 1)
	tm.expectExit(1, `the task "api" is working, so its prompt cannot change`, "job", "apply",
		jobFile(t, strings.Replace(changed, "Add the endpoint", "Add two", 1), "WORKER", worker))
	if out := tm.mustFloe("task", "show", "button"); strings.Contains(out, "on top") {
		t.Errorf("a refused file changed:\n%s", out)
	}

	changed = strings.Replace(changed, "  api:\n    agent: WORKER\n    prompt: Add the endpoint\n", "  docs:\n    agent: WORKER\n    prompt: Write them\n    check: \"true\"\n    retry: 1\n", 1)
	changed = strings.Replace(changed, "[api]", "[docs]", 1)
	r := tm.floeAt(dir, tm.env, strings.ReplaceAll(changed, "WORKER", worker), "job", "apply", "-")
	if r.code != 0 || !strings.HasPrefix(r.stdout, "The job \"csv-export\" is updated: added docs; changed button.\n") {
		t.Fatalf("update: %+v", r)
	}
	if !strings.Contains(r.stderr, "still part of the job: api.") || strings.Contains(r.stderr, "retry") {
		t.Errorf("update said %q", r.stderr)
	}
	if out := tm.mustFloe("task", "show", "button"); !strings.Contains(out, "on top") || !strings.Contains(out, "After: docs\n") {
		t.Errorf("show:\n%s", out)
	}
	// An agent that has a task cannot apply one, and another not this one.
	if r := tm.floeIn(3, "job", "apply", file); r.code != 1 || !strings.Contains(r.stderr, "while it works on a task") {
		t.Errorf("from an agent with a task: %+v", r)
	}
	if r := tm.floeIn(2, "job", "apply", file); r.code != 1 || !strings.Contains(r.stderr, "only its leader or the user") {
		t.Errorf("from another agent: %+v", r)
	}
}

func TestAJobFileThatCannotBeCarriedOutStartsNothing(t *testing.T) {
	t.Parallel()
	tm := launch(t, 140, 40)
	tm.waitPrompts(1)
	repo := newRepo(t)
	base := filepath.Dir(repo)
	// It passes for a program until it is started.
	broken := filepath.Join(base, "broken")
	if err := os.WriteFile(broken, []byte("#!/no/such/interpreter\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	worker := fakeAgent(t)
	inTree := strings.Replace(exportJob, "    prompt: Add the button", "    worktree: csv/button\n    prompt: Add the button", 1)
	for name, tc := range map[string]struct {
		text string
		want []string
	}{
		"a mistake":        {strings.Replace(exportJob, "[api]", "[apo]", 1), []string{"job.yaml", `line 6: the task "button" comes after "apo"`}},
		"no program":       {strings.Replace(inTree, "api:\n    agent: WORKER", "api:\n    agent: no-such-agent", 1), []string{`the agent of the task "api"`, "no-such-agent"}},
		"none that starts": {strings.Replace(inTree, "api:\n    agent: WORKER", "api:\n    agent: "+broken, 1), []string{`the task "api" could not start`}},
		"no worktree":      {strings.Replace(inTree, "csv/button", "a..b", 1), []string{`no worktree for the task "button"`}},
	} {
		file := jobFile(t, tc.text, "WORKER", worker)
		cmd := exec.Command(binary, "job", "apply", file)
		cmd.Dir, cmd.Env = repo, tm.env
		out, err := cmd.CombinedOutput()
		if err == nil {
			t.Errorf("%s: it was applied", name)
		}
		for _, want := range tc.want {
			if !strings.Contains(string(out), want) {
				t.Errorf("%s: no %q in %s", name, want, out)
			}
		}
		if n := tm.windowCount(); n != 1 {
			t.Errorf("%s: %d windows", name, n)
		}
		if out := tm.mustFloe("job", "list"); strings.Contains(out, "csv-export") {
			t.Errorf("%s: there is a job:\n%s", name, out)
		}
		if _, err := os.Stat(filepath.Join(base, "app-worktrees")); !os.IsNotExist(err) {
			t.Errorf("%s: a worktree is left: %v", name, err)
		}
		if out, _ := exec.Command("git", "-C", repo, "branch", "--format=%(refname:short)").Output(); string(out) != "main\n" {
			t.Errorf("%s: the branches are %q", name, out)
		}
	}
	tm.expectExit(2, "no floe window", "job", "apply", "--lead", jobFile(t, exportJob, "WORKER", worker))
	if r := tm.floeIn(1, "job", "apply", "--lead", jobFile(t, exportJob, "WORKER", worker)); r.code != 1 || !strings.Contains(r.stderr, "only an agent can lead") {
		t.Errorf("--lead from a shell: %+v", r)
	}

	cmd := exec.Command(binary, "job", "apply", jobFile(t, inTree, "WORKER", worker))
	cmd.Dir, cmd.Env = repo, tm.env
	if out, err := cmd.CombinedOutput(); err != nil || !strings.Contains(string(out), "made a worktree for new branch csv/button in "+filepath.Join(base, "app-worktrees", "csv-button")) {
		t.Errorf("with a worktree: %v: %s", err, out)
	}
}

// draftJob has a task whose reviewer finds something, and one beside it that is not done
// before the test says so.
const draftJob = `job: cases
goal: The notes are final
leader: LEADER
tasks:
  other:
    agent: OTHER
    prompt: Hold the rest up
  case:
    agent: WORKER
    prompt: Write the notes
    worktree: cases-case
    check: test -e notes.md
`

// stuckOnAFinding applies draftJob with a review, and returns once its task case is stuck
// over what the reviewer found. log is where the test says "go" to let the task other end.
func stuckOnAFinding(t *testing.T) (tm *term, repo, log string, leader int, programs []string) {
	t.Helper()
	tm = launchWith(t, options{w: 140, h: 40})
	tm.waitPrompts(1)
	repo, log = newRepo(t), t.TempDir()
	other, worker := filepath.Join(t.TempDir(), "holding-agent"), filepath.Join(t.TempDir(), "stuck-agent")
	writeProgram(t, other, `"$FLOE_BIN" agent report idle --kind fake
while IFS= read -r line; do
	case "$line" in
	"When it is finished"*) while [ ! -e `+log+`/go ]; do sleep 0.05; done; "$FLOE_BIN" task done "held" ;;
	esac
done
`)
	// It commits a draft, is stuck once that is found, and then done with nothing new.
	writeProgram(t, worker, `report() { "$FLOE_BIN" agent report "$@" --kind fake; }
report idle
while IFS= read -r line; do
	case "$line" in
	"[floe] Your task"*) report working ;;
	"When it is finished"*)
		echo try >> `+log+`/tries
		case "$(grep -c try `+log+`/tries)" in
		1) echo draft > notes.md; git add -A && git -c user.name=t -c user.email=t@example.com commit -q -m work
			"$FLOE_BIN" task done "wrote the notes" ;;
		2) "$FLOE_BIN" task stuck "They are final to me" ;;
		*) "$FLOE_BIN" task done "they are as they were" ;;
		esac ;;
	"If you cannot"*) report idle ;;
	esac
done
`)
	programs = []string{"LEADER", fakeAgent(t), "OTHER", other, "WORKER", worker,
		"REVIEWER", reviewer(t, log, `"$FLOE_BIN" task fail "the notes are a draft" --run '! grep -q draft notes.md'`, "")}
	tm.applyIn(repo, jobFile(t, draftJob+"    review: REVIEWER\n", programs...))
	_, leader = leaderOf(tm, "cases")
	tm.waitUntil("the task to be stuck", func(string) bool { return strings.Contains(tm.mustFloe("task", "list"), "stuck") })
	return tm, repo, log, leader, programs
}

func TestJobApplyKeepsWhatHoldsAFinding(t *testing.T) {
	t.Parallel()
	tm, repo, log, leader, programs := stuckOnAFinding(t)

	// Its leader gives it again and, while it waits, would take out its review and have it
	// checked by less.
	target, _ := leaderOf(tm, "case")
	if r := tm.floeIn(leader, "task", "give", target, "Write the notes", "--name", "case", "--after", "other"); r.code != 0 {
		t.Fatalf("the leader gives the task again: %+v", r)
	}
	weaker := jobFile(t, strings.Replace(draftJob, "test -e notes.md", "true", 1)+"    after: [other]\n", programs...)
	kept := func() string {
		return tm.mustFloe("task", "show", "case", "--json") + tm.mustFloe("task", "list", "--json")
	}
	before := kept()
	r := tm.floeAt(repo, append(slices.Clone(tm.env), fmt.Sprintf("FLOE_PANE=%d", leader)), "", "job", "apply", weaker)
	if r.code == 0 {
		t.Errorf("its leader weakened the task: %+v", r)
	}
	for _, want := range []string{`the task "case"`, "check and review", "put back what floe task show case prints", "the user has to apply"} {
		if !strings.Contains(r.stderr, want) {
			t.Errorf("no %q in:\n%s", want, r.stderr)
		}
	}
	if after := kept(); after != before {
		t.Errorf("it changed\n%s\nto\n%s", before, after)
	}

	// The user may, and the finding stays in the proof all the same.
	tm.applyIn(repo, weaker)
	if err := os.WriteFile(filepath.Join(log, "go"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if out := tm.mustFloe("job", "wait", "cases", "--timeout", "25s"); !strings.Contains(out, "case: done\nthey are as they were\n") {
		t.Errorf("the reports:\n%s", out)
	}
	if got, want := tm.mustFloe("job", "proof", "cases"), "failed: task \"case\" - 1 finding counted, and no reviewer has passed it since\n"; !strings.Contains(got, want) {
		t.Errorf("no %q in:\n%s", want, got)
	}
}

func TestATaskThatAFindingHoldsIsNotDoneByAnAgentElsewhere(t *testing.T) {
	t.Parallel()
	tm, repo, _, leader, _ := stuckOnAFinding(t)
	elsewhere := filepath.Join(t.TempDir(), "elsewhere-agent")
	writeProgram(t, elsewhere, `"$FLOE_BIN" agent report idle --kind fake
while IFS= read -r line; do
	case "$line" in
	"When it is finished"*) echo draft > notes.md; "$FLOE_BIN" task done "it is fine as it is" ;;
	esac
done
`)
	if r := tm.floeIn(leader, "new-window", "--no-focus", "-c", repo, "--name", "second", elsewhere); r.code != 0 {
		t.Fatalf("the leader opens another agent: %+v", r)
	}
	second, _ := leaderOf(tm, "second")
	before := tm.mustFloe("task", "list", "--json")
	r := tm.floeIn(leader, "task", "give", second, "Write the notes", "--name", "case")
	if r.code == 0 {
		t.Errorf("its leader gave the task to an agent elsewhere: %+v\n%s", r, tm.mustFloe("task", "wait", "case", "--timeout", "10s"))
	}
	for _, want := range []string{`the task "case"`, "worktree cases-case", "give it to an agent there"} {
		if !strings.Contains(r.stderr, want) {
			t.Errorf("no %q in:\n%s", want, r.stderr)
		}
	}
	if after := tm.mustFloe("task", "list", "--json"); after != before {
		t.Errorf("it changed\n%s\nto\n%s", before, after)
	}

	// The user may, which makes it a task of their own and leaves that of the job.
	tm.mustFloe("task", "give", second, "Write the notes", "--name", "case")
	tm.waitUntil("the user's task to be done", func(string) bool { return strings.Contains(tm.mustFloe("task", "list"), "done") })
	if got, want := tm.mustFloe("job", "proof", "cases"), "not done: task \"case\" - stuck\n"; !strings.Contains(got, want) {
		t.Errorf("no %q in:\n%s", want, got)
	}

	// Its own agent can have it again, and is reviewed again.
	own, _ := leaderOf(tm, "case")
	if r := tm.floeIn(leader, "task", "give", own, "Write the notes", "--name", "case"); r.code != 0 {
		t.Fatalf("the leader gives the task to its own agent: %+v", r)
	}
	tm.waitUntil("the task to be reviewed", func(string) bool { return strings.Contains(tm.mustFloe("job", "show", "cases"), "reviewing") })
}
