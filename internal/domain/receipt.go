package domain

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/thomassbooth/floe/internal/heard"
)

const (
	// maxAnswered bounds the answers that a job keeps a log of.
	maxAnswered = 200
	// maxLoggedOptions bounds what is kept of the choices of one question.
	maxLoggedOptions = 20
)

// CheckRun is what floe keeps of a run of a check that has ended: how it went, and where
// all that it printed is. The zero CheckRun is none.
type CheckRun struct {
	// Ended is when it did, and Took how long it ran.
	Ended time.Time
	Took  time.Duration
	// Exited is set if it ran to its end, and Code is what it exited with. If it did not,
	// How says why, as CheckFailure.How does.
	Exited bool
	Code   int
	How    string
	// Output is the file that has all that it printed, or "" if none was kept. Printed is
	// how many bytes it printed, and Cut is set if the file lacks the middle of them.
	Output  string
	Printed int64
	Cut     bool
	// Sandbox is set if it ran in a sandbox. Such a run shows mistakes, and proves nothing
	// against code that sets out to deceive, as that can make up how it went.
	Sandbox bool
}

// Known reports whether there was such a run.
func (r CheckRun) Known() bool { return !r.Ended.IsZero() }

// Passed reports whether it ran to its end and exited with 0.
func (r CheckRun) Passed() bool { return r.Exited && r.Code == 0 }

// Verdict is how it went in a word or a few, such as "failed with exit code 1".
func (r CheckRun) Verdict() string {
	return r.verdict() + r.where()
}

func (r CheckRun) verdict() string {
	switch {
	case r.Passed():
		return "passed"
	case r.Exited:
		return fmt.Sprintf("failed with exit code %d", r.Code)
	case r.How == "":
		return "failed"
	}
	return "failed, " + r.How
}

// where says of a run in a sandbox that it was, for all that floe shows of it.
func (r CheckRun) where() string {
	if r.Sandbox {
		return ", in a sandbox"
	}
	return ""
}

// Outcome is Verdict with how long it took.
func (r CheckRun) Outcome() string { return r.Verdict() + ", in " + Took(r.Took) }

func (r CheckRun) clean() CheckRun {
	r.How = CleanAgentText(r.How, maxAgentMessage)
	r.Took, r.Printed = max(r.Took, 0), max(r.Printed, 0)
	return r
}

// Took says how long something took in a few characters, such as "40ms", "12.3s" or "2m5s".
func Took(d time.Duration) string {
	switch {
	case d < time.Millisecond:
		return "0ms"
	case d < time.Second:
		return d.Round(time.Millisecond).String()
	case d < time.Minute:
		return d.Round(100 * time.Millisecond).String()
	}
	return d.Round(time.Second).String()
}

// Breaches counts how often floe found, when it looked at what a task changed, a breach
// of each kind: of what its job froze, of what another job froze in its worktree, of its
// touches, and a new link to a folder.
type Breaches struct {
	Frozen, Others, Touches, Links int
}

// or is for the breaches of one look, of which each kind counts once.
func (b Breaches) or(o Breaches) Breaches {
	return Breaches{max(b.Frozen, o.Frozen), max(b.Others, o.Others), max(b.Touches, o.Touches), max(b.Links, o.Links)}
}

func (b Breaches) plus(o Breaches) Breaches {
	return Breaches{b.Frozen + o.Frozen, b.Others + o.Others, b.Touches + o.Touches, b.Links + o.Links}
}

// Looked is what floe found when it looked at what a task changed. The zero Looked is
// that it never did.
type Looked struct {
	At time.Time
	// Changed is how many paths the task was charged with, and Clean is set if none of
	// them was one that it may not change.
	Changed int
	Clean   bool
	// Frozen is what was frozen for it then, and Others which of that other jobs froze.
	Frozen []string
	Others []Freeze
}

// Past is what floe knows of the tasks that a task took the place of, when it was given
// again under their name.
type Past struct {
	// Times is how often that was, and Tries how many tries of those failed.
	Times, Tries int
	// NeverBegan is set if floe knows that no agent was handed any of those.
	NeverBegan bool
}

