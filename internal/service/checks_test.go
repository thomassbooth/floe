package service

import (
	"fmt"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/heard"
	"github.com/thomassbooth/floe/internal/queue"
)

// fakeChecks runs nothing: tests say what comes of each check.
type fakeChecks struct {
	mu      sync.Mutex
	started []domain.Check
	envs    [][]string
	stopped []domain.CheckID
	// interrupted counts the calls of Interrupt.
	interrupted int
	ends        *queue.Unbounded[domain.CheckEnd]
}

func newFakeChecks() *fakeChecks { return &fakeChecks{ends: queue.New[domain.CheckEnd]()} }

func (f *fakeChecks) Start(c domain.Check, env []string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.started, f.envs = append(f.started, c), append(f.envs, env)
}

func (f *fakeChecks) Stop(id domain.CheckID) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.stopped = append(f.stopped, id)
}

func (f *fakeChecks) Interrupt() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.interrupted++
	f.ends.Drain()
}

func (f *fakeChecks) Ended() <-chan struct{}       { return f.ends.Ready() }
func (f *fakeChecks) TakeEnded() []domain.CheckEnd { return f.ends.Drain() }

// nth waits for the nth check to start.
func (f *fakeChecks) nth(t *testing.T, n int) (domain.Check, []string) {
	t.Helper()
	count := func() int { f.mu.Lock(); defer f.mu.Unlock(); return len(f.started) }
	eventually(t, func() bool { return count() >= n })
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.started) != n {
		t.Fatalf("%d checks started, want %d", len(f.started), n)
	}
	return f.started[n-1], f.envs[n-1]
}

func (f *fakeChecks) end(id domain.CheckID, failure domain.CheckFailure) {
	f.ends.Push(domain.CheckEnd{ID: id, Failure: failure})
}

var red = domain.CheckFailure{How: "with exit code 1", Output: heard.Outside("\x1b[31mFAIL\x1b[0m")}

// checkedJob is a job of one task with a check, led by the agent in pane 1, whose agent
// is at work on it in the pane that is returned.
func checkedJob(t *testing.T, change func(*domain.ApplyJob)) (*harness, *testClient, *fakeChecks, domain.PaneID) {
	t.Helper()
	checks := newFakeChecks()
	h := startWith(t, newFakeHost(), Options{Checks: checks})
	twoWindows(h)
	c := h.connect()
	h.host.setBusy(1, true)
	h.agentIs(1, domain.AgentIdle, "")
	apply := csvExport()
	apply.From, apply.Lead = 1, true
	apply.Spec.Tasks = apply.Spec.Tasks[:1]
	apply.Spec.Tasks[0].Check = "go test"
	delete(apply.Agents, "button")
	if change != nil {
		change(&apply)
	}
	api := c.must(apply).Jobs[0].Tasks[0].Agent.Pane
	h.rests(api)
	h.types(api, 1, "floe runs this check")
	h.works(api)
	return h, c, checks, api
}

func (c *testClient) done(pane domain.PaneID, report string) {
	c.t.Helper()
	if got := c.must(domain.EndTask{From: pane, State: domain.TaskDone, Report: report}); got.Task.State != domain.TaskChecking {
		c.t.Fatalf("the task is %s", got.Task.State)
	}
}

func TestAnAgentGoesOnUntilTheCheckOfItsTaskPasses(t *testing.T) {
	t.Parallel()
	h, c, checks, api := checkedJob(t, nil)
	c.done(api, "GET /x")
	check, env := checks.nth(t, 1)
	if check.Command != "go test" || check.Dir != "/src" || !slices.Equal(env, []string{"A=b"}) {
		t.Errorf("ran %+v with %q", check, env)
	}
	h.rests(api)
	h.pass(c, time.Hour)
	h.types(api, 1, "build it") // it is not reminded
	if j := c.task("api"); j.Status() != "checking" {
		t.Errorf("it is %s", j.Status())
	}

	checks.end(check.ID, red)
	h.types(api, 2, "> FAIL\n")
	h.pass(c, time.Millisecond)
	h.works(api)
	c.done(api, "GET /x, better")
	h.rests(api)
	check, _ = checks.nth(t, 2)
	checks.end(check.ID, domain.CheckFailure{})
	h.types(1, 1, "> GET /x, better")
	if j := c.task("api"); j.State != domain.TaskDone {
		t.Errorf("it is %s", j.State)
	}
}

