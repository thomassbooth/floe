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
	if out := tm.mustFloe("agent", "status"); !strings.Contains(out, name+" hooks: installed in "+filepath.Join(home, file)) {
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
	tm.waitFor("─ Which target? ─")
	says("PostToolUse", lead, ask)
	tm.waitStatusOf("1:1", "antigravity  working")
	says("PreInvocation", child, `"invocationNum":0,"lastUserInput":"Read the docs"`)
	tm.waitSidebar("   └ • Read the docs")
	says("Stop", child, `"terminationReason":"NO_TOOL_CALL"`)
	tm.waitSidebar("   └ ✓ Read the docs")
	says("Stop", lead, `"terminationReason":"ERROR","error":"quota exceeded"`)
	tm.waitStatusOf("1:1", "antigravity  failed")
	tm.waitFor("─ quota exceeded ─")
	t.Logf("failed:\n%s", tm.screen())
}
