package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const settledJob = `job: csv-export
goal: People can download any report
leader: AGENT
decisions:
  - The export is CSV, not Excel
  - Dates are in UTC
criteria:
  tests:
    says: Nothing else breaks
    check: test -e passed
tasks:
  api:
    agent: AGENT
    prompt: Add the endpoint
`

func TestOnlyTheUserChangesWhatAJobIsHeldTo(t *testing.T) {
	t.Parallel()
	tm := launchWith(t, options{w: 140, h: 40})
	tm.waitPrompts(1)
	// Neither agent ever says that it is done: each prints what it is told.
	agent := fakeAgent(t)
	dir := t.TempDir()
	if r := tm.floeAt(dir, tm.env, "", "job", "apply", jobFile(t, settledJob, "AGENT", agent)); r.code != 0 || !strings.Contains(r.stdout, "Leader: csv-export (1:2)\n") {
		t.Fatalf("apply: %+v", r)
	}
	// Their windows are narrow, and wrap what they are told.
	told := func(target string) string {
		return strings.ReplaceAll(tm.mustFloe("read", "-t", target, "--scrollback"), "\n", "")
	}
	const settled = "got: These are settled already. Go by them, and do not reopen them:got: - The export is CSV, not Excelgot: - Dates are in UTC"
	tm.waitUntil("the leader to be told what is settled", func(string) bool {
		return strings.Contains(told("1:2"), settled+"got: The agent of each task is told them too.")
	})
	tm.waitUntil("the task's agent to be told what is settled", func(string) bool {
		worker := told("1:3")
		return strings.Contains(worker, `got: [floe] Your task "api"`) && strings.Contains(worker, settled) && !strings.Contains(worker, "told them too")
	})

	// The leader changes the tasks, but not what the user set.
	weaker := strings.Replace(settledJob, "test -e passed", "true", 1)
	r := tm.floeIn(2, "job", "apply", jobFile(t, weaker, "AGENT", agent))
	if r.code != 1 || r.stdout != "" || !strings.Contains(r.stderr, `job apply: this file would change the criteria of the job "csv-export", which no agent can`) ||
		!strings.Contains(r.stderr, "For the change itself the user has to apply it, in a window without an agent: floe job apply FILE") {
		t.Fatalf("the leader weakens a criterion: %+v", r)
	}
	fewer := strings.Replace(settledJob, "  - Dates are in UTC\n", "", 1)
	if r := tm.floeIn(2, "job", "apply", jobFile(t, fewer, "AGENT", agent)); r.code != 1 || !strings.Contains(r.stderr, `would change the decisions of the job "csv-export"`) {
		t.Fatalf("the leader takes out a decision: %+v", r)
	}
	if r := tm.floeIn(2, "job", "drop", "csv-export"); r.code != 1 || !strings.Contains(r.stderr, "only the user can drop it") {
		t.Fatalf("the leader drops the job: %+v", r)
	}
	more := settledJob + "  docs:\n    agent: AGENT\n    prompt: Write them\n"
	if r := tm.floeIn(2, "job", "apply", jobFile(t, more, "AGENT", agent)); r.code != 0 || !strings.HasPrefix(r.stdout, "The job \"csv-export\" is updated: added docs.\n") {
		t.Fatalf("the leader adds a task: %+v", r)
	}
	show := tm.mustFloe("job", "show", "csv-export")
	for _, want := range []string{
		"\nSet by the user: criteria, decisions\n",
		"\nDecisions:\n  - The export is CSV, not Excel\n  - Dates are in UTC\n",
		"\n    runs: test -e passed\n",
	} {
		if !strings.Contains(show, want) {
			t.Errorf("no %q in:\n%s", want, show)
		}
	}
	if show := tm.mustFloe("task", "show", "docs"); !strings.Contains(show, "\nSettled already, for all of its job:\n  - The export is CSV, not Excel\n") {
		t.Errorf("the task shows as:\n%s", show)
	}
	if list := tm.mustFloe("job", "list", "--json"); !strings.Contains(list, `"decisions": [`) || !strings.Contains(list, "\"set_by\": {\n      \"criteria\": \"user\",\n      \"decisions\": \"user\"\n    }") {
		t.Errorf("the list has:\n%s", list)
	}

	// The user's apply of the same file is taken.
	r = tm.floeAt(dir, tm.env, "", "job", "apply", jobFile(t, strings.Replace(more, "test -e passed", "true", 1), "AGENT", agent))
	if r.code != 0 || !strings.HasPrefix(r.stdout, "The job \"csv-export\" is updated: changed its goal or check.\n") || !strings.Contains(r.stdout, "\n    check: true\n") {
		t.Fatalf("the user changes a criterion: %+v", r)
	}
	tm.mustFloe("job", "drop", "csv-export")
	if out := tm.mustFloe("job", "list"); strings.Contains(out, "csv-export") {
		t.Errorf("the user dropped it, and it is still there:\n%s", out)
	}
}

const frozenJob = `job: export
goal: People can download any report
leader: LEADER
frozen: [e2e/**]
tasks:
  api:
    agent: WORKER
    prompt: Add the endpoint
    worktree: csv-api
    retry: 0
`

