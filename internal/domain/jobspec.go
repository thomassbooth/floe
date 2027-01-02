package domain

import (
	"fmt"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// JobSpec is a job as someone wrote it down: a goal, and the tasks that lead to it.
type JobSpec struct {
	Name string
	Goal string
	// Leader is the program that leads the job and its arguments, or empty.
	Leader []string
	// Check is a shell command to run once all tasks are done, or "". It is short for
	// one criterion without a name, and there are no Criteria then.
	Check string
	// Criteria are what has to hold once all tasks are done, in the order they were written.
	Criteria []CriterionSpec
	// Frozen are globs for what no task may change in its worktree.
	Frozen []string
	// Decisions are what is settled already, which every agent of the job is told.
	Decisions []string
	// Tasks are in the order they were written. There are none if the leader
	// is to plan them.
	Tasks []TaskSpec
	// Sandbox asks for the job to be in a sandbox: its agents, its checks and its reviewers.
	Sandbox bool
}

// JobFile is where a job of that name is written down, from the root of its project.
func JobFile(job string) string {
	return ".floe/jobs/" + strings.ReplaceAll(job, "/", "-") + ".yaml"
}

// TaskSpec is one agent's part of a JobSpec.
type TaskSpec struct {
	Name string
	// Agent is the program to start and its arguments.
	Agent  []string
	Prompt string
	// After names the tasks that have to be done first.
	After []string
	// Check is a shell command that has to pass before the task is done, or "".
	Check string
	Retry Retry
	// Worktree is the branch to work on, or "" for the job's folder.
	Worktree string
	// Touches are globs for all that the task may change in its worktree, or none.
	Touches []string
	// Review is the program that reviews the task once its check has passed, and its
	// arguments, or empty.
	Review []string
}

// DefaultRetries is how often a failed task is tried again if nothing else was said.
const DefaultRetries = 3

// Retry is how often to try a failed task again. The zero Retry says nothing of
// it. It is no pointer, as gob cannot tell one to 0 from nil.
type Retry struct {
	Set   bool
	Times int
}

// Max is Times, or the default if it was left out.
func (r Retry) Max() int {
	if !r.Set {
		return DefaultRetries
	}
	return r.Times
}

// SpecMistake is something wrong with a JobSpec.
type SpecMistake struct {
	// Task is the index of the task it is in, or -1 if it is about the job itself.
	Task int
	// Field is what a job file calls the field, such as "goal" or "after". It is
	// "name" for a task's name.
	Field string
	// Text says what is wrong and what to do about it.
	Text string
}

// Validate returns every mistake that can be told from the spec alone. Whether
// programs and branches exist is for whoever carries it out.
func (s JobSpec) Validate() []SpecMistake {
	var out []SpecMistake
	at := -1
	add := func(field, text string) {
		if text != "" {
			out = append(out, SpecMistake{Task: at, Field: field, Text: text})
		}
	}
	add("job", nameMistake("the job", s.Name))
	add("goal", textMistake("the job's goal", s.Goal, true))
	add("leader", commandMistake("the job's leader", s.Leader, false))
	add("check", textMistake("the job's check", s.Check, false))
	if s.Check != "" && len(s.Criteria) > 0 {
		add("check", "the job has a check and criteria as well: make the check one of the criteria, under a name of its own")
	}
	for i, c := range s.Criteria {
		who := fmt.Sprintf("the criterion %q", c.Name)
		first := slices.IndexFunc(s.Criteria, func(o CriterionSpec) bool { return o.Name == c.Name })
		if text := nameMistake("a criterion", c.Name); text != "" {
			add(CriterionField(i, "name"), text)
		} else if first != i {
			add(CriterionField(i, "name"), fmt.Sprintf("there are two criteria called %q: rename one", c.Name))
		}
		add(CriterionField(i, "says"), textMistake("what "+who+" says", c.Says, false))
		add(CriterionField(i, "check"), textMistake(who+"'s check", c.Check, false))
		switch {
		case c.Says == "" && c.Check == "":
			add(CriterionField(i, ""), who+" is empty: write what has to hold after says, a command that shows it after check, or both")
		case c.Check == "" && c.Before != BeforeAny:
			add(CriterionField(i, "before"), who+" has a before, but no check that floe could run then: add its check, or take out before")
		}
	}
	add("frozen", globsMistake("frozen", s.Frozen))
	decisionsMistakes(s.Decisions, add)
	if len(s.Tasks) == 0 && len(s.Leader) == 0 {
		add("tasks", "the job has no tasks and no leader to plan them: add tasks, or a leader")
	}

	index := make(map[string]int, len(s.Tasks))
	for i, t := range s.Tasks {
		if _, taken := index[t.Name]; !taken {
			index[t.Name] = i
		}
	}
	for i, t := range s.Tasks {
		at = i
		who := fmt.Sprintf("the task %q", t.Name)
		if text := nameMistake("a task", t.Name); text != "" {
			add("name", text)
		} else if index[t.Name] != i {
			add("name", fmt.Sprintf("there are two tasks called %q: rename one", t.Name))
		}
		add("agent", commandMistake(who+"'s agent", t.Agent, true))
		add("prompt", textMistake(who+"'s prompt", t.Prompt, true))
		add("check", textMistake(who+"'s check", t.Check, false))
		if t.Retry.Set && t.Retry.Times < 0 {
			add("retry", fmt.Sprintf("%s's retry is %d: write 0 to never try again, or how often to", who, t.Retry.Times))
		}
		add("worktree", branchMistake(who, t.Worktree))
		add("touches", globsMistake(who+"'s touches", t.Touches))
		add("review", commandMistake(who+"'s review", t.Review, false))
		if len(t.Review) > 0 && t.Worktree == "" {
			add("review", who+" has a review but no worktree, and a reviewer gets a checkout of what the task's branch has, which takes a git worktree of its own: add worktree: BRANCH, or take out review")
		}
		shares := slices.IndexFunc(s.Tasks[:i], func(o TaskSpec) bool { return o.Worktree == t.Worktree })
		switch {
		case t.Worktree == "" && len(t.Touches) > 0:
			add("touches", who+" has touches but no worktree, and floe can tell what a task changed only in a git worktree of its own: add worktree: BRANCH, or take out touches")
		case t.Worktree == "" && len(s.Frozen) > 0:
			add("worktree", who+" has no worktree, and with frozen in the file floe has to tell what each task changed, which it can only in a git worktree of its own: add worktree: BRANCH")
		case t.Worktree != "" && shares >= 0 && (len(s.Frozen) > 0 || len(t.Touches)+len(s.Tasks[shares].Touches) > 0):
			add("worktree", fmt.Sprintf("%s shares the worktree %q with %q, so floe could not tell which of them changed what: give each a branch of its own", who, t.Worktree, s.Tasks[shares].Name))
		}
		for _, name := range t.After {
			if _, ok := index[name]; !ok {
				add("after", fmt.Sprintf("%s comes after %q, which is no task in this file: correct the name, or add that task", who, name))
			} else if name == t.Name {
				add("after", who+" comes after itself: take it out of its own after")
			}
		}
	}
	for _, circle := range s.circles(index) {
		at = circle[0]
		names := make([]string, 0, len(circle)+1)
		for _, i := range circle {
			names = append(names, fmt.Sprintf("%q", s.Tasks[i].Name))
		}
		add("after", fmt.Sprintf("these tasks wait for each other, so none can start: %s. Take one of them out of an after",
			strings.Join(append(names, names[0]), " after ")))
	}
	return out
}

// circles finds tasks that wait for each other, each task in one circle at most.
// One that shares tasks with another may only show once that is mended.
func (s JobSpec) circles(index map[string]int) [][]int {
	const (
		unseen = iota
		onPath
		finished
	)
	state := make([]int, len(s.Tasks))
	var path []int
	var out [][]int
	var walk func(i int) (found bool)
	walk = func(i int) bool {
		state[i] = onPath
		path = append(path, i)
		defer func() {
			state[i] = finished
			path = path[:len(path)-1]
		}()
		for _, name := range s.Tasks[i].After {
			next, ok := index[name]
			if !ok || next == i {
				continue
			}
			switch state[next] {
			case onPath:
				out = append(out, slices.Clone(path[slices.Index(path, next):]))
				return true
			case unseen:
				if walk(next) {
					return true
				}
			}
		}
		return false
	}
	for i := range s.Tasks {
		if state[i] == unseen {
			walk(i)
		}
	}
	return out
}

// nameMistake says what is wrong with a name, which people type in commands and
// read in lists.
func nameMistake(whose, name string) string {
	switch {
	case strings.TrimSpace(name) == "":
		return whose + " has no name: give it a short one"
	case utf8.RuneCountInString(name) > maxTaskName:
		return fmt.Sprintf("the name %q is too long: use %d characters at most", CleanAgentText(name, maxTaskName), maxTaskName)
	case CleanAgentText(name, maxTaskName) != name:
		return fmt.Sprintf("the name %q has characters that do not show, or more spaces than it needs: use plain words", name)
	case strings.HasPrefix(name, "-"):
		return fmt.Sprintf("the name %q starts with a dash, so commands would take it for a flag: start it with a letter", name)
	}
	return ""
}

func textMistake(what, text string, required bool) string {
	switch {
	case text == "" && !required:
		return ""
	case strings.TrimSpace(text) == "":
		return what + " is missing or empty: write it down"
	case strings.ContainsFunc(text, hidden):
		return what + " has control characters, which do not show: take them out"
	case utf8.RuneCountInString(text) > maxAnswer:
		return fmt.Sprintf("%s is too long: use %d characters at most, and put the rest in a file it can point to", what, maxAnswer)
	}
	return ""
}

func commandMistake(what string, args []string, required bool) string {
	switch {
	case len(args) == 0 && !required:
		return ""
	case len(args) == 0 || strings.TrimSpace(args[0]) == "":
		return what + " is missing or names no program: write the command that starts it"
	}
	return textMistake(what, strings.Join(args, " "), true)
}

// branchMistake leaves it to git which names it allows, but for those that are
// no name at all or that git would take for a flag.
func branchMistake(who, branch string) string {
	if branch == "" {
		return ""
	}
	if strings.HasPrefix(branch, "-") || strings.ContainsFunc(branch, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) {
		return fmt.Sprintf("%s's worktree %q cannot be a branch: use a name without spaces that does not start with a dash", who, branch)
	}
	return ""
}

func hidden(r rune) bool { return unicode.IsControl(r) && r != '\n' && r != '\t' }
