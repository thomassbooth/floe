package service

import (
	"slices"
	"testing"

	"github.com/thomassbooth/floe/internal/domain"
)

func TestAnAgentKeepsToWhatTheUserSetOfAJob(t *testing.T) {
	t.Parallel()
	set := func(a *domain.ApplyJob) {
		a.Spec.Check, a.Spec.Tasks[0].Check = "make test", "true"
		a.Spec.Decisions = []string{"CSV, not Excel"}
	}
	h, c, checks, api := checkedJob(t, set)
	file := func(from domain.PaneID, env string) domain.ApplyJob {
		a := csvExport()
		a.From, a.Env, a.Spec.Tasks = from, []string{env}, a.Spec.Tasks[:1]
		set(&a)
		return a
	}
	// The agent in pane 1 began it. The user applies its file, and so makes it their own.
	r := c.must(file(0, "A=user"))
	if !slices.Equal(r.Plan.Adopted, []string{"check", "decisions"}) || r.Jobs[0].Authors != (domain.Authors{Criteria: domain.ByUser, Decisions: domain.ByUser}) {
		t.Fatalf("got %+v, set by %+v", r.Plan, r.Jobs[0].Authors)
	}

	weaker := file(1, "A=agent")
	weaker.Spec.Check = "true"
	c.refusedWith(`would change the check of the job "csv-export", which no agent can`, weaker)
	weaker.DryRun = true
	c.refusedWith(`would change the check of the job "csv-export", which no agent can`, weaker)
	c.refusedWith("only the user can drop it", domain.DropJob{Name: "csv-export", From: 1})

	// Its checks run with what the user has on the PATH, whoever applies the file after that.
	if r := c.must(file(1, "A=agent")); r.Plan.Changes() {
		t.Fatalf("got %+v", r.Plan)
	}
	c.done(api, "GET /x")
	h.rests(api)
	of, env := checks.nth(t, 1)
	if !slices.Equal(env, []string{"A=user"}) {
		t.Errorf("the task's check ran with %q", env)
	}
	checks.end(of.ID, domain.CheckFailure{})
	if _, env := checks.nth(t, 2); !slices.Equal(env, []string{"A=user"}) {
		t.Errorf("the job's check ran with %q", env)
	}
	if r := c.must(domain.DropJob{Name: "csv-export"}); len(r.Jobs) != 1 {
		t.Fatalf("the user cannot drop it: %+v", r)
	}
}

func TestWhatIsFrozenHoldsInTheFolderOfATaskThatWasDropped(t *testing.T) {
	t.Parallel()
	h, c, trees, _, api := scopedJob(t, func(a *domain.ApplyJob) { a.Spec.Tasks[0].Retry = domain.Retry{Set: true} })
	trees.ends.Push(domain.TreeResult{Branch: "refs/heads/csv-api", ID: trees.nth(t, 1).ID, Head: "c0ffee"})
	h.types(api, 1, "These are frozen")
	h.works(api)
	c.done(api, "GET /x")
	h.rests(api)
	trees.ends.Push(domain.TreeResult{Branch: "refs/heads/csv-api", ID: trees.nth(t, 2).ID, Paths: []string{"e2e/export_test.go"}})
	eventually(t, func() bool { return c.task("api").State == domain.TaskStopped })
	c.must(domain.DropTask{Name: "api", From: 1})

	// floe sees which folder its agent is in, and that a task of the job worked there.
	h.host.notify(domain.PaneNotice{Pane: api, Kind: domain.NoticeAgent, Text: "codex", Agent: domain.AgentIdle, Branch: "csv-api", Path: "/src-worktrees/csv-api"})
	eventually(t, func() bool {
		return slices.ContainsFunc(c.must(domain.ListWindows{}).Windows, func(w domain.WindowInfo) bool {
			return w.Pane == api && w.Agent.Path.ForUser() == "/src-worktrees/csv-api"
		})
	})
	if fix := c.must(domain.GiveTask{Pane: api, Name: "fix", Prompt: "Mend it"}).Task; fix.Worktree != "csv-api" || fix.First != "c0ffee" || !fix.Unbased() {
		t.Fatalf("got %+v", fix)
	}
	trees.ends.Push(domain.TreeResult{Branch: "refs/heads/csv-api", ID: trees.nth(t, 3).ID, Head: "beef"})
	h.types(api, 2, `These are frozen, so leave them as they are: e2e/** (by the job "csv-export", which has a task in this worktree or had).`)
	h.works(api)
	c.done(api, "mended")
	if asked := trees.nth(t, 4); asked.Kind != domain.TreeChanges || asked.Commit != "beef" || asked.First != "c0ffee" || asked.Repo != "/src" {
		t.Fatalf("asked %+v", asked)
	}
}
