package domain

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/thomassbooth/floe/internal/heard"
)

// maxTold bounds how much of a report floe types into another agent.
const maxTold = 4000

// quoted marks text from an agent as that, so that it does not pass for floe's
// or the user's words. reader is where whoever is
// to read it is, and more the command that prints all of it.
func quoted(said heard.Text, reader heard.Sandbox, more string) string {
	text := said.Or(reader, withheld)
	cut := ""
	if r := []rune(text); len(r) > maxTold {
		text, cut = string(r[:maxTold]), "\n(cut short; all of it: "+more+")"
	}
	return "> " + strings.ReplaceAll(text, "\n", "\n> ") + cut
}

// called names an agent's window for a reader: by its name, or if that is from a sandbox that
// the reader is not in, by its number.
func (p Party) called(reader heard.Sandbox) string {
	return p.Name.Or(reader, cmp.Or(p.Target(), "a window that has closed"))
}

// brief is what floe types into an agent to hand it a task of the job.
func (j *Job) brief(t Task, out outside) string {
	var b strings.Builder
	reader := out.place(t.Agent.Pane)
	from := "the user"
	switch {
	// Who wrote the task is not known: its leader, the user, or another agent.
	case j.Name != "" && j.Leader.IsUser():
		from = fmt.Sprintf("the job %q", j.Name)
	case j.Name != "":
		from = fmt.Sprintf("the job %q, which the agent in %s leads", j.Name, j.Leader.called(reader))
	case !j.Leader.IsUser():
		from = "the agent in " + j.Leader.called(reader) + " and not the user"
	}
	fmt.Fprintf(&b, "[floe] Your task %q, from %s:\n\n%s\n", t.Name, from, t.Prompt)
	if j.Goal != "" {
		fmt.Fprintf(&b, "\nIt is part of the job %q, whose goal is:\n%s\n", j.Title(), j.Goal)
	}
	if settled := j.settled(); settled != "" {
		b.WriteString("\n" + settled)
	}
	for _, id := range t.After {
		first, ok := out.Task(id)
		if !ok {
			continue
		}
		fmt.Fprintf(&b, "\nWhat came before it, %q by %s, reported:\n%s\n", first.Name, first.Agent.called(reader), quoted(first.Report, reader, "floe task show "+shellQuote(first.Name)))
	}
	if scope := out.Scope(t); t.Worktree != "" && scope.Limits() {
		b.WriteString("\nOnce you say that it is finished, floe looks at what changed in your worktree since now, committed or not.")
		if len(scope.Frozen) > 0 {
			fmt.Fprintf(&b, " These are frozen, so leave them as they are: %s.", scope.FrozenText())
		}
		if len(scope.Touches) > 0 {
			fmt.Fprintf(&b, " Change only: %s.", strings.Join(scope.Touches, ", "))
		}
		if merged := t.mergeable(out); merged != "" {
			fmt.Fprintf(&b, " Not counted is what you have exactly as a task before yours left it, or as git itself merges those: %s. So merge those commits, by their names, and not the branches, which may have more by now.", merged)
		}
		b.WriteString("\n")
	}
	if t.Check != "" {
		fmt.Fprintf(&b, "\nOnce you say that it is finished, floe runs this check, which has to pass:\n%s\n", t.Check)
	}
	if t.reviewed() {
		fmt.Fprintf(&b, "\nBefore it is done, another agent reviews what your branch %s has by then, so commit your work before you say that it is finished.\n", shellQuote(t.Worktree))
	}
	b.WriteString("\n")
	if t.Recovery == AgentAnew && t.State == TaskWorking {
		b.WriteString(takenOver + "\n\n")
	}
	if !j.asksWhom().IsUser() {
		b.WriteString(questionsGo(t.ref()) + "\n\n")
	}
	b.WriteString(endings(t.ref()))
	return b.String()
}

// takenOver is for an agent that is handed a task which a restart cut off for another.
const takenOver = "An agent was at work on this task when floe was restarted, and that one is gone. Its work may be in this folder, and counts as yours: look there first, and go on from that."

// questionsGo is for an agent that has a leader, and each such agent reads it.
func questionsGo(ref string) string {
	return fmt.Sprintf(`Do not ask the user. A question that keeps you from going on goes to the agent that leads, with floe task stuck --task %s "QUESTION"; any other goes in your report only. If the user decides something in your window, your report says what.`, ref)
}