func TestAFailedCheckIsToldOnceItsAgentRests(t *testing.T) {
	t.Parallel()
	h, c, checks, api := checkedJob(t, nil)
	c.done(api, "GET /x")
	check, _ := checks.nth(t, 1)
	checks.end(check.ID, red)
	eventually(t, func() bool { return c.task("api").State == domain.TaskWorking })
	h.pass(c, time.Minute)
	h.types(api, 1, "build it")
	h.rests(api)
	h.types(api, 2, "its check failed, with exit code 1")
	// It is minded like any other task from then on.
	h.works(api)
	h.rests(api)
	h.pass(c, taskGrace)
	h.types(api, 3, "still open")
}

func TestATaskWhoseCheckFailsTooOftenStops(t *testing.T) {
	t.Parallel()
	h, c, checks, api := checkedJob(t, func(a *domain.ApplyJob) { a.Spec.Tasks[0].Retry = domain.Retry{Set: true} })
	c.done(api, "GET /x")
	h.rests(api)
	waited := c.c.Request(domain.ShowTask{Name: "api", Wait: true})
	check, _ := checks.nth(t, 1)
	checks.end(check.ID, red)
	if r := result(t, waited); r.Err != nil || r.Task.State != domain.TaskStopped || r.Task.Failure.Output.ForUser() != "FAIL" {
		t.Errorf("got %+v", r)
	}
	h.types(1, 1, "> FAIL")
	h.pass(c, time.Hour)
	h.types(api, 1, "build it")
}

func TestACheckNobodyWaitsForIsStopped(t *testing.T) {
	t.Parallel()
	_, c, checks, api := checkedJob(t, nil)
	c.done(api, "GET /x")
	first, _ := checks.nth(t, 1)
	// The next one waits until the first is out of its folder.
	c.done(api, "GET /y")
	eventually(t, func() bool {
		checks.mu.Lock()
		defer checks.mu.Unlock()
		return slices.Equal(checks.stopped, []domain.CheckID{first.ID})
	})
	checks.nth(t, 1)
	checks.end(first.ID, domain.CheckFailure{})
	second, _ := checks.nth(t, 2)
	if j := c.task("api"); j.State != domain.TaskChecking || j.Report.ForUser() != "GET /y" {
		t.Errorf("the first still counted: %+v", j)
	}
	c.must(domain.DropJob{Name: "csv-export", From: 1})
	eventually(t, func() bool {
		checks.mu.Lock()
		defer checks.mu.Unlock()
		return slices.Equal(checks.stopped, []domain.CheckID{first.ID, second.ID})
	})
	checks.end(second.ID, red)
	if jobs := c.must(domain.ListJobs{}).Jobs; len(jobs) != 0 {
		t.Errorf("there is %+v", jobs)
	}
}

func TestTheCheckOfAJobDecidesWhetherItIsDone(t *testing.T) {
	t.Parallel()
	apply := func(a *domain.ApplyJob) {
		a.Spec.Check, a.Spec.Tasks[0].Check = "make test", "true"
	}
	h, c, checks, api := checkedJob(t, apply)
	c.done(api, "GET /x")
	h.rests(api)
	of, _ := checks.nth(t, 1)
	checks.end(of.ID, domain.CheckFailure{})
	job, env := checks.nth(t, 2)
	if job.Command != "make test" || job.Dir != "/src" || !slices.Equal(env, []string{"A=b"}) {
		t.Errorf("ran %+v with %q", job, env)
	}
	h.types(1, 1, "GET /x")
	h.works(1)
	h.rests(1)
	h.pass(c, taskGrace)
	waited := c.c.Request(domain.ShowJob{Name: "csv-export", Wait: true})
	checks.end(job.ID, red)
	if r := result(t, waited); r.Err != nil || r.Jobs[0].Status() != "failed" {
		t.Errorf("got %+v", r)
	}
	h.types(1, 2, `the check of the job "csv-export" failed, with exit code 1`)
	h.pass(c, time.Hour)
	checks.nth(t, 2)

	// Applied again, with another environment and nothing else new.
	again := csvExport()
	again.From, again.Env = 1, []string{"A=c"}
	again.Spec.Tasks = again.Spec.Tasks[:1]
	apply(&again)
	if r := c.must(again); !r.Plan.Recheck {
		t.Errorf("got %+v", r.Plan)
	}
	job, env = checks.nth(t, 3)
	if !slices.Equal(env, []string{"A=c"}) {
		t.Errorf("ran with %q", env)
	}
	h.works(1)
	h.rests(1)
	h.pass(c, taskGrace)
	checks.end(job.ID, domain.CheckFailure{})
	h.types(1, 3, "and its check passed")
}

