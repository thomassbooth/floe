package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// floe's plugins for these say the same, as recorded from OpenCode itself.
func TestTheAgentsWithAPluginAreFollowed(t *testing.T) {
	for _, kind := range []string{"opencode", "kilo"} {
		t.Run(kind, func(t *testing.T) {
			tm := startPlayer(t, kind, "HOOKING "+plainPlayer, "ready")
			tm.leaveWindow()
			var lines []string
			// until tells what the plugin said up to a line with some text.
			until := func(text string) {
				t.Helper()
				for len(lines) > 0 {
					line := lines[0]
					lines = lines[1:]
					tm.play("1", playerRequest{Tell: line})
					if strings.Contains(line, text) {
						return
					}
				}
				t.Fatalf("the plugin did not say %s", text)
			}
			load := func(name string) {
				t.Helper()
				said, err := os.ReadFile(filepath.Join("..", "internal", "adapter", "hooks", "testdata", "opencode-2.5.1", name+".said"))
				if err != nil {
					t.Fatal(err)
				}
				lines = strings.Split(strings.TrimSpace(string(said)), "\n")
			}

			load("nested-subagent-asks")
			until(`"started","conversation"`)
			tm.waitStatusOf("1:1", kind+"  idle")
			until(`"turn_started"`)
			tm.waitStatusOf("1:1", kind+"  working")
			until(`"asked"`)
			tm.waitStatusOf("1:1", kind+"  blocked")
			tm.waitSidebar("   └ ? Survey please run")
			tm.waitFor("─ shell: touch probe-file ─")
			t.Logf("asking:\n%s", tm.screen())
			until(`"settled"`)
			tm.waitStatusOf("1:1", kind+"  working")
			until(`"child_ended"`)
			until(`"turn_ended"`)
			tm.waitStatusOf("1:1", kind+"  done")

			load("question-answered-then-dismissed")
			until(`"asked"`)
			tm.waitFor("─ Which color? ─")
			until(`"settled"`)
			until(`"turn_ended"`)
			tm.waitStatusOf("1:1", kind+"  done")

			load("turn-fails")
			until(`"turn_ended"`)
			tm.waitStatusOf("1:1", kind+"  failed")
			tm.waitFor("─ the model is broken ─")
			tm.mustFloe("send-keys", "-t", "1:1", "exit", "enter")
			tm.waitUntil("it to be gone", func(string) bool { return tm.agentStatus("1:1") == "" })
		})
	}
}

func TestAgentInstallPutsAPluginInItsPlace(t *testing.T) {
	tm := launch(t, 100, 30)
	tm.waitFor(" 1 sh ")
	for kind, env := range map[string]string{"opencode": "OPENCODE_CONFIG_DIR", "kilo": "KILO_CONFIG_DIR"} {
		home := t.TempDir()
		tm.env = append(tm.env, env+"="+home)
		dir := filepath.Join(home, "plugins")
		says := func(want string, args ...string) {
			t.Helper()
			if out := tm.mustFloe(args...); !strings.Contains(out, want) {
				t.Fatalf("%q does not say %q:\n%s", args, want, out)
			}
		}
		says("not installed; floe agent install "+kind+" adds them to "+dir, "agent", "status")
		says("Added floe's hooks to "+dir, "agent", "install", kind)
		says(" installed in "+dir, "agent", "status")
		says("already in "+dir, "agent", "install", kind)

		agent := filepath.Join(dir, "floe", "agent.js")
		if err := os.WriteFile(agent, []byte("// Installed by floe: an older one"), 0o644); err != nil {
			t.Fatal(err)
		}
		says(" out of date in "+dir, "agent", "status")
		says("Added floe's hooks to "+dir, "agent", "install", kind)
		says(" installed in "+dir, "agent", "status")

		tm.mustFloe("agent", "uninstall", kind)
		if left, err := os.ReadDir(dir); err != nil || len(left) != 0 {
			t.Errorf("uninstall left %v, %v", left, err)
		}
	}
}
