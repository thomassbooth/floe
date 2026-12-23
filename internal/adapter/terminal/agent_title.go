package terminal

import "strings"

// agentTask is what the agent of a kind says in its title that it works on, or
// "" if it does not say.
func agentTask(kind, title string) string {
	for _, a := range agentPrograms {
		if a.kind == kind && a.task != nil {
			return a.task(title)
		}
	}
	return ""
}

// claudeTask reads "✳ Fix the login", with a spinner for the star at work.
func claudeTask(title string) string {
	sign, task, _ := strings.Cut(title, " ")
	if !claudeSign.MatchString(sign) || task == "Claude Code" {
		return ""
	}
	return strings.TrimSpace(task)
}

// codexTask reads "⠹ Fix the login | project", which leaves out the task until
// there is one. The user can have Codex show other things as well, but nothing
// tells those apart, so what comes first counts.
func codexTask(title string) string {
	items := strings.Split(title, " | ")
	if codexAsks.MatchString(items[0]) {
		items = items[1:]
	}
	if len(items) < 2 {
		return ""
	}
	return strings.TrimSpace(brailleSpinner.ReplaceAllString(items[0], ""))
}

// openCodeTask reads "OC | Fix the login", or "OpenCode" without a task.
func openCodeTask(title string) string {
	task, _ := strings.CutPrefix(title, "OC | ")
	if task == title {
		return ""
	}
	return strings.TrimSpace(task)
}
