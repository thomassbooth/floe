package domain

import (
	"fmt"
	"math/rand/v2"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/thomassbooth/floe/internal/heard"
)

// jobStep is one thing that happens to a job. N picks what it is about when it runs, so that
// any step can be left out and the rest still makes sense.
type jobStep struct {
	Kind string
	N    int
}

// heldTo is what only the user can change of a job.
func heldTo(j Job) string {
	var specs []CriterionSpec
	for _, c := range j.Criteria {
		specs = append(specs, c.CriterionSpec)
	}
	return fmt.Sprintf("%+v %q %q %+v", specs, j.Frozen, j.Decisions, j.Authors)
}

// fileOf is a job file: which of the tasks a to d it has, in what words, and what it holds
// the job to, all told from n.
func fileOf(n int) JobSpec {
	pick := func(of int) int { k := n % of; n /= of; return k }
	spec := JobSpec{Name: "x", Goal: []string{"goal", "other goal\n"}[pick(8)/7], Leader: []string{"checker"}}
	switch pick(4) {
	case 0:
		spec.Check = "make test"
	case 1:
		spec.Criteria = []CriterionSpec{{Name: "a", Says: " holds "}, {Name: "b", Check: "true"}}
	case 2:
		spec.Criteria = []CriterionSpec{{Name: "a", Says: "holds"}}
	}
	spec.Frozen = [][]string{nil, {"e2e/**"}, {"docs"}}[pick(3)]
	spec.Decisions = [][]string{nil, {"in UTC\n"}, {"in UTC", "no Excel"}}[pick(3)]
	has := pick(16)
	for i, name := range []string{"a", "b", "c", "d"} {
		if has&(1<<i) == 0 {
			continue
		}
		t := TaskSpec{Name: name, Agent: []string{"worker"}, Worktree: "w-" + name, Prompt: []string{"do " + name + "\n", "do more"}[pick(5)/4]}
		if i > 0 && has&(1<<(i-1)) != 0 && pick(2) == 0 {
			t.After = []string{string(rune('a' + i - 1))}
		}
		if pick(3) == 0 {
			t.Check = "go test"
		}
		spec.Tasks = append(spec.Tasks, t)
	}
	return spec
}

// playJob runs steps and says which rule the last one broke, or "".
func playJob(t *testing.T, steps []jobStep) string {
	js := newJobsAt(t)
	js.applies(fileOf(steps[0].N), Party{}, false)
	most := Cost{}
	for _, s := range steps[1:] {
		j := js.Jobs.named("x")
		if j == nil {
			return ""
		}
		before, was := js.List(), j.copy()
		leader := j.Leader
		by := []Party{leader, {}}[s.N%2]
		var task Task
		if len(was.Tasks) > 0 {
			task = was.Tasks[s.N%len(was.Tasks)]
		}
		var err error
		switch s.Kind {
		case "apply":
			spec := fileOf(s.N / 2)
			if _, err = js.apply(spec, by, false); err != nil {
				break
			}
			now, _ := js.Job(was.ID)
			for _, who := range []Party{leader, {}} {
				plan, err := js.Plan(spec, who, false)
				if by.IsUser() || !who.IsUser() {
					if err != nil {
						return fmt.Sprintf("a file that was applied is refused when it is applied again: %v", err)
					}
					if plan.Recheck = false; plan.Changes() {
						return fmt.Sprintf("a file that was applied changes something when it is applied again: %+v", plan)
					}
				}
			}
			for _, old := range was.Tasks {
				i := slices.IndexFunc(now.Tasks, func(t Task) bool { return t.ID == old.ID })
				if i < 0 || !old.changeable() && !reflect.DeepEqual(now.Tasks[i], old) {
					return fmt.Sprintf("the file changed the task %q, which was %s", old.Name, old.State)
				}
			}
			if by.IsUser() {
				_, has, differs := now.held(spec)
				if differs != [3]bool{} || has[0] && now.Authors.Criteria != ByUser || has[1] && now.Authors.Frozen != ByUser || has[2] && now.Authors.Decisions != ByUser {
					return "the job is not held to what the user applied"
				}
			}
		case "drop":
			if task.ID == 0 {
				continue
			}
			_, err = js.Drop(task.Name, by)
		case "drop job":
			if _, err = js.DropJob("x", by); err == nil && !by.IsUser() && was.Guarded() {
				return "an agent dropped a job that is guarded"
			}
		case "give":
			if task.ID == 0 {
				continue
			}
			agent := []Party{task.Agent, css}[s.N/2%2]
			if agent.Pane == 0 {
				agent = css
			}
			_, err = js.Give(Task{Name: task.Name, Prompt: []string{task.Prompt, "in other words"}[s.N/4%2], Agent: agent, Dir: "/src"}, leader, nil, js.tick())
		case "begin":
			if next, ok := js.Next(task.Agent.Pane); ok {
				if next.Unbased() {
					js.Ground(next.ID, TreeResult{Head: "c0ffee", Branch: "refs/heads/" + next.Worktree}, js.tick())
				}
				js.Begin(next.ID, js.tick())
			}
		case "say":
			if task.State == TaskWorking {
				js.Finish(task.Agent.Pane, task.Name, []TaskState{TaskDone, TaskStuck}[s.N/3%2], heard.Outside("so"), js.tick())
			}
		case "look":
			if r := js.ToScope(); len(r) > 0 {
				js.Scoped(TreeResult{ID: r[0].ID, Head: "beef", Branch: "refs/heads/" + task.Worktree, Paths: [][]string{nil, {"e2e/a"}}[s.N/3%4/3]}, js.tick())
			}
		case "check":
			if c, _ := js.ToCheck(); len(c) > 0 {
				js.Checked(CheckEnd{ID: c[0].ID, Ran: true, Failure: []CheckFailure{{}, red}[s.N%2]}, js.tick())
			}
		case "stop":
			js.Stop(task.ID, "why", js.tick())
		}
		if err != nil {
			if after := js.List(); !reflect.DeepEqual(before, after) {
				return fmt.Sprintf("%s was refused with %q, and changed something:\n%+v\n%+v", s.Kind, err, before, after)
			}
			continue
		}
		now, ok := js.Job(was.ID)
		if !ok {
			return ""
		}
		if heldTo(now) != heldTo(was) && (s.Kind != "apply" || !by.IsUser()) {
			return fmt.Sprintf("%s changed what the job is held to:\n%s\n%s", s.Kind, heldTo(was), heldTo(now))
		}
		cost := now.Cost(js.now)
		if most.Planned > 0 && cost.Planned != most.Planned || cost.Agents < most.Agents || cost.Regiven < most.Regiven || cost.Tasks+cost.Dropped < most.Tasks+most.Dropped {
			return fmt.Sprintf("%s took something out of the count: %+v, then %+v", s.Kind, most, cost)
		}
		most = cost
	}
	return ""
}

