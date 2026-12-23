package e2e

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// These come before Codex's first prompt, so without them it seems at rest.
func TestCodexWaitingToStartNeedsSomeone(t *testing.T) {
	for name, screen := range map[string]string{
		"sign in": "Choose how you want to use Codex.\n\n> 1. Sign in with ChatGPT\n  2. Sign in another way\n  Press enter to continue",
		"trust":   "Trust this folder? Codex can read, edit, and run files here.\nYour trust decision will be saved.",
		"hooks":   "Hooks need review\n10 hooks are new or changed.\n\n› 1. Review hooks\n  2. Trust all and continue\n  3. Continue without trusting (hooks won't run)",
	} {
		t.Run(name, func(t *testing.T) {
			tm := launch(t, 100, 30)
			tm.waitPrompts(1)
			script := filepath.Join(t.TempDir(), "codex")
			writeProgram(t, script, "cat <<'X'\n"+screen+"\nX\nread -r line\n")
			tm.typeLine(script)
			tm.waitUntil("codex to need someone", func(string) bool {
				return strings.Contains(tm.mustFloe("agent", "list"), "blocked")
			})
		})
	}
}

func TestAgentInstallCodexHooks(t *testing.T) {
	tm := launch(t, 100, 30)
	tm.waitFor(" 1 sh ")
	home := t.TempDir()
	tm.env = append(tm.env, "CODEX_HOME="+home, "CLAUDE_CONFIG_DIR="+t.TempDir())
	file := filepath.Join(home, "hooks.json")
	const mine = "{\n  \"hooks\": {\n    \"Stop\": [\n      {\n        \"hooks\": [\n          {\n            \"type\": \"command\",\n            \"command\": \"say 'done' && true\"\n          }\n        ]\n      }\n    ]\n  }\n}\n"
	if err := os.WriteFile(file, []byte(mine), 0o600); err != nil {
		t.Fatal(err)
	}
	says := func(want string, args ...string) {
		t.Helper()
		if out := tm.mustFloe(args...); !strings.Contains(out, want) {
			t.Fatalf("%q does not say %q:\n%s", args, want, out)
		}
	}

	says("codex hooks:  not installed; floe agent install codex adds them to "+file, "agent", "status")
	says("Added floe's hooks to "+file, "agent", "install", "codex")
	installed, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		Hooks map[string][]struct{ Hooks []struct{ Command string } }
	}
	if err := json.Unmarshal(installed, &got); err != nil {
		t.Fatal(err)
	}
	if stop := got.Hooks["Stop"]; len(stop) != 2 || stop[0].Hooks[0].Command != "say 'done' && true" || !strings.Contains(stop[1].Hooks[0].Command, "agent report --hook --kind codex") {
		t.Fatalf("the hooks for Stop: %+v", stop)
	}
	says("codex hooks:  installed in "+file, "agent", "status")
	says("already in "+file, "agent", "install", "codex")
	if again, _ := os.ReadFile(file); string(again) != string(installed) {
		t.Fatalf("a second install changed the file:\n%s", again)
	}

	if err := os.WriteFile(file, []byte(strings.Replace(string(installed), "2>/dev/null || true", "", 1)), 0o600); err != nil {
		t.Fatal(err)
	}
	says("codex hooks:  out of date in "+file, "agent", "status")
	says("Added floe's hooks to "+file, "agent", "install", "codex")
	if again, _ := os.ReadFile(file); string(again) != string(installed) {
		t.Fatalf("an update left:\n%s", again)
	}

	says("Removed 10 hooks of floe's from "+file, "agent", "uninstall", "codex")
	if after, _ := os.ReadFile(file); string(after) != mine {
		t.Fatalf("after uninstall:\n%s", after)
	}
	says("floe has no hooks in "+file, "agent", "uninstall", "codex")

	const broken = `{"hooks": `
	if err := os.WriteFile(file, []byte(broken), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, op := range []string{"install", "uninstall"} {
		tm.expectExit(1, file+": the settings are not valid JSON", "agent", op, "codex")
	}
	if after, _ := os.ReadFile(file); string(after) != broken {
		t.Fatalf("a broken file was changed: %q", after)
	}
}