// Dropped is what a job keeps of a task that was dropped, as what floe found of it is
// no less so for that.
type Dropped struct {
	At   time.Time
	Name string
	// State is what it was in then, and Tries how many of its tries had failed, those
	// before it was given again included.
	State TaskState
	Tries int
	// NeverBegan is set if floe knows that no agent was handed it, or one that it took the
	// place of. Without it the task counts as begun, as one does from before floe kept this.
	NeverBegan bool
	// Sandbox is set if a program in a sandbox can have written its name and its findings.
	Sandbox  bool
	Breaches Breaches
	// Reviews is what came of its reviews, without what the commands of its findings printed.
	Reviews Reviews
}

// maxDropped bounds the dropped tasks that a job keeps.
const maxDropped = 100

// inherit has a task that takes the place of old keep what floe found of that.
func (t *Task) inherit(old Task) {
	t.Past, t.Breaches = Past{Times: old.Past.Times + 1, Tries: old.Past.Tries + old.Tries, NeverBegan: !old.worked()}, old.Breaches
	t.Reviews = old.Reviews.past()
	// What a check left there is still there, and the same work goes on, which the
	// reviewer that found something in it still waits to see.
	if t.Worktree == old.Worktree && t.Dir == old.Dir {
		t.Left, t.LeftMore = old.Left, old.LeftMore
		t.Finder, t.FinderDir, t.FinderLast, t.FinderRead = old.Finder, old.FinderDir, old.FinderLast, old.FinderRead
	}
	if t.Check == old.Check {
		t.Run = old.Run
	}
	if t.Worktree == old.Worktree && t.Dir == old.Dir && t.Base == old.Base && t.First == old.First {
		t.Looked = old.Looked
	}
}

// Answered is a question that the agent of a task asked and that another agent answered
// with floe, in place of the user, or what another agent decided for a task whose agent
// had said that it was stuck.
type Answered struct {
	At time.Time
	// Task is the task that it was about, Asker its agent and By who answered, each as
	// its window was called then.
	Task, Asker, By string
	Items           []AnsweredItem
	// Decided is what By did for a task that was stuck, and Stuck why its agent said it
	// was, in that agent's words, since StuckAt.
	Decided Decided
	Stuck   string
	StuckAt time.Time
}

// Decision is what an agent did for a task that was stuck, as floe saw it itself.
type Decision int

const (
	// NoDecision is none: the entry is of a question that was answered.
	NoDecision Decision = iota
	// GaveAgain is that the task was given again under its name.
	GaveAgain
	// DroppedIt is that the task was dropped.
	DroppedIt
	// AppliedFile is that the file of the task's job was applied again.
	AppliedFile
)

// Decided is a Decision, with the tasks that applying the job's file added and changed.
type Decided struct {
	How            Decision
	Added, Changed []string
}

// text says what was done, after the name of who did it.
func (d Decided) text() string {
	switch d.How {
	case GaveAgain:
		return "gave the task again"
	case DroppedIt:
		return "dropped the task"
	}
	var did []string
	if len(d.Added) > 0 {
		did = append(did, "added "+allNamed(d.Added))
	}
	if len(d.Changed) > 0 {
		did = append(did, "changed "+allNamed(d.Changed))
	}
	return "applied the job's file again, which " + strings.Join(did, " and ")
}

// decided keeps what an agent did for a task of the job that was stuck, in place of the
// user. Only what floe sees itself is kept: not what the agent typed to anyone.
func (j *Job) decided(t Task, by Party, did Decided, now time.Time) {
	if t.State != TaskStuck || by.IsUser() {
		return
	}
	j.answered(Answered{At: now, Task: t.Name, Asker: t.Agent.known(), By: by.known(), Decided: did, Stuck: t.Report.Or(heard.Nowhere, unnamed), StuckAt: t.Since})
}

func (j *Job) answered(a Answered) {
	j.Answers = append(slices.Clone(j.Answers), a)
	if over := len(j.Answers) - maxAnswered; over > 0 {
		j.Answers, j.AnswersLost = j.Answers[over:], j.AnswersLost+over
	}
}

