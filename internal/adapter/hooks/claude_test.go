package hooks

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/thomassbooth/floe/internal/domain"
)

// floeGroup is floe's matcher group as it reads in the file at indent.
func floeGroup(indent string) string {
	return strings.ReplaceAll(`{
  "hooks": [
    {
      "type": "command",
      "command": "[ -z \"$FLOE_PANE\" ] || \"${FLOE_BIN:-floe}\" agent report --hook --kind claude 2>/dev/null || true",
      "timeout": 5
    }
  ]
}`, "\n", "\n"+indent)
}

// newest knows every event floe listens to.
var newest = ParseClaudeVersion("2.1.355 (Claude Code)")

func eventNames() []string {
	var names []string
	for _, e := range claudeEvents {
		names = append(names, e.name)
	}
	return names
}

// allEvents lists every event with only floe's group.
func allEvents(indent string) string { return listEvents(indent, eventNames()) }

func listEvents(indent string, events []string) string {
	var b strings.Builder
	for i, e := range events {
		b.WriteString(indent + `"` + e + `": [` + "\n")
		b.WriteString(indent + "  " + floeGroup(indent+"  ") + "\n" + indent + "]")
		if i < len(events)-1 {
			b.WriteByte(',')
		}
		b.WriteByte('\n')
	}
	return b.String()
}

const userHooks = `{
  "model": "opus",
  "hooks": {
    "Stop": [
      {
        "hooks": [
          {
            "type": "command",
            "command": "say done && echo '<ok>'"
          }
        ]
      }
    ],
    "PreToolUse": [
      {
        "matcher": "Bash",
        "hooks": [
          {
            "type": "command",
            "command": "check-bash"
          }
        ]
      }
    ]
  },
  "permissions": {
    "allow": [
      "Bash(go test:*)"
    ]
  }
}
`

func TestAddClaudeToEmptySettings(t *testing.T) {
	for _, empty := range []string{"", "  \n", "{}"} {
		got, err := AddClaude([]byte(empty), newest)
		if err != nil {
			t.Fatal(err)
		}
		want := "{\n  \"hooks\": {\n" + allEvents("    ") + "  }\n}\n"
		if string(got) != want {
			t.Errorf("from %q got:\n%s\nwant:\n%s", empty, got, want)
		}
	}
}

func TestAddClaudeKeepsTheUsersHooksAndKeyOrder(t *testing.T) {
	got, err := AddClaude([]byte(userHooks), newest)
	if err != nil {
		t.Fatal(err)
	}
	s := string(got)
	// Keys keep their order: model, hooks, permissions; and in hooks the
	// user's events come first, in their order.
	order := []string{`"model"`, `"hooks"`, `"Stop"`, `"PreToolUse"`, `"SessionStart"`, `"permissions"`}
	last := -1
	for _, k := range order {
		i := strings.Index(s, k)
		if i <= last {
			t.Fatalf("%s is out of order:\n%s", k, s)
		}
		last = i
	}
	if !strings.Contains(s, `"say done && echo '<ok>'"`) {
		t.Errorf("the user's command should be kept exactly, unescaped:\n%s", s)
	}
	if !strings.Contains(s, `"matcher": "Bash"`) || !strings.Contains(s, `"check-bash"`) {
		t.Errorf("the user's PreToolUse hook is lost:\n%s", s)
	}
	st, err := ClaudeStatus(got, newest)
	if err != nil || !st.Current() {
		t.Fatalf("status after install = %+v, %v", st, err)
	}

	again, err := AddClaude(got, newest)
	if err != nil || string(again) != s {
		t.Fatalf("a second install changed the file: %v\n%s", err, again)
	}

	back, n, err := RemoveClaude(got)
	if err != nil || n != len(claudeEvents) {
		t.Fatalf("removed %d, %v; want %d", n, err, len(claudeEvents))
	}
	if string(back) != userHooks {
		t.Fatalf("uninstall left:\n%s\nwant:\n%s", back, userHooks)
	}
}