func TestACheckThatARestartCutOffRunsAgain(t *testing.T) {
	t.Parallel()
	checks := newFakeChecks()
	saved := func(id domain.JobID, name string, state domain.TaskState, check domain.CheckState) domain.Job {
		return domain.Job{ID: id, Name: name, Goal: "x", Criteria: []domain.Criterion{{CriterionSpec: domain.CriterionSpec{Check: "make " + name}, State: check}}, Dir: "/src", Tasks: []domain.Task{{
			ID: domain.TaskID(id), Name: name, Prompt: "build it", State: state, Begun: time.Unix(1, 0), Check: "test " + name, Report: heard.Outside("ok"),
			Agent: domain.Party{Name: heard.Outside("server"), Session: "work", Window: 2},
		}}}
	}
	jobs := &fakeJobs{loaded: []domain.Job{
		saved(1, "a", domain.TaskChecking, domain.CheckDue),
		saved(2, "b", domain.TaskDone, domain.CheckRunning),
		saved(3, "c", domain.TaskDone, domain.CheckDue), // done before floe ran checks
		saved(4, "d", domain.TaskDone, domain.CheckFailed),
	}}
	h := startWith(t, newFakeHost(), Options{Checks: checks, Jobs: jobs, Store: &fakeStore{loaded: []domain.SavedSession{{
		Name: "work", Area: domain.Rect{W: 80, H: 24},
		Windows: []domain.SavedWindow{{ID: 2, Name: "server", Frame: domain.Rect{W: 80, H: 24}}},
	}}}})
	c := h.connect()
	if last, env := checks.nth(t, 2); last.Command != "make b" || env != nil || checks.started[0].Command != "test a" {
		t.Errorf("ran %+v", checks.started)
	}

	// Its agent takes a while to be brought back.
	checks.end(checks.started[0].ID, red)
	eventually(t, func() bool { return c.task("a").State == domain.TaskWorking })
	h.pass(c, taskGrace+time.Second)
	h.pass(c, taskGrace)
	if j := c.task("a"); j.State != domain.TaskWorking {
		t.Fatalf("it is %s: %s", j.State, j.Report)
	}
	h.host.setBusy(1, true)
	h.agentIs(1, domain.AgentIdle, "")
	h.types(1, 1, "its check failed")
}

// checkQueue steps a checkService by hand.
type checkQueue struct {
	*checkService
	fake *fakeChecks
}

func newCheckQueue(most int) checkQueue {
	fake := newFakeChecks()
	return checkQueue{newCheckService(fake, most), fake}
}

// want has these be the checks that are wanted, each in a folder of its own.
func (q checkQueue) want(ids ...domain.CheckID) (changed bool) {
	var want []domain.Check
	for _, id := range ids {
		want = append(want, domain.Check{ID: id, Dir: fmt.Sprint("/", id)})
	}
	return q.keepTo(want, func(domain.JobID) bool { return true })
}

func (q checkQueue) over(id domain.CheckID) {
	q.fake.end(id, domain.CheckFailure{})
	q.take()
}

func (q checkQueue) started() []domain.CheckID {
	var out []domain.CheckID
	for _, c := range q.fake.started {
		out = append(out, c.ID)
	}
	return out
}

