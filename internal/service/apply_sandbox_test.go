package service

import (
	"fmt"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/gate"
)

// boxedFloe is a floe that can start sandboxes, with the user's one window.
func boxedFloe(t *testing.T) (*harness, *testClient, *fakeChecks, *fakeTrees) {
	t.Helper()
	checks, trees := newFakeChecks(), newFakeTrees()
	host := newFakeHost()
	h := startWith(t, host, Options{Sandbox: fakeSandbox{}, Checks: checks, Worktrees: trees})
	h.boxes()
	return h, h.open(), checks, trees
}

// boxes has all that starts in a sandbox without joining one be in the sandbox of the
// first, as the windows of one project are.
func (h *harness) boxes() {
	var first atomic.Int64
	h.host.mu.Lock()
	defer h.host.mu.Unlock()
	h.host.boxed = func(pane domain.PaneID) {
		first.CompareAndSwap(0, int64(pane))
		h.svc.Sandboxed(pane, domain.PaneID(first.Load()), pane, "floe-run")
	}
}

// boxedExport is csvExport with sandbox: true in its file.
func boxedExport() domain.ApplyJob {
	apply := csvExport()
	apply.Spec.Sandbox = true
	return apply
}

// onActor runs do on the actor, and waits until it has.
func (h *harness) onActor(do func()) {
	h.t.Helper()
	done := make(chan struct{})
	h.svc.onActor(func() {
		do()
		close(done)
	})
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		h.t.Fatal("the actor did not get to it")
	}
}

// prog is the program that a pane was started with.
func (h *fakeHost) prog(pane domain.PaneID) (domain.Program, string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.programs[pane], h.spawnDirs[pane]
}

// floe itself does what whoever applies a job outside does: whoever applies one for a
// sandbox may be in it, and is believed nothing about its checks or its folders.
func TestFloeProvesAndPlantsAJobInASandboxItself(t *testing.T) {
	t.Parallel()
	h, user, checks, trees := boxedFloe(t)
	apply := boxedExport()
	apply.Spec.Criteria = []domain.CriterionSpec{{Name: "works", Check: "make e2e", Before: domain.BeforeFails}}
	apply.Spec.Tasks[0].Worktree = "side"
	// What it says came of the check, and where its worktree is, counts for nothing.
	apply.Trials = map[string]domain.Trial{"works": {Ran: true, Failure: red}}
	apply.Agents["api"] = domain.AgentStart{Args: []string{"/bin/codex"}, Dir: "/etc"}
	replies := user.c.Request(apply)

	trial, env := checks.nth(t, 1)
	if !trial.Sandbox || !slices.Equal(trial.Args, []string{fakeBox, "/src", "make e2e"}) || env != nil {
		t.Fatalf("before the work floe ran %+v with %q", trial, env)
	}
	if n := len(user.windows()); n != 1 {
		t.Fatalf("%d windows are open before the check has ended", n)
	}
	checks.ends.Push(domain.CheckEnd{ID: trial.ID, Ran: true, Failure: red})
	made := trees.nth(t, 1)
	if made.Kind != domain.TreeMake || made.Dir != "/src" || made.Branch != "side" {
		t.Fatalf("floe asked git for %+v", made)
	}
	trees.ends.Push(domain.TreeResult{ID: made.ID, Made: "/src-worktrees/side", Created: true, NewBranch: true})
	r := result(t, replies)
	if r.Err != nil || len(r.Jobs) != 1 || !r.Jobs[0].Sandbox || !slices.Equal(r.Made, []domain.MadeTree{{Branch: "side", Path: "/src-worktrees/side", NewBranch: true}}) {
		t.Fatalf("got %+v", r)
	}
	for _, task := range r.Jobs[0].Tasks {
		prog, dir := h.host.prog(task.Agent.Pane)
		want := map[string]string{"api": "/src-worktrees/side", "button": "/src"}[task.Name]
		if !prog.Sandbox || dir != want || task.Dir != want || !task.Sandbox {
			t.Errorf("the agent of %s started as %+v in %s, and its task is in %s", task.Name, prog, dir, task.Dir)
		}
	}
}

