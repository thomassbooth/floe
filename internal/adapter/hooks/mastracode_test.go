package hooks

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// As MastraCode's documentation of its hooks.json has them, and a key that it
// does not know.
const mastraMine = `{
  "note": "mine",
  "PreToolUse": [
    {
      "type": "command",
      "command": "echo 'tool called' && true",
      "matcher": {
        "tool_name": "execute_command"
      }
    }
  ],
  "Stop": []
}
`

func TestInstallingInMastraCodeLeavesOtherHooks(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "hooks.json")
	if err := os.WriteFile(path, []byte(mastraMine), 0o600); err != nil {
		t.Fatal(err)
	}
	ch, err := InstallMastra(Home{}, path)
	if err != nil || !ch.Changed || ch.Backup == "" {
		t.Fatalf("%+v, %v", ch, err)
	}
	installed, _ := os.ReadFile(path)
	st, err := ReadMastraStatus(Home{}, path)
	if err != nil || !st.Current() || len(st.Installed) != len(mastraEvents) {
		t.Errorf("status %+v, %v", st, err)
	}
	if got := string(installed); strings.Index(got, "tool called") > strings.Index(got, "agent report") || strings.Count(got, "agent report") != len(mastraEvents) {
		t.Errorf("installed:\n%s", got)
	}
	if ch, err := InstallMastra(Home{}, path); err != nil || ch.Changed {
		t.Errorf("a second install: %+v, %v", ch, err)
	}

	old := strings.Replace(string(installed), " || true", "", 1)
	old = strings.Replace(old, `"Stop": []`, `"Stop": [{"type": "command", "command": "floe agent report --hook # $FLOE_PANE"}]`, 1)
	if err := os.WriteFile(path, []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	if st, _ := ReadMastraStatus(Home{}, path); st.Stale != 2 || st.Current() || slices.Contains(st.Installed, "Stop") {
		t.Errorf("status of old hooks: %+v", st)
	}
	if _, err := InstallMastra(Home{}, path); err != nil {
		t.Fatal(err)
	}
	if st, _ := ReadMastraStatus(Home{}, path); !st.Current() {
		t.Errorf("status after an update: %+v", st)
	}

	if err := os.WriteFile(path, installed, 0o600); err != nil {
		t.Fatal(err)
	}
	if ch, err := UninstallMastra(Home{}, path); err != nil || ch.Removed != len(mastraEvents) {
		t.Errorf("uninstall: %+v, %v", ch, err)
	}
	if left, _ := os.ReadFile(path); string(left) != mastraMine {
		t.Errorf("left:\n%s", left)
	}
	if ch, err := UninstallMastra(Home{}, path); err != nil || ch.Changed {
		t.Errorf("a second uninstall: %+v, %v", ch, err)
	}
}

func TestHooksOfMastraCodeThatFloeCannotAddTo(t *testing.T) {
	t.Parallel()
	for _, text := range []string{`{"AgentStart": `, `[]`, `{"AgentStart": {}}`} {
		path := filepath.Join(t.TempDir(), "hooks.json")
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := InstallMastra(Home{}, path); err == nil || !strings.Contains(err.Error(), path) {
			t.Errorf("%s: %v", text, err)
		}
		if after, _ := os.ReadFile(path); string(after) != text {
			t.Errorf("%s became %s", text, after)
		}
	}
}

func TestMastraHooksPath(t *testing.T) {
	t.Setenv("HOME", "/home/me")
	if got, err := MastraHooksPath(os.Getenv); err != nil || got != "/home/me/.mastracode/hooks.json" {
		t.Errorf("%s, %v", got, err)
	}
}
