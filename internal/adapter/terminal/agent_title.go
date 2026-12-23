package terminal

import (
	"slices"
	"strings"

	"github.com/thomassbooth/floe/internal/harness"
)

// titleReader makes sense of what an agent says in its window's title.
type titleReader struct {
	// task reads what the agent works on, or is nil for one that does not say
	// it there.
	task func(title string) string
	// conversation reads the ID of the agent's conversation, or enough of its
	// beginning to tell it, from the arguments that resume it or from its
	// title. Either can be empty. It is nil for an agent that says neither.
	conversation func(resume []string, title string) string
}

var agentTitles = map[string]titleReader{
	harness.Claude:   {task: claudeTask},
	harness.Codex:    {task: codexTask, conversation: codexConversation},
	harness.OpenCode: {task: openCodeTask},
}

// agentTask is what the agent of a kind says in its title that it works on, or
// "" if it does not say.
func agentTask(kind, title string) string {
	if read := agentTitles[kind].task; read != nil {
		return read(title)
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
	items := strings.Split(brailleSpinner.ReplaceAllString(title, ""), " | ")
	if codexAsks.MatchString(items[0]) {
		items = items[1:]
	}
	items = slices.DeleteFunc(items, codexID.MatchString)
	if len(items) < 2 {
		return ""
	}
	return strings.TrimSpace(items[0])
}

// codexConversation goes by the command, "codex resume ID", which Codex only
// gives once a turn is over and never for some ways to start it. The title has
// the ID from the start, but only if the user chose that.
func codexConversation(resume []string, title string) string {
	if len(resume) > 2 && resume[1] == "resume" && codexID.MatchString(resume[2]) {
		return resume[2]
	}
	items := strings.Split(brailleSpinner.ReplaceAllString(title, ""), " | ")
	slices.Reverse(items)
	if i := slices.IndexFunc(items, codexID.MatchString); i >= 0 {
		return strings.TrimSuffix(items[i], "...")
	}
	return ""
}

// agentConversation is the conversation that the agent of a kind says it is in.
func agentConversation(kind string, resume []string, title string) string {
	if read := agentTitles[kind].conversation; read != nil {
		return read(resume, title)
	}
	return ""
}

// openCodeTask reads "OC | Fix the login", or "OpenCode" without a task.
func openCodeTask(title string) string {
	task, _ := strings.CutPrefix(title, "OC | ")
	if task == title {
		return ""
	}
	return strings.TrimSpace(task)
}