// endings always says which task it is about: the agent can have another by the time that it
// follows this, also one of the same name.
func endings(ref string) string {
	return fmt.Sprintf(`When it is finished, run: floe task done --task %s "REPORT"
If you cannot go on, run: floe task stuck --task %s "WHY"`, ref, ref)
}

// reminder is what floe types into an agent that rests with its task open.
func (t Task) reminder() string {
	return fmt.Sprintf("[floe] Your task %q is still open. Go on with it if there is more to do; floe task show %s prints it.\n%s",
		t.Name, shellQuote(t.Name), endings(t.ref()))
}

// carryOn is what floe types into an agent that is back in its conversation after a restart.
func (t Task) carryOn() string {
	failed := ""
	if t.Failure.Failed() {
		failed = " Before that, " + t.Failure.said() + "."
	}
	return fmt.Sprintf("[floe] floe was restarted while you worked on your task %q, which cut off what you were at.%s See how far you got, and go on with it; floe task show %s prints it.\n%s",
		t.Name, failed, shellQuote(t.Name), endings(t.ref()))
}

// askTheUser is what the leader of a task that stopped as noFurther says is told.
func (t Task) askTheUser() string {
	return fmt.Sprintf("Whether to give %q again or to drop it is for the user to decide, as it may be what ends floe: ask them, and do not give it again by yourself.\n", t.Name)
}

// RestartNews is what floe types into the leader of these jobs about what it did after a
// restart with the tasks that were cut off.
func (js *Jobs) RestartNews(jobs []Job) string {
	var b strings.Builder
	b.WriteString("[floe] floe was restarted, which cut off agents at work for you. It has seen to that by itself.\n")
	stopped := false
	var ask strings.Builder
	for _, j := range jobs {
		if j.Name == "" {
			b.WriteString("Of the tasks you gave:\n")
		} else {
			fmt.Fprintf(&b, "Of the job %q:\n", j.Name)
		}
		for _, t := range j.recovered() {
			switch t.Recovery {
			case AgentBack, CarriedOn:
				fmt.Fprintf(&b, "- %q carries on, as its agent is back in its conversation.\n", t.Name)
			case AgentAnew, BegunAgain:
				fmt.Fprintf(&b, "- %q begins again, with a new agent in the same window and folder.\n", t.Name)
			case GivenUp:
				fmt.Fprintf(&b, "- %q stopped, and may not be done: %s.\n", t.Name, strings.TrimSuffix(t.Report.Or(js.place(j.Leader.Pane), withheld), "."))
				if t.noUse() {
					ask.WriteString(t.askTheUser())
				} else {
					stopped = true
				}
			}
		}
	}
	b.WriteString(ask.String())
	if stopped {
		which := "what stopped"
		if ask.Len() > 0 {
			which = "what else stopped"
		}
		b.WriteString("Decide what becomes of " + which + ": floe task give has another agent do it, under the same name. ")
	}
	b.WriteString("floe tells you of the others as ever, so there is nothing to do for them.")
	return b.String()
}

// tried says how often a task was tried, and how that went last.
func (t Task) tried(last string) string {
	if t.Tries > 1 {
		return fmt.Sprintf("it was tried %d times, and the last time %s", t.Tries, last)
	}
	return last
}

// sentence is s as one that another can follow, though an agent may have ended it.
func sentence(s string) string { return strings.TrimRight(s, ". ") + ". " }

func (f CheckFailure) said() string {
	if f.Review {
		return "a reviewer found a problem, and the command that shows it failed, " + f.How
	}
	return "its check failed, " + f.How
}

// printed has the end of what a check that failed printed, marked as not floe's words.
func (f CheckFailure) printed(reader heard.Sandbox) string {
	output := f.Output.Or(reader, withheld)
	if f.Scope && output != "" {
		return "> " + strings.ReplaceAll(output, "\n", "\n> ") + "\n"
	}
	if output == "" {
		return "It printed nothing.\n"
	}
	return "The end of what it printed:\n> " + strings.ReplaceAll(output, "\n", "\n> ") + "\n"
}

