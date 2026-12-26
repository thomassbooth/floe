package e2e

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// installedHooks installs an agent's hooks below a home of the test's own and
// returns what their file says each event runs.
func (tm *term) installedHooks(name, file string) map[string]string {
	tm.t.Helper()
	home := tm.t.TempDir()
	tm.env = append(tm.env, "HOME="+home)
	tm.mustFloe("agent", "install", name)
	data, err := os.ReadFile(filepath.Join(home, file))
	if err != nil {
		tm.t.Fatal(err)
	}
	if out := tm.mustFloe("agent", "status"); !strings.Contains(out, " installed in "+home) {
		tm.t.Fatalf("the status says\n%s", out)
	}
	var root any
	if err := json.Unmarshal(data, &root); err != nil {
		tm.t.Fatalf("%v in\n%s", err, data)
	}
	commands := map[string]string{}
	var find func(event string, v any)
	find = func(event string, v any) {
		switch v := v.(type) {
		case []any:
			for _, item := range v {
				find(event, item)
			}
		case map[string]any:
			if c, ok := v["command"].(string); ok {
				commands[event] = c
			}
			for key, value := range v {
				if _, ok := value.([]any); ok && key != "hooks" {
					find(key, value)
				} else {
					find(event, value)
				}
			}
		}
	}
	find("", root)
	return commands
}

// The hooks run as Antigravity CLI 1.6.3 documents it.
func TestAntigravityTellsWhatItDoes(t *testing.T) {
	t.Parallel()
	tm := startPlayer(t, "agy", "HOOKING "+plainPlayer, "ready")
	tm.leaveWindow()
	commands := tm.installedHooks("antigravity", ".gemini/config/hooks.json")
	says := func(event, who, rest string) {
		t.Helper()
		out := tm.play("1", playerRequest{Hook: commands[event], Input: `{"hookEventName":"` + event + `",` + who + `,"cwd":"/",` + rest + `}`})
		if !json.Valid([]byte(out)) || strings.Contains(out, "deny") {
			t.Errorf("%s answers %q", event, out)
		}
	}
	const lead, child = `"conversationId":"c1","rootConversationId":"c1"`, `"conversationId":"k1","rootConversationId":"c1"`
	says("PreInvocation", lead, `"invocationNum":0,"lastUserInput":"build it"`)
	tm.waitStatusOf("1:1", "antigravity  working")
	const ask = `"toolCall":{"id":"t1","name":"ask_question","args":{"questions":[{"question":"Which target?"}]}}`
	says("PreToolUse", lead, ask)
	tm.waitStatusOf("1:1", "antigravity  blocked")
	tm.waitAsks("Which target?")
	says("PostToolUse", lead, ask)
	tm.waitStatusOf("1:1", "antigravity  working")
	says("PreInvocation", child, `"invocationNum":0,"lastUserInput":"Read the docs"`)
	tm.waitSidebar("      Read the docs")
	says("Stop", child, `"terminationReason":"NO_TOOL_CALL"`)
	tm.waitSidebar("    ✓ Read the docs")
	says("Stop", lead, `"terminationReason":"ERROR","error":"quota exceeded"`)
	tm.waitStatusOf("1:1", "antigravity  failed")
	tm.waitFor("─ quota exceeded ─")
	t.Logf("failed:\n%s", tm.screen())
}