func TestAJobInASandboxDoesNotBeginIfItsChecksDoNotDoWhatItsFileSays(t *testing.T) {
	t.Parallel()
	_, user, checks, trees := boxedFloe(t)
	apply := boxedExport()
	apply.Spec.Criteria = []domain.CriterionSpec{{Name: "works", Check: "make e2e", Before: domain.BeforeFails}}
	apply.Spec.Tasks[0].Worktree = "side"
	// Whoever applies it says that the check failed, as the file wants. It passes.
	apply.Trials = map[string]domain.Trial{"works": {Ran: true, Failure: red}}
	replies := user.c.Request(apply)
	trial, _ := checks.nth(t, 1)
	checks.ends.Push(domain.CheckEnd{ID: trial.ID, Ran: true})
	if r := result(t, replies); r.Err == nil || !strings.Contains(r.Err.Error(), "does not hold") {
		t.Fatalf("got %+v", r)
	}
	if n, asked := len(user.windows()), len(trees.started); n != 1 || asked != 0 {
		t.Errorf("%d windows are open and git was asked %d times for a job that did not begin", n, asked)
	}
}

// A worktree that floe made is removed again if the job does not begin, and a branch name
// that git would take for an option never gets to git.
func TestAJobInASandboxThatDoesNotBeginLeavesNoWorktree(t *testing.T) {
	t.Parallel()
	h, user, _, trees := boxedFloe(t)
	apply := boxedExport()
	apply.Spec.Tasks[0].Worktree = "--upload-pack=evil"
	if r := result(t, user.c.Request(apply)); r.Err == nil || len(trees.started) != 0 {
		t.Fatalf("a branch called as an option: %+v, and git was asked %+v", r, trees.started)
	}
	apply.Spec.Tasks[0].Worktree = "side"
	h.host.mu.Lock()
	h.host.broken = "/bin/codex"
	h.host.mu.Unlock()
	replies := user.c.Request(apply)
	made := trees.nth(t, 1)
	trees.ends.Push(domain.TreeResult{ID: made.ID, Made: "/src-worktrees/side", Created: true, NewBranch: true})
	if r := result(t, replies); r.Err == nil {
		t.Fatalf("got %+v", r)
	}
	if undo := trees.nth(t, 2); undo.Kind != domain.TreeUnmake || undo.Made != "/src-worktrees/side" || !undo.NewBranch || undo.Branch != "side" {
		t.Errorf("floe asked git for %+v", undo)
	}
}

// The checks of a job in a sandbox go to whatever runs them as a command of the sandbox, and
// never as the shell command that the job's file has.
func TestTheChecksOfAJobInASandboxRunInIt(t *testing.T) {
	t.Parallel()
	for name, sandbox := range map[string]Sandbox{"with a sandbox": fakeSandbox{}, "with none to be had": nil} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			checks := newFakeChecks()
			h := startWith(t, newFakeHost(), Options{Sandbox: fakeSandbox{}, Checks: checks})
			h.boxes()
			user := h.open()
			apply := boxedExport()
			apply.Spec.Tasks = apply.Spec.Tasks[:1]
			apply.Spec.Tasks[0].Check = "go test"
			delete(apply.Agents, "button")
			api := user.must(apply).Jobs[0].Tasks[0].Agent.Pane
			h.host.setBusy(api, true)
			h.agentIs(api, domain.AgentIdle, "")
			h.types(api, 1, "floe runs this check")
			h.works(api)
			// The sandbox is gone by the time the check is due.
			if sandbox == nil {
				h.onActor(func() { h.svc.jobs.checks.sandbox = nil })
			}
			user.done(api, "GET /x")
			check, env := checks.nth(t, 1)
			if !check.Sandbox || env != nil {
				t.Fatalf("ran %+v with %q", check, env)
			}
			if sandbox == nil {
				if check.Args != nil || check.Refused == "" {
					t.Errorf("without a sandbox, the check went out as %+v", check)
				}
				return
			}
			if !slices.Equal(check.Args, []string{fakeBox, "/src", "go test"}) || check.Refused != "" {
				t.Errorf("ran %+v", check)
			}
		})
	}
}

// A job is all inside one sandbox or all outside: an agent outside cannot lead one that is
// in a sandbox, as it would be typed nothing of it.
func TestNoAgentOutsideLeadsAJobInASandbox(t *testing.T) {
	t.Parallel()
	h, user, _, _ := boxedFloe(t)
	h.host.setBusy(1, true)
	h.agentIs(1, domain.AgentIdle, "")
	apply := boxedExport()
	apply.From, apply.Lead = 1, true
	user.refusedWith("an agent outside cannot lead it", apply)
	if n := len(user.windows()); n != 1 {
		t.Errorf("%d windows are open", n)
	}
	// Nor is a job that began outside put in one, or one that is in one taken out.
	outside := csvExport()
	user.must(outside)
	user.refusedWith("began outside", boxedExport())
	other := boxedExport()
	other.Spec.Name = "boxed"
	user.must(other)
	other.Spec.Sandbox, other.Outside = false, true
	user.refusedWith("stays so", other)
}

