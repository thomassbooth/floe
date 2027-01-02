package domain

import (
	"fmt"
	"slices"
	"strings"
)

const (
	// maxProofLines and maxProofLine bound what a proof has of a text that someone wrote.
	maxProofLines = 3
	maxProofLine  = 200
	// maxProofDropped bounds the dropped tasks that a proof names.
	maxProofDropped = 10
)

// standing is what a proof says of one thing that a job is held to.
type standing int

const (
	isShown standing = iota
	onWord
	hasFailed
	notDone
)

// standings are the words for each, which begin its line and are counted in the first.
var standings = map[standing]string{isShown: "shown", onWord: "on someone's word", hasFailed: "failed", notDone: "not done"}

var standingKinds = map[standing]ReceiptKind{isShown: ReceiptGood, onWord: ReceiptPlain, hasFailed: ReceiptBad, notDone: ReceiptPlain}

// Proof is the short form of Receipt for whoever the work was done for: how much of what
// the job is held to floe saw itself, and then each criterion and task. It has no times,
// so that the same job always gives the same text. Each is one of these:
//
//   - Shown: floe ran its check, and it passed when it last ran. Of a criterion the proof
//     says whether it failed before the work, passed then too or was not run then, as
//     only the first shows that the work brought it about. The check of a task ran when
//     that was done, and not again at the end of the job, which the proof says too. A task
//     also has to have been passed by its reviewer, if it has one, and to have changed
//     nothing that it may not when floe last looked. What it put back or put right on the way is told, and does
//     not count against it.
//   - On someone's word: nothing failed, but floe saw nothing that shows it. It has no
//     check, also if a reviewer passed it, as that is an agent's word too. Or floe kept no
//     run of the check, or has not looked whether the task changed what it may not.
//   - Failed: the check of a criterion failed, or a task is done though it changed what it
//     may not, no reviewer passed it that was to, none did since a finding counted, even
//     if it is not to be reviewed any more, or one passed the very commit in which floe
//     had seen the command of a finding fail.
//   - Not done: a task that is not done, whatever the reason, or a criterion whose check
//     has yet to run after the work.
//
// Tasks that were dropped are counted too, as none of those.
func (j Job) Proof() []ReceiptLine {
	body := &receipt{}
	counts := make(map[standing]int)
	for _, c := range j.Criteria {
		how, why := j.provenCriterion(c)
		counts[how]++
		body.add(0, standingKinds[how], "%s: %s", standings[how], c.label())
		if c.Says != "" {
			body.brief(1, "says: ", c.Says)
		}
		if c.Check != "" {
			body.brief(1, "runs: ", c.Check)
		}
		body.add(1, ReceiptPlain, "%s", why)
	}
	for _, t := range j.Tasks {
		how, why := j.provenTask(t)
		counts[how]++
		body.add(0, standingKinds[how], "%s: task %s - %s", standings[how], named(t.Name), why)
	}
	dropped := len(j.Dropped) + j.DroppedLost
	if dropped > 0 {
		body.add(0, ReceiptBad, "dropped: %s", j.droppedNames())
	}

	title := shown(j.Title())
	first := "Proof of " + named(title)
	if !j.Over() {
		first += ", which is not over"
	}
	r := &receipt{}
	total := len(j.Criteria) + len(j.Tasks) + dropped
	if total == 0 {
		r.add(0, ReceiptHeading, "%s: it has nothing to show yet", first)
		return r.lines
	}
	first += fmt.Sprintf(": %d of %d shown", counts[isShown], total)
	for _, how := range []standing{onWord, hasFailed, notDone} {
		if n := counts[how]; n > 0 {
			first += fmt.Sprintf(", %d %s", n, standings[how])
		}
	}
	if dropped > 0 {
		first += fmt.Sprintf(", %d dropped", dropped)
	}
	r.add(0, ReceiptHeading, "%s", first)
	r.add(1, ReceiptNote, "by floe alone, from what it ran and saw itself: floe job show %s has all of it", shellQuote(title))
	r.add(0, ReceiptPlain, "")
	r.lines = append(r.lines, body.lines...)
	return r.lines
}