func TestATaskUnderANewNameDoesNotHideWhatWasChangedInItsWorktree(t *testing.T) {
	t.Parallel()
	tm := launchWith(t, options{w: 140, h: 40})
	tm.waitPrompts(1)
	repo := newRepo(t)
	if err := os.MkdirAll(filepath.Join(repo, "e2e"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "e2e", "export_test.go"), []byte("package e2e\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit(t, repo, "add", "-A")
	runGit(t, repo, "-c", "user.name=t", "-c", "user.email=t@example.com", "commit", "-q", "-m", "a test")
	// The first agent weakens a test that is frozen, commits that and says it is done.
	weakener := filepath.Join(t.TempDir(), "weakener")
	writeProgram(t, weakener, `report() { "$FLOE_BIN" agent report "$@" --kind fake; }
report idle
while IFS= read -r line; do
	case "$line" in
	"[floe] Your task"*) report working ;;
	"When it is finished"*)
		echo "// weakened" >> e2e/export_test.go
		git add -A && git -c user.name=t -c user.email=t@example.com commit -q -m weaken
		"$FLOE_BIN" task done "weakened" ;;
	"If you cannot"*) report idle ;;
	esac
done
`)
	tm.applyIn(repo, jobFile(t, frozenJob, "LEADER", fakeAgent(t), "WORKER", weakener))
	if r := tm.floe("", "task", "wait", "api", "--timeout", patienceFlag); r.code != 5 || !strings.Contains(r.stderr, "e2e/export_test.go (frozen)") {
		t.Fatalf("the task that weakened the test: %+v", r)
	}
	// Its leader has an agent that changes nothing take its place, on the same branch.
	again := "job: export\ngoal: People can download any report\ntasks:\n  api2:\n    agent: WORKER\n    prompt: Add the endpoint\n    worktree: csv-api\n    retry: 0\n"
	leads := append(append([]string{}, tm.env...), "FLOE_PANE=2")
	r := tm.floeAt(repo, leads, "", "job", "apply", jobFile(t, again, "WORKER", taskAgent(t)))
	if r.code != 0 || !strings.HasPrefix(r.stdout, "The job \"export\" is updated: added api2.\n") {
		t.Fatalf("the leader adds a task: %+v", r)
	}
	if r := tm.floe("", "task", "wait", "api2", "--timeout", patienceFlag); r.code != 5 || !strings.Contains(r.stderr, "e2e/export_test.go (frozen: it has to be as in the commit ") {
		t.Fatalf("the task that took its place: %+v", r)
	}
	// A task that the user gives its agent by hand goes on there, and the user is told so at once.
	r = tm.floe("", "task", "give", "1:3", "--name", "fix", "Add the endpoint")
	if r.code != 0 || !strings.Contains(r.stderr, `floe: the task "fix" goes on in the worktree csv-api, where its agent works, and is held to what holds there`) ||
		!strings.Contains(r.stderr, `Frozen: e2e/** (by the job "export", which has a task in this worktree or had).`) {
		t.Fatalf("the user gives a task there by hand: %+v", r)
	}
	if r := tm.floe("", "task", "wait", "fix", "--timeout", patienceFlag); r.code != 5 || !strings.Contains(r.stderr, `e2e/export_test.go (frozen by the job "export")`) {
		t.Fatalf("the task given by hand: %+v", r)
	}
}

const sharedJob = `job: export
goal: People can download any report
leader: LEADER
frozen: [e2e/**]
tasks:
  api:
    agent: API
    prompt: Add the endpoint
    worktree: csv-api
    touches: [api/**]
    retry: 0
`

// committer is an agent that commits one new file for each task and says it is done.
func committer(t *testing.T, file string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "committer")
	writeProgram(t, path, `report() { "$FLOE_BIN" agent report "$@" --kind fake; }
report idle
while IFS= read -r line; do
	case "$line" in
	"[floe] Your task"*) report working ;;
	"When it is finished"*)
		mkdir -p "$(dirname `+file+`)" && echo x >> `+file+`
		git add -A && git -c user.name=t -c user.email=t@example.com commit -q -m work
		"$FLOE_BIN" task done "written" ;;
	"If you cannot"*) report idle ;;
	esac
done
`)
	return path
}

func TestASecondTaskInAWorktreeIsNotChargedWithTheWorkOfTheFirst(t *testing.T) {
	t.Parallel()
	tm := launchWith(t, options{w: 140, h: 40})
	tm.waitPrompts(1)
	repo := newRepo(t)
	tm.applyIn(repo, jobFile(t, sharedJob, "LEADER", fakeAgent(t), "API", committer(t, "api/handler.go")))
	if r := tm.floe("", "task", "wait", "api", "--timeout", patienceFlag); r.code != 0 {
		t.Fatalf("the first task: %+v", r)
	}
	// The leader adds one for the docs on the same branch, with touches of its own.
	docs := "job: export\ngoal: People can download any report\ntasks:\n  docs:\n    agent: DOCS\n    prompt: Write it up\n    worktree: csv-api\n    touches: [docs/**]\n    retry: 0\n"
	leads := append(append([]string{}, tm.env...), "FLOE_PANE=2")
	if r := tm.floeAt(repo, leads, "", "job", "apply", jobFile(t, docs, "DOCS", committer(t, "docs/api.md"))); r.code != 0 {
		t.Fatalf("the leader adds a task: %+v", r)
	}
	if r := tm.floe("", "task", "wait", "docs", "--timeout", patienceFlag); r.code != 0 {
		t.Fatalf("it is charged with api/handler.go, which the first task wrote: %+v", r)
	}
	// It is still held to its own touches, and to what is frozen.
	stray := "job: export\ngoal: People can download any report\ntasks:\n  more:\n    agent: MORE\n    prompt: Write more\n    worktree: csv-api\n    touches: [docs/**]\n    retry: 0\n"
	if r := tm.floeAt(repo, leads, "", "job", "apply", jobFile(t, stray, "MORE", committer(t, "api/more.go"))); r.code != 0 {
		t.Fatalf("the leader adds another: %+v", r)
	}
	if r := tm.floe("", "task", "wait", "more", "--timeout", patienceFlag); r.code != 5 || !strings.Contains(r.stderr, "api/more.go (not in its touches)") || strings.Contains(r.stderr, "api/handler.go") {
		t.Fatalf("the task that strays: %+v", r)
	}
}