// AnsweredItem is one question of those asked together.
type AnsweredItem struct {
	Text string
	// Options are what there was to pick from, each as "1. Label", and More how many
	// others there were.
	Options []string
	More    int
	// Answer is what was picked, as in Options, or the text that was typed.
	Answer string
}

// answered is what to keep of a question and the answers that an agent gave to it.
func answered(q *Question, answers []Answer) []AnsweredItem {
	var out []AnsweredItem
	for i, it := range q.Items {
		item := AnsweredItem{Text: cutTo(CleanAnswer(it.Text), maxAgentMessage)}
		label := func(k int) string {
			return fmt.Sprintf("%d. %s", k+1, cutTo(oneLine(it.Options[k].Label), maxTaskName*2))
		}
		for k := range it.Options {
			if k == maxLoggedOptions {
				item.More = len(it.Options) - k
				break
			}
			item.Options = append(item.Options, label(k))
		}
		if i < len(answers) {
			a := answers[i]
			var picked []string
			for _, p := range a.Picks {
				if p >= 1 && p <= len(it.Options) {
					picked = append(picked, label(p-1))
				}
			}
			item.Answer = strings.Join(picked, ", ")
			if a.Text != "" {
				item.Answer = cutTo(CleanAnswer(a.Text), maxAnswerText)
			}
		}
		out = append(out, item)
	}
	return out
}

func cutTo(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n-1]) + "…"
	}
	return s
}

// ReceiptKind is what a line of a receipt is, for whoever draws it.
type ReceiptKind int

const (
	ReceiptPlain ReceiptKind = iota
	// ReceiptHeading begins a part of it.
	ReceiptHeading
	// ReceiptGood and ReceiptBad say that something held, or did not.
	ReceiptGood
	ReceiptBad
	// ReceiptNote is about the receipt, and not about the job.
	ReceiptNote
	// ReceiptMore is a further line of a text that someone wrote, after floe's mark.
	ReceiptMore
)

// ReceiptLine is a line of a receipt. Text is one line, and has nothing that a terminal
// acts on.
type ReceiptLine struct {
	// Indent is how far in it is, in steps.
	Indent int
	Kind   ReceiptKind
	Text   string
}

// receiptTime is how a receipt tells a time.
const receiptTime = "2006-01-02 15:04"

// moreMark begins each further line of a text of several lines that someone wrote, so
// that no such line can pass for one of floe's.
const moreMark = "| "

// receipt is one that is being written.
type receipt struct {
	lines []ReceiptLine
	loc   *time.Location
}

func (r *receipt) add(indent int, kind ReceiptKind, format string, args ...any) {
	r.lines = append(r.lines, ReceiptLine{Indent: indent, Kind: kind, Text: fmt.Sprintf(format, args...)})
}

func (r *receipt) part(format string, args ...any) {
	r.add(0, ReceiptPlain, "")
	r.add(0, ReceiptHeading, format, args...)
}

// text adds what someone else wrote, after a label of floe's.
func (r *receipt) text(indent int, label, text string) {
	for i, line := range strings.Split(strings.TrimSpace(text), "\n") {
		line = strings.TrimRight(shown(strings.ReplaceAll(line, "\t", " ")), " ")
		if i == 0 {
			r.add(indent, ReceiptPlain, "%s%s", label, line)
		} else {
			r.add(indent, ReceiptMore, "%s", strings.TrimRight(moreMark+line, " "))
		}
	}
}

func (r *receipt) at(t time.Time) string { return t.In(r.loc).Format(receiptTime) }

// ran says how a run of a check went, and when.
func (r *receipt) ran(run CheckRun) string { return run.Outcome() + ", at " + r.at(run.Ended) }

// named is a name that someone gave, shown so that it cannot be taken for floe's words.
func named(name string) string { return strconv.Quote(shown(name)) }

func allNamed(names []string) string {
	out := make([]string, len(names))
	for i, n := range names {
		out[i] = named(n)
	}
	return strings.Join(out, ", ")
}