// The windows of a job that is outside are outside, whatever the user set for new windows,
// and those of a job that the setting puts in a sandbox are all in it.
func TestAJobIsAllInsideOrAllOutside(t *testing.T) {
	t.Parallel()
	h, user, _, _ := boxedFloe(t)
	h.svc.SetSandboxing(domain.SandboxingAll, false)
	set := csvExport()
	job := user.must(set).Jobs[0]
	if !job.Sandbox {
		t.Fatalf("with windows set to start in a sandbox, the job is %+v", job)
	}
	out := csvExport()
	out.Spec.Name, out.Outside = "outside", true
	job = user.must(out).Jobs[0]
	if job.Sandbox {
		t.Fatalf("with --outside the job is in a sandbox")
	}
	for _, task := range job.Tasks {
		if prog, _ := h.host.prog(task.Agent.Pane); prog.Sandbox || task.Sandbox {
			t.Errorf("the agent of %s, of a job outside, started as %+v", task.Name, prog)
		}
	}
}

// applier is an agent in a window that floe opened in a sandbox, which can apply jobs.
func applier(t *testing.T) (*harness, *testClient, *inmate, *fakeChecks, *fakeTrees) {
	t.Helper()
	h, user, checks, trees := boxedFloe(t)
	guest := h.inside(1)
	first := guest.opens(gate.OpenWindow{Command: []string{"/bin/agent"}})
	idles(first)
	return h, user, first, checks, trees
}

func gateExport() gate.ApplyJob {
	return gate.ApplyJob{
		Job: gate.JobSpec{Name: "csv-export", Goal: "Export any report", Tasks: []gate.TaskSpec{
			{Name: "api", Agent: []string{"codex"}, Prompt: "build it", Check: "go test", Worktree: "side"},
			{Name: "button", Agent: []string{"codex"}, Prompt: "add it", After: []string{"api"}},
		}},
		Dir: "/work/sub",
	}
}

func TestAJobAppliedFromInsideASandboxIsInIt(t *testing.T) {
	t.Parallel()
	h, user, first, _, trees := applier(t)
	ask := gateExport()
	ask.Plan = true
	plan, ok := first.allowed(ask).(gate.Planned)
	if !ok || !plan.New || !slices.Equal(plan.Agents, []string{"api", "button"}) {
		t.Fatalf("the plan is %+v", plan)
	}
	ask.Plan = false
	ask.Programs.Agents = []gate.Program{{Task: "api", Command: []string{"/bin/codex"}}, {Task: "button", Command: []string{"/bin/codex"}}}
	replies, cancel := first.replies(ask)
	defer cancel()
	// From the root of the project, as the sandbox has it, and never a folder that it names.
	made := trees.nth(t, 1)
	if made.Kind != domain.TreeMake || made.Dir != "/work" || made.Branch != "side" {
		t.Fatalf("floe asked git for %+v", made)
	}
	trees.ends.Push(domain.TreeResult{ID: made.ID, Made: "/work-worktrees/side", Created: true})
	got, ok := next(t, replies).(gate.JobReply)
	if !ok || got.Job.Name != "csv-export" || len(got.Job.Tasks) != 2 {
		t.Fatalf("got %+v", got)
	}
	job := user.must(domain.ShowJob{Name: "csv-export"}).Jobs[0]
	if !job.Sandbox {
		t.Fatal("a job that was applied from inside a sandbox is not in one")
	}
	group := h.svc.confined
	for _, task := range job.Tasks {
		prog, dir := h.host.prog(task.Agent.Pane)
		own := task.Name == "api"
		want := map[bool]string{true: "/work-worktrees/side", false: "/work/sub"}[own]
		if !prog.Sandbox || prog.Join == 0 || prog.Own != own || dir != want || !task.Sandbox || !task.Inside {
			t.Errorf("the agent of %s started as %+v in %s: %+v", task.Name, prog, dir, task)
		}
		var same bool
		h.onActor(func() { same = group.home(task.Agent.Pane) == group.home(first.pane) })
		if !same {
			t.Errorf("the agent of %s is not in the sandbox that the job was applied from", task.Name)
		}
	}
	// It stays there, whoever applies the file again and however.
	again := csvExport()
	again.Outside = true
	user.refusedWith("stays so", again)
}

