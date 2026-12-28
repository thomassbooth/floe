package domain

import (
	"errors"
	"fmt"
	"path"
	"slices"
	"strings"
	"time"
)

const (
	// MaxReviewTime is how long a reviewer has to end its review, from when it was opened.
	MaxReviewTime = time.Hour
	// ReviewerOpenGrace is how long floe has to open the window of a reviewer, from when
	// the review began: it cannot while nobody has ever shown the session.
	ReviewerOpenGrace = 2 * time.Minute / retryHaste
	// maxReviewers is how many reviewers floe opens for one review, if the first is lost.
	maxReviewers = 2
	// MaxDismissed is how many findings that do not count a reviewer can hand in for one
	// review. With the last of them the task passes.
	MaxDismissed = 3
	// maxFindings bounds the findings that are kept of a task, and maxReviewPaths the paths
	// that a reviewer is told of.
	maxFindings    = 20
	maxReviewPaths = 200
	// maxProblem bounds the line that says what a finding is about.
	maxProblem = 500
	// maxNamed bounds the paths that a finding can name.
	maxNamed = 20
)

// ReviewPhase is how far the review of a task is.
type ReviewPhase int

const (
	// ReviewNone is no review.
	ReviewNone ReviewPhase = iota
	// ReviewPreparing is while floe makes the checkout that the reviewer works in.
	ReviewPreparing
	// ReviewOpening is while the reviewer's window is to be opened there.
	ReviewOpening
	// ReviewReading is while the reviewer is at it.
	ReviewReading
	// ReviewProving is while floe makes a clean checkout for the command of a finding.
	ReviewProving
	// ReviewRunning is while that command runs.
	ReviewRunning
)

// ReviewRound is the review of a task that goes on, of the commit that its branch is at.
// The zero ReviewRound is none.
type ReviewRound struct {
	Phase ReviewPhase
	// Commit is what is reviewed. Paths are those that differ in it from the commit that
	// the task began from, and More how many others there are. Paths are never changed in
	// place, as copies of a task share them.
	Commit string
	Paths  []string
	More   int
	// Scratch is the folder of the checkout that the reviewer works in, and Proof that of
	// the one in which the command of Finding runs. Both are floe's own.
	Scratch, Proof string
	// Reviewer is the window of the agent that reviews, whose Pane is 0 once it closed.
	Reviewer Party
	// Opened counts the reviewers that were opened, and Since is when the last was.
	Opened int
	Since  time.Time
	// Told is set once the reviewer was typed what to review, and Reminded once it was
	// told that it has yet to end.
	Told, Reminded bool
	// Finding is what the reviewer handed in, while floe finds out whether it counts.
	Finding Finding
	// Dismissed counts the findings of this review that did not count, and Unheard is why
	// the last of them did not, until the reviewer was told.
	Dismissed int
	Unheard   string
	// Again is set for a review by the reviewer whose finding counted before, in its
	// window: it is told what is new, and where the checkout of the new commit is.
	Again bool
}

// Finding is a problem that a reviewer says the work has, with the command that is to show it.
type Finding struct {
	// Problem is what is wrong, in a line of the reviewer's.
	Problem string
	// Command is a shell command that fails if the problem is there.
	Command string
	// Commit is the one that was reviewed.
	Commit string
	// Run is how the command went when floe ran it, and Output the end of what it printed.
	Run    CheckRun
	Output string
	// Paths are what the reviewer says the task's agent would have to change to put the
	// problem right. floe goes by its word for them.
	Paths []string
	// By is the reviewer that handed it in. Its Pane is not kept when floe restarts.
	By Party
	// Fate is what became of it.
	Fate Fate
}

// Settling is how a finding that counted was settled.
type Settling int

const (
	// Unsettled is one that no review of the task has ended since.
	Unsettled Settling = iota
	// PassedLater is one after which a reviewer passed a later commit.
	PassedLater
	// PassedAsItWas is one after which a reviewer passed the commit that it was found in.
	PassedAsItWas
	// NeverPassed is one whose task was done without any reviewer passing it.
	NeverPassed
)

// Fate is what became of a finding that counted, as far as floe's own records say.
type Fate struct {
	How Settling
	// Commit is the one that the task was done at, and At when.
	Commit string
	At     time.Time
	// Same is set if the reviewer that handed the finding in is the one that passed.
	Same bool
	// Regiven counts how often the task was given again under its name before that, and
	// ByUser is set if the user last did so, and not the task's leader.
	Regiven int
	ByUser  bool
	// Stuck is set if the task's agent said that it was stuck before that.
	Stuck bool
}

// Refusal is a finding that floe refused, as it named a path that the task may not change.
type Refusal struct {
	Problem string
	// Paths are those that it named and the task may not change, each with why.
	Paths  []string
	Commit string
	At     time.Time
}

// ReviewOutcome is how a review of a task ended.
type ReviewOutcome int

const (
	// ReviewOpen is none that has ended.
	ReviewOpen ReviewOutcome = iota
	// ReviewPassed is one whose reviewer passed the task.
	ReviewPassed
	// ReviewFound is one with a finding that counted, so that the task went back.
	ReviewFound
	// ReviewWaived is one that the task passed as none of the findings counted.
	ReviewWaived
	// ReviewMissed is one that did not come about, so that the task is done unreviewed.
	ReviewMissed
)

