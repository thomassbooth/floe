package hooks

import (
	"encoding/json"
	"fmt"

	"github.com/thomassbooth/floe/internal/domain"
)

// claudeOutput is the JSON a hook prints for Claude Code to act on.
type claudeOutput struct {
	HookSpecificOutput claudeContext `json:"hookSpecificOutput"`
}

type claudeContext struct {
	HookEventName     string `json:"hookEventName"`
	AdditionalContext string `json:"additionalContext"`
}

// ClaudeAddsContext reports whether the hook adds to the agent's context:
// on each of its prompts it tells the agent its window's name, since the
// skill's advice to name the window is easily forgotten, and the name is
// what the user sees in the title, the tab and the sidebar.
func ClaudeAddsContext(in ClaudeInput) bool {
	return in.Event == "UserPromptSubmit" && in.AgentID == ""
}

// ClaudeContext is what the hook prints when ClaudeAddsContext, for the
// agent in window w.
func ClaudeContext(w domain.WindowInfo) []byte {
	const how = `in one to three short words, like a branch name: floe rename-window "fix login"`
	text := fmt.Sprintf("You are in floe window %s, which has no name yet. Name it after your task %s", w.Target(), how)
	if w.Named {
		text = fmt.Sprintf("You are in floe window %s, named %q. If this prompt starts a different task, rename it %s. Otherwise leave the name as it is.", w.Target(), w.Label, how)
	}
	out, _ := json.Marshal(claudeOutput{claudeContext{HookEventName: "UserPromptSubmit", AdditionalContext: text}})
	return out
}
