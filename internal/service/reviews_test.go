package service

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/heard"
)

// reviewedJob is a job of one task in a worktree, with a check and a reviewer, whose
// agent says that it is done. Its check has passed, and git is asked for the checkout
// that its reviewer is to work in, which is returned.
func reviewedJob(t *testing.T) (*harness, *testClient, *fakeTrees, *fakeChecks, domain.PaneID, domain.TreeRequest) {
	t.Helper()
	return reviewedJobWith(t, nil, nil)
}

// reviewedJobWith is reviewedJob for a job that has frozen these paths, and is saved in
// jobs if that is not nil.
func reviewedJobWith(t *testing.T, frozen []string, jobs *fakeJobs) (*harness, *testClient, *fakeTrees, *fakeChecks, domain.PaneID, domain.TreeRequest) {
	t.Helper()
	h, c, trees, checks, api := scopedJobSavedIn(t, jobs, func(a *domain.ApplyJob) {
		a.Spec.Frozen, a.Spec.Tasks[0].Touches = frozen, nil
		a.Spec.Tasks[0].Review = []string{"critic", "--fast"}
		a.Reviewers = map[string]domain.AgentStart{"api": {Args: []string{"/bin/critic", "--fast"}}}
	})
	head := trees.nth(t, 1)
	trees.ends.Push(domain.TreeResult{Branch: "refs/heads/csv-api", ID: head.ID, Head: "c0ffee"})
	h.types(api, 1, "another agent reviews what your branch csv-api has by then")
	h.works(api)
	c.done(api, "GET /x")
	trees.looked(t, 1)
	check, _ := checks.nth(t, 1)
	checks.end(check.ID, domain.CheckFailure{})
	trees.looked(t, 2, "coverage.out")
	scratch := trees.scratch(t, 1)
	if scratch.Kind != domain.TreeScratch || scratch.Dir != "/src-worktrees/csv-api" || scratch.Since != "c0ffee" || scratch.Commit != "" {
		t.Fatalf("asked %+v", scratch)
	}
	if got := c.task("api"); got.State != domain.TaskReviewing {
		t.Fatalf("the task is %s", got.State)
	}
	return h, c, trees, checks, api, scratch
}

// reviewer waits for the window of the reviewer of api to open, and returns its pane.
func (c *testClient) reviewer(not domain.PaneID) domain.PaneID {
	c.t.Helper()
	var pane domain.PaneID
	eventually(c.t, func() bool {
		pane = c.task("api").Round.Reviewer.Pane
		return pane != 0 && pane != not
	})
	return pane
}

// asked reports whether git was asked for something of that kind about a folder.
func (f *fakeTrees) asked(kind domain.TreeRequestKind, dir string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.ContainsFunc(f.started, func(r domain.TreeRequest) bool { return r.Kind == kind && r.Dir == dir })
}

func (h *fakeHost) alive(pane domain.PaneID) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	_, ok := h.sizes[pane]
	return ok
}

// looked waits for the nth time that floe looks at a worktree for what is in no commit,
// and answers that these paths are.
func (f *fakeTrees) looked(t *testing.T, n int, uncommitted ...string) {
	t.Helper()
	var asked []domain.TreeRequest
	eventually(t, func() bool {
		f.mu.Lock()
		defer f.mu.Unlock()
		asked = nil
		for _, r := range f.started {
			if r.Uncommitted {
				asked = append(asked, r)
			}
		}
		return len(asked) >= n
	})
	if len(asked) != n || asked[n-1].Kind != domain.TreeChanges || asked[n-1].Commit != "c0ffee" {
		t.Fatalf("%d looks asked for, want %d: %+v", len(asked), n, asked)
	}
	f.ends.Push(domain.TreeResult{ID: asked[n-1].ID, Branch: "refs/heads/csv-api", Head: "seen", Uncommitted: uncommitted})
}

// scratch waits for the nth checkout that git is asked to make.
func (f *fakeTrees) scratch(t *testing.T, n int) domain.TreeRequest {
	t.Helper()
	var asked []domain.TreeRequest
	eventually(t, func() bool {
		f.mu.Lock()
		defer f.mu.Unlock()
		asked = nil
		for _, r := range f.started {
			if r.Kind == domain.TreeScratch {
				asked = append(asked, r)
			}
		}
		return len(asked) >= n
	})
	if len(asked) != n {
		t.Fatalf("%d checkouts asked for, want %d: %+v", len(asked), n, asked)
	}
	return asked[n-1]
}