// Reviews is what floe keeps of the reviews of a task.
type Reviews struct {
	// Rounds counts the reviews for which a reviewer was opened.
	Rounds int
	// Outcome is how the last ended, At when, Commit what it was of, and Why the reason
	// that it did not come about, for ReviewMissed.
	Outcome ReviewOutcome
	At      time.Time
	Commit  string
	Why     string
	// Counted and Dismissed count the findings that counted and those that did not, those
	// that floe refused included.
	Counted, Dismissed int
	// Findings are the last of those that counted, oldest first. They are never changed
	// in place.
	Findings []Finding
	// Refused counts the findings that floe refused, and Refusals are the last of them,
	// oldest first. They are never changed in place either.
	Refused  int
	Refusals []Refusal
}

// Awaiting reports whether the task's agent says that it is done, and floe has yet to
// bear that out: by what it changed, its check or its review.
func (t Task) Awaiting() bool { return t.State.Awaiting() }

// Awaiting reports whether it is a state in which floe looks at a task that its agent
// says is done.
func (s TaskState) Awaiting() bool { return s == TaskChecking || s == TaskReviewing }

// reviewed reports whether an agent is to review the task before it is done.
func (t Task) reviewed() bool { return len(t.ReviewArgs) > 0 && t.Dir != "" }

// passed takes a task on whose check has passed, if it has one, and that changed nothing
// which it may not: it is done, or its review begins.
func (js *Jobs) passed(t *Task, now time.Time) {
	report := t.Report
	if !t.reviewed() {
		t.to(TaskDone, report, now)
		t.Failure = CheckFailure{}
		return
	}
	began := t.ReviewBegan
	if began.IsZero() {
		began = now
	}
	t.to(TaskReviewing, report, now)
	t.Failure, t.Committed, t.ReviewBegan = CheckFailure{}, true, began
	t.Round = ReviewRound{Phase: ReviewPreparing}
	t.CheckID = js.newCheck()
}

// scratchRequests returns what git has to be doing now for the reviews: a checkout for
// each reviewer that is to be opened, and for each finding whose command is to run.
func (js *Jobs) scratchRequests() []TreeRequest {
	var out []TreeRequest
	for _, t := range js.tasks {
		if t.State != TaskReviewing {
			continue
		}
		switch t.Round.Phase {
		case ReviewPreparing:
			out = append(out, TreeRequest{ID: t.CheckID, Kind: TreeScratch, Dir: t.Dir, Repo: js.repo(t), Since: t.Base})
		case ReviewProving:
			out = append(out, TreeRequest{ID: t.CheckID, Kind: TreeScratch, Dir: t.Dir, Repo: js.repo(t), Commit: t.Round.Commit})
		}
	}
	return out
}

// Scratches returns the folders of the checkouts that reviews still need. Any other
// that floe made is to go.
func (js *Jobs) Scratches() map[string]bool {
	out := make(map[string]bool)
	for _, t := range js.tasks {
		// The reviewer that waits for what comes of its finding still sits in its folder.
		if t.Finder.Pane != 0 {
			for _, dir := range []string{t.FinderDir, t.FinderLast} {
				if dir != "" {
					out[dir] = true
				}
			}
		}
		if t.State != TaskReviewing {
			continue
		}
		for _, dir := range []string{t.Round.Scratch, t.Round.Proof} {
			if dir != "" {
				out[dir] = true
			}
		}
	}
	return out
}

// Reviewers returns the panes of the reviewers whose reviews go on, and of those that
// wait to confirm a finding of theirs that counted: such a one stays until its task is
// done or dropped. The window of any other that floe opened is to close.
func (js *Jobs) Reviewers() map[PaneID]bool {
	out := make(map[PaneID]bool)
	for _, t := range js.tasks {
		if t.State == TaskReviewing && t.Round.Reviewer.Pane != 0 {
			out[t.Round.Reviewer.Pane] = true
		}
		if t.Finder.Pane != 0 {
			out[t.Finder.Pane] = true
		}
	}
	return out
}

const uncommitted = "as work in its worktree is not committed"

// maxLeft bounds the paths that floe keeps of what a check left in no commit.
const maxLeft = 1000

// looked takes what git says is in no commit in the worktree of a task with a reviewer,
// and returns the paths that the agent has to commit before anyone reviews its work.
// Only what is there before the task's check ran is the agent's: what floe finds after
// it is what the check left, such as a report of its tests or a file that it formats,
// and is kept so that it is not held against the agent the next time either.
func (t *Task) looked(r TreeResult) []string {
	if !t.reviewed() || r.Err != "" || treeBranch(r.Branch) != t.Worktree {
		return nil
	}
	if t.Checked {
		t.Left, t.LeftMore = slices.Clone(r.Uncommitted), 0
		if more := len(t.Left) - maxLeft; more > 0 {
			t.Left, t.LeftMore = t.Left[:maxLeft], more
		}
		return nil
	}
	// After a restart floe looks again, and the check may have run before it.
	if t.Committed || t.LeftMore > 0 {
		return nil
	}
	var loose []string
	for _, p := range r.Uncommitted {
		if !slices.Contains(t.Left, p) {
			loose = append(loose, p)
		}
	}
	t.Committed = len(loose) == 0
	return loose
}

