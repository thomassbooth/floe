package domain

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/thomassbooth/floe/internal/heard"
)

// reviewSpec has one task with a check, a reviewer, limits and 2 retries.
func reviewSpec() JobSpec {
	return JobSpec{Name: "x", Goal: "y", Frozen: []string{"e2e/**"}, Tasks: []TaskSpec{{Name: "api", Agent: []string{"worker"}, Prompt: "build it",
		Check: "go test", Worktree: "csv-api", Review: []string{"checker"}, Retry: Retry{Set: true, Times: 2}}}}
}

// playReview runs steps on the task of reviewSpec, keeps a simple count of its own of what a
// review comes to, and says where the task is otherwise, or "".
func playReview(t *testing.T, steps []jobStep) string {
	js := newJobsAt(t)
	js.applies(reviewSpec(), lead, true)
	commit, panes := 0, PaneID(100)
	tries, counted, dismissed, round, unanswered := 0, 0, 0, 0, false
	branch := "refs/heads/csv-api"
	for _, s := range steps {
		was := js.named("api")
		commits := fmt.Sprint("commit", commit)
		switch s.Kind {
		case "say":
			if was.State == TaskWaiting {
				js.Ground(was.ID, TreeResult{Head: "base", Branch: branch}, js.tick())
				js.Begin(was.ID, js.tick())
			}
			if s.N%6 == 0 {
				js.Finish(was.Agent.Pane, "api", TaskStuck, heard.Outside("no"), js.tick())
			} else if was.State != TaskChecking && was.State != TaskReviewing {
				commit += s.N % 3 / 2
				js.Finish(was.Agent.Pane, "api", TaskDone, heard.Outside("yes"), js.tick())
			}
		case "git":
			r := js.ToScope()
			if len(r) == 0 {
				continue
			}
			res := TreeResult{ID: r[0].ID, Head: commits, Branch: branch}
			if r[0].Kind != TreeScratch {
				if s.N%5 == 0 {
					res.Paths = []string{"e2e/a"}
					if !was.Failing {
						tries++
					}
				}
				if was.Failing {
					tries++ // of the check, which counts once floe looked at what it left
				}
				js.Scoped(res, js.tick())
				break
			}
			if res.Scratch = "/scratch"; s.N%9 == 0 {
				res.Err = "no"
			}
			js.Scratched(res, js.tick())
		case "check":
			c, _ := js.ToCheck()
			if len(c) == 0 {
				continue
			}
			end := CheckEnd{ID: c[0].ID, Ran: true, Run: ranFor(time.Second, 0)}
			if s.N%3 == 0 {
				end.Failure, end.Run = red, ranFor(time.Second, 1)
			}
			if was.State == TaskReviewing {
				if end.Failure.Failed() {
					tries, counted, unanswered, round = tries+1, counted+1, true, 0
				} else {
					dismissed, round = dismissed+1, round+1
				}
			}
			js.Checked(end, js.tick())
		case "open":
			if was.Round.Phase != ReviewOpening {
				continue
			}
			if s.N%2 == 0 && was.Finder.Pane != 0 {
				js.ReviewerKept(was.ID, js.tick())
			} else {
				panes++
				js.ReviewerOpened(was.ID, Party{Pane: panes, Name: heard.Outside("api review")}, js.tick())
			}
		case "verdict":
			v := Verdict{Pass: s.N%4 == 0, Problem: "p", Command: "c", Paths: []string{[]string{"api", "e2e/a"}[s.N%3/2]}}
			if was.State != TaskReviewing || was.Round.Phase != ReviewReading {
				if _, err := js.Review(was.Round.Reviewer.Pane, v, js.tick()); err == nil {
					return "a verdict was taken when none was asked for"
				}
				continue
			}
			js.Review(was.Round.Reviewer.Pane, v, js.tick())
			if v.Pass {
				unanswered = false
			} else if s.N%3 == 2 {
				dismissed, round = dismissed+1, round+1
			}
		case "close":
			js.Closed([]PaneID{was.Round.Reviewer.Pane, was.Finder.Pane}[s.N%2], js.tick())
		case "lost":
			js.ReviewerFailed(was.ID, "it is gone", s.N%2 == 0, js.tick())
		case "give":
			if was.State == TaskDone {
				continue // that would be another task of the same name, in a job of its own
			}
			if _, err := js.Give(Task{Name: "api", Prompt: "again", Agent: was.Agent}, lead, nil, js.tick()); err == nil {
				tries = 0
			}
		}
		now := js.named("api")
		if now.State != TaskReviewing {
			round = 0
		}
		switch rv := now.Reviews; {
		case now.Tries != tries:
			return fmt.Sprintf("%s: %d tries, and %d failed", s.Kind, now.Tries, tries)
		// One that stopped can still be done, if its agent says so.
		case now.State == TaskWorking && now.Tries > 2:
			return fmt.Sprintf("%s: it goes on after %d tries as %s", s.Kind, now.Tries, now.State)
		case rv.Counted != counted || len(rv.Findings) != min(counted, maxFindings) || rv.Dismissed != dismissed:
			return fmt.Sprintf("%s: %d counted, %d kept and %d did not, want %d and %d", s.Kind, rv.Counted, len(rv.Findings), rv.Dismissed, counted, dismissed)
		case round >= MaxDismissed:
			return fmt.Sprintf("%s: %d findings of one review did not count, and it goes on", s.Kind, round)
		case unanswered != (now.Reviews.Counted > 0 && rv.Unanswered()) && now.State != TaskDone && now.Past.Times == 0:
			return fmt.Sprintf("%s: whether a finding holds the task is %v, want %v", s.Kind, rv.Unanswered(), unanswered)
		case now.State == TaskDone && rv.Outcome != ReviewPassed && rv.Outcome != ReviewWaived && rv.Outcome != ReviewMissed:
			return fmt.Sprintf("%s: it is done with the review %v", s.Kind, rv.Outcome)
		}
		job, _ := js.Job(now.Job)
		if isProven := strings.Contains(proofText(job), "shown: task"); isProven && now.Reviews.Outcome != ReviewPassed {
			return "it is shown and nobody passed it:\n" + proofText(job)
		}
		if receipt := receiptText(job); strings.Count(receipt, "\n    finding ") != len(now.Reviews.Findings) || strings.Count(receipt, "\n      since: ") != len(now.Reviews.Findings) {
			return "the receipt has not every finding:\n" + receipt
		}
	}
	return ""
}