// discarded waits until git was asked to remove each of the folders.
func (f *fakeTrees) discarded(t *testing.T, dirs ...string) {
	t.Helper()
	eventually(t, func() bool {
		f.mu.Lock()
		defer f.mu.Unlock()
		return !slices.ContainsFunc(dirs, func(dir string) bool {
			return !slices.ContainsFunc(f.started, func(r domain.TreeRequest) bool { return r.Kind == domain.TreeDiscard && r.Dir == dir })
		})
	})
}

func TestAFindingThatCountsGoesBackToTheAgent(t *testing.T) {
	t.Parallel()
	h, c, trees, checks, api, scratch := reviewedJob(t)
	calls := h.callsFor(api)
	h.rests(api)
	trees.ends.Push(domain.TreeResult{ID: scratch.ID, Branch: "refs/heads/csv-api", Head: "c1", Scratch: "/scratch/1", Changed: []string{"api/export.go"}})
	critic := c.reviewer(0)
	waits := h.callsFor(critic)
	h.host.mu.Lock()
	prog, dir := h.host.programs[critic], h.host.spawnDirs[critic]
	h.host.mu.Unlock()
	if !slices.Equal(prog.Args, []string{"/bin/critic", "--fast"}) || dir != "/scratch/1" || !slices.Equal(prog.Env, []string{"A=b"}) {
		t.Errorf("it runs %+v in %q", prog, dir)
	}
	if i := slices.IndexFunc(c.windows(), func(w domain.WindowInfo) bool { return w.Pane == critic }); i < 0 || c.windows()[i].Label.ForUser() != "api review" {
		t.Errorf("the windows are %+v", c.windows())
	}
	if page := pageOf(t, c.windows(), "api", "api review"); page == 1 {
		t.Error("the reviewer is on the page of the user, not the job's")
	}
	// The agent of the task shows as at work on it meanwhile.
	if a := c.agentIn(api); a.State != domain.AgentWorking || !a.Reviewed || a.Message.ForUser() != "reviewing" || a.Attention() {
		t.Errorf("the agent shows as %+v", a)
	}
	h.rests(critic)
	h.types(critic, 1, `[floe] You review the task "api" of the job "csv-export"`)
	if p, _ := h.pasted(critic); strings.Contains(p[0], "GET /x") || !strings.Contains(p[0], "git diff c0ffee HEAD") {
		t.Errorf("it was told:\n%s", p[0])
	}
	h.works(critic)

	// Only its reviewer can say what comes of the review.
	for _, from := range []domain.PaneID{api, 1, 0} {
		if r := result(t, c.c.Request(domain.ReviewTask{From: from, Verdict: domain.Verdict{Pass: true}})); r.Err == nil {
			t.Errorf("pane %d passed it", from)
		}
	}
	c.must(domain.ReviewTask{From: critic, Verdict: domain.Verdict{Problem: "it loses the last row", Command: "go test ./api"}})
	proof := trees.scratch(t, 2)
	if proof.Kind != domain.TreeScratch || proof.Commit != "c1" {
		t.Fatalf("asked %+v", proof)
	}
	trees.ends.Push(domain.TreeResult{ID: proof.ID, Head: "c1", Scratch: "/scratch/2"})
	run, env := checks.nth(t, 2)
	if run.Command != "go test ./api" || run.Dir != "/scratch/2" || !slices.Equal(env, []string{"A=b"}) {
		t.Fatalf("ran %+v with %q", run, env)
	}
	h.rests(critic)
	h.pass(c, time.Hour/2)
	if p, _ := h.pasted(critic); len(p) != 1 {
		t.Errorf("it was typed %q while its command ran", p[1:])
	}
	checks.ends.Push(domain.CheckEnd{ID: run.ID, Ran: true, Failure: red, Run: domain.CheckRun{Ended: h.clock.Now(), Exited: true, Code: 1}})
	h.types(api, 2, "a reviewer found a problem, and the command that shows it failed, with exit code 1")
	if p, _ := h.pasted(api); !strings.Contains(p[1], "> it loses the last row") || !strings.Contains(p[1], "> go test ./api") || !strings.Contains(p[1], "> FAIL") {
		t.Errorf("the agent was told:\n%s", p[1])
	}
	got := c.task("api")
	if got.State != domain.TaskWorking || got.Tries != 1 || got.Reviews.Counted != 1 || got.Reviews.Findings[0].Run.Code != 1 {
		t.Errorf("the task is %+v", got)
	}
	// The checkout that its command ran in goes. The reviewer stays, in its own, to see
	// what comes of the finding, and its rest calls nobody.
	trees.discarded(t, "/scratch/2")
	if n := calls.n() + waits.n(); n != 0 {
		t.Errorf("the user was called %d times", n)
	}
	if got := c.task("api"); got.Finder.Pane != critic || !h.host.alive(critic) || trees.asked(domain.TreeDiscard, "/scratch/1") {
		t.Errorf("the reviewer is gone: %+v", got)
	}

	// The next round is the same reviewer's, in a checkout of the new commit.
	h.works(api)
	c.done(api, "GET /x, with the last row")
	// What the check left the first time is not the agent's to commit.
	trees.looked(t, 3, "coverage.out")
	check, _ := checks.nth(t, 3)
	checks.end(check.ID, domain.CheckFailure{})
	trees.looked(t, 4, "coverage.out")
	again := trees.scratch(t, 3)
	trees.ends.Push(domain.TreeResult{ID: again.ID, Branch: "refs/heads/csv-api", Head: "c2", Scratch: "/scratch/3", Changed: []string{"api/export.go"}})
	if next := c.reviewer(0); next != critic {
		t.Fatalf("pane %d reviews it, and not %d", next, critic)
	}
	h.types(critic, 2, `[floe] The task "api" of the job "csv-export", which you reviewed: your finding counted`)
	if p, _ := h.pasted(critic); !strings.Contains(p[1], ": cd /scratch/3\n") || !strings.Contains(p[1], "The command of your finding, which failed then:\n> go test ./api") {
		t.Errorf("it was told:\n%s", p[1])
	}
	h.works(critic)
	if got := c.must(domain.ReviewTask{From: critic, Verdict: domain.Verdict{Pass: true}}); got.Task.State != domain.TaskDone {
		t.Fatalf("the task is %+v", got.Task)
	}
	eventually(t, func() bool { return !h.host.alive(critic) })
	trees.discarded(t, "/scratch/1", "/scratch/3")
	got = c.task("api")
	if got.Reviews.Outcome != domain.ReviewPassed || got.Reviews.Rounds != 2 || got.Tries != 1 || got.CheckLeft() != 1 || got.Report.ForUser() != "GET /x, with the last row" {
		t.Errorf("the task is %+v", got)
	}
	if fate := got.Reviews.Findings[0].Fate; fate.How != domain.PassedLater || !fate.Same || fate.Commit != "c2" {
		t.Errorf("the finding came to %+v", fate)
	}
	// It was one agent of the job all along.
	if job := c.must(domain.ShowJob{Name: "csv-export"}).Jobs[0]; len(job.Crew) != 2 {
		t.Errorf("the job counts the agents %+v", job.Crew)
	}
}

