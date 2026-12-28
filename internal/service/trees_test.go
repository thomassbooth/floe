package service

import (
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/queue"
)

// fakeTrees asks no git: tests say what comes of each request.
type fakeTrees struct {
	mu      sync.Mutex
	started []domain.TreeRequest
	stopped []domain.CheckID
	ends    *queue.Unbounded[domain.TreeResult]
}

func newFakeTrees() *fakeTrees { return &fakeTrees{ends: queue.New[domain.TreeResult]()} }

func (f *fakeTrees) Start(r domain.TreeRequest) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.started = append(f.started, r)
}

func (f *fakeTrees) Stop(id domain.CheckID) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.stopped = append(f.stopped, id)
}

func (f *fakeTrees) Ended() <-chan struct{}         { return f.ends.Ready() }
func (f *fakeTrees) TakeEnded() []domain.TreeResult { return f.ends.Drain() }

// nth waits for the nth request to start.
func (f *fakeTrees) nth(t *testing.T, n int) domain.TreeRequest {
	t.Helper()
	count := func() int { f.mu.Lock(); defer f.mu.Unlock(); return len(f.started) }
	eventually(t, func() bool { return count() >= n })
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.started) != n {
		t.Fatalf("%d requests started, want %d: %+v", len(f.started), n, f.started)
	}
	return f.started[n-1]
}

// scopedJob is a job of one task in a worktree, with a check, that may change only api
// and never e2e. The agent in pane 1 leads it, and its own agent rests in the pane that
// is returned, with the task still to be handed to it.
func scopedJob(t *testing.T, change func(*domain.ApplyJob)) (*harness, *testClient, *fakeTrees, *fakeChecks, domain.PaneID) {
	t.Helper()
	return scopedJobSavedIn(t, nil, change)
}

// scopedJobSavedIn is scopedJob with the jobs saved in jobs, if that is not nil.
func scopedJobSavedIn(t *testing.T, jobs *fakeJobs, change func(*domain.ApplyJob)) (*harness, *testClient, *fakeTrees, *fakeChecks, domain.PaneID) {
	t.Helper()
	trees, checks := newFakeTrees(), newFakeChecks()
	opts := Options{Checks: checks, Worktrees: trees}
	if jobs != nil {
		// Nothing is saved without somewhere to save the sessions.
		opts.Jobs, opts.Store = jobs, &fakeStore{}
	}
	h := startWith(t, newFakeHost(), opts)
	twoWindows(h)
	c := h.connect()
	h.host.setBusy(1, true)
	h.agentIs(1, domain.AgentIdle, "")
	apply := csvExport()
	apply.From, apply.Lead = 1, true
	apply.Spec.Frozen = []string{"e2e/**"}
	apply.Spec.Tasks = apply.Spec.Tasks[:1]
	apply.Spec.Tasks[0].Check, apply.Spec.Tasks[0].Worktree, apply.Spec.Tasks[0].Touches = "go test", "csv-api", []string{"api/**"}
	apply.Agents = map[string]domain.AgentStart{"api": {Args: []string{"/bin/codex"}, Dir: "/src-worktrees/csv-api"}}
	if change != nil {
		change(&apply)
	}
	api := c.must(apply).Jobs[0].Tasks[0].Agent.Pane
	h.rests(api)
	return h, c, trees, checks, api
}