// Whatever is done to a job, no agent changes what it is held to or drops it if the user set
// that, what is refused changes nothing, a file that was applied changes nothing when it is
// applied again, no file changes a task that has begun, and nothing leaves the count of what
// the job has taken.
func TestPropertyStepsOfAJobKeepWhatTheDocsPromise(t *testing.T) {
	t.Parallel()
	kinds := []string{"apply", "apply", "apply", "drop", "drop job", "give", "give", "begin", "begin", "begin", "say", "say", "say", "look", "look", "check", "check", "stop"}
	for seed := range uint64(1500) {
		r := rand.New(rand.NewPCG(seed, 9))
		steps := []jobStep{{"apply", r.IntN(1 << 20)}}
		for range r.IntN(30) {
			steps = append(steps, jobStep{kinds[r.IntN(len(kinds))], r.IntN(1 << 20)})
		}
		if playJob(t, steps) == "" {
			continue
		}
		for i := 1; i < len(steps); {
			if less := slices.Delete(slices.Clone(steps), i, i+1); playJob(t, less) != "" {
				steps, i = less, 1
			} else {
				i++
			}
		}
		var files strings.Builder
		for _, s := range steps {
			if s.Kind == "apply" {
				fmt.Fprintf(&files, "%+v\n%+v\n", fileOf(s.N), fileOf(s.N/2))
			}
		}
		t.Fatalf("seed %d: %+v: %s\nfiles:\n%s", seed, steps, playJob(t, steps), files.String())
	}
}

// After each further turn in a row that fails floe waits 30 seconds, then twice as long, up
// to 30 minutes, with up to a fifth more, and for a limit until five to six minutes after
// it resets if that is later.
func TestPropertyTheWaitAfterAFailedTurnIsAsTheDocsSay(t *testing.T) {
	t.Parallel()
	for row := 1; row < 100; row++ {
		wait := time.Duration(firstRetryWait)
		for range row - 1 {
			wait = min(2*wait, maxRetryWait)
		}
		for _, roll := range []float64{0, 0.3, 0.999, 1} {
			passes := TurnFailure{Kind: FailurePassing, At: taskT0}
			got := passes.retryAt(row, roll).Sub(taskT0)
			if got < wait || got > wait+wait/5 {
				t.Fatalf("after %d it waits %v, want %v and up to a fifth more", row, got, wait)
			}
			for _, resets := range []time.Duration{0, time.Minute, time.Hour, maxLimitWait} {
				limited := TurnFailure{Kind: FailureLimited, At: taskT0, Resets: taskT0.Add(resets)}
				at := limited.retryAt(row, roll)
				if at.Before(limited.Resets.Add(limitGrace)) || at.After(taskT0.Add(got)) && at.After(limited.Resets.Add(limitGrace+limitSpread)) || at.Before(taskT0.Add(got)) {
					t.Fatalf("after %d and a limit of %v it goes on at %v", row, resets, at.Sub(taskT0))
				}
			}
		}
	}
}