func TestWhoAppliesAJobFromInsideASandbox(t *testing.T) {
	t.Parallel()
	h, user, first, _, _ := applier(t)
	guest := h.inside(1)
	// Not whoever is in a sandbox in the user's own shell, and nobody but an agent.
	guest.refused(gateExport(), gate.Failed)
	second := guest.opens(gate.OpenWindow{})
	second.refused(gateExport(), gate.NotAllowed)
	// A folder outside the project is refused as any other that is not there.
	h.onActor(func() { h.svc.sandbox = fakeSandbox{err: errNoWayInside} })
	ask := gateExport()
	ask.Job.Tasks = ask.Job.Tasks[1:]
	ask.Job.Tasks[0].After = nil
	ask.Programs.Agents = []gate.Program{{Task: "button", Command: []string{"/bin/codex"}}}
	ask.Dir = "/etc"
	first.refused(ask, gate.Failed)
	if n := len(user.windows()); n != 3 {
		t.Errorf("%d windows are open", n)
	}
	// Nor does a sandbox learn of, or change, a job that is not its own.
	h.onActor(func() { h.svc.sandbox = fakeSandbox{} })
	users := boxedExport()
	user.must(users)
	for _, r := range []gate.Request{gate.ShowJob{Job: "csv-export"}, gate.PauseJob{Job: "csv-export"}, gate.JobProof{Job: "csv-export"}, gate.JobOutput{Job: "csv-export"}} {
		first.refused(r, gate.None)
	}
	same := gateExport()
	same.Job.Tasks = same.Job.Tasks[1:]
	same.Job.Tasks[0].After = nil
	first.refused(same, gate.Failed)
	if job := user.must(domain.ShowJob{Name: "csv-export"}).Jobs[0]; job.State != domain.JobRunning || len(job.Tasks) != 2 {
		t.Errorf("the user's job is now %+v", job)
	}
}

// Whoever starts a sandbox says which one a window is in by another way than that its
// program runs, so that can come later: the job waits for it, and is not there before.
func TestAJobInASandboxWaitsToKnowTheSandboxOfEachWindow(t *testing.T) {
	t.Parallel()
	h := startWith(t, newFakeHost(), Options{Sandbox: fakeSandbox{}})
	started := make(chan domain.PaneID, 4)
	h.host.mu.Lock()
	h.host.boxed = func(pane domain.PaneID) { started <- pane }
	h.host.mu.Unlock()
	user := h.open()
	replies := user.c.Request(boxedExport())
	panes := []domain.PaneID{<-started, <-started}
	for i, pane := range panes {
		eventually(t, func() bool { return len(user.windows()) == 3 })
		// All that the actor had to do about the windows is done by now.
		h.onActor(func() {})
		h.onActor(func() {})
		select {
		case r := <-replies:
			t.Fatalf("with %d of 2 windows known to be in the sandbox, the job is there: %+v", i, r)
		default:
		}
		h.svc.Sandboxed(pane, panes[0], pane, "floe-run")
	}
	if r := result(t, replies); r.Err != nil || len(r.Jobs) != 1 || !r.Jobs[0].Sandbox {
		t.Fatalf("got %+v", r)
	}
	// One that closes before it is known undoes the job, as any that ends as it starts.
	other := boxedExport()
	other.Spec.Name = "other"
	replies = user.c.Request(other)
	first, second := <-started, <-started
	h.svc.Sandboxed(first, panes[0], first, "floe-run")
	eventually(t, func() bool { return len(user.windows()) == 5 })
	h.host.Kill(second)
	if r := result(t, replies); r.Err == nil || !strings.Contains(r.Err.Error(), "ended as it started") {
		t.Fatalf("got %+v", r)
	}
	eventually(t, func() bool { return len(user.windows()) == 3 })
}

// One sandbox has only so many jobs, as the server goes through them all for each request.
func TestASandboxHasOnlySoManyJobs(t *testing.T) {
	t.Parallel()
	_, user, first, _, _ := applier(t)
	ask := gateExport()
	ask.Job.Tasks = ask.Job.Tasks[1:]
	ask.Job.Tasks[0].After = nil
	ask.Programs.Agents = []gate.Program{{Task: "button", Command: []string{"/bin/codex"}}}
	for i := range maxConfinedJobs {
		ask.Job.Name = fmt.Sprint("job-", i)
		if _, ok := first.allowed(ask).(gate.JobReply); !ok {
			t.Fatalf("the job %d did not begin", i)
		}
	}
	ask.Job.Name = "one-more"
	first.refused(ask, gate.TooMany)
	// The user's own are not counted, and a job of theirs is none of the sandbox's.
	user.must(csvExport())
	first.refused(ask, gate.TooMany)
}