func TestAFindingThatIsRefusedIsKeptAndTakesNoTry(t *testing.T) {
	t.Parallel()
	jobs := &fakeJobs{}
	h, c, trees, _, api, scratch := reviewedJobWith(t, []string{"e2e/**"}, jobs)
	h.rests(api)
	trees.ends.Push(domain.TreeResult{ID: scratch.ID, Branch: "refs/heads/csv-api", Head: "c1", Scratch: "/scratch/1"})
	critic := c.reviewer(0)
	h.rests(critic)
	h.types(critic, 1, "Frozen for all of the job: e2e/**\n")
	h.works(critic)
	// Whatever is still to be saved for what happened so far is saved first, so that only
	// the refusal can be why the jobs are saved after it.
	time.Sleep(saveDelay + 200*time.Millisecond)
	r := result(t, c.c.Request(domain.ReviewTask{From: critic, Verdict: domain.Verdict{Problem: "no case", Command: "grep -q three e2e/a_test.go", Paths: []string{"e2e/a_test.go"}}}))
	if r.Err == nil || !strings.Contains(r.Err.Error(), "> e2e/a_test.go (frozen)") {
		t.Fatalf("it hears %v", r.Err)
	}
	// It is saved though the command failed, and nothing is run or typed for it.
	eventually3s(t, func() bool {
		jobs.mu.Lock()
		defer jobs.mu.Unlock()
		return len(jobs.saved) == 1 && len(jobs.saved[0].Tasks) == 1 && jobs.saved[0].Tasks[0].Reviews.Refused == 1
	})
	h.rests(critic)
	h.pass(c, taskGrace/2)
	got := c.task("api")
	if p, _ := h.pasted(critic); len(p) != 1 || got.Tries != 0 || got.State != domain.TaskReviewing || got.Reviews.Dismissed != 1 {
		t.Errorf("it was typed %q, and the task is %+v", p[1:], got)
	}
}

