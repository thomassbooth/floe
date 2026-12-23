package e2e

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"testing"

	"github.com/thomassbooth/floe/internal/adapter/hooks"
)

// hookingAgent runs the hooks that it reads from its terminal, a line each, the
// way Claude Code does. It is named after Claude Code, so floe takes it for that.
const hookingAgent = `#!/bin/sh
echo "agent $$ ready"
while read -r hook; do
	printf '%s' "$hook" | sh -c "$HOOK" >/dev/null
	echo "ran $hook" | cut -c1-20
done
`

// What floe shows of an agent and what its lifecycle makes of it are compared
// in the server's log, until the second takes over.
func TestTheServerLogSaysWhereAnAgentsLifecycleDiffers(t *testing.T) {
	state := t.TempDir()
	tm := launchWith(t, options{w: 100, h: 40, state: state})
	tm.waitFor(" 1 sh ")
	tm.waitPrompts(1)
	dir, err := os.MkdirTemp("/tmp", "mx")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	if err := os.WriteFile(filepath.Join(dir, "claude"), []byte(hookingAgent), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "hook"), []byte(hooks.ClaudeCommand), 0o644); err != nil {
		t.Fatal(err)
	}
	logged := func() []string {
		raw, err := os.ReadFile(filepath.Join(state, "floe", "server.log"))
		if err != nil {
			t.Fatal(err)
		}
		return regexp.MustCompile(`agent in pane .*`).FindAllString(string(raw), -1)
	}
	n := 0
	hook := func(event, rest string) {
		t.Helper()
		n++
		tm.typeLine(fmt.Sprintf(`{"n":%d,"session_id":"c1","hook_event_name":%q%s}`, n, event, rest))
		tm.waitFor(fmt.Sprintf(`ran {"n":%d,`, n))
	}

	tm.typeLine(fmt.Sprintf(`(HOOK="$(cat %s/hook)" %s/claude; cat)`, dir, dir))
	tm.waitFor("ready")
	started := regexp.MustCompile(`agent (\d+) ready`).FindStringSubmatch(tm.screen())
	hook("SessionStart", `,"source":"startup"`)
	hook("UserPromptSubmit", `,"prompt_id":"p1"`)
	hook("PreToolUse", `,"prompt_id":"p1","tool_name":"Bash","tool_use_id":"t1","tool_input":{}`)
	// Only the lifecycle takes this one in.
	hook("PermissionRequest", `,"prompt_id":"p1","tool_name":"Bash","tool_input":{}`)
	want := "agent in pane 1: shown as working, but by its lifecycle blocked; last heard lifecycle.Asked"
	tm.waitUntil("the difference in the log", func(string) bool { return len(logged()) == 1 })
	if got := logged(); !strings.HasPrefix(got[0], want) {
		t.Fatalf("logged %q, want %q", got, want)
	}
	hook("PostToolUse", `,"prompt_id":"p1","tool_name":"Bash","tool_use_id":"t1","tool_input":{}`)
	tm.waitUntil("both to agree", func(string) bool { return len(logged()) == 2 })

	// It is killed, which no hook tells of. The program that takes its place
	// keeps the shell's prompt away, so only the lifecycle knows.
	pid, _ := strconv.Atoi(started[1])
	if err := syscall.Kill(pid, syscall.SIGKILL); err != nil {
		t.Fatal(err)
	}
	tm.waitUntil("its end in the log", func(string) bool { return len(logged()) == 3 })
	want = "agent in pane 1: shown as working, but by its lifecycle none; last heard lifecycle.ToolEnded"
	if got := logged(); !strings.HasPrefix(got[1], "agent in pane 1: both say working, after") || !strings.HasPrefix(got[2], want) {
		t.Fatalf("logged %q, want %q last", got, want)
	}
}