func (q checkQueue) startedAre(t *testing.T, want ...domain.CheckID) {
	t.Helper()
	if got := q.started(); !slices.Equal(got, want) {
		t.Fatalf("started %v, want %v", got, want)
	}
}

func TestChecksWaitForTheirTurn(t *testing.T) {
	t.Parallel()
	q := newCheckQueue(0)
	if q.want(5, 6, 7) {
		t.Error("none should wait")
	}
	// Jobs are asked in their own order, which is not that in which these came.
	if !q.want(5, 6, 7, 9) || !q.want(8, 5, 6, 7, 9) || q.want(8, 5, 6, 7, 9) {
		t.Error("it should say when others wait, and only then")
	}
	q.startedAre(t, 5, 6, 7)
	if q.waits(5) || !q.waits(8) || !q.waits(9) || q.waits(10) {
		t.Error("8 and 9 should wait")
	}
	q.over(6)
	if !q.want(8, 5, 7, 9) || q.waits(9) {
		t.Error("9 should wait no more")
	}
	q.startedAre(t, 5, 6, 7, 9)

	// One that is not wanted any more leaves the queue, and one that is being ended counts.
	q.want(5, 9, 10)
	q.startedAre(t, 5, 6, 7, 9)
	q.over(7)
	q.want(5, 9, 10)
	q.startedAre(t, 5, 6, 7, 9, 10)
}

func TestHowManyChecksRunCanChange(t *testing.T) {
	t.Parallel()
	q := newCheckQueue(1)
	q.want(1, 2, 3, 4)
	q.startedAre(t, 1)
	q.limit(3)
	q.want(1, 2, 3, 4)
	q.startedAre(t, 1, 2, 3)
	q.limit(1)
	q.want(1, 2, 3, 4)
	if len(q.fake.stopped) != 0 {
		t.Errorf("ended %v", q.fake.stopped)
	}
	q.over(1)
	q.over(2)
	q.want(3, 4)
	q.startedAre(t, 1, 2, 3)
	q.over(3)
	q.want(4)
	q.startedAre(t, 1, 2, 3, 4)
}

func TestAnInterruptedCheckKeepsItsTurn(t *testing.T) {
	t.Parallel()
	q := newCheckQueue(1)
	q.want(2)
	q.want(1, 2)
	q.interrupt()
	q.want(1, 2)
	q.startedAre(t, 2, 2)
}

func TestWhatWaitsForItsCheckSaysSoUntilMoreMayRun(t *testing.T) {
	t.Parallel()
	checks := newFakeChecks()
	saved := func(id domain.JobID, name string, state domain.TaskState, check domain.CheckState) domain.Job {
		return domain.Job{ID: id, Name: name, Dir: "/src", Criteria: []domain.Criterion{{CriterionSpec: domain.CriterionSpec{Check: "make " + name}, State: check}}, Tasks: []domain.Task{{
			ID: domain.TaskID(id), Name: name, Prompt: "build it", State: state, Begun: time.Unix(1, 0), Check: "test " + name, Report: heard.Outside("ok"),
		}}}
	}
	h := startWith(t, newFakeHost(), Options{Checks: checks, MaxChecks: 1, Store: &fakeStore{}, Jobs: &fakeJobs{loaded: []domain.Job{
		saved(1, "a", domain.TaskChecking, domain.CheckDue), saved(2, "b", domain.TaskChecking, domain.CheckDue), saved(3, "c", domain.TaskDone, domain.CheckRunning),
	}}})
	c := h.connect()
	c.apply(domain.Watch{})
	told := func(want ...string) {
		t.Helper()
		eventually(t, func() bool {
			ev, ok := c.next().(domain.JobsChanged)
			var got []string
			for _, j := range ev.Jobs {
				got = append(got, j.Status())
			}
			return ok && slices.Equal(got, want)
		})
	}
	told("checking", "check queued", "check queued")
	if got := c.task("b").Status(); got != "check queued" {
		t.Errorf("the task is %s", got)
	}
	checks.nth(t, 1)
	h.svc.LimitChecks(3)
	told("checking", "checking", "checking")
	checks.nth(t, 3)
}