// CheckLeft is how many paths the task's check left in its worktree that are in no
// commit, so that no reviewer saw them, when floe last looked after it.
func (t Task) CheckLeft() int { return len(t.Left) + t.LeftMore }

// CheckLeftText says that in a line, or "" if there are none or nobody reviews the task.
func (t Task) CheckLeftText() string {
	n := t.CheckLeft()
	if n == 0 || len(t.Review) == 0 {
		return ""
	}
	return fmt.Sprintf("its check left %s in its worktree that %s in no commit, which no reviewer sees", plural(n, "1 path", fmt.Sprintf("%d paths", n)), plural(n, "is", "are"))
}

// Scratched takes the checkout that git made for a review, and reports false if that
// does not count any more, as Checked does: the folder is then to go.
func (js *Jobs) Scratched(r TreeResult, now time.Time) bool {
	i := slices.IndexFunc(js.tasks, func(t Task) bool {
		return t.State == TaskReviewing && t.CheckID == r.ID && (t.Round.Phase == ReviewPreparing || t.Round.Phase == ReviewProving)
	})
	if r.ID == 0 || i < 0 {
		return false
	}
	t := &js.tasks[i]
	switch {
	case t.Round.Phase == ReviewProving && (r.Err != "" || r.Scratch == ""):
		js.unreviewed(t, "floe could not make a clean checkout to run a finding's command in: "+r.Err, now)
	case t.Round.Phase == ReviewProving:
		t.Round.Proof, t.Round.Phase, t.CheckID = r.Scratch, ReviewRunning, js.newCheck()
		return true
	case r.Err != "":
		js.unreviewed(t, "floe could not make a checkout of its branch for a reviewer: "+r.Err, now)
	// What is merged is the branch, so that is what a reviewer has to see.
	case treeBranch(r.Branch) != t.Worktree:
		js.failed(t, CheckFailure{Scope: true, How: offBranch, Output: fmt.Sprintf("the branch %s is not checked out there, but %s", t.Worktree, checkedOut(r.Branch))}.clean(), now)
	case r.Scratch == "":
		js.unreviewed(t, "floe could not make a checkout of its branch for a reviewer", now)
	default:
		if t.Round.Opened == 0 {
			t.Reviews.Rounds++
		}
		t.Round.Commit, t.Round.Scratch, t.Round.Phase, t.CheckID = r.Head, r.Scratch, ReviewOpening, 0
		t.Round.Paths, t.Round.More = r.Changed, 0
		if more := len(r.Changed) - maxReviewPaths; more > 0 {
			t.Round.Paths, t.Round.More = slices.Clone(r.Changed[:maxReviewPaths]), more
		}
		return true
	}
	// The folder is of no use any more, which Scratches says by not naming it.
	return true
}

// unreviewed has a task be done though no reviewer said anything of it that counts.
// The task must not wait for good on a reviewer that floe cannot get to answer, and
// what is kept says that nobody reviewed it.
func (js *Jobs) unreviewed(t *Task, why string, now time.Time) {
	t.Reviews.Outcome, t.Reviews.Commit, t.Reviews.Why = ReviewMissed, t.Round.Commit, CleanAgentText(why, maxProblem)
	t.Reviews.At = now
	t.reviewOver(now)
}

// reviewOver has a task be done whose review ended, at the commit that was reviewed.
// What became of the findings that counted before is settled by that, and the reviewer
// that waited to confirm one has nothing left to wait for.
func (t *Task) reviewOver(now time.Time) {
	commit, by := t.Round.Commit, t.Round.Reviewer
	t.Reviews.Findings = slices.Clone(t.Reviews.Findings)
	for i := range t.Reviews.Findings {
		f := &t.Reviews.Findings[i]
		if f.Fate.How != Unsettled {
			continue
		}
		f.Fate.Commit, f.Fate.At = commit, now
		switch {
		case t.Reviews.Outcome != ReviewPassed:
			f.Fate.How = NeverPassed
		case commit == f.Commit:
			f.Fate.How = PassedAsItWas
		default:
			f.Fate.How = PassedLater
		}
		f.Fate.Same = t.Reviews.Outcome == ReviewPassed && by.Pane != 0 && by.Pane == f.By.Pane
	}
	t.to(TaskDone, t.Report, now)
	t.Tip = commit
	t.noFinder()
}

// noFinder says that no reviewer waits any more to confirm a finding of the task.
func (t *Task) noFinder() {
	t.Finder, t.FinderDir, t.FinderLast, t.FinderRead = Party{}, "", "", ""
}

// unsettled has what happened to a task be noted with each of its findings that counted
// and that no review has settled since.
func (rv *Reviews) unsettled(note func(*Fate)) {
	rv.Findings = slices.Clone(rv.Findings)
	for i := range rv.Findings {
		if rv.Findings[i].Fate.How == Unsettled {
			note(&rv.Findings[i].Fate)
		}
	}
}

