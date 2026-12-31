package hooks

import (
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/thomassbooth/floe/internal/agentscreen"
	"github.com/thomassbooth/floe/internal/harness"
)

// callHooks has, for each harness whose questions floe answers, what its hook
// gets on stdin when it is about to ask one.
var callHooks = map[string]string{
	harness.Claude:     `{"hook_event_name":"PreToolUse","session_id":"s","tool_name":"Bash","tool_use_id":"c","tool_input":{"command":"ls"}}`,
	harness.Codex:      `{"hook_event_name":"PreToolUse","session_id":"s","turn_id":"t","tool_name":"Bash","tool_use_id":"c","tool_input":{"command":"ls"}}`,
	harness.Gemini:     `{"hook_event_name":"BeforeTool","session_id":"s","cwd":"/src","tool_name":"run_shell_command","tool_input":{"command":"ls"}}`,
	harness.Qwen:       `{"hook_event_name":"PreToolUse","session_id":"s","cwd":"/src","tool_name":"run_shell_command","tool_use_id":"c","tool_input":{"command":"ls"}}`,
	harness.Maki:       `{"event":"PermissionPrompt","session_id":"s","cwd":"/","tool":"bash","tool_id":"c","input":{"command":"ls"},"scopes":["ls"]}`,
	harness.Kimi:       `{"hook_event_name":"PermissionRequest","session_id":"s","client_type":"kimi_code_cli","agent_id":"main","tool_name":"Bash","tool_call_id":"c","display":{"cwd":"/tmp"},"tool_input":{"command":"ls"}}`,
	harness.MastraCode: `{"hook_event_name":"PermissionRequest","session_id":"s","run_id":"r","cwd":"/tmp","permission_kind":"tool_approval","tool_call_id":"c","tool_name":"execute_command","tool_input":{"command":"ls"}}`,
	harness.Grok:       `{"hook_event_name":"PreToolUse","sessionId":"s","toolName":"run_terminal_command","toolUseId":"c","toolInput":{"command":"ls","description":"List"},"cwd":"/w"}`,
}

func TestTheHooksAreOfKnownHarnesses(t *testing.T) {
	t.Parallel()
	names := slices.Collect(maps.Keys(callHooks))
	for _, h := range Harnesses() {
		names = append(names, h.Name)
	}
	for _, name := range names {
		if _, ok := harness.Named(name); !ok {
			t.Errorf("%q is not in internal/harness", name)
		}
	}
}

// An answer that is typed takes a driver, which reads the dialog too, and hooks
// that tell which call the dialog is about. One without the other does nothing.
// One by the ID of the request takes only a plugin that speaks floe's own words.
func TestQuestionsCanBeAnsweredOrNot(t *testing.T) {
	t.Parallel()
	for _, h := range harness.All() {
		_, reads := agentscreen.DriverFor(h.Name)
		hooked, ok := HarnessNamed(h.Name)
		if hooked.Answers && hooked.Read != nil {
			t.Errorf("%s: only what speaks floe's own words is answered by request", h.Name)
		}
		if !reads {
			continue
		}
		if !ok {
			t.Errorf("%s: floe reads its dialogs but no hooks", h.Name)
			continue
		}
		said, err := hooked.Read([]byte(callHooks[h.Name]))
		if err != nil || said.Call == nil {
			t.Errorf("%s: its hook in callHooks announces no tool call: %+v, %v", h.Name, said, err)
		}
	}
}

// The docs say which agents have hooks and can be answered, as the tables have it. The
// other columns are checked in internal/agentscreen.
func TestTheDocsSayWhatFloeCanDoWithEachHarness(t *testing.T) {
	t.Parallel()
	docs, err := os.ReadFile("../../../docs/coding-agents.md")
	if err != nil {
		t.Fatal(err)
	}
	readme, err := os.ReadFile("../../../README.md")
	if err != nil {
		t.Fatal(err)
	}
	_, table, _ := strings.Cut(string(docs), "\n\n| Agent | Name | Screen | Title | Hooks | Answers |\n|---|---|---|---|---|---|\n")
	table, _, _ = strings.Cut(table, "\n\n")
	rows := strings.Split(table, "\n")
	yes := func(can bool) string {
		if can {
			return "yes"
		}
		return "-"
	}
	if len(rows) != len(harness.All()) {
		t.Fatalf("docs/coding-agents.md has %d agents, want %d", len(rows), len(harness.All()))
	}
	var answered, followed, seen []string
	for i, h := range harness.All() {
		hook, hooked := HarnessNamed(h.Name)
		_, typed := agentscreen.DriverFor(h.Name)
		answers := typed || hook.Answers
		begins, ends := fmt.Sprintf("| %s | `%s` | ", h.Product, h.Name), fmt.Sprintf(" | %s | %s |", yes(hooked), yes(answers))
		if !strings.HasPrefix(rows[i], begins) || !strings.HasSuffix(rows[i], ends) {
			t.Errorf("docs/coding-agents.md has the row\n%s\nwhich should be\n%s...%s", rows[i], begins, ends)
		}
		switch {
		case answers:
			answered = append(answered, h.Product)
		case hooked:
			followed = append(followed, h.Product)
		default:
			seen = append(seen, h.Product)
		}
	}
	short := fmt.Sprintf("| floe can | Agents |\n|---|---|\n"+
		"| Follow them by their hooks and answer them | %s |\n"+
		"| Follow them by their hooks | %s |\n"+
		"| Tell from the screen how they are doing | %s |\n",
		strings.Join(answered, ", "), strings.Join(followed, ", "), strings.Join(seen, ", "))
	if !strings.Contains(string(readme), "\n\n"+short+"\n") {
		t.Errorf("the table in README.md should be:\n\n%s", short)
	}
}