// Receipt is what floe itself knows of how a job went, in a fixed form: what its checks
// did, what its tasks changed, who set what it is held to and what was answered in place
// of the user. It comes from exit codes, listings of what changed and floe's own records,
// and has nothing that an agent said of its work. Times are told in loc.
func (j Job) Receipt(loc *time.Location) []ReceiptLine {
	r := &receipt{loc: loc}
	r.add(0, ReceiptHeading, "Receipt:")
	r.add(1, ReceiptNote, "by floe alone, from exit codes, what changed on disk and its own records")
	j.criteria(r)
	j.frozen(r)
	j.tasks(r)
	if by := j.SetBy(); len(by) > 0 {
		r.add(0, ReceiptPlain, "")
		for _, line := range by {
			r.add(0, ReceiptPlain, "%s", line)
		}
	}
	if len(j.Decisions) > 0 {
		r.part("Decisions:")
		for _, d := range j.Decisions {
			r.text(1, "- ", d)
		}
	}
	j.answers(r)
	if j.keptOutput() {
		r.add(0, ReceiptPlain, "")
		r.add(0, ReceiptNote, "All that a check printed: %s", j.OutputHelp())
	}
	return r.lines
}

func (j Job) criteria(r *receipt) {
	if len(j.Criteria) > 0 {
		r.part("Criteria:")
	}
	for _, c := range j.Criteria {
		verdict, kind := c.verdict(j.Leader)
		r.add(1, kind, "%s: %s", c.label(), verdict)
		if c.Says != "" {
			r.text(2, "says: ", c.Says)
		}
		if c.Check == "" {
			continue
		}
		r.text(2, "runs: ", c.Check)
		switch {
		case c.Before == BeforeAny:
		case c.Trial.Known():
			r.add(2, ReceiptPlain, "before the work: %s, as it had to", r.ran(c.Trial))
		default:
			r.add(2, ReceiptPlain, "before the work: %s, of which floe kept no more", map[Before]string{BeforeFails: "failed", BeforePasses: "passed"}[c.Before])
		}
		switch {
		case c.Queued:
			r.add(2, ReceiptPlain, "after the work: queued")
		case c.State == CheckRunning:
			r.add(2, ReceiptPlain, "after the work: running")
		case c.State == CheckDue:
			r.add(2, ReceiptPlain, "after the work: not run")
		case c.Run.Known():
			r.add(2, ReceiptPlain, "after the work: %s", r.ran(c.Run))
		default:
			r.add(2, ReceiptPlain, "after the work: %s", verdict)
		}
	}
}

// frozen says of each task whether floe found that it had changed what the job froze.
// Each task is in one line of how it stands now, and those that floe ever found a change
// of have one more.
func (j Job) frozen(r *receipt) {
	if len(j.Frozen) == 0 {
		return
	}
	r.part("Frozen: %s", strings.Join(j.Frozen, ", "))
	var never, notYet, unseen, stale, unheld []string
	for _, t := range j.Tasks {
		switch {
		// Unlike Unheld, also those that are done: nobody looked at what they changed.
		case !t.Begun.IsZero() && t.Base == "":
			unheld = append(unheld, t.Name)
		// It was done before floe had anything to look for.
		case t.Looked.At.IsZero() && t.Over():
			unseen = append(unseen, t.Name)
		case t.Looked.At.IsZero():
			notYet = append(notYet, t.Name)
		case !j.lookedAtAll(t):
			stale = append(stale, t.Name)
		case t.Breaches.Frozen == 0:
			never = append(never, t.Name)
		}
	}
	if len(never) > 0 {
		r.add(1, ReceiptGood, "never found changed: %s", allNamed(never))
	}
	for _, t := range j.Tasks {
		switch n := t.Breaches.Frozen; {
		case n == 0:
		// What is frozen then has to be as before any of the work there, whoever changed it.
		case t.since():
			r.add(1, ReceiptBad, "found changed in the worktree of %s, by it or a task before it: %s%s", named(t.Name), times(n), j.putBack(t))
		default:
			r.add(1, ReceiptBad, "changed by %s: %s%s", named(t.Name), times(n), j.putBack(t))
		}
	}
	for _, d := range j.Dropped {
		if n := d.Breaches.Frozen; n > 0 {
			r.add(1, ReceiptBad, "changed by %s, which was dropped since: %s", named(d.Name), times(n))
		}
	}
	if len(notYet) > 0 {
		r.add(1, ReceiptPlain, "not looked at yet, as floe looks when a task's agent says that it is done: %s", allNamed(notYet))
	}
	if len(unseen) > 0 {
		r.add(1, ReceiptBad, "never looked at: %s", allNamed(unseen))
	}
	if len(stale) > 0 {
		r.add(1, ReceiptBad, "not looked at since what is frozen changed: %s", allNamed(stale))
	}
	if len(unheld) > 0 {
		r.add(1, ReceiptBad, "not held to it: %s", allNamed(unheld))
	}
}

