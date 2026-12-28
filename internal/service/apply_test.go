package service

import (
	"errors"
	"strings"
	"testing"

	"github.com/thomassbooth/floe/internal/domain"
)

func csvExport() domain.ApplyJob {
	codex := domain.AgentStart{Args: []string{"/bin/codex"}, Dir: "/src"}
	return domain.ApplyJob{
		Spec: domain.JobSpec{Name: "csv-export", Goal: "Export any report", Tasks: []domain.TaskSpec{
			{Name: "api", Agent: []string{"codex"}, Prompt: "build it"},
			{Name: "button", Agent: []string{"codex"}, Prompt: "add it", After: []string{"api"}},
		}},
		Dir: "/src", Env: []string{"A=b"},
		Agents: map[string]domain.AgentStart{"api": codex, "button": codex},
	}
}

func (c *testClient) windows() []domain.WindowInfo {
	c.t.Helper()
	return c.must(domain.ListWindows{}).Windows
}

func TestAnAppliedJobOpensItsAgentsAndHandsOverItsTasks(t *testing.T) {
	t.Parallel()
	h, c := crew(t)
	apply := csvExport()
	apply.From, apply.Lead = 1, true
	viewer := h.open()
	r := c.must(apply)
	if len(r.Jobs) != 1 || r.Jobs[0].Leader.Pane != 1 || len(r.Jobs[0].Tasks) != 2 {
		t.Fatalf("got %+v", r.Jobs)
	}
	for _, w := range viewer.layoutUntil(windows(4)).Windows {
		if w.Focused && w.Pane != 1 && w.Pane != 2 {
			t.Errorf("%d took the focus", w.Pane)
		}
	}
	for _, w := range c.windows()[2:] {
		if w.Leader != 1 || w.Label != "api" && w.Label != "button" {
			t.Errorf("got %+v", w)
		}
	}
	api, button := r.Jobs[0].Tasks[0].Agent.Pane, r.Jobs[0].Tasks[1].Agent.Pane
	h.rests(api)
	h.rests(button)
	h.types(api, 1, "build it")
	h.works(api)
	c.must(domain.EndTask{From: api, State: domain.TaskDone, Report: "GET /x"})
	h.types(button, 1, "> GET /x")
	h.works(button)
	h.types(1, 1, `The task "api" in `)
	h.works(1)
	c.must(domain.EndTask{From: button, State: domain.TaskDone, Report: "ok"})
	h.rests(1)
	h.pass(c, taskGrace)
	h.types(1, 2, "Export any report")
}

func TestALeaderIsOpenedAndTold(t *testing.T) {
	t.Parallel()
	h, c := crew(t)
	apply := csvExport()
	apply.Spec.Leader = []string{"claude"}
	apply.Leader = domain.AgentStart{Args: []string{"/bin/claude"}, Dir: "/src"}
	job := c.must(apply).Jobs[0]
	lead := job.Leader.Pane
	if lead == 0 || lead <= 2 {
		t.Fatalf("got %+v", job.Leader)
	}
	h.rests(lead)
	h.types(lead, 1, "You lead the job")
	for _, w := range c.windows() {
		if (w.Label == "api" || w.Label == "button") && w.Leader != lead {
			t.Errorf("%s works for %d", w.Label, w.Leader)
		}
	}
}

func TestAJobWhoseAgentCannotStartLeavesNothing(t *testing.T) {
	t.Parallel()
	h, c := crew(t)
	h.host.failing("/bin/none")
	apply := csvExport()
	apply.Agents["button"] = domain.AgentStart{Args: []string{"/bin/none"}, Dir: "/src"}
	r := result(t, c.c.Request(apply))
	if r.Err == nil || !strings.Contains(r.Err.Error(), `the task "button" could not start`) {
		t.Errorf("got %v", r.Err)
	}
	if n := len(c.windows()); n != 2 {
		t.Errorf("%d windows are left", n)
	}
	if jobs := c.must(domain.ListJobs{}).Jobs; len(jobs) != 0 {
		t.Errorf("there is %+v", jobs)
	}

	apply = csvExport()
	delete(apply.Agents, "button")
	if r := result(t, c.c.Request(apply)); !errors.Is(r.Err, errPlanChanged) {
		t.Errorf("one with no way to start its agent: %v", r.Err)
	}
	if n := len(c.windows()); n != 2 {
		t.Errorf("%d windows are left", n)
	}
}