// Codex's windows share a server that runs all their hooks, with the
// environment of the window that started it.
func TestTheHooksOfCodexsServerReachTheRightWindow(t *testing.T) {
	const one, two, three = "01a2a3c3-73e2-75e3-9aa0-2002c3d4e5f6", "01a2a3c3-83a4-78e3-8752-15b9d4f34bca", "01a2a3c4-4544-7f41-a9cb-909d50b597ff"
	for _, startedIn := range []string{"1", ""} {
		t.Run("started in "+startedIn, func(t *testing.T) {
			tm := startPlayer(t, "codex", "HOOKING "+plainPlayer, "ready")
			tm.leaveWindow()
			tm.waitPrompts(1)
			tm.typeLine(playerProgram(t, "codex") + " " + plainPlayer)
			tm.waitUntil("a second codex", func(s string) bool { return strings.Count(s, "ready") == 2 })
			tm.does(1, "draw rest")
			tm.does(2, "draw rest")
			tm.waitStatusOf("1:2", "codex  idle")
			tm.startCodexServer(startedIn)

			// The window says nothing until its first turn is over.
			tm.serverHook(two, `{"hook_event_name":"SessionStart","source":"startup"}`)
			tm.serverHook(two, `{"hook_event_name":"UserPromptSubmit","turn_id":"t1"}`)
			tm.does(2, "draw work")
			tm.waitStatusOf("1:2", "codex  working")
			tm.serverHook(two, `{"hook_event_name":"PostToolUse","turn_id":"t1","tool_name":"spawn_agent","tool_use_id":"c1","tool_input":{"message":"Survey the tests"},"tool_response":"{\"agent_id\":\"k1\"}"}`)
			tm.serverHook(two, `{"hook_event_name":"SubagentStart","turn_id":"k-t1","agent_id":"k1","agent_type":"default"}`)
			tm.serverHook(two, `{"hook_event_name":"Stop","turn_id":"t1"}`)
			tm.does(2, "draw rest")
			tm.does(2, "shows "+two)
			tm.waitStatusOf("1:2", "codex  working")
			tm.waitSidebar("▌  └ • Survey the tests")
			tm.staysFor(3*time.Second, "at work for its subagent alone", func() bool {
				return strings.Contains(tm.agentStatus("1:2"), "codex  working") && strings.Contains(tm.agentStatus("1:1"), "codex  idle")
			})
			t.Logf("a subagent goes on:\n%s", tm.screen())

			// The other one has the ID in its title.
			tm.does(1, "title ⠹ Fix the login | project | "+one[:29]+"...")
			tm.waitStatusOf("1:1", "codex  working")
			tm.serverHook(one, `{"hook_event_name":"UserPromptSubmit","turn_id":"t1"}`)
			tm.does(1, "draw work")
			tm.serverHook(one, `{"hook_event_name":"PermissionRequest","turn_id":"t1","tool_name":"Bash","tool_input":{"command":"make"}}`)
			tm.waitStatusOf("1:1", "codex  blocked")

			// In a new conversation the second is known by its screen, and a
			// subagent of the last one is still its own.
			tm.does(2, "unsaid")
			tm.serverHook(two, `{"hook_event_name":"SubagentStop","turn_id":"k-t1","agent_id":"k1","agent_type":"default"}`)
			tm.waitStatusOf("1:2", "codex  idle")
			tm.serverHook(three, `{"hook_event_name":"UserPromptSubmit","turn_id":"t1"}`)
			tm.does(2, "draw work")
			tm.waitStatusOf("1:2", "codex  working")
			tm.serverHook(two, `{"hook_event_name":"SessionEnd"}`)
			tm.staysFor(time.Second, "working", func() bool { return strings.Contains(tm.agentStatus("1:2"), "codex  working") })
			tm.serverHook(three, `{"hook_event_name":"Stop","turn_id":"t1"}`)
			tm.does(2, "draw rest")
			tm.does(2, "shows "+three)
			tm.waitStatusOf("1:2", "codex  idle")
			tm.serverHook(three, `{"hook_event_name":"UserPromptSubmit","turn_id":"t2"}`)
			tm.waitStatusOf("1:2", "codex  working")
		})
	}
}
