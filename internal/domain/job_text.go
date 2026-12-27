package domain

import (
	"fmt"
	"slices"
	"strings"
)

// maxTold bounds how much of a report floe types into another agent.
const maxTold = 4000

// quoted marks text from an agent as that, so that it does not pass for floe's
// or the user's words. more is the command that prints all of it.
func quoted(text, more string) string {
	cut := ""
	if r := []rune(text); len(r) > maxTold {
		text, cut = string(r[:maxTold]), "\n(cut short; all of it: "+more+")"
	}
	return "> " + strings.ReplaceAll(text, "\n", "\n> ") + cut
}

// Brief is what floe types into an agent to hand it a task.
func (js *Jobs) Brief(t Task) string {
	var b strings.Builder
	from := "the user"
	job, _ := js.Job(t.Job)
	switch {
	// Who wrote the task is not known: its leader, the user, or another agent.
	case job.Name != "" && job.Leader.IsUser():
		from = fmt.Sprintf("the job %q", job.Name)
	case job.Name != "":
		from = fmt.Sprintf("the job %q, which the agent in %s leads", job.Name, job.Leader.Name)
	case !job.Leader.IsUser():
		from = "the agent in " + job.Leader.Name + " and not the user"
	}
	fmt.Fprintf(&b, "[floe] Your task %q, from %s:\n\n%s\n", t.Name, from, t.Prompt)
	if job.Goal != "" {
		fmt.Fprintf(&b, "\nIt is part of the job %q, whose goal is:\n%s\n", job.Title(), job.Goal)
	}
	for _, id := range t.After {
		first, ok := js.Task(id)
		if !ok {
			continue
		}
		fmt.Fprintf(&b, "\nWhat came before it, %q by %s, reported:\n%s\n", first.Name, first.Agent.Name, quoted(first.Report, "floe task show "+shellQuote(first.Name)))
	}
	b.WriteString("\n" + endings)
	return b.String()
}

const endings = `When it is finished, run: floe task done "REPORT"
If you cannot go on, run: floe task stuck "WHY"`

// Reminder is what floe types into an agent that rests with its task open.
func (js *Jobs) Reminder(t Task) string {
	return fmt.Sprintf("[floe] Your task %q is still open. Go on with it if there is more to do; floe task show %s prints it.\n%s",
		t.Name, shellQuote(t.Name), endings)
}

// Charge is what floe types into the agent that it opened to lead a job, for by.
func (j Job) Charge(by Party) string {
	var b strings.Builder
	begun := ""
	if !by.IsUser() {
		begun = ", which the agent in " + by.Name + " began and not the user"
	}
	fmt.Fprintf(&b, "[floe] You lead the job %q%s. Its goal is:\n%s\n", j.Name, begun, j.Goal)
	if len(j.Tasks) == 0 {
		fmt.Fprintf(&b, `
It has no tasks yet: plan them. The job's file is %s at the root of the project: write it with the same job and goal if it is not there, add a task for each part, and run: floe job apply FILE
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
	b.WriteString(`
Do not wait for them: end your turn, and floe tells you when a task is done, stuck or stopped. Help those that are stuck. Once all are done, judge whether the goal is met and report to the user, here.`)
	return b.String()
}

// Outcome is what the leader is told once all of a job is done.
func (j Job) Outcome() string {
	return fmt.Sprintf(`All tasks of the job %q are done, %d of %d. Its goal is:
%s
Judge whether that is met, and report to the user. If something is missing, add a task for it under a new name to the job's file and run floe job apply again: what is done stays done.`,
		j.Name, j.Done(), len(j.Tasks), j.Goal)
}

// told is how a leader is told of a task: one of a job with a name need not be from it.
func (js *Jobs) told(t Task) string {
	job, _ := js.Job(t.Job)
	if job.Name == "" {
		return fmt.Sprintf("The task %q you gave %s", t.Name, t.Agent.Name)
	}
	where := ""
	if target := t.Agent.Target(); target != "" {
		where = " in " + target
	}
	return fmt.Sprintf("The task %q%s, of the job %q,", t.Name, where, job.Name)
}

// Tidings is what floe types into an agent about the tasks of the jobs it leads, and
// about those jobs that are finished with them.
func (js *Jobs) Tidings(news []Task, finished []Job) string {
	var b strings.Builder
	b.WriteString("[floe] ")
	for i, t := range news {
		if i > 0 {
			b.WriteString("\n")
		}
		more := "floe task show " + shellQuote(t.Name)
		switch t.State {
		case TaskDone:
			fmt.Fprintf(&b, "%s is done. It reported:\n%s\n", js.told(t), quoted(t.Report, more))
		case TaskStuck:
			fmt.Fprintf(&b, "%s is stuck. It said:\n%s\nTo help it, run: floe agent prompt %s \"ANSWER\"\n", js.told(t), quoted(t.Report, more), shellQuote(t.Agent.Target()))
		default:
			fmt.Fprintf(&b, "%s stopped, and may not be done: %s.\n", js.told(t), strings.TrimSuffix(t.Report, "."))
		}
		for _, o := range js.tasks {
			if t.State != TaskDone && slices.Contains(o.After, t.ID) && o.State == TaskWaiting {
				fmt.Fprintf(&b, "%q waits for it.\n", o.Name)
			}
		}
	}
	for _, job := range js.List() {
		in := func(id JobID) bool { return slices.ContainsFunc(news, func(t Task) bool { return t.Job == id }) }
		// Of the jobs without a name, which it cannot tell apart, only the newest.
		later := slices.ContainsFunc(js.jobs, func(o Job) bool { return o.Name == "" && o.ID > job.ID && in(o.ID) })
		if !in(job.ID) || job.Name == "" && later || slices.ContainsFunc(finished, func(j Job) bool { return j.ID == job.ID }) {
			continue
		}
		which := "tasks you gave"
		if job.Name != "" {
			which = fmt.Sprintf("tasks of the job %q", job.Name)
		}
		fmt.Fprintf(&b, "\n%d of the %d %s are done.", job.Done(), len(job.Tasks), which)
	}
	for i, j := range finished {
		if i > 0 || len(news) > 0 {
			b.WriteString("\n")
		}
		b.WriteString(j.Outcome())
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