func TestAJobWhoseChecksWereNotTriedBeforeTheWorkOpensNothing(t *testing.T) {
	t.Parallel()
	_, c := crew(t)
	apply := csvExport()
	apply.Spec.Criteria = []domain.CriterionSpec{{Name: "export", Check: "go test ./api", Before: domain.BeforeFails}}
	dry := apply
	dry.DryRun = true
	if r := c.must(dry); len(r.Plan.Prove) != 1 || r.Plan.Prove[0] != "export" {
		t.Fatalf("got %+v", r.Plan)
	}
	for want, trials := range map[string]map[string]domain.Trial{
		`the check "export" was not run before the work`: nil,
		`the check "export" passes already`:              {"export": {Ran: true}},
	} {
		apply.Trials = trials
		if r := result(t, c.c.Request(apply)); r.Err == nil || !strings.Contains(r.Err.Error(), want) {
			t.Errorf("got %v, want %q", r.Err, want)
		}
		if n, jobs := len(c.windows()), c.must(domain.ListJobs{}).Jobs; n != 2 || len(jobs) != 0 {
			t.Errorf("%d windows are left, and %+v", n, jobs)
		}
	}
	apply.Trials = map[string]domain.Trial{"export": {Ran: true, Failure: domain.CheckFailure{How: "with exit code 1"}}}
	if job := c.must(apply).Jobs[0]; len(job.Criteria) != 1 || len(c.windows()) != 4 {
		t.Errorf("got %+v", job)
	}
}

func TestTwoAppliedAtOnceMakeOneJob(t *testing.T) {
	t.Parallel()
	_, c := crew(t)
	one, two := c.c.Request(csvExport()), c.c.Request(csvExport())
	errs := []error{result(t, one).Err, result(t, two).Err}
	jobs := c.must(domain.ListJobs{}).Jobs
	if len(jobs) != 1 || len(jobs[0].Tasks) != 2 || errs[0] != nil {
		t.Errorf("got %v and %+v", errs, jobs)
	}
	if n := len(c.windows()); n != 4 {
		t.Errorf("%d windows", n)
	}
}

func TestADryRunOpensNothing(t *testing.T) {
	t.Parallel()
	_, c := crew(t)
	apply := csvExport()
	apply.DryRun = true
	r := c.must(apply)
	if len(r.Plan.Added) != 2 || len(c.windows()) != 2 || len(c.must(domain.ListJobs{}).Jobs) != 0 {
		t.Errorf("got %+v", r.Plan)
	}
}

func helperOf(lead domain.PaneID) domain.Command {
	return domain.Scripted{Pane: lead, Command: domain.CreateWindow{Program: domain.Program{Args: []string{"/bin/codex"}}, Background: true, Leader: lead}}
}

// under opens a window for the agent in pane lead, with an agent at rest in it.
func (h *harness) under(c *testClient, lead domain.PaneID) domain.PaneID {
	h.t.Helper()
	pane := c.must(helperOf(lead)).Windows[0].Pane
	h.rests(pane)
	return pane
}

func (c *testClient) refusedWith(want string, cmd domain.Command) {
	c.t.Helper()
	before := len(c.windows())
	if r := result(c.t, c.c.Request(cmd)); r.Err == nil || !strings.Contains(r.Err.Error(), want) {
		c.t.Errorf("%T: %v, want %q", cmd, r.Err, want)
	}
	if n := len(c.windows()); n != before {
		c.t.Errorf("%T: %d windows, and %d before", cmd, n, before)
	}
}

func TestAnAgentOnTheDeepestLevelLeadsNobody(t *testing.T) {
	t.Parallel()
	h, c := crew(t)
	middle := h.under(c, 1)
	deepest := h.under(c, middle)

	apply := csvExport()
	apply.From, apply.Lead = deepest, true
	dry := apply
	dry.DryRun = true
	const want = "do the work yourself"
	c.refusedWith(want, dry)
	c.refusedWith(want, apply)
	c.refusedWith(want, domain.GiveTask{Pane: 2, Name: "x", Prompt: "y", From: deepest})
	c.refusedWith(want, helperOf(deepest))
	c.refusedWith("is above you", domain.GiveTask{Pane: 1, Name: "x", Prompt: "y", From: middle})
	if jobs := c.must(domain.ListJobs{}).Jobs; len(jobs) != 0 {
		t.Errorf("there is %+v", jobs)
	}

	// The one above it can, and so can a leader that it has opened.
	apply.From = middle
	c.must(apply)
	apply = csvExport()
	apply.From, apply.Spec.Name, apply.Spec.Leader = deepest, "docs", []string{"claude"}
	apply.Leader = domain.AgentStart{Args: []string{"/bin/claude"}, Dir: "/src"}
	job := c.must(apply).Jobs[0]
	if w, _ := windowOf(c, job.Leader.Pane); w.Leader != 0 {
		t.Errorf("the new leader works for %d", w.Leader)
	}
}

func windowOf(c *testClient, pane domain.PaneID) (domain.WindowInfo, bool) {
	for _, w := range c.windows() {
		if w.Pane == pane {
			return w, true
		}
	}
	return domain.WindowInfo{}, false
}

func TestOneThatLeadsIsUnderWhoGaveItATask(t *testing.T) {
	t.Parallel()
	h, c := crew(t)
	own := h.under(c, 2)
	c.must(domain.GiveTask{Pane: 2, Name: "x", Prompt: "y", From: 1})
	if w, _ := windowOf(c, 2); w.Leader != 1 {
		t.Errorf("it works for %d", w.Leader)
	}
	if w, _ := windowOf(c, own); w.Leader != 2 {
		t.Errorf("its own agent works for %d", w.Leader)
	}
}