// The hooks run as Grok CLI 1.0.45 does it. It also runs those of Claude Code.
func TestGrokTellsWhatItDoes(t *testing.T) {
	t.Parallel()
	tm := startPlayer(t, "grok", "HOOKING "+plainPlayer, "ready")
	tm.leaveWindow()
	commands := tm.installedHooks("grok", ".grok/hooks/floe.json")
	says := func(event, session, rest string) {
		t.Helper()
		input := `{"hook_event_name":"` + event + `","sessionId":"` + session + `","session_id":"` + session + `","cwd":"/",` + rest + `}`
		tm.play("1", playerRequest{Kind: "claude", Input: input})
		if out := tm.play("1", playerRequest{Hook: commands[event], Input: input}); out != "" {
			t.Errorf("%s printed %q", event, out)
		}
	}
	says("UserPromptSubmit", "s1", `"promptId":"p1"`)
	tm.waitStatusOf("1:1", "grok  working")
	says("PreToolUse", "s1", `"toolName":"run_terminal_cmd","toolUseId":"c1","toolInput":{"command":"make"}`)
	says("Notification", "s1", `"notificationType":"permission_prompt","message":"Tool permission requested"`)
	tm.waitStatusOf("1:1", "grok  blocked")
	tm.waitAsks("Tool permission requested")
	says("PreToolUse", "s1", `"toolName":"spawn_subagent","toolUseId":"c2","toolInput":{"description":"Survey the tests","subagent_type":"explore"}`)
	tm.waitStatusOf("1:1", "grok  working")
	says("SubagentStart", "s1", `"subagentId":"k1","subagentType":"explore"`)
	tm.waitSidebar("      Survey the tests")
	says("SubagentStop", "k1", `"subagentId":"k1","subagentType":"explore"`)
	tm.waitSidebar("    ✓ Survey the tests")
	says("StopFailure", "s1", `"promptId":"p1","error":"rate_limit","lastAssistantMessage":"Too many requests"`)
	tm.waitStatusOf("1:1", "grok  failed")
	tm.waitFor("─ Too many requests ─")
}

// The lines are those that the tests of package hooks have the mod write.
func TestLettaTellsWhatItDoes(t *testing.T) {
	t.Parallel()
	said, err := os.ReadFile(filepath.Join("..", "internal", "adapter", "hooks", "testdata", "letta", "events.said.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	tm := startPlayer(t, "letta", "HOOKING "+plainPlayer, "ready")
	tm.leaveWindow()
	for i, line := range strings.Split(strings.TrimSpace(string(said)), "\n") {
		tm.play("1", playerRequest{Tell: line})
		// The second conversation comes in at rest.
		tm.waitStatusOf("1:1", "letta  "+[]string{"idle", "working", "working", "working", "working", "done", "done", "working"}[i])
	}
}

func TestLettasSubagentsShowInTheSidebar(t *testing.T) {
	t.Parallel()
	said, err := os.ReadFile(filepath.Join("..", "internal", "adapter", "hooks", "testdata", "letta", "subagents.said.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	tm := startPlayer(t, "letta", "HOOKING "+plainPlayer, "ready")
	for _, line := range strings.Split(strings.TrimSpace(string(said)), "\n") {
		tm.play("1", playerRequest{Tell: line})
		switch {
		case strings.Contains(line, `"child_started","child":"sub-2"`):
			tm.waitSidebar("      Survey the tests")
			tm.waitSidebar("      Watch the build")
		case strings.Contains(line, `"child_ended","child":"sub-1"`):
			tm.waitSidebar("    ✓ Survey the tests")
			tm.waitSidebar("      Watch the build")
		}
	}
}

func TestAgentInstallLetta(t *testing.T) {
	t.Parallel()
	tm := launch(t, 100, 30)
	tm.waitFor(" 1 sh ")
	home := t.TempDir()
	tm.env = append(tm.env, "HOME="+home, "LETTA_CONFIG_DIR=", "LETTA_MODS_DIR=")
	dir := filepath.Join(home, ".letta", "mods")
	for _, step := range []struct{ do, says string }{
		{"status", "floe goes by the screen of these"},
		{"install letta", "Added floe's mod to " + dir},
		{"status", " installed in " + dir},
		{"uninstall letta", "Removed floe's mod from " + dir},
	} {
		if out := tm.mustFloe(append([]string{"agent"}, strings.Fields(step.do)...)...); !strings.Contains(out, step.says) {
			t.Errorf("agent %s says\n%s", step.do, out)
		}
	}
}
