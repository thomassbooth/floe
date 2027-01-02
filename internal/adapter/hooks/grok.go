package hooks

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/thomassbooth/floe/internal/harness"
)

var grokEvents = []string{
	"UserPromptSubmit", "PreToolUse", "PostToolUse", "PostToolUseFailure", "PermissionDenied",
	"Notification", "Stop", "StopFailure", "StopCancelled", "SubagentStart", "SubagentStop", "SessionEnd",
}

// grokCommand gives FLOE_PANE a default, or Grok reports a failed hook outside
// floe: it runs none that names a variable that is not set.
func grokCommand() string {
	return strings.Replace(reportCommand(harness.Grok), `"$FLOE_PANE"`, `"${FLOE_PANE:-}"`, 1)
}

// grokFiles go in a directory of which Grok reads every file and trusts them all.
func grokFiles() ownFiles {
	events := object()
	for _, name := range grokEvents {
		events.set(name, &node{kind: arrayNode, items: []*node{commandGroup(grokCommand())}})
	}
	root := object()
	root.set("description", &node{scalar: "Installed by floe: tells it what Grok does. Outside floe it does nothing."})
	root.set("hooks", events)
	return ownFiles{{name: "floe.json", text: root.encode()}}
}

var grokHarness = Harness{
	Name:         harness.Grok,
	SettingsPath: GrokHooksDir,
	install:      func(home Home, dir string) (Change, error) { return grokFiles().install(home, dir) },
	uninstall:    func(home Home, dir string) (Change, error) { return grokFiles().uninstall(home, dir) },
	status:       func(home Home, dir string) (Status, error) { return grokFiles().status(home, dir) },
	Installed: `Grok CLI 1.0.4 or later in a floe window now tells floe what it does, from the
next time you start it. Outside floe the hooks do nothing.
`,
	Read:   readGrok,
	Shared: grokShared,
}

// GrokHooksDir is where Grok looks for the user's hooks.
func GrokHooksDir(getenv func(string) string) (string, error) {
	dir, err := homePath(getenv, getenv("GROK_HOME"), ".grok", "hooks")
	if err != nil {
		return "", fmt.Errorf("find Grok's hooks: %w", err)
	}
	return dir, nil
}

// grokShared is for Grok's leader, a process that several windows can share.
func grokShared(args []string) bool {
	return len(args) > 2 && slices.Equal(args[1:3], []string{"agent", "leader"})
}

// GrokInput is the part of a hook's stdin that floe reads.
type GrokInput struct {
	Event string `json:"hook_event_name"`
	// Session is a subagent's own in what that does, and then SubagentType is
	// set, except in PermissionDenied and Notification.
	Session      string `json:"sessionId"`
	SubagentType string `json:"subagentType"`
	SubagentID   string `json:"subagentId"`
	Description  string `json:"description"`
	Prompt       string `json:"promptId"`
	// PromptText is what the user typed, for UserPromptSubmit.
	PromptText string `json:"prompt"`
	Dir        string `json:"cwd"`

	ToolName   string          `json:"toolName"`
	ToolUseID  string          `json:"toolUseId"`
	ToolInput  json.RawMessage `json:"toolInput"`
	ToolResult json.RawMessage `json:"toolResult"`
	// InputCut means that ToolInput is not all of it.
	InputCut bool `json:"toolInputTruncated"`

	Notification string `json:"notificationType"`
	Message      string `json:"message"`

	Error       string `json:"error"`
	Details     string `json:"errorDetails"`
	LastMessage string `json:"lastAssistantMessage"`
	Background  []struct {
		ID   string `json:"id"`
		Type string `json:"type"`
	} `json:"backgroundTasks"`
}