// reviewerLost opens another reviewer in place of one that is gone or said nothing, in a
// checkout that nobody wrote to, or gives the review up after the last.
func (js *Jobs) reviewerLost(t *Task, why string, now time.Time) {
	if t.Round.Opened >= maxReviewers {
		js.unreviewed(t, why, now)
		return
	}
	// Nothing is to come of the one that was to confirm its finding either.
	if t.Round.Again {
		t.noFinder()
	}
	t.Round = ReviewRound{Phase: ReviewPreparing, Opened: t.Round.Opened, Dismissed: t.Round.Dismissed}
	t.CheckID = js.newCheck()
}

// ReviewerOpened says that a window was opened for the agent that is to review a task.
func (js *Jobs) ReviewerOpened(id TaskID, reviewer Party, now time.Time) {
	if t := js.at(id); t != nil && t.State == TaskReviewing && t.Round.Phase == ReviewOpening {
		t.Round.Phase, t.Round.Reviewer, t.Round.Since = ReviewReading, reviewer, now
		t.Round.Opened++
		if i := slices.IndexFunc(js.jobs, func(j Job) bool { return j.ID == t.Job }); i >= 0 {
			js.jobs[i].seat(reviewer)
		}
	}
}

// ReviewerKept says that the reviewer whose finding counted before reviews the task
// again, in its window, and reports whether it does: it has to be waiting still.
func (js *Jobs) ReviewerKept(id TaskID, now time.Time) bool {
	t := js.at(id)
	if t == nil || t.State != TaskReviewing || t.Round.Phase != ReviewOpening || t.Finder.Pane == 0 {
		return false
	}
	t.Round.Phase, t.Round.Reviewer, t.Round.Since, t.Round.Again = ReviewReading, t.Finder, now, true
	t.Round.Opened++
	return true
}

// ReviewerGone says that nothing is to come of the reviewer that waited to confirm a
// finding of a task, as no agent runs in its window any more.
func (js *Jobs) ReviewerGone(id TaskID) {
	if t := js.at(id); t != nil && (t.State != TaskReviewing || t.Round.Reviewer.Pane != t.Finder.Pane) {
		t.noFinder()
	}
}

// ReviewerTold says that the reviewer of a task was typed what round has it yet to hear:
// what to review, or that its last finding did not count.
func (js *Jobs) ReviewerTold(id TaskID, round ReviewRound) {
	t := js.at(id)
	if t == nil || t.State != TaskReviewing || t.Round.Reviewer.Pane != round.Reviewer.Pane || t.Round.Dismissed != round.Dismissed {
		return
	}
	if !t.Round.Told {
		t.Round.Told = true
		return
	}
	t.Round.Unheard = ""
}

// ReviewerReminded says that the reviewer of a task was told that it has yet to end.
func (js *Jobs) ReviewerReminded(id TaskID) {
	if t := js.at(id); t != nil && t.State == TaskReviewing {
		t.Round.Reminded = true
	}
}

// ReviewerFailed says that nothing is to come of the reviewer of a task, and why. With
// again another is opened in its place, unless that was the last.
func (js *Jobs) ReviewerFailed(id TaskID, why string, again bool, now time.Time) {
	t := js.at(id)
	if t == nil || t.State != TaskReviewing || t.Round.Phase != ReviewOpening && t.Round.Phase != ReviewReading {
		return
	}
	if again {
		js.reviewerLost(t, why, now)
		return
	}
	js.unreviewed(t, why, now)
}

// ReviewOverdue reports whether the reviewer of a task has had all the time there is.
func (t Task) ReviewOverdue(now time.Time) bool {
	return t.State == TaskReviewing && t.Round.Phase == ReviewReading && !now.Before(t.ReviewEnds())
}

// ReviewerDue is when the window of the reviewer of a task has to be open, counted from
// when its review began: a task must not wait for one for good while nobody looks at floe.
func (t Task) ReviewerDue() time.Time { return t.ReviewBegan.Add(ReviewerOpenGrace) }

// ReviewEnds is when the reviewer of a task has to have ended.
func (t Task) ReviewEnds() time.Time { return t.Round.Since.Add(MaxReviewTime) }

// Verdict is what a reviewer says of a task: that it passes, or what is wrong with it
// and the shell command that shows so.
type Verdict struct {
	Pass             bool
	Problem, Command string
	// Paths are what the task's agent would have to change to put the problem right.
	Paths []string
}