// lookedAtAll reports whether floe has looked at what a task changed with all that the
// job has frozen now.
func (j Job) lookedAtAll(t Task) bool {
	return !t.Looked.At.IsZero() && !slices.ContainsFunc(j.Frozen, func(glob string) bool { return !slices.Contains(t.Looked.Frozen, glob) })
}

// putBack goes on from how often a task changed what it may not.
func (j Job) putBack(t Task) string {
	if t.Looked.Clean && j.lookedAtAll(t) {
		return ", and put back since"
	}
	return ""
}

func tries(n int) string {
	if n == 0 {
		return ""
	}
	return ", " + plural(n, "1 try failed", fmt.Sprintf("%d tries failed", n))
}

func (j Job) tasks(r *receipt) {
	if len(j.Tasks)+len(j.Dropped)+j.DroppedLost > 0 {
		r.part("Tasks:")
	}
	for _, t := range j.Tasks {
		kind := map[TaskState]ReceiptKind{TaskDone: ReceiptGood, TaskStopped: ReceiptBad}[t.State]
		again := ""
		if t.Past.Times > 0 {
			again = fmt.Sprintf(", given again %s", times(t.Past.Times))
		}
		r.add(1, kind, "%s: %s%s%s", named(t.Name), t.Progress(), again, tries(t.Past.Tries+t.Tries))
		switch {
		case t.Check == "" && t.State == TaskDone:
			r.add(2, ReceiptPlain, "check: none, so done on its agent's word")
		case t.Check == "":
			r.add(2, ReceiptPlain, "check: none")
		default:
			r.text(2, "check: ", t.Check)
		}
		switch {
		case t.Check == "":
		case t.Queued:
			r.add(2, ReceiptPlain, "its last run: queued")
		case t.State == TaskChecking && !t.Scoping:
			r.add(2, ReceiptPlain, "its last run: running")
		case t.Run.Known():
			r.add(2, ReceiptPlain, "its last run: %s", r.ran(t.Run))
		default:
			r.add(2, ReceiptPlain, "its last run: none")
		}
		looked := !t.Looked.At.IsZero()
		if looked {
			r.add(2, ReceiptPlain, "changed: %s, when floe last looked, at %s", plural(t.Looked.Changed, "1 path", fmt.Sprintf("%d paths", t.Looked.Changed)), r.at(t.Looked.At))
		}
		switch n := t.Breaches.Touches; {
		case len(t.Touches) == 0:
		case n > 0:
			r.add(2, ReceiptBad, "touches: changed other paths %s%s", times(n), j.putBack(t))
		case looked:
			r.add(2, ReceiptGood, "touches: kept to them")
		default:
			r.add(2, ReceiptPlain, "touches: not looked at yet")
		}
		if n := t.Breaches.Links; n > 0 {
			r.add(2, ReceiptBad, "links to folders, which floe does not look behind: made %s%s", times(n), j.putBack(t))
		}
		for _, o := range t.Looked.Others {
			r.add(2, ReceiptPlain, "also frozen in its worktree, by the job %s: %s", named(o.Job), strings.Join(o.Globs, ", "))
		}
		switch n := t.Breaches.Others; {
		case n > 0:
			r.add(2, ReceiptBad, "what another job froze: changed %s%s", times(n), j.putBack(t))
		case len(t.Looked.Others) > 0:
			r.add(2, ReceiptGood, "what another job froze: unchanged")
		}
		if len(t.Review) > 0 || t.Reviews.Known() {
			if len(t.Review) > 0 {
				r.text(2, "review: ", strings.Join(t.Review, " "))
			} else {
				r.add(2, ReceiptPlain, "review: none any more")
			}
			r.add(2, t.reviewKind(), "its last review: %s%s", t.ReviewText(), r.since(t))
			if left := t.CheckLeftText(); left != "" {
				r.add(2, ReceiptPlain, "%s", left)
			}
			r.reviews(t.Reviews, j.Leader, t.State == TaskDone, false)
		}
	}
	if j.DroppedLost > 0 {
		r.add(1, ReceiptNote, "%d tasks that were dropped earlier are no longer kept", j.DroppedLost)
	}
	for _, d := range j.Dropped {
		r.add(1, ReceiptBad, "%s: dropped at %s, when it was %s%s", named(d.Name), r.at(d.At), d.State, tries(d.Tries))
		b := d.Breaches
		for i, n := range []int{b.Touches, b.Links, b.Others} {
			if n > 0 {
				r.add(2, ReceiptBad, "%s %s", []string{"touches: changed other paths", "links to folders, which floe does not look behind: made", "what another job froze: changed"}[i], times(n))
			}
		}
		if d.Reviews.Known() {
			kind := ReceiptBad
			if d.Reviews.Outcome == ReviewPassed || d.Reviews.Outcome == ReviewOpen {
				kind = ReceiptPlain
			}
			r.add(2, kind, "its last review: %s%s", d.Reviews.ended(), r.when(d.Reviews.At))
			r.reviews(d.Reviews, j.Leader, false, true)
		}
	}
}