// setback is what floe types into an agent whose task is not done, as its check failed.
func (t Task) setback(out outside) string {
	left := fmt.Sprintf("You have %d tries left.", t.TriesLeft())
	if t.TriesLeft() == 1 {
		left = "This is the last try: if the check fails again, the task stops."
	}
	if t.Failure.Scope {
		return t.scopeSetback(left, out)
	}
	if t.Failure.Review {
		return t.reviewSetback(left, out)
	}
	return fmt.Sprintf(`[floe] Your task %q is not done yet: its check failed, %s. The check is:
%s
%s
Put that right and say again that the task is finished, and floe runs the check again. %s
%s`, t.Name, t.Failure.How, t.Check, t.Failure.printed(out.place(t.Agent.Pane)), left, endings(t.ref()))
}

// resumption is what floe types into an agent that is to go on after a turn that failed.
func (t Task) resumption(out outside) string {
	if t.Untold {
		return t.setback(out)
	}
	return fmt.Sprintf("[floe] Your last turn failed before your task %q was finished. Go on with it where you left off; floe task show %s prints it.\n%s",
		t.Name, shellQuote(t.Name), endings(t.ref()))
}

// Charge is what floe types into the agent that it opened to lead a job, for by.
func (j Job) Charge(by Party) string {
	var b strings.Builder
	begun := ""
	if !by.IsUser() {
		begun = ", which the agent in " + by.known() + " began and not the user"
	}
	fmt.Fprintf(&b, "[floe] You lead the job %q%s. Its goal is:\n%s\n", j.Name, begun, j.Goal)
	if len(j.Tasks) == 0 {
		fmt.Fprintf(&b, `
It has no tasks yet: plan them, all in one file, with one review for each piece of work that needs one. The job's file is %s at the root of the project: write it with the same job and goal if it is not there, add a task for each part, and run: floe job apply FILE
floe then opens an agent for each task. floe job help says what goes in the file.
`, JobFile(j.Name))
	} else {
		b.WriteString("\nIts tasks, which floe hands to an agent each, in turn:\n")
		for _, t := range j.Tasks {
			b.WriteString("- " + t.Name)
			for i, first := range t.WaitsFor(j.Tasks) {
				b.WriteString([]string{", after ", " and "}[min(i, 1)] + first.Name)
			}
			b.WriteString("\n")
		}
		fmt.Fprintf(&b, "floe job show %s says how they get on, and floe task show NAME prints one.\n", shellQuote(j.Name))
	}
	if len(j.Criteria) > 0 {
		b.WriteString("\nThe job is done once all of this holds. floe runs the checks when all tasks are done:\n")
		for _, c := range j.Criteria {
			b.WriteString("- " + c.told() + "\n")
		}
	}
	if settled := j.settled(); settled != "" {
		b.WriteString("\n" + settled + "The agent of each task is told them too.\n")
	}
	b.WriteString(`
Do not wait for them: end your turn, and floe tells you when a task is done, stuck or stopped. Help those that are stuck. Hold to the plan: a fix goes back to its author, and what the goal does not ask for goes in your report, for the user to decide. Their questions come to you: answer what is settled already, and ask the user the rest, here. Once all are done, judge whether the goal is met and report to the user, here. `)
	b.WriteString(j.showProof())
	return b.String()
}

// showProof has a leader bring the user the job's proof apart from its own account, as
// only what floe itself words can be taken for what floe saw. It is the Markdown form in
// the report too: a fence that an agent writes can end early at backticks in a criterion.
func (j Job) showProof() string {
	return fmt.Sprintf("In that report, and in the pull request if you open one, show what floe job proof %s --markdown prints, as floe prints it, with your own judgment beside it and not in it.", shellQuote(j.Name))
}

// told is a criterion in a line: what it says, and the check that shows it.
func (c Criterion) told() string {
	switch {
	case c.Name == "":
		return "its check: " + c.Check
	case c.Check == "":
		return fmt.Sprintf("%s: %s (no check shows this: judge it)", c.Name, c.Says)
	case c.Says == "":
		return fmt.Sprintf("%s, by the check: %s", c.Name, c.Check)
	}
	return fmt.Sprintf("%s: %s (by the check: %s)", c.Name, c.Says, c.Check)
}