// namedPaths are the paths that a finding names as floe compares them with what a task
// may change: from the root of the checkout and with slashes, each once.
func namedPaths(paths []string) ([]string, error) {
	var out []string
	for _, p := range paths {
		p = strings.TrimSuffix(strings.TrimPrefix(strings.TrimSpace(p), "./"), "/")
		switch {
		case p == "":
			return nil, errors.New("--path is empty: name a path from the root of the checkout, such as api/export.go")
		case len(p) > maxGlob || strings.ContainsFunc(p, hidden) || strings.ContainsAny(p, "\n\t"):
			return nil, errors.New("a path that the finding names is too long or has characters that do not show: name it from the root of the checkout, such as api/export.go")
		case path.IsAbs(p) || strings.Contains(p, `\`) || path.Clean(p) != p || p == ".." || strings.HasPrefix(p, "../"):
			return nil, fmt.Errorf("%q is no path from the root of the checkout: name it as git does, such as api/export.go", p)
		case !slices.Contains(out, p):
			out = append(out, p)
		}
	}
	if len(out) > maxNamed {
		return nil, fmt.Errorf("the finding names %d paths: name %d at most, with a folder for all in it", len(out), maxNamed)
	}
	return out, nil
}

// againstLimits says which of the paths that a finding names the task's agent may not
// change, each on a line with why, or nothing if it may change them all.
func (s Scope) againstLimits(paths []string) []string {
	lines, _ := s.breach(paths, nil, nil)
	return lines
}

// Review takes the verdict of the reviewer in a pane. A finding has yet to count: floe
// runs its command first.
func (js *Jobs) Review(pane PaneID, v Verdict, now time.Time) (Task, error) {
	i := slices.IndexFunc(js.tasks, func(t Task) bool {
		return pane != 0 && t.State == TaskReviewing && t.Round.Reviewer.Pane == pane
	})
	if i < 0 {
		return Task{}, errors.New("this window reviews no task: floe task pass and floe task fail are for the agent that floe opened to review one")
	}
	t := &js.tasks[i]
	if t.Round.Phase != ReviewReading {
		return Task{}, errors.New("floe is still finding out whether the finding that you handed in counts: end your turn, and floe tells you here if it does not")
	}
	if v.Pass {
		t.Reviews.Outcome, t.Reviews.Commit, t.Reviews.Why = ReviewPassed, t.Round.Commit, ""
		t.Reviews.At = now
		t.reviewOver(now)
		return *t, nil
	}
	problem, command := CleanAgentText(v.Problem, maxProblem), strings.TrimSpace(v.Command)
	switch {
	case problem == "":
		return Task{}, errors.New("say in a line what the problem is")
	case command == "":
		return Task{}, errors.New("a finding counts only with a shell command that shows the problem by failing: give one")
	}
	if text := textMistake("the command", command, true); text != "" {
		return Task{}, errors.New(text)
	}
	paths, err := namedPaths(v.Paths)
	if err != nil {
		return Task{}, err
	}
	scope := js.Scope(*t)
	if scope.Limits() && len(paths) == 0 {
		return Task{}, errors.New("name with --path each path that the task's agent would have to change to put this right, as the task is limited in what it may change:\n" + scope.limits() + "floe refuses a finding that names a path which the agent may not change, and goes by your word for the rest. This one was not handed in")
	}
	if against := scope.againstLimits(paths); len(against) > 0 {
		return *t, js.refused(t, problem, against, now)
	}
	t.Round.Finding = Finding{Problem: problem, Command: command, Commit: t.Round.Commit, Paths: paths, By: t.Round.Reviewer}
	t.Round.Phase, t.Round.Unheard, t.CheckID = ReviewProving, "", js.newCheck()
	return *t, nil
}

// refused keeps a finding that names what the task's agent may not change as one that
// does not count, and says why: the agent could not put it right. Its command is not run,
// the agent hears nothing of it and it takes none of the task's tries.
func (js *Jobs) refused(t *Task, problem string, against []string, now time.Time) error {
	t.Reviews.Dismissed++
	t.Reviews.Refused++
	t.Reviews.Refusals = append(slices.Clone(t.Reviews.Refusals), Refusal{Problem: problem, Paths: against, Commit: t.Round.Commit, At: now})
	if over := len(t.Reviews.Refusals) - maxFindings; over > 0 {
		t.Reviews.Refusals = t.Reviews.Refusals[over:]
	}
	t.Round.Dismissed++
	t.Round.Reminded = false
	why := fmt.Sprintf("this finding does not count, and floe did not run its command: it names what the task's agent may not change.\n> %s\nA finding counts only if the agent can put it right within its limits. ", strings.Join(against, "\n> "))
	if t.Round.Dismissed >= MaxDismissed {
		t.Reviews.Outcome, t.Reviews.Commit, t.Reviews.Why = ReviewWaived, t.Round.Commit, ""
		t.Reviews.At = now
		t.reviewOver(now)
		return fmt.Errorf("%sThat was the last of the %d findings that a review can have without one that counts, so the task has passed without your word, and floe closes this window", why, MaxDismissed)
	}
	return fmt.Errorf("%sIf the problem can be put right in paths that it may change, hand it in again and name those. If it cannot, it is not this task's to put right: hand in another finding, or pass the task. %s, the task passes", why, t.Round.dismissedLeft())
}

// dismissedLeft says how many more findings that do not count a review can have.
func (r ReviewRound) dismissedLeft() string {
	if left := MaxDismissed - r.Dismissed; left > 1 {
		return fmt.Sprintf("After %d more that do not count", left)
	}
	return "After one more that does not count"
}

// proven takes what came of the command of a finding. Only one that ran to its end and
// failed shows a problem: the task then goes back to its agent as after a check that failed.
func (js *Jobs) proven(t *Task, end CheckEnd, failure CheckFailure, now time.Time) {
	f := t.Round.Finding
	f.Run = end.Run.clean()
	if end.Ran && failure.Failed() {
		f.Output = failure.Output
		t.Reviews.Counted++
		t.Reviews.Findings = append(slices.Clone(t.Reviews.Findings), f)
		if over := len(t.Reviews.Findings) - maxFindings; over > 0 {
			t.Reviews.Findings = t.Reviews.Findings[over:]
		}
		t.Reviews.Outcome, t.Reviews.Commit, t.Reviews.Why = ReviewFound, f.Commit, ""
		t.Reviews.At = now
		// The reviewer stays to confirm what comes of it. Its program runs in the folder that
		// it was opened in, and it stands in the checkout of this round: both are kept, and
		// the checkout of a round between them goes.
		switch {
		case t.Round.Reviewer.Pane == 0:
			t.noFinder()
		case !t.Round.Again:
			t.Finder, t.FinderDir = t.Round.Reviewer, t.Round.Scratch
			fallthrough
		default:
			t.FinderLast, t.FinderRead = t.Round.Scratch, t.Prompt
		}
		js.failed(t, CheckFailure{How: failure.How, Output: failure.Output, Review: true}, now)
		return
	}
	t.Reviews.Dismissed++
	t.Round.Dismissed++
	if t.Round.Dismissed >= MaxDismissed {
		t.Reviews.Outcome, t.Reviews.Commit, t.Reviews.Why = ReviewWaived, f.Commit, ""
		t.Reviews.At = now
		t.reviewOver(now)
		return
	}
	why := "floe ran its command in a clean checkout of the commit, where it exited with 0, so it shows no problem"
	if !end.Ran {
		why = "floe could not run its command to the end in a clean checkout of the commit, " + failure.How + ", so it shows no problem"
	}
	t.Round.Phase, t.Round.Finding, t.Round.Proof, t.Round.Unheard, t.Round.Reminded, t.CheckID = ReviewReading, Finding{}, "", why, false, 0
	if t.Round.Reviewer.Pane == 0 {
		js.reviewerLost(t, reviewerClosed, now)
	}
}

const reviewerClosed = "its reviewer's window was closed"

// reviewerGone has the reviews go on without the reviewer in a pane, whose window closed.
func (js *Jobs) reviewerGone(pane PaneID, now time.Time) {
	for i := range js.tasks {
		t := &js.tasks[i]
		if t.Finder.Pane == pane {
			t.noFinder()
		}
		if t.State != TaskReviewing || t.Round.Reviewer.Pane != pane {
			continue
		}
		t.Round.Reviewer.Pane = 0
		// What it handed in still counts if its command fails.
		if t.Round.Phase == ReviewReading {
			js.reviewerLost(t, reviewerClosed, now)
		}
	}
}

const reviewEndings = `If you find nothing that a command can show: floe task pass
If you find a problem: floe task fail "PROBLEM" --run 'COMMAND'`

// reviewEndings are the two ways in which a reviewer ends, for one of a task with that scope.
func (s Scope) reviewEndings() string {
	if s.Limits() {
		return reviewEndings + " --path PATH"
	}
	return reviewEndings
}

// limits lists what a task may not change, each kind on a line.
func (s Scope) limits() string {
	var b strings.Builder
	if len(s.Frozen) > 0 {
		fmt.Fprintf(&b, "Frozen for all of the job: %s\n", s.FrozenText())
	}
	if len(s.Touches) > 0 {
		fmt.Fprintf(&b, "This task touches only: %s\n", strings.Join(s.Touches, ", "))
	}
	return b.String()
}

// reviewLimits tells a reviewer what the task's agent may change, and that a finding
// has to be one that it can put right within that. It is "" for a task without limits.
func (s Scope) reviewLimits() string {
	if !s.Limits() {
		return ""
	}
	return "\nThe task's agent is limited in what it may change, and floe holds it to that:\n" + s.limits() +
		"A finding counts only if the task's agent can put it right within these limits. Name each path that it would have to change for that, with --path PATH once for each: floe refuses a finding that names a path which the agent may not change, and goes by your word for the rest. What can only be put right in such a path is no finding against this task, also where the task's own text asks for that change: leave it out, and pass the task if there is nothing else.\n"
}

const (
	reviewHow = `PROBLEM says in a line what is wrong. COMMAND is a shell command that shows it by exiting with other than 0, such as a test that fails. floe runs it itself, in a clean checkout of this commit and not in this folder, and the finding counts only if it fails there. So it has to bring all that it needs: a test that is not in the commit has to be written by the command. For more than a line, put a script in a file and hand it in with --script FILE in place of --run. Try it here first. What no command can show does not count, so leave it out. Hand in one finding, the one that matters most: floe tells you here if it does not count.`
	reviewEnd = "Do not ask the user, and leave the task's own worktree alone."
)

// changedText tells a reviewer what the commit under review changed since the task began.
func (t Task) changedText() string {
	var b strings.Builder
	switch {
	case t.Base == "":
		b.WriteString("\nfloe does not know which commit the task began from: git log shows what its branch has.\n")
	case len(t.Round.Paths) == 0:
		fmt.Fprintf(&b, "\nNothing differs from the commit %s that the task began from.\n", shortCommit(t.Base))
	default:
		n := len(t.Round.Paths) + t.Round.More
		fmt.Fprintf(&b, "\nWhat it changed since the commit %s that it began from, %s:\n> %s\n", shortCommit(t.Base), plural(n, "1 path", fmt.Sprintf("%d paths", n)), strings.Join(t.Round.Paths, "\n> "))
		if t.Round.More > 0 {
			fmt.Fprintf(&b, "> and %d more\n", t.Round.More)
		}
		fmt.Fprintf(&b, "To see how, run: git diff %s HEAD\n", t.Base)
	}
	return b.String()
}

// ReviewBrief is what floe types into the agent that reviews a task: what was asked for
// and what changed, and nothing of what the task's agent said or thought. The reviewer
// whose finding counted before is told only what is new.
func (js *Jobs) ReviewBrief(t Task) string {
	if t.Round.Again {
		return js.reviewAgain(t)
	}
	var b strings.Builder
	job, _ := js.Job(t.Job)
	scope := js.Scope(t)
	fmt.Fprintf(&b, "[floe] You review the task %q of the job %q. Another agent did the work and says that it is done", t.Name, job.Title())
	if t.Check != "" {
		b.WriteString(", and its check has passed")
	}
	fmt.Fprintf(&b, ". You are in a checkout of the commit %s, which its branch %s is at. The checkout is yours alone: nothing that you do here changes the work.\n", shortCommit(t.Round.Commit), t.Worktree)
	if job.Goal != "" {
		fmt.Fprintf(&b, "\nThe job's goal is:\n%s\n", job.Goal)
	}
	if len(job.Criteria) > 0 {
		b.WriteString("\nThe job is done once all of this holds:\n")
		for _, c := range job.Criteria {
			b.WriteString("- " + c.told() + "\n")
		}
	}
	if settled := job.settled(); settled != "" {
		b.WriteString("\n" + settled)
	}
	fmt.Fprintf(&b, "\nThe task was:\n> %s\n", strings.ReplaceAll(t.Prompt, "\n", "\n> "))
	if t.Check != "" {
		fmt.Fprintf(&b, "\nIts check, which passed in the task's own worktree:\n%s\n", t.Check)
	}
	b.WriteString(t.changedText())
	if n := len(t.Reviews.Findings); n > 0 {
		last := t.Reviews.Findings[n-1]
		fmt.Fprintf(&b, "\nAn earlier review of the commit %s found a problem, and the work was changed since. The command that showed it, which failed then:\n> %s\n", shortCommit(last.Commit), strings.ReplaceAll(last.Command, "\n", "\n> "))
	}
	b.WriteString(scope.reviewLimits())
	fmt.Fprintf(&b, `
Look for what is wrong with the work: where it does not do what the task and the job ask for, breaks what worked before, or goes against what is settled. Then end in one of two ways.
%s
%s
%s`, scope.reviewEndings(), reviewHow, reviewEnd)
	return b.String()
}

// reviewAgain is ReviewBrief for the reviewer whose finding counted, once the task's
// agent says again that it is done: it gets a checkout of the new commit to see for
// itself what came of its finding. It knows the task as it was told it, so it hears what
// happened to the task since and its text if that is another now.
func (js *Jobs) reviewAgain(t Task) string {
	var b strings.Builder
	job, _ := js.Job(t.Job)
	scope := js.Scope(t)
	var last Finding
	if n := len(t.Reviews.Findings); n > 0 {
		last = t.Reviews.Findings[n-1]
	}
	// What happened since is said without an order, which floe does not keep, and without
	// saying that the task went back to its agent: a finding that took the last try stopped it.
	fmt.Fprintf(&b, "[floe] The task %q of the job %q, which you reviewed: your finding counted", t.Name, job.Title())
	var since []string
	if last.Fate.Stuck {
		since = append(since, "its agent said that it was stuck")
	}
	if given := last.Fate.Regiven; given > 0 {
		by := "the agent that leads its job"
		if last.Fate.ByUser || job.Leader.IsUser() {
			by = "the user"
		}
		if given > 1 {
			since = append(since, fmt.Sprintf("the task was given again %s, last by %s", times(given), by))
		} else {
			since = append(since, "the task was given again by "+by)
		}
	}
	if len(since) > 0 {
		fmt.Fprintf(&b, ". Since then %s. Its agent now says that it is done", strings.Join(since, " and "))
	} else {
		b.WriteString(", and its agent says again that it is done")
	}
	if t.Check != "" {
		b.WriteString(", and its check has passed")
	}
	if t.Round.Commit == last.Commit {
		fmt.Fprintf(&b, ". Its branch %s is still at the commit %s that you reviewed: nothing was committed since.\n", t.Worktree, shortCommit(t.Round.Commit))
	} else {
		fmt.Fprintf(&b, ". Its branch %s is now at the commit %s.\n", t.Worktree, shortCommit(t.Round.Commit))
	}
	fmt.Fprintf(&b, "Work in a fresh checkout of that commit, which is yours alone: cd %s\n", shellQuote(t.Round.Scratch))
	if t.FinderLast != "" {
		fmt.Fprintf(&b, "The checkout of the commit %s, in which you found that, is as you left it: %s\n", shortCommit(last.Commit), t.FinderLast)
	}
	other := t.Prompt != t.FinderRead
	switch {
	case other:
		fmt.Fprintf(&b, "\nThe task is given in other words now than you were told. Hold the work to these, and no longer to what you read before:\n> %s\n", strings.ReplaceAll(t.Prompt, "\n", "\n> "))
	case last.Fate.Regiven > 0:
		b.WriteString("\nThe task is given in the same words that you were told.\n")
	}
	b.WriteString(t.changedText())
	if last.Commit != "" && last.Commit != t.Round.Commit {
		fmt.Fprintf(&b, "To see what changed since the commit that you reviewed, run there: git diff %s HEAD\n", last.Commit)
	}
	if last.Command != "" {
		fmt.Fprintf(&b, "\nThe command of your finding, which failed then:\n> %s\nfloe does not run it again by itself.\n", strings.ReplaceAll(last.Command, "\n", "\n> "))
	}
	b.WriteString(scope.reviewLimits())
	see := "See whether what you found is put right"
	if other {
		see = "Your finding was of the task as it was given then: see whether it still holds against the task as it is given now"
	}
	fmt.Fprintf(&b, `
%s, and look again for what is wrong with the work as it is now. Then end in one of two ways, as before: floe runs the command of a finding in a clean checkout of the new commit.
%s
%s`, see, scope.reviewEndings(), reviewEnd)
	return b.String()
}

// ReviewNote is what floe types into a reviewer that has yet to hear that its last
// finding did not count.
func (js *Jobs) ReviewNote(t Task) string {
	return fmt.Sprintf(`[floe] Your finding does not count: %s. Nothing that you made in this folder is in that checkout, so a command has to bring what it needs. Hand in another, or pass the task. %s, the task passes.
%s`, t.Round.Unheard, t.Round.dismissedLeft(), js.Scope(t).reviewEndings())
}

// ReviewReminder is what floe types into a reviewer that rests without having ended.
func (js *Jobs) ReviewReminder(t Task) string {
	return fmt.Sprintf("[floe] Your review of the task %q is still open. End it in one of two ways.\n%s", t.Name, js.Scope(t).reviewEndings())
}

// reviewSetback is Setback for a task whose reviewer found a problem that counted.
func (t Task) reviewSetback(left string) string {
	var f Finding
	if n := len(t.Reviews.Findings); n > 0 {
		f = t.Reviews.Findings[n-1]
	}
	printed := "It printed nothing.\n"
	if t.Failure.Output != "" {
		printed = "The end of what it printed:\n> " + strings.ReplaceAll(t.Failure.Output, "\n", "\n> ") + "\n"
	}
	return fmt.Sprintf(`[floe] Your task %q is not done yet: its check failed, as a reviewer found a problem, and the command that shows it failed, %s. floe ran it in a clean checkout of the commit %s, which your branch was at. The problem, as the reviewer put it:
> %s
The command:
> %s
%sPut that right, commit it and say again that the task is finished: floe then checks the task again, and has it reviewed anew. %s
%s`, t.Name, t.Failure.How, shortCommit(f.Commit), f.Problem, strings.ReplaceAll(f.Command, "\n", "\n> "), printed, left, endings)
}

// ReviewText says in a line how the review of a task stands, or "" for one that is
// not to be reviewed and never was.
func (t Task) ReviewText() string {
	switch {
	case len(t.Review) == 0 && !t.Reviews.Known():
		return ""
	case t.State == TaskReviewing && t.Round.Commit != "":
		return "running, at commit " + shortCommit(t.Round.Commit)
	case t.State == TaskReviewing:
		return "running"
	}
	return t.Reviews.ended()
}

// ended says in a line how the last review ended.
func (rv Reviews) ended() string {
	at := ""
	if c := rv.Commit; c != "" {
		at = ", at commit " + shortCommit(c)
	}
	switch rv.Outcome {
	case ReviewPassed:
		return "passed" + at
	case ReviewFound:
		return "a finding counted" + at
	case ReviewWaived:
		return fmt.Sprintf("passed without its reviewer's word, as none of its %d findings counted%s", MaxDismissed, at)
	case ReviewMissed:
		return "not reviewed, as " + rv.Why
	}
	return "none yet"
}

// Unreviewed reports whether the task is done though it was to be reviewed and no
// reviewer passed it.
func (t Task) Unreviewed() bool {
	return t.State == TaskDone && len(t.Review) > 0 && t.Reviews.Outcome != ReviewPassed
}

// Unanswered reports whether a finding counted and no reviewer has passed the task since.
// Such a finding holds the task: an agent cannot change what it would have to pass.
func (rv Reviews) Unanswered() bool { return rv.Counted > 0 && rv.Outcome != ReviewPassed }

// Discard asks for the folder of a checkout that floe made for a review to be removed.
func (js *Jobs) Discard(dir string) TreeRequest {
	return TreeRequest{ID: js.newCheck(), Kind: TreeDiscard, Dir: dir}
}