func (j Job) answers(r *receipt) {
	if len(j.Answers) > 0 || !j.Leader.IsUser() {
		r.part("Answered by an agent in place of you:")
		if len(j.Answers) == 0 {
			r.add(1, ReceiptPlain, "nothing")
		}
		if j.AnswersLost > 0 {
			r.add(1, ReceiptNote, "%d earlier ones are no longer kept", j.AnswersLost)
		}
	}
	for _, a := range j.Answers {
		if a.Decided.How != NoDecision {
			r.add(1, ReceiptPlain, "%s, task %s: %s was stuck, %s %s", r.at(a.At), named(a.Task), named(a.Asker), named(a.By), a.Decided.text())
			r.text(2, fmt.Sprintf("stuck since %s, in its agent's words: ", r.at(a.StuckAt)), a.Stuck)
			continue
		}
		r.add(1, ReceiptPlain, "%s, task %s: %s asked, %s answered", r.at(a.At), named(a.Task), named(a.Asker), named(a.By))
		for _, it := range a.Items {
			r.text(2, "question: ", it.Text)
			if choices := strings.Join(it.Options, "; "); choices != "" {
				if it.More > 0 {
					choices += fmt.Sprintf("; and %d more", it.More)
				}
				r.text(2, "choices: ", choices)
			}
			r.text(2, "answer: ", it.Answer)
		}
	}
}

// Known reports whether any review of the task was begun or gave up.
func (rv Reviews) Known() bool { return rv.Rounds > 0 || rv.Outcome != ReviewOpen }

// past is what a task keeps of the reviews of the one that it takes the place of: what
// they found, but not how the last ended, which was said of other work.
func (rv Reviews) past() Reviews {
	return Reviews{Rounds: rv.Rounds, Counted: rv.Counted, Dismissed: rv.Dismissed, Findings: rv.Findings, Refused: rv.Refused, Refusals: rv.Refusals}
}

// settled is for the reviews of a task of an earlier run: a finding of a floe that did not
// keep what became of it gets what the end of the task's last review says of that.
func (rv *Reviews) settled() {
	if rv.Outcome == ReviewOpen || rv.Outcome == ReviewFound {
		return
	}
	rv.Findings = slices.Clone(rv.Findings)
	for i := range rv.Findings {
		f := &rv.Findings[i]
		if f.Fate.How != Unsettled {
			continue
		}
		f.Fate.Commit, f.Fate.At = rv.Commit, rv.At
		switch {
		case rv.Outcome != ReviewPassed:
			f.Fate.How = NeverPassed
		case rv.Commit == f.Commit:
			f.Fate.How = PassedAsItWas
		default:
			f.Fate.How = PassedLater
		}
	}
}

