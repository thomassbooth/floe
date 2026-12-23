package e2e

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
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