// CheckReport says how the job's checks failed, for whoever is to put that right.
func (j Job) CheckReport() string {
	var b strings.Builder
	for i, c := range j.Failed() {
		if i > 0 {
			b.WriteString("Also, ")
		}
		fmt.Fprintf(&b, "%s of the job %q failed, %s. ", c.Called(), j.Name, c.Failure.How)
		if c.Says != "" {
			fmt.Fprintf(&b, "It is to show: %s\n", c.Says)
		}
		fmt.Fprintf(&b, "The check is:\n%s\n%s", c.Check, c.Failure.printed(heard.Nowhere))
	}
	return b.String()
}

// Outcome is what the leader is told once all tasks of a job are done, and its check ran.
func (j Job) Outcome() string {
	if j.FailedCheck() {
		return fmt.Sprintf(`All tasks of the job %q are done, but %s
The job is not done until %s. Decide what to do: give the fix to the agent whose work it is, with floe task give, or correct the check in the job's file if that is what is wrong, and run floe job apply again. floe then runs %s again, once all tasks are done. If you leave it failed, tell the user and show what floe job proof %s --markdown prints, as floe prints it. The job's goal is:
%s`,
			j.Name, j.CheckReport(), plural(j.checks(), "its check passes", "all of its checks pass"), plural(j.checks(), "it", "them"), shellQuote(j.Name), j.Goal)
	}
	passed := ""
	if j.HasChecks() && j.checked() && j.CheckID != 0 {
		passed = plural(j.checks(), ", and its check passed", fmt.Sprintf(", and its %d checks passed", j.checks()))
	}
	judge := ""
	if judged := j.Judged(); len(judged) > 0 {
		judge = "\nNo check shows these, which are part of it:\n"
		for _, c := range judged {
			judge += fmt.Sprintf("- %s: %s\n", c.Name, c.Says)
		}
		judge = strings.TrimSuffix(judge, "\n")
	}
	return fmt.Sprintf(`All tasks of the job %q are done, %d of %d%s. Its goal is:
%s%s
Judge whether that is met, and report to the user. %s Only what the goal lacks gets a task, under a new name in the job's file. Name what else you would do in your report: the user decides.`,
		j.Name, j.Done(), len(j.Tasks), passed, j.Goal, judge, j.showProof())
}

// checks counts the criteria that a check shows.
func (j Job) checks() int { return len(j.Criteria) - len(j.Judged()) }

func plural(n int, one, more string) string {
	if n == 1 {
		return one
	}
	return more
}

// told is how a leader is told of a task: one of a job with a name need not be from it.
func (j *Job) told(t Task, reader heard.Sandbox) string {
	if j.Name == "" {
		return fmt.Sprintf("The task %q you gave %s", t.Name, t.Agent.called(reader))
	}
	where := ""
	if target := t.Agent.Target(); target != "" {
		where = " in " + target
	}
	return fmt.Sprintf("The task %q%s, of the job %q,", t.Name, where, j.Name)
}

// Asked is a question that the agent of a task asks its leader.
type Asked struct {
	Task     Task
	Question heard.Heard[*Question]
}

// Ask is what the leader is told of questions, each with how to answer it.
func (js *Jobs) Ask(asked []Asked) string {
	var b strings.Builder
	for _, a := range asked {
		j := js.jobOf(a.Task)
		reader := js.place(j.Leader.Pane)
		q, ok := a.Question.Within(reader)
		if !ok {
			fmt.Fprintf(&b, "%s waits for the user's answer to what it asks. %s\n", j.told(a.Task, reader), withheld)
			continue
		}
		fmt.Fprintf(&b, "%s waits for your answer. Its agent asks:\n%s\nTo answer, run: %s\n",
			j.told(a.Task, reader), quoted(heard.Outside(q.text()), heard.Nowhere, "floe agent list --json"), q.howToAnswer(a.Task.Agent.Target()))
	}
	b.WriteString("Answer what is settled already, or ask another agent that may know. Otherwise ask the user here, with what you recommend, and do not guess. floe tells you of a question once.")
	return b.String()
}