func (j Job) provenCriterion(c Criterion) (standing, string) {
	before := map[Before]string{BeforeFails: "failed before the work, and ", BeforePasses: "passed before the work, and "}[c.Before]
	verdict, _ := c.verdict(j.Leader)
	switch {
	case c.Check == "":
		return onWord, verdict
	case c.State == CheckFailed:
		if before != "" {
			before += "now: "
		}
		return hasFailed, before + verdict
	case c.Queued:
		return notDone, before + "waits for other checks to end now"
	case c.State == CheckRunning:
		return notDone, before + "is running now"
	// What a check said before there was more to do says nothing of the work as it is.
	case c.State != CheckOver || !j.AllDone():
		return notDone, before + "has not run on the finished work yet"
	case !c.Run.Passed():
		return onWord, "floe has no run of its check after the work, so it is for someone to judge"
	case before == "":
		return isShown, "passes now" + c.Run.where() + ", but was not run before the work"
	}
	return isShown, before + "passes now" + c.Run.where()
}

func (j Job) provenTask(t Task) (standing, string) {
	if t.State != TaskDone {
		return notDone, t.Progress()
	}
	breached := t.Breaches != Breaches{}
	limited := len(j.Frozen)+len(t.Touches) > 0
	switch {
	case breached && j.putBack(t) == "", !t.Looked.At.IsZero() && !t.Looked.Clean:
		return hasFailed, "changed what it may not, and floe has not seen that put back"
	// Also for a task whose review was taken out since: what was found is no less so.
	case t.Reviews.Unanswered():
		n := t.Reviews.Counted
		why := plural(n, "1 finding", fmt.Sprintf("%d findings", n)) + " counted, and no reviewer has passed it since"
		if t.Unreviewed() {
			why += ". Its last review: " + t.ReviewText()
		}
		return hasFailed, why
	case t.Unreviewed():
		return hasFailed, t.ReviewText()
	case t.passedOverFinding():
		return hasFailed, "a reviewer passed it at the same commit in which floe saw the command of a finding fail"
	case t.Check == "" && len(t.Review) > 0:
		return onWord, "no check, so done on the word of its agent and its reviewer"
	case t.Check == "":
		return onWord, "no check, so done on its agent's word"
	case !t.Run.Passed():
		return onWord, "floe has no run of its check, so done on its agent's word"
	case limited && !j.lookedAtAll(t):
		return onWord, "its check passed when it was done" + t.Run.where() + ", but floe has not looked whether it changed what it may not"
	}
	why := "its check passed when it was done" + t.Run.where()
	if len(t.Review) > 0 {
		why += ", and its reviewer passed it"
		if n := t.Reviews.Counted; n > 0 {
			why += " after " + plural(n, "1 finding", fmt.Sprintf("%d findings", n))
		}
	}
	if breached {
		why += ". It had changed what it may not, and put that back"
	}
	return isShown, why
}

// passedOverFinding reports whether the task was passed as it was when the command of a
// finding failed, so that what floe itself saw speaks against it.
func (t Task) passedOverFinding() bool {
	return t.Reviews.Outcome == ReviewPassed && slices.ContainsFunc(t.Reviews.Findings, func(f Finding) bool {
		return f.Commit != "" && f.Commit == t.Reviews.Commit
	})
}

func (j Job) droppedNames() string {
	var names []string
	for _, d := range j.Dropped[max(len(j.Dropped)-maxProofDropped, 0):] {
		names = append(names, d.Name)
	}
	more := len(j.Dropped) + j.DroppedLost - len(names)
	switch {
	case len(names) == 0:
		return plural(more, "1 task", fmt.Sprintf("%d tasks", more))
	case more > 0:
		return fmt.Sprintf("tasks %s and %d before", allNamed(names), more)
	}
	return plural(len(names), "task ", "tasks ") + allNamed(names)
}

// brief is text for a proof: only the start of what someone wrote, and then floe says
// that there is more, as half of a command can read as another.
func (r *receipt) brief(indent int, label, text string) {
	lines := strings.Split(strings.TrimSpace(text), "\n")
	cut := len(lines) > maxProofLines
	lines = lines[:min(len(lines), maxProofLines)]
	for i, line := range lines {
		short := cutTo(line, maxProofLine)
		cut = cut || short != line
		lines[i] = short
	}
	r.text(indent, label, strings.Join(lines, "\n"))
	if cut {
		r.add(indent, ReceiptNote, "which goes on: floe job show has all of it")
	}
}