func TestAReviewerThatSaysNothingIsReplacedOnceAndThenGivenUp(t *testing.T) {
	t.Parallel()
	h, c, trees, _, api, scratch := reviewedJob(t)
	h.rests(api)
	trees.ends.Push(domain.TreeResult{ID: scratch.ID, Branch: "refs/heads/csv-api", Head: "c1", Scratch: "/scratch/1"})
	critic := c.reviewer(0)
	h.rests(critic)
	h.types(critic, 1, "[floe] You review the task")
	// It rests without a word: it is reminded once.
	h.works(critic)
	h.rests(critic)
	h.pass(c, 2*taskGrace)
	h.types(critic, 2, "floe task pass")
	h.works(critic)
	h.rests(critic)
	h.pass(c, 2*taskGrace)
	// Another is opened in its place, in a checkout that the first did not write to.
	again := trees.scratch(t, 2)
	if again.Kind != domain.TreeScratch || again.Commit != "" {
		t.Fatalf("asked %+v", again)
	}
	eventually(t, func() bool { return !h.host.alive(critic) })
	trees.ends.Push(domain.TreeResult{ID: again.ID, Branch: "refs/heads/csv-api", Head: "c1", Scratch: "/scratch/2"})
	next := c.reviewer(critic)
	h.rests(next)
	h.types(next, 1, "[floe] You review the task")
	// That one's window is closed.
	h.host.Kill(next)
	eventually(t, func() bool { return c.task("api").State == domain.TaskDone })
	got := c.task("api")
	if got.Reviews.Outcome != domain.ReviewMissed || !got.Unreviewed() || got.Reviews.Why != "its reviewer's window was closed" || got.Reviews.Rounds != 1 {
		t.Errorf("the task is %+v", got)
	}
	trees.discarded(t, "/scratch/1", "/scratch/2")
	// Its leader hears that nobody reviewed it.
	h.types(1, 1, "It was to be reviewed, and floe says of that: not reviewed, as its reviewer's window was closed")
}

func TestAReviewerHasAnHour(t *testing.T) {
	t.Parallel()
	h, c, trees, _, api, scratch := reviewedJob(t)
	h.rests(api)
	trees.ends.Push(domain.TreeResult{ID: scratch.ID, Branch: "refs/heads/csv-api", Head: "c1", Scratch: "/scratch/1"})
	critic := c.reviewer(0)
	h.rests(critic)
	h.types(critic, 1, "[floe] You review the task")
	h.works(critic)
	h.pass(c, domain.MaxReviewTime-time.Minute)
	if got := c.task("api"); got.State != domain.TaskReviewing {
		t.Fatalf("the task is %+v", got)
	}
	h.pass(c, 2*time.Minute)
	eventually(t, func() bool { return c.task("api").State == domain.TaskDone })
	if got := c.task("api"); got.Reviews.Outcome != domain.ReviewMissed || !strings.Contains(got.Reviews.Why, "did not end within 1h") {
		t.Errorf("the task is %+v", got)
	}
	eventually(t, func() bool { return !h.host.alive(critic) })
	trees.discarded(t, "/scratch/1")
}

func TestDroppingAJobEndsItsReview(t *testing.T) {
	t.Parallel()
	h, c, trees, _, api, scratch := reviewedJob(t)
	h.rests(api)
	trees.ends.Push(domain.TreeResult{ID: scratch.ID, Branch: "refs/heads/csv-api", Head: "c1", Scratch: "/scratch/1"})
	critic := c.reviewer(0)
	c.must(domain.DropJob{Name: "csv-export", From: 1})
	eventually(t, func() bool { return !h.host.alive(critic) })
	trees.discarded(t, "/scratch/1")
}