// dropped is what a job keeps of the reviews of a task that was dropped. What the
// commands of its findings printed goes with it, as no command prints that of such a task.
func (rv Reviews) dropped() Reviews {
	rv.Findings = slices.Clone(rv.Findings)
	for i := range rv.Findings {
		rv.Findings[i].Run.Output = ""
	}
	return rv
}

// when goes on from a line with the time of something, if floe knows it.
func (r *receipt) when(at time.Time) string {
	if at.IsZero() {
		return ""
	}
	return ", at " + r.at(at)
}

// since is when for the last review of a task that ended, and nothing while one goes on.
func (r *receipt) since(t Task) string {
	if t.State == TaskReviewing {
		return ""
	}
	return r.when(t.Reviews.At)
}

// reviews says what the reviews of a task found: how many findings counted, and of the
// last of those what the reviewer wrote, the command, how it went when floe ran it and
// what became of the finding since. done is set for a task that is done, and dropped for
// one that was dropped.
func (r *receipt) reviews(rv Reviews, leader Party, done, dropped bool) {
	if rv.Rounds > 0 {
		r.add(2, ReceiptPlain, "findings: %d counted, %d did not, in %s", rv.Counted, rv.Dismissed, plural(rv.Rounds, "1 review", fmt.Sprintf("%d reviews", rv.Rounds)))
	}
	if lost := rv.Refused - len(rv.Refusals); lost > 0 {
		r.add(2, ReceiptNote, "%s that floe refused earlier are no longer kept", plural(lost, "1 finding", fmt.Sprintf("%d findings", lost)))
	}
	for i, f := range rv.Refusals {
		r.add(2, ReceiptPlain, "refused %d, at commit %s%s: it names what the task may not change, by its reviewer's word", rv.Refused-len(rv.Refusals)+i+1, shortCommit(f.Commit), r.when(f.At))
		r.text(3, "problem: ", f.Problem)
		r.text(3, "names: ", strings.Join(f.Paths, ", "))
	}
	first := rv.Counted - len(rv.Findings)
	if first > 0 {
		r.add(2, ReceiptNote, "%s that counted earlier are no longer kept", plural(first, "1 finding", fmt.Sprintf("%d findings", first)))
	}
	for i, f := range rv.Findings {
		ran := f.Run.Outcome()
		if f.Run.Known() {
			ran = r.ran(f.Run)
		}
		r.add(2, ReceiptPlain, "finding %d, at commit %s: its command %s", first+i+1, shortCommit(f.Commit), ran)
		r.text(3, "problem: ", f.Problem)
		r.text(3, "command: ", f.Command)
		if len(f.Paths) > 0 {
			r.text(3, "to change, by its reviewer's word: ", strings.Join(f.Paths, ", "))
		}
		if since, kind := f.since(r, leader, done, dropped); since != "" {
			r.add(3, kind, "since: %s", since)
		}
	}
}

// since says what became of a finding that counted, from what floe itself knows: which
// commit a reviewer passed after it, and what was done with the task before that. It is
// "" for one of a task that is done and of which an earlier floe kept no more.
func (f Finding) since(r *receipt, leader Party, done, dropped bool) (string, ReceiptKind) {
	fate := f.Fate
	who := "another reviewer"
	if fate.Same {
		who = "the same reviewer"
	}
	var before []string
	if fate.Stuck {
		before = append(before, "its agent said that it was stuck")
	}
	if fate.Regiven > 0 {
		by := "its leader"
		if fate.ByUser || leader.IsUser() {
			by = "you"
		}
		again := "the task was given again by " + by
		if fate.Regiven > 1 {
			again = fmt.Sprintf("the task was given again %s, last by %s", times(fate.Regiven), by)
		}
		before = append(before, again)
	}
	// then joins what came before with how it ended. Those are joined by "and", as floe
	// does not keep in which order they came.
	then := func(end string) string {
		if len(before) == 0 {
			return "the task " + end
		}
		return strings.Join(before, " and ") + ", and " + end
	}
	switch {
	case fate.How == PassedLater:
		// Whether the later commit puts it right is not floe's to know.
		passed := fmt.Sprintf("%s passed the later commit %s%s", who, shortCommit(fate.Commit), r.when(fate.At))
		if len(before) > 0 {
			return strings.Join(before, " and ") + ", and " + passed, ReceiptPlain
		}
		return passed, ReceiptPlain
	case fate.How == PassedAsItWas:
		return fmt.Sprintf("not acted on: %s, by %s%s", then("passed at the same commit"), who, r.when(fate.At)), ReceiptBad
	case fate.How == NeverPassed:
		return fmt.Sprintf("not known to be put right: %s%s", then("was done without a reviewer passing it"), r.when(fate.At)), ReceiptBad
	case dropped:
		return "not acted on: " + then("was dropped"), ReceiptBad
	case done:
		return "", ReceiptPlain
	case len(before) > 0:
		return "no reviewer has passed the task since: " + strings.Join(before, " and "), ReceiptPlain
	}
	return "no reviewer has passed the task since", ReceiptPlain
}

