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
	if !job.Leader.IsUser() {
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

// Tidings is what floe types into the agent in pane about the
// tasks of the jobs it leads.
func (js *Jobs) Tidings(news []Task) string {
	var b strings.Builder
	for i, t := range news {
		if i == 0 {
			b.WriteString("[floe] ")
		} else {
			b.WriteString("\n")
		}
		more := "floe task show " + shellQuote(t.Name)
		switch t.State {
		case TaskDone:
			fmt.Fprintf(&b, "The task %q you gave %s is done. It reported:\n%s\n", t.Name, t.Agent.Name, quoted(t.Report, more))
		case TaskStuck:
			fmt.Fprintf(&b, "The task %q you gave %s is stuck. It said:\n%s\nTo help it, run: floe agent prompt %s \"ANSWER\"\n", t.Name, t.Agent.Name, quoted(t.Report, more), shellQuote(t.Agent.Target()))
		default:
			fmt.Fprintf(&b, "The task %q you gave %s stopped, and may not be done: %s.\n", t.Name, t.Agent.Name, strings.TrimSuffix(t.Report, "."))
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
		if !in(job.ID) || job.Name == "" && later {
			continue
		}
		which := "tasks you gave"
		if job.Name != "" {
			which = fmt.Sprintf("tasks of the job %q", job.Name)
		}
		fmt.Fprintf(&b, "\n%d of the %d %s are done.", job.Done(), len(job.Tasks), which)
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