func TestAReviewerThatWaitedIsNotThereAfterARestart(t *testing.T) {
	t.Parallel()
	began := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	jobs := &fakeJobs{loaded: []domain.Job{{ID: 1, Name: "export", Goal: "x", Dir: "/src", Tasks: []domain.Task{{
		ID: 1, Name: "api", Prompt: "build it", State: domain.TaskStuck, Begun: began, Report: heard.Outside("what is missing?"),
		Worktree: "csv-api", Dir: "/src-worktrees/csv-api", Base: "c0ffee", Review: []string{"critic"}, ReviewArgs: []string{"/bin/critic"},
		Agent:  domain.Party{Name: heard.Outside("api"), Session: "work", Window: 2},
		Finder: domain.Party{Name: heard.Outside("api review"), Session: "work", Window: 3},
		Reviews: domain.Reviews{Rounds: 1, Counted: 1, Outcome: domain.ReviewFound, Commit: "c1", At: began,
			Findings: []domain.Finding{{Problem: "a bug", Command: "false", Commit: "c1"}}},
	}}}}}
	h := startWith(t, newFakeHost(), Options{Checks: newFakeChecks(), Worktrees: newFakeTrees(), Jobs: jobs, Store: &fakeStore{loaded: []domain.SavedSession{{
		Name: "work", Area: domain.Rect{W: 160, H: 48}, Windows: []domain.SavedWindow{
			{ID: 2, Name: "api", Frame: domain.Rect{W: 80, H: 24}}, {ID: 3, Name: "api review", Frame: domain.Rect{X: 80, W: 80, H: 24}},
		},
	}}}})
	c := h.connect()
	// The window of the task's agent is there again, and that of the reviewer is closed:
	// the checkout that it stood in is gone, and no review would ever reach it.
	eventually(t, func() bool {
		ws := c.windows()
		return len(ws) == 1 && ws[0].Label.ForUser() == "api"
	})
	if got := c.task("api"); got.State != domain.TaskStuck || !got.Finder.IsUser() {
		t.Errorf("the task is %+v", got)
	}
}

func TestATaskDoesNotWaitForGoodForAReviewerThatFloeCannotOpen(t *testing.T) {
	t.Parallel()
	trees, checks := newFakeTrees(), newFakeChecks()
	began := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	jobs := &fakeJobs{loaded: []domain.Job{{ID: 1, Name: "export", Goal: "x", Dir: "/src", Tasks: []domain.Task{{
		ID: 1, Name: "api", Prompt: "build it", State: domain.TaskReviewing, Begun: began, Report: heard.Outside("GET /x"), ReviewBegan: began,
		Check: "go test", Worktree: "csv-api", Dir: "/src-worktrees/csv-api", Base: "c0ffee", Committed: true,
		Review: []string{"critic"}, ReviewArgs: []string{"/bin/critic"},
		Agent: domain.Party{Name: heard.Outside("api"), Session: "work", Window: 2},
	}}}}}
	// The session was saved before anyone had shown it, so it has no room for a window.
	h := startWith(t, newFakeHost(), Options{Checks: checks, Worktrees: trees, Jobs: jobs, Store: &fakeStore{loaded: []domain.SavedSession{{
		Name: "work", Windows: []domain.SavedWindow{{ID: 2, Name: "api", Frame: domain.Rect{W: 80, H: 24}}},
	}}}})
	c := h.connect()
	trees.looked(t, 1)
	check, _ := checks.nth(t, 1)
	checks.end(check.ID, domain.CheckFailure{})
	trees.looked(t, 2)
	scratch := trees.scratch(t, 1)
	trees.ends.Push(domain.TreeResult{ID: scratch.ID, Branch: "refs/heads/csv-api", Head: "c1", Scratch: "/scratch/1"})

	// floe waits for someone to show it, but only for the time that began before the restart.
	h.pass(c, domain.ReviewerOpenGrace-time.Second)
	if got := c.task("api"); got.State != domain.TaskReviewing || got.Round.Phase != domain.ReviewOpening {
		t.Fatalf("the task is %s, in phase %d: %s", got.State, got.Round.Phase, got.ReviewText())
	}
	h.pass(c, time.Second)
	eventually(t, func() bool { return c.task("api").State == domain.TaskDone })
	got := c.task("api")
	if !strings.HasPrefix(got.ReviewText(), "not reviewed, as floe could not open a window for its reviewer, as nobody had shown its session within 2m0s") || got.Report.ForUser() != "GET /x" {
		t.Errorf("its review: %s, its report: %s", got.ReviewText(), got.Report)
	}
	trees.discarded(t, "/scratch/1")
}