// tidings is what the job's leader is told of a task that is done, stuck or stopped.
func (j *Job) tidings(t Task, reader heard.Sandbox) string {
	var b strings.Builder
	more := "floe task show " + shellQuote(t.Name)
	switch t.State {
	case TaskDone:
		fmt.Fprintf(&b, "%s is done. It reported:\n%s\n", j.told(t, reader), quoted(t.Report, reader, more))
		if t.Unreviewed() {
			fmt.Fprintf(&b, "It was to be reviewed, and floe says of that: %s.\n", t.ReviewText())
		}
	case TaskStuck:
		fmt.Fprintf(&b, "%s is stuck. It said:\n%s\nTo help it, run: floe agent prompt %s \"ANSWER\"\n", j.told(t, reader), quoted(t.Report, reader, more), shellQuote(t.Agent.Target()))
	default:
		fmt.Fprintf(&b, "%s stopped, and may not be done: %s.\n", j.told(t, reader), strings.TrimSuffix(t.Report.Or(reader, withheld), "."))
		if t.Failure.Failed() {
			b.WriteString(t.Failure.printed(reader))
		}
		if t.noUse() {
			b.WriteString(t.askTheUser())
		}
	}
	return b.String()
}

// progress is what its leader is told of how far the job is, with news of its tasks.
func (j *Job) progress(now time.Time) string {
	var b strings.Builder
	which := "tasks you gave"
	if j.Name != "" {
		which = fmt.Sprintf("tasks of the job %q", j.Name)
	}
	fmt.Fprintf(&b, "\n%d of the %d %s are done.", j.Done(), len(j.Tasks), which)
	if j.Checking() {
		b.WriteString(plural(j.checks(), " The job is once its check passes: floe runs that now, or once the checks before it have ended, and tells you what comes of it.",
			" The job is once its checks pass: floe runs them now, or once the checks before them have ended, and tells you what comes of them."))
	}
	if grown := j.grown(now); grown != "" {
		b.WriteString(" " + grown)
	}
	return b.String()
}

// Tidings is what floe types into an agent about the tasks of the jobs it leads, what
// their agents ask, and those jobs that are finished with them. A job that has grown
// beyond what it began with comes with what it has taken by now.
func (js *Jobs) Tidings(news []Task, asked []Asked, finished []Job, now time.Time) string {
	var b strings.Builder
	b.WriteString("[floe] ")
	if len(asked) > 0 {
		b.WriteString(js.Ask(asked))
		if len(news) > 0 || len(finished) > 0 {
			b.WriteString("\n\n")
		}
	}
	for i, t := range news {
		if i > 0 {
			b.WriteString("\n")
		}
		b.WriteString(js.jobOf(t).tidings(t, js.place(js.jobOf(t).Leader.Pane)))
		for _, o := range js.Tasks() {
			if t.State != TaskDone && slices.Contains(o.After, t.ID) && o.State == TaskWaiting {
				fmt.Fprintf(&b, "%q waits for it.\n", o.Name)
			}
		}
	}
	if slices.ContainsFunc(news, func(t Task) bool { return t.State == TaskDone }) {
		b.WriteString("If a report leaves a question open, settle it if that is agreed already, or ask the user.\n")
	}
	if slices.ContainsFunc(news, func(t Task) bool {
		return t.State == TaskDone && !js.jobOf(t).AllDone()
	}) {
		b.WriteString("Keep to your plan: a fix goes back to its author with floe task give, and whoever found the problem confirms it.\n")
	}
	for _, job := range js.jobs {
		in := func(id JobID) bool { return slices.ContainsFunc(news, func(t Task) bool { return t.Job == id }) }
		// Of the jobs without a name, which it cannot tell apart, only the newest.
		later := slices.ContainsFunc(js.jobs, func(o *Job) bool { return o.Name == "" && o.ID > job.ID && in(o.ID) })
		if !in(job.ID) || job.Name == "" && later || slices.ContainsFunc(finished, func(j Job) bool { return j.ID == job.ID }) {
			continue
		}
		b.WriteString(job.progress(now))
	}
	for i, j := range finished {
		if i > 0 || len(news) > 0 {
			b.WriteString("\n")
		}
		b.WriteString(j.Outcome())
		if grown := j.grown(now); grown != "" {
			b.WriteString("\n" + grown)
		}
	}
	return b.String()
}

// shellQuote quotes s for a shell if it has to be.
func shellQuote(s string) string {
	if s != "" && !strings.ContainsFunc(s, func(r rune) bool {
		return !strings.ContainsRune("abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789-_./:", r)
	}) {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}