func TestATaskBeginsFromTheCommitThatItsWorktreeIsAt(t *testing.T) {
	t.Parallel()
	h, c, trees, checks, api := scopedJob(t, nil)
	head := trees.nth(t, 1)
	if head.Kind != domain.TreeHead || head.Dir != "/src-worktrees/csv-api" {
		t.Fatalf("asked %+v", head)
	}
	h.pass(c, time.Hour)
	if p, _ := h.pasted(api); len(p) != 0 {
		t.Fatalf("it was handed its task before floe knew where it begins: %q", p)
	}
	trees.ends.Push(domain.TreeResult{Branch: "refs/heads/csv-api", ID: head.ID, Head: "c0ffee"})
	h.types(api, 1, "These are frozen, so leave them as they are: e2e/**. Change only: api/**.")
	if got := c.task("api"); got.Base != "c0ffee" {
		t.Errorf("it began from %q", got.Base)
	}
	h.works(api)

	// What it changed comes before its check.
	if got := c.must(domain.EndTask{From: api, State: domain.TaskDone, Report: "GET /x"}); got.Task.State != domain.TaskChecking || !got.Task.Scoping {
		t.Fatalf("the task is %+v", got.Task)
	}
	changes := trees.nth(t, 2)
	if changes.Kind != domain.TreeChanges || changes.Commit != "c0ffee" || changes.Dir != "/src-worktrees/csv-api" {
		t.Fatalf("asked %+v", changes)
	}
	h.rests(api)
	trees.ends.Push(domain.TreeResult{Branch: "refs/heads/csv-api", ID: changes.ID, Paths: []string{"api/export.go", "e2e/export_test.go"}})
	h.types(api, 2, "> e2e/export_test.go (frozen)\nFrozen for all of the job: e2e/**\nThis task touches only: api/**\n")
	if got := c.task("api"); got.State != domain.TaskWorking || got.Tries != 1 || got.Status() != "working" {
		t.Errorf("after a breach: %+v", got)
	}
	checks.mu.Lock()
	ran := len(checks.started)
	checks.mu.Unlock()
	if ran != 0 {
		t.Fatal("its check ran though it changed what it may not")
	}

	h.pass(c, time.Millisecond)
	h.works(api)
	c.done(api, "GET /x, without the test")
	h.rests(api)
	changes = trees.nth(t, 3)
	trees.ends.Push(domain.TreeResult{Branch: "refs/heads/csv-api", ID: changes.ID, Paths: []string{"api/export.go"}})
	check, _ := checks.nth(t, 1)
	if check.Command != "go test" || check.Dir != "/src-worktrees/csv-api" {
		t.Errorf("ran %+v", check)
	}
	// And once more after its check, which can have changed something too.
	checks.end(check.ID, domain.CheckFailure{})
	changes = trees.nth(t, 4)
	if got := c.task("api"); got.State != domain.TaskChecking || changes.Kind != domain.TreeChanges {
		t.Fatalf("after its check it is %s, and floe asked %+v", got.State, changes)
	}
	trees.ends.Push(domain.TreeResult{Branch: "refs/heads/csv-api", ID: changes.ID, Paths: []string{"api/export.go", "e2e/golden.txt"}})
	h.types(api, 3, "> e2e/golden.txt (frozen)\n")
	h.pass(c, time.Millisecond)
	h.works(api)
	c.done(api, "GET /x, as it was")
	h.rests(api)
	trees.ends.Push(domain.TreeResult{Branch: "refs/heads/csv-api", ID: trees.nth(t, 5).ID, Paths: []string{"api/export.go"}})
	check, _ = checks.nth(t, 2)
	checks.end(check.ID, domain.CheckFailure{})
	trees.ends.Push(domain.TreeResult{Branch: "refs/heads/csv-api", ID: trees.nth(t, 6).ID, Paths: []string{"api/export.go"}})
	h.types(1, 1, "> GET /x, as it was")
	if got := c.task("api"); got.State != domain.TaskDone {
		t.Errorf("it is %s", got.State)
	}
}

func TestATaskDoesNotBeginWhereItsWorktreeHasChanges(t *testing.T) {
	t.Parallel()
	h, c, trees, _, api := scopedJob(t, nil)
	head := trees.nth(t, 1)
	trees.ends.Push(domain.TreeResult{Branch: "refs/heads/csv-api", ID: head.ID, Head: "c0ffee", Paths: []string{"notes.txt"}})
	h.types(1, 1, "stopped, and may not be done: its worktree has changes that are not committed")
	if got := c.task("api"); got.State != domain.TaskStopped || !strings.HasSuffix(got.Report, "They are notes.txt") {
		t.Errorf("got %+v", got)
	}
	h.pass(c, time.Hour)
	if p, _ := h.pasted(api); len(p) != 0 {
		t.Errorf("it was handed its task: %q", p)
	}
}

func TestATaskThatIsHeldToNothingBeginsWithoutGit(t *testing.T) {
	t.Parallel()
	h, c, trees, checks, api := scopedJob(t, func(a *domain.ApplyJob) { a.Spec.Frozen, a.Spec.Tasks[0].Touches = nil, nil })
	head := trees.nth(t, 1)
	trees.ends.Push(domain.TreeResult{Branch: "refs/heads/csv-api", ID: head.ID, Err: "git is not installed"})
	h.types(api, 1, "build it")
	h.works(api)
	c.done(api, "GET /x")
	checks.nth(t, 1)
	trees.nth(t, 1)
	if got := c.task("api"); got.Base != "" || got.Scoping {
		t.Errorf("got %+v", got)
	}
}

func TestFloeStopsAskingWhatATaskChangedOnceItIsDropped(t *testing.T) {
	t.Parallel()
	h, c, trees, _, api := scopedJob(t, nil)
	trees.ends.Push(domain.TreeResult{Branch: "refs/heads/csv-api", ID: trees.nth(t, 1).ID, Head: "c0ffee"})
	h.types(api, 1, "build it")
	h.works(api)
	c.done(api, "GET /x")
	changes := trees.nth(t, 2)
	c.must(domain.DropJob{Name: "csv-export", From: 1})
	eventually(t, func() bool {
		trees.mu.Lock()
		defer trees.mu.Unlock()
		return slices.Contains(trees.stopped, changes.ID)
	})
	// What still comes of it is for nobody.
	trees.ends.Push(domain.TreeResult{Branch: "refs/heads/csv-api", ID: changes.ID, Paths: []string{"e2e/a"}})
	h.pass(c, time.Hour)
	h.types(api, 1, "build it")
}