func TestAFindingThatDoesNotCountIsSaidToItsReviewerAlone(t *testing.T) {
	t.Parallel()
	h, c, trees, checks, api, scratch := reviewedJob(t)
	h.rests(api)
	trees.ends.Push(domain.TreeResult{ID: scratch.ID, Branch: "refs/heads/csv-api", Head: "c1", Scratch: "/scratch/1"})
	critic := c.reviewer(0)
	h.rests(critic)
	h.types(critic, 1, "[floe] You review the task")
	h.works(critic)
	c.must(domain.ReviewTask{From: critic, Verdict: domain.Verdict{Problem: "it leaves a file behind", Command: "test ! -e made-here"}})
	// It runs in a checkout of its own, which has nothing of what the reviewer did in its.
	proof := trees.scratch(t, 2)
	if proof.Commit != "c1" {
		t.Fatalf("asked %+v", proof)
	}
	trees.ends.Push(domain.TreeResult{ID: proof.ID, Head: "c1", Scratch: "/scratch/2"})
	run, _ := checks.nth(t, 2)
	if run.Command != "test ! -e made-here" || run.Dir != "/scratch/2" {
		t.Fatalf("ran %+v", run)
	}
	checks.ends.Push(domain.CheckEnd{ID: run.ID, Ran: true, Run: domain.CheckRun{Exited: true}})
	trees.discarded(t, "/scratch/2")
	h.rests(critic)
	h.pass(c, taskGrace)
	h.types(critic, 2, "Your finding does not count")
	h.works(critic)
	c.must(domain.ReviewTask{From: critic, Verdict: domain.Verdict{Pass: true}})
	got := c.task("api")
	if got.State != domain.TaskDone || got.Tries != 0 || got.Reviews.Dismissed != 1 || got.Reviews.Counted != 0 || got.Reviews.Rounds != 1 {
		t.Errorf("the task is %+v", got)
	}
	h.typedNothing(api, 1)
	trees.discarded(t, "/scratch/1")
}

// Its program has ended, but its window is still there.
func TestAWaitingReviewerThatNoLongerRunsMakesWayForAnother(t *testing.T) {
	t.Parallel()
	h, c, trees, checks, api, scratch := reviewedJob(t)
	h.rests(api)
	trees.ends.Push(domain.TreeResult{ID: scratch.ID, Branch: "refs/heads/csv-api", Head: "c1", Scratch: "/scratch/1"})
	critic := c.reviewer(0)
	h.rests(critic)
	h.types(critic, 1, "[floe] You review the task")
	h.works(critic)
	c.must(domain.ReviewTask{From: critic, Verdict: domain.Verdict{Problem: "it loses the last row", Command: "go test ./api"}})
	trees.ends.Push(domain.TreeResult{ID: trees.scratch(t, 2).ID, Head: "c1", Scratch: "/scratch/2"})
	run, _ := checks.nth(t, 2)
	checks.ends.Push(domain.CheckEnd{ID: run.ID, Ran: true, Failure: red, Run: domain.CheckRun{Exited: true, Code: 1}})
	h.types(api, 2, "a reviewer found a problem")
	if got := c.task("api").Finder.Pane; got != critic {
		t.Fatalf("pane %d waits to confirm it, and not %d", got, critic)
	}

	h.agentIs(critic, domain.AgentNone, "")
	h.works(api)
	c.done(api, "GET /x, with the last row")
	trees.looked(t, 3)
	check, _ := checks.nth(t, 3)
	checks.end(check.ID, domain.CheckFailure{})
	trees.looked(t, 4)
	trees.ends.Push(domain.TreeResult{ID: trees.scratch(t, 3).ID, Branch: "refs/heads/csv-api", Head: "c2", Scratch: "/scratch/3"})
	if next := c.reviewer(0); next == critic {
		t.Fatal("the one that no longer runs is to review it")
	}
	eventually(t, func() bool { return !h.host.alive(critic) })
}
