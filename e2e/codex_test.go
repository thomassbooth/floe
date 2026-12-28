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
	t.Parallel()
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
	t.Parallel()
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

	says("floe goes by the screen of these", "agent", "status")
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
	says(" installed in "+file, "agent", "status")
	says("already in "+file, "agent", "install", "codex")
	if again, _ := os.ReadFile(file); string(again) != string(installed) {
		t.Fatalf("a second install changed the file:\n%s", again)
	}

	if err := os.WriteFile(file, []byte(strings.Replace(string(installed), "2>/dev/null || true", "", 1)), 0o600); err != nil {
		t.Fatal(err)
	}
	says(" out of date in "+file, "agent", "status")
	says("Added floe's hooks to "+file, "agent", "install", "codex")
	if again, _ := os.ReadFile(file); string(again) != string(installed) {
		t.Fatalf("an update left:\n%s", again)
	}

	says("Removed floe's hooks from "+file, "agent", "uninstall", "codex")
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
	t.Parallel()
	const one, two, three = "01a2a3c3-73e2-75e3-9aa0-2002c3d4e5f6", "01a2a3c3-83a4-78e3-8752-15b9d4f34bca", "01a2a3c4-4544-7f41-a9cb-909d50b597ff"
	for _, startedIn := range []string{"1", ""} {
		t.Run("started in "+startedIn, func(t *testing.T) {
			t.Parallel()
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
			tm.waitSidebar("      Survey the tests")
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

// The hooks of a shared server name no window, so only one that says which
// conversation it shows can have its question answered.
func TestAnswerCodexOnlyWhereItsWindowIsKnown(t *testing.T) {
	t.Parallel()
	const one, two = "01a2a3c3-73e2-75e3-9aa0-2002c3d4e5f6", "01a2a3c3-83a4-78e3-8752-15b9d4f34bca"
	tm := startPlayer(t, "codex", "HOOKING "+plainPlayer, "ready")
	tm.leaveWindow()
	tm.waitPrompts(1)
	tm.typeLine(playerProgram(t, "codex") + " " + plainPlayer)
	tm.waitUntil("a second codex", func(s string) bool { return strings.Count(s, "ready") == 2 })
	tm.startCodexServer("1")

	question := func(pane int) *questionSeen {
		t.Helper()
		var list []struct {
			Pane     int
			Question *questionSeen
		}
		if err := json.Unmarshal([]byte(tm.mustFloe("agent", "list", "--json")), &list); err != nil {
			t.Fatal(err)
		}
		for _, a := range list {
			if a.Pane == pane {
				return a.Question
			}
		}
		return nil
	}
	asks := func(pane int, conversation, call string) {
		t.Helper()
		tm.serverHook(conversation, `{"hook_event_name":"UserPromptSubmit","turn_id":"t1"}`)
		tm.serverHook(conversation, `{"hook_event_name":"PreToolUse","turn_id":"t1","tool_name":"Bash","tool_use_id":"`+call+`","cwd":"/srv/`+call+`","tool_input":{"command":"touch a.txt"}}`)
		tm.serverHook(conversation, `{"hook_event_name":"PermissionRequest","turn_id":"t1","tool_name":"Bash","tool_input":{"command":"touch a.txt","description":"May I?"}}`)
		tm.does(pane, "permit touch a.txt")
	}
	// Both ask for the same in their first turn, so nothing tells them apart.
	asks(1, one, "c1")
	asks(2, two, "c2")
	tm.waitStatusOf("1:1", "codex  blocked")
	tm.waitStatusOf("1:2", "codex  blocked")
	tm.staysFor(time.Second, "without a question", func() bool { return question(1) == nil && question(2) == nil })

	tm.does(2, "title ⠹ Touch | project | "+two[:29]+"...")
	tm.waitUntil("the second one's question", func(string) bool { return question(2) != nil })
	q := question(2)
	if it := q.Items[0]; !strings.HasSuffix(it.Text, "$ touch a.txt") || len(it.Options) != 3 || it.Options[1].Label != "Yes, and don't ask again for commands that start with `touch a.txt`" {
		t.Fatalf("question = %+v", q)
	}
	if dir := q.Items[0].Dir; dir != "/srv/c2" {
		t.Fatalf("it runs in %q", dir)
	}
	if other := question(1); other != nil {
		t.Fatalf("the other window has the question %+v", other)
	}
	tm.waitUntil("the typing to be long enough ago", func(string) bool {
		r := tm.floe("", "agent", "answer", "--id", q.ID, "--", "1:2", "1")
		return r.code == 0
	})
	tm.waitUntil("the key to arrive in the second window alone", func(string) bool {
		return strings.Contains(tm.mustFloe("read", "-t", "1:2"), `picked "1"`)
	})
	// Codex says nothing more until the command is done.
	tm.waitStatusOf("1:2", "codex  working")
	if got := tm.mustFloe("read", "-t", "1:1"); !strings.Contains(got, "1. Yes, proceed") {
		t.Fatalf("the first window shows\n%s", got)
	}
}

// The commands that Codex runs have the environment of its shared server too, so
// they went to the window that started it, whichever they came from.
func TestTheCommandsOfCodexsServerActOnTheirOwnWindow(t *testing.T) {
	t.Parallel()
	const one, two = "01a2a3c3-73e2-75e3-9aa0-2002c3d4e5f6", "01a2a3c3-83a4-78e3-8752-15b9d4f34bca"
	for _, startedIn := range []string{"1", ""} {
		t.Run("started in "+startedIn, func(t *testing.T) {
			t.Parallel()
			tm := startPlayer(t, "codex", "HOOKING "+plainPlayer, "ready")
			tm.leaveWindow()
			tm.waitPrompts(1)
			tm.typeLine(playerProgram(t, "codex") + " " + plainPlayer)
			tm.waitUntil("a second codex", func(s string) bool { return strings.Count(s, "ready") == 2 })
			tm.startCodexServer(startedIn)
			floe := func(thread string, args ...string) playerReply {
				t.Helper()
				return tm.tryPlay(serverPlayer, playerRequest{Args: args, Thread: thread})
			}

			// Until a window shows the conversation, no command guesses.
			for _, args := range [][]string{
				{"rename-window", "lost"}, {"agent", "describe", "Lost"}, {"agent", "report", "blocked"},
				{"task", "done", "Lost"}, {"new-window", "--no-focus"}, {"read"}, {"read", "-t", "2"},
				{"kill-window"}, {"agent", "start", "--", "sh"}, {"send-keys", "-t", "1:1", "x"},
			} {
				if r := floe(two, args...); !r.Failed || !strings.Contains(r.Err, "which window this Codex is in") {
					t.Errorf("%v: %+v", args, r)
				}
			}
			for _, args := range [][]string{{"read", "-t", "1:2"}, {"agent", "list", "--json"}, {"ls"}} {
				if r := floe(two, args...); r.Failed {
					t.Errorf("%v needs no window of its own: %+v", args, r)
				}
			}

			tm.does(2, "shows "+two)
			tm.waitUntil("the second window to be known", func(string) bool {
				return !floe(two, "agent", "describe", "Fixing the second").Failed
			})
			if r := floe(two, "rename-window", "second"); r.Failed {
				t.Fatalf("%+v", r)
			}
			tm.waitFor(" 2 second ")
			tm.does(1, "shows "+one)
			tm.waitUntil("the first window to be known", func(string) bool { return !floe(one, "rename-window", "first").Failed })
			tm.waitFor(" 1 first ")
			tm.waitFor(" 2 second ")

			// A subagent has a conversation of its own.
			tm.serverHook(two, `{"hook_event_name":"UserPromptSubmit","turn_id":"t1"}`)
			tm.serverHook(two, `{"hook_event_name":"SubagentStart","turn_id":"k-t1","agent_id":"k1","agent_type":"default"}`)
			tm.waitUntil("the subagent to be known", func(string) bool { return !floe("k1", "rename-window", "by the kid").Failed })
			tm.waitFor(" 2 by the kid ")

			// Another window can go on with a conversation that this one left, but
			// what it still runs in the background is its own.
			tm.serverHook(two, `{"hook_event_name":"PostToolUse","turn_id":"t1","tool_name":"spawn_agent","tool_use_id":"c1","tool_input":{"message":"Survey the tests"},"tool_response":"{\"agent_id\":\"k2\"}"}`)
			tm.serverHook(two, `{"hook_event_name":"SubagentStart","turn_id":"k-t2","agent_id":"k2","agent_type":"default"}`)
			tm.serverHook(two, `{"hook_event_name":"Stop","turn_id":"t1"}`)
			tm.waitSidebar("      Survey the tests")
			tm.does(2, "unsaid")
			tm.waitUntil("the conversation to have no window", func(string) bool { return floe(two, "read").Failed })
			if r := floe(two, "rename-window", "lost"); !r.Failed || !strings.Contains(r.Err, "which window this Codex is in") {
				t.Errorf("a conversation the window left: %+v", r)
			}
			if r := floe("k2", "rename-window", "still the kid"); r.Failed {
				t.Errorf("a subagent of the conversation the window left: %+v", r)
			}
		})
	}
}

// A helper's task is often done in its first turn, before a shared server's
// commands can be told apart, so it gets a Codex to itself.
func TestACodexThatAnAgentStartsHasNoSharedServer(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	codex := func(name, help string) string {
		path := filepath.Join(dir, name, "codex")
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		writeProgram(t, path, "#!/bin/sh\n[ \"$1\" = --help ] && { echo '"+help+"'; exit; }\necho \"given:$*:\"\nsleep 600\n")
		return path
	}
	recent, old := codex("recent", "  --no-daemon"), codex("old", "  --search")
	tm := startPlayer(t, "claude", "HOOKING "+plainPlayer, "ready")
	tm.leaveWindow()
	starts := func(want string, start func(args ...string) string, args ...string) {
		t.Helper()
		target := strings.TrimSpace(start(append([]string{"agent", "start", "--no-focus", "--"}, args...)...))
		tm.waitUntil(want, func(string) bool { return strings.Contains(tm.mustFloe("read", "-t", target), want) })
	}
	agent := func(args ...string) string { return tm.play("1", playerRequest{Args: args}) }
	tm.waitStatusOf("1:1", "claude")
	starts("given:--no-daemon -m gpt:", agent, recent, "-m", "gpt")
	starts("given:--no-daemon:", agent, recent, "--no-daemon")
	starts("given:--remote unix://:", agent, recent, "--remote", "unix://")
	starts("given:-m gpt:", agent, old, "-m", "gpt")
	starts("given:-m gpt:", func(args ...string) string { return tm.mustFloe(args...) }, recent, "-m", "gpt")

	// One whose window is not known can still say which session it means.
	tm.startCodexServer("1")
	starts("given:--no-daemon -m gpt:", func(args ...string) string {
		t.Helper()
		args = append([]string{"agent", "start", "--session", "1"}, args[2:]...)
		r := tm.tryPlay(serverPlayer, playerRequest{Args: args, Thread: "01a2a3c3-73e2-75e3-9aa0-2002c3d4e5f6"})
		if r.Failed {
			t.Fatalf("%v: %+v", args, r)
		}
		return r.Out
	}, recent, "-m", "gpt")
}