func TestAddClaudeLeavesSettingsWithCurrentHooksAlone(t *testing.T) {
	installed, _ := AddClaude([]byte(userHooks), newest)
	// Reformatted by hand, but still current: not rewritten.
	compact := strings.ReplaceAll(string(installed), "\n      ", "\n ")
	got, err := AddClaude([]byte(compact), newest)
	if err != nil || string(got) != compact {
		t.Fatalf("got %v:\n%s", err, got)
	}
}

func TestAddClaudeReplacesAnOlderHook(t *testing.T) {
	old := `{"hooks": {"Stop": [{"hooks": [{"type": "command", "command": "[ -n \"$FLOE_PANE\" ] && floe agent report --hook idle"}]}]}}`
	st, _ := ClaudeStatus([]byte(old), newest)
	if st.Stale != 1 || st.Current() || st.None() {
		t.Fatalf("status = %+v; want one stale hook", st)
	}
	got, err := AddClaude([]byte(old), newest)
	if err != nil {
		t.Fatal(err)
	}
	want := "{\n  \"hooks\": {\n" + allEvents("    ") + "  }\n}\n"
	if string(got) != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestRemoveClaude(t *testing.T) {
	for _, tc := range []struct {
		name, in, want string
	}{
		{name: "no file", in: "", want: ""},
		{name: "no hooks", in: `{"a": 1}`, want: `{"a": 1}`},
		{name: "only user hooks", in: userHooks, want: userHooks},
		{
			name: "only floe's",
			in:   "{\n  \"x\": true,\n  \"hooks\": {\n" + allEvents("    ") + "  }\n}\n",
			want: "{\n  \"x\": true\n}\n",
		},
		{
			// A group shared with the user's handler keeps the user's.
			name: "shared group",
			in:   `{"hooks": {"Stop": [{"hooks": [{"type": "command", "command": "mine"}, {"type": "command", "command": "[ -z \"$FLOE_PANE\" ] || floe agent report --hook"}]}], "Empty": []}}`,
			want: "{\n  \"hooks\": {\n    \"Stop\": [\n      {\n        \"hooks\": [\n          {\n            \"type\": \"command\",\n            \"command\": \"mine\"\n          }\n        ]\n      }\n    ],\n    \"Empty\": []\n  }\n}\n",
		},
	} {
		got, _, err := RemoveClaude([]byte(tc.in))
		if err != nil {
			t.Errorf("%s: %v", tc.name, err)
			continue
		}
		if string(got) != tc.want {
			t.Errorf("%s: got:\n%s\nwant:\n%s", tc.name, got, tc.want)
		}
	}
}

func TestBrokenSettingsAreLeftAlone(t *testing.T) {
	for _, in := range []string{`{"hooks": `, `[1]`, `{"hooks": []}`, `{"hooks": {"Stop": {}}}`, `{} {}`} {
		if _, err := AddClaude([]byte(in), newest); err == nil {
			t.Errorf("AddClaude(%q) should fail", in)
		}
	}
}

func TestInstallClaudeWritesAtomicallyWithABackup(t *testing.T) {
	dir := t.TempDir()
	real := filepath.Join(dir, "dotfiles", "settings.json")
	if err := os.MkdirAll(filepath.Dir(real), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(real, []byte(userHooks), 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "settings.json")
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}

	ch, err := InstallClaude(link, newest)
	if err != nil || !ch.Changed {
		t.Fatalf("install: %+v, %v", ch, err)
	}
	if fi, err := os.Lstat(link); err != nil || fi.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("the link should stay a link: %v", err)
	}
	if fi, _ := os.Stat(real); fi.Mode().Perm() != 0o600 {
		t.Errorf("mode = %v; want the file's own 0600", fi.Mode().Perm())
	}
	if b, _ := os.ReadFile(ch.Backup); string(b) != userHooks {
		t.Errorf("backup %s = %q", ch.Backup, b)
	}
	if st, err := ReadClaudeStatus(link, newest); err != nil || !st.Current() {
		t.Fatalf("status = %+v, %v", st, err)
	}
	if ch, err := InstallClaude(link, newest); err != nil || ch.Changed {
		t.Fatalf("a second install should change nothing: %+v, %v", ch, err)
	}

	ch, err = UninstallClaude(link)
	if err != nil || !ch.Changed || ch.Removed != len(claudeEvents) {
		t.Fatalf("uninstall: %+v, %v", ch, err)
	}
	if b, _ := os.ReadFile(real); string(b) != userHooks {
		t.Fatalf("after uninstall:\n%s", b)
	}
}

func TestInstallClaudeCreatesTheFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "claude", "settings.json")
	if st, err := ReadClaudeStatus(path, newest); err != nil || !st.None() {
		t.Fatalf("status of a missing file = %+v, %v", st, err)
	}
	ch, err := InstallClaude(path, newest)
	if err != nil || !ch.Changed || ch.Backup != "" {
		t.Fatalf("install: %+v, %v", ch, err)
	}
	if ch, err := UninstallClaude(path); err != nil || ch.Removed != len(claudeEvents) {
		t.Fatalf("uninstall: %+v, %v", ch, err)
	}
	if b, _ := os.ReadFile(path); string(b) != "{}\n" {
		t.Fatalf("after uninstall: %q", b)
	}
}

func TestClaudeState(t *testing.T) {
	for _, tc := range []struct {
		in    string
		state domain.AgentState
		ok    bool
	}{
		{`{"hook_event_name":"SessionStart","source":"startup"}`, domain.AgentIdle, true},
		{`{"hook_event_name":"UserPromptSubmit","prompt":"hi"}`, domain.AgentWorking, true},
		{`{"hook_event_name":"PreToolUse","tool_name":"Bash"}`, domain.AgentWorking, true},
		{`{"hook_event_name":"PostToolUse"}`, domain.AgentWorking, true},
		{`{"hook_event_name":"PostToolUseFailure"}`, domain.AgentWorking, true},
		{`{"hook_event_name":"Notification","notification_type":"permission_prompt","message":"Claude needs your permission to use Bash"}`, domain.AgentBlocked, true},
		{`{"hook_event_name":"Notification","notification_type":"elicitation_dialog","message":"?"}`, domain.AgentBlocked, true},
		{`{"hook_event_name":"Notification","notification_type":"idle_prompt"}`, domain.AgentIdle, true},
		{`{"hook_event_name":"Notification","notification_type":"auth_success"}`, domain.AgentNone, false},
		{`{"hook_event_name":"Notification","message":"Claude needs your permission to use Bash"}`, domain.AgentBlocked, true},
		{`{"hook_event_name":"Notification","message":"Claude is waiting for your input"}`, domain.AgentIdle, true},
		{`{"hook_event_name":"Stop","stop_hook_active":false}`, domain.AgentIdle, true},
		{`{"hook_event_name":"StopFailure","error":"rate_limit"}`, domain.AgentIdle, true},
		{`{"hook_event_name":"SessionEnd","reason":"prompt_input_exit"}`, domain.AgentNone, true},
		{`{"hook_event_name":"SessionEnd","reason":"clear"}`, domain.AgentNone, false},
		{`{"hook_event_name":"SubagentStop"}`, domain.AgentNone, false},
		{`{"hook_event_name":"PermissionRequest","tool_name":"Bash"}`, domain.AgentNone, false},
		{`{"hook_event_name":"Interrupt","source":"user","reason":"stop"}`, domain.AgentNone, false},
		{`{}`, domain.AgentNone, false},
	} {
		in, err := ParseClaudeInput([]byte(tc.in))
		if err != nil {
			t.Fatal(err)
		}
		state, ok := ClaudeState(in)
		if state != tc.state || ok != tc.ok {
			t.Errorf("%s: got %v, %v; want %v, %v", tc.in, state, ok, tc.state, tc.ok)
		}
	}
	if _, err := ParseClaudeInput([]byte("not json")); err == nil {
		t.Error("bad input should fail")
	}
}

func TestClaudeSettingsPath(t *testing.T) {
	got, err := ClaudeSettingsPath(func(k string) string {
		if k == "CLAUDE_CONFIG_DIR" {
			return "/x/claude"
		}
		return ""
	})
	if err != nil || got != "/x/claude/settings.json" {
		t.Fatalf("got %q, %v", got, err)
	}
	got, err = ClaudeSettingsPath(func(string) string { return "" })
	if err != nil || !strings.HasSuffix(got, filepath.Join(".claude", "settings.json")) {
		t.Fatalf("got %q, %v", got, err)
	}
}