// However a review goes, a task is tried as often as things failed and no more than its retry
// allows, each finding is counted once and kept, the third of a review that does not count
// ends it, and no task is done or shown that its reviewer did not pass, unless it says so.
func TestPropertyAReviewIsCountedAsTheDocsSay(t *testing.T) {
	t.Parallel()
	kinds := []string{"say", "say", "git", "git", "git", "git", "git", "git", "check", "check", "check", "check", "open", "open", "verdict", "verdict", "verdict", "verdict", "verdict", "verdict", "close", "lost", "give"}
	for seed := range uint64(1000) {
		r := rand.New(rand.NewPCG(seed, 10))
		steps := make([]jobStep, r.IntN(120))
		for i := range steps {
			steps[i] = jobStep{kinds[r.IntN(len(kinds))], r.IntN(1 << 20)}
		}
		if playReview(t, steps) == "" {
			continue
		}
		for i := 0; i < len(steps); {
			if less := slices.Delete(slices.Clone(steps), i, i+1); playReview(t, less) != "" {
				steps, i = less, 0
			} else {
				i++
			}
		}
		t.Fatalf("seed %d: %+v: %s", seed, steps, playReview(t, steps))
	}
}

// Whatever a question or an agent is like, floe never plans to look again at a time that has
// come already, which it would do over and over, and what it decides of a question stays so
// if nothing changes.
func TestPropertyFloeLooksAgainOnlyLater(t *testing.T) {
	t.Parallel()
	looks := 0
	for seed := range uint64(20000) {
		r := rand.New(rand.NewPCG(seed, 11))
		now := taskT0.Add(24 * time.Hour)
		yes := func() bool { return r.IntN(2) == 0 }
		at := func() time.Time {
			if r.IntN(4) == 0 {
				return time.Time{}
			}
			near := []time.Duration{0, QuestionGrace, TaskGrace, InterruptedGrace, questionPatience, MaxReviewTime}[r.IntN(6)]
			return now.Add(-near + time.Duration(r.IntN(3)-1))
		}
		state := func() AgentState {
			return []AgentState{AgentNone, AgentIdle, AgentWorking, AgentBlocked, AgentQuiet}[r.IntN(5)]
		}
		ask := AskView{Unsure: r.IntN(8) == 0, Since: at(), UnreadSince: at(),
			Was:    Standing{Of: AskedOf(r.IntN(4)), Late: r.IntN(4) == 0, Called: yes(), Hushed: yes()},
			Leader: LeaderView{Closed: r.IntN(8) == 0, State: state(), AbsentSince: at(), Failed: r.IntN(4) == 0},
			Told:   ToldView{Times: r.IntN(3), Another: r.IntN(4) == 0, Began: yes(), StartBy: at(), Rested: yes()}}
		got := ask.Decide(now)
		if !got.LookAt.IsZero() && !got.LookAt.After(now) {
			t.Fatalf("seed %d: %+v\nlooks again at %v, and it is %v", seed, ask, got.LookAt, now)
		}
		ask.Was = got.Standing
		if again := ask.Decide(now); again.Standing != got.Standing {
			t.Fatalf("seed %d: %+v\nis decided as %+v, and then as %+v", seed, ask, got.Standing, again.Standing)
		}

		js := newJobsAt(t)
		job := js.applies(reviewSpec(), lead, true)
		js.restored = at()
		task := js.at(job.Tasks[0].ID)
		task.State, task.Recovery, task.AgentSeen, task.AgentStarted = []TaskState{TaskWaiting, TaskWorking, TaskStuck, TaskReviewing}[r.IntN(4)], Recovery(r.IntN(7)), yes(), at()
		task.Untold, task.Reminded, task.RetryAt, task.Revivals = yes(), yes(), at(), r.IntN(5)
		if yes() {
			task.RetryAt = time.Time{}
		}
		task.Round = ReviewRound{Phase: ReviewReading, Since: at(), Told: yes(), Reminded: yes()}
		a := AgentView{State: state(), AbsentSince: at(), Exited: yes(), Since: at(), TypedAt: at(), Typing: r.IntN(4) == 0, Open: yes(), OpenFrom: at(), Drafted: r.IntN(4) == 0,
			Waits: yes(), Rested: yes(), Return: Return(r.IntN(3)), Turn: TurnView{Heeds: yes(), Failed: r.IntN(4) == 0, Interrupted: yes(), SinceFailure: SinceFailure(r.IntN(4))}}
		for _, m := range []Matter{{Worker, 10, task.ID}, {StuckWorker, 10, task.ID}, {Reviewer, 11, task.ID}, {NextWorker, task.Agent.Pane, 0}, {Leader, 1, 0}, {LostLeader, 1, 0}} {
			for _, act := range js.Decide(m, a, now) {
				if act.Kind != ActLook {
					continue
				}
				if looks++; !act.At.After(now) {
					t.Fatalf("seed %d: %+v of %+v\nlooks again at %v, and it is %v", seed, m, a, act.At, now)
				}
			}
		}
	}
	if looks < 1000 {
		t.Errorf("it looked again only %d times", looks)
	}
}