// reviewKind says whether how the review of a task stands is good, bad or neither. One
// that is done without a reviewer's word is not good, as nobody vouches for it.
func (t Task) reviewKind() ReceiptKind {
	switch {
	case t.State == TaskReviewing:
		return ReceiptPlain
	case t.Reviews.Outcome == ReviewPassed:
		return ReceiptGood
	case t.Reviews.Outcome == ReviewFound, t.Unreviewed():
		return ReceiptBad
	}
	return ReceiptPlain
}

// OutputHelp is the command that prints all of what a check of the job printed.
func (j Job) OutputHelp() string {
	help := fmt.Sprintf("floe job output %s [CRITERION] [--before], or --task TASK", shellQuote(j.Title()))
	if slices.ContainsFunc(j.Tasks, func(t Task) bool { return len(t.Reviews.Findings) > 0 }) {
		help += ", with --finding N for the command of a finding"
	}
	return help
}

// keptOutput reports whether floe has what any check of the job printed.
func (j Job) keptOutput() bool {
	return slices.ContainsFunc(j.Criteria, func(c Criterion) bool { return c.Trial.Output != "" || c.Run.Output != "" }) ||
		slices.ContainsFunc(j.Tasks, func(t Task) bool {
			return t.Run.Output != "" || slices.ContainsFunc(t.Reviews.Findings, func(f Finding) bool { return f.Run.Output != "" })
		})
}

// label is what a criterion goes by in a receipt.
func (c CriterionSpec) label() string {
	if c.Name == "" {
		return "the job's one check"
	}
	return named(c.Name)
}

// verdict says how a criterion stands, which without a check is for someone to judge.
func (c Criterion) verdict(leader Party) (string, ReceiptKind) {
	switch {
	case c.Check == "" && leader.IsUser():
		return "no check, so for you to judge", ReceiptPlain
	case c.Check == "":
		return "no check, so for its leader or you to judge", ReceiptPlain
	case c.State == CheckFailed && c.Run.Known():
		return c.Run.Verdict(), ReceiptBad
	case c.State == CheckFailed:
		return "failed, " + c.Failure.How, ReceiptBad
	case c.State == CheckOver && c.Run.Known():
		return "passed", ReceiptGood
	case c.State == CheckOver:
		return "passed, of which floe kept no more", ReceiptPlain
	}
	return c.Status(), ReceiptPlain
}

func times(n int) string {
	switch n {
	case 1:
		return "once"
	case 2:
		return "twice"
	}
	return fmt.Sprintf("%d times", n)
}

// SetBy has a line for the user and one for agents, with what each last set of the job.
func (j Job) SetBy() []string {
	criteria := "criteria"
	if len(j.Criteria) == 1 && j.Criteria[0].Name == "" {
		criteria = "check"
	}
	var out []string
	for _, who := range []Author{ByUser, ByAgent} {
		var set []string
		for i, by := range []Author{j.Authors.Criteria, j.Authors.Frozen, j.Authors.Decisions} {
			if by == who {
				set = append(set, []string{criteria, "frozen paths", "decisions"}[i])
			}
		}
		if len(set) > 0 {
			out = append(out, fmt.Sprintf("Set by %s: %s", map[Author]string{ByUser: "the user", ByAgent: "an agent"}[who], strings.Join(set, ", ")))
		}
	}
	return out
}
