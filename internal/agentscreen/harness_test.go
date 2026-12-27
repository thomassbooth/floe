package agentscreen

import (
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/thomassbooth/floe/internal/adapter/hooks"
	"github.com/thomassbooth/floe/internal/domain"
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

func TestTheTablesAreOfKnownHarnesses(t *testing.T) {
	var hooked []string
	for _, h := range hooks.Harnesses() {
		hooked = append(hooked, h.Name)
	}
	for table, names := range map[string][]string{
		"agents":           slices.Collect(maps.Keys(agents)),
		"hooks.harnesses":  hooked,
		"callHooks (test)": slices.Collect(maps.Keys(callHooks)),
		"seenScreens":      slices.Collect(maps.Keys(seenScreens)),
	} {
		for _, name := range names {
			if _, ok := harness.Named(name); !ok {
				t.Errorf("%s has %q, which is not in internal/harness", table, name)
			}
		}
	}
}

// seenScreens has, for each harness whose rules are marked seen, a screen for
// every state that they can tell.
var seenScreens = map[string][]screenCase{
	harness.Claude: {
		{name: "at rest", title: "✳ Count to 3000", want: domain.AgentIdle, screen: claudeInterrupted},
		{name: "at work", title: "◐ Count to 3000", want: domain.AgentWorking, screen: claudeIdle},
		{name: "asking", title: "✳ Count to 3000", want: domain.AgentBlocked, screen: claudeAsksToRun},
	},
}

func TestRulesMarkedSeenHaveAScreenForEachState(t *testing.T) {
	for kind := range agents {
		rules := rulesOf(kind)
		if !rules.seen {
			if len(seenScreens[kind]) > 0 {
				t.Errorf("%s has screens in seenScreens, but its rules are not marked seen", kind)
			}
			continue
		}
		shown := map[domain.AgentState]bool{}
		for _, c := range seenScreens[kind] {
			state, sure := agentState(kind, strings.Split(strings.TrimPrefix(c.screen, "\n"), "\n"), c.title)
			if state != c.want || !sure {
				t.Errorf("%s %s: state = %v, sure = %v; want %v, true", kind, c.name, state, sure, c.want)
			}
			shown[state] = true
		}
		for state, rs := range map[domain.AgentState][]screenRule{
			domain.AgentBlocked: rules.blocked, domain.AgentWorking: rules.working, domain.AgentIdle: rules.idle,
		} {
			if len(rs) > 0 && !shown[state] {
				t.Errorf("%s is sure of %v, but seenScreens has no such screen", kind, state)
			}
		}
	}
	if genericScreen.seen {
		t.Error("the generic rules are for programs that nobody has seen")
	}
}

// An answer that is typed takes a driver, which reads the dialog too, and hooks
// that tell which call the dialog is about. One without the other does nothing.
// One by the ID of the request takes only a plugin that speaks floe's own words.
func TestQuestionsCanBeAnsweredOrNot(t *testing.T) {
	for _, h := range harness.All() {
		_, reads := DriverFor(h.Name)
		hooked, ok := hooks.HarnessNamed(h.Name)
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

// The docs say what floe can do with each harness, as the tables have it.
func TestTheDocsSayWhatFloeCanDoWithEachHarness(t *testing.T) {
	yes := func(can bool) string {
		if can {
			return "yes"
		}
		return "-"
	}
	var answered, followed, seen []string
	var want strings.Builder
	want.WriteString("| Agent | Name | Screen | Title | Hooks | Answers |\n|---|---|---|---|---|---|\n")
	for _, h := range harness.All() {
		screen := "common signs"
		if agents[h.Name].screen != nil {
			screen = "yes"
		}
		var title []string
		if agents[h.Name].title.task != nil {
			title = append(title, "task")
		}
		if agents[h.Name].title.conversation != nil {
			title = append(title, "conversation")
		}
		if title == nil {
			title = []string{"-"}
		}
		hook, hooked := hooks.HarnessNamed(h.Name)
		_, typed := DriverFor(h.Name)
		fmt.Fprintf(&want, "| %s | `%s` | %s | %s | %s | %s |\n",
			h.Product, h.Name, screen, strings.Join(title, ", "), yes(hooked), yes(typed || hook.Answers))
		switch {
		case typed || hook.Answers:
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
	for file, table := range map[string]string{"docs/coding-agents.md": want.String(), "README.md": short} {
		doc, err := os.ReadFile("../../" + file)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(doc), "\n\n"+table+"\n") {
			t.Errorf("the table in %s should be:\n\n%s", file, table)
		}
	}
}
