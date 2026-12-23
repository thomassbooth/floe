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
// way Claude Code does, sets its title to what follows "title", or has floe
// report the state that follows "report". It is named after the agent it stands
// for, so floe takes it for that.
const hookingAgent = `#!/bin/sh
echo "agent $$ ready"
while read -r hook; do
	case "$hook" in title*)
		printf '\033]0;%s\007' "${hook#title }"
		continue
		;;
	report*)
		"$FLOE_BIN" agent report "${hook#report }" --kind claude
		echo "reported ${hook#report }"
		continue
	esac
	printf '%s' "$hook" | sh -c "$HOOK" >/dev/null
	echo "ran $hook" | cut -c1-20
done
`

// agentLog is what the server whose state is kept in a directory logged of agents.
func agentLog(t *testing.T, state string) []string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(state, "floe", "server.log"))
	if err != nil {
		t.Fatal(err)
	}
	return regexp.MustCompile(`agent in pane .*`).FindAllString(string(raw), -1)
}

// startHookingAgent runs one of a kind by a command with HOOKING in its place. It returns a
// way to run a hook in it and one to read what the server logged of agents.
func startHookingAgent(t *testing.T, kind, command string) (tm *term, hook func(event, rest string), logged func() []string) {
	t.Helper()
	state := t.TempDir()
	tm = launchWith(t, options{w: 100, h: 40, state: state})
	tm.waitFor(" 1 sh ")
	tm.waitPrompts(1)
	dir, err := os.MkdirTemp("/tmp", "mx")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	if err := os.WriteFile(filepath.Join(dir, kind), []byte(hookingAgent), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "hook"), []byte(strings.Replace(hooks.ClaudeCommand, "--kind claude", "--kind "+kind, 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	logged = func() []string { return agentLog(t, state) }
	n := 0
	hook = func(event, rest string) {
		t.Helper()
		n++
		tm.typeLine(fmt.Sprintf(`{"n":%d,"session_id":"c1","hook_event_name":%q%s}`, n, event, rest))
		tm.waitFor(fmt.Sprintf(`ran {"n":%d,`, n))
	}
	tm.typeLine(strings.Replace(command, "HOOKING", fmt.Sprintf(`HOOK="$(cat %s/hook)" %s/%s`, dir, dir, kind), 1))
	tm.waitFor("ready")
	return tm, hook, logged
}

// Claude Code runs no hook when it is given permission, only once the call it
// was for is over, which can take long.
func TestTheScreenTellsThatPermissionWasGiven(t *testing.T) {
	tm, hook, logged := startHookingAgent(t, "claude", "HOOKING")
	hook("SessionStart", `,"source":"startup"`)
	hook("UserPromptSubmit", `,"prompt_id":"p1"`)
	hook("PreToolUse", `,"prompt_id":"p1","tool_name":"Bash","tool_use_id":"t1","tool_input":{}`)
	hook("PermissionRequest", `,"prompt_id":"p1","tool_name":"Bash","tool_input":{}`)
	tm.waitUntil("the difference in the log", func(string) bool { return len(logged()) == 1 })
	tm.typeLine("title ⠂ Build")
	tm.waitUntil("both to agree", func(string) bool { return len(logged()) == 3 })
	got := logged()
	if want := "agent in pane 1: its screen says working, so took in a lifecycle.NobodyWaits"; !strings.HasPrefix(got[1], want) {
		t.Errorf("logged %q, want %q", got[1], want)
	}
	if !strings.HasPrefix(got[2], "agent in pane 1: both say working") {
		t.Errorf("logged %q, want both to agree", got[2])
	}
}

func TestCodexsHooksReachItsLifecycle(t *testing.T) {
	tm, hook, logged := startHookingAgent(t, "codex", "HOOKING")
	hook("SessionStart", `,"source":"startup"`)
	hook("UserPromptSubmit", `,"turn_id":"t1"`)
	hook("PreToolUse", `,"turn_id":"t1","tool_name":"Bash","tool_use_id":"c1","tool_input":{"command":"make"}`)
	hook("PermissionRequest", `,"turn_id":"t1","tool_name":"Bash","tool_input":{"command":"make","description":"Build"}`)
	last := func(want string) func(string) bool {
		return func(string) bool {
			l := logged()
			return len(l) > 0 && strings.Contains(l[len(l)-1], want)
		}
	}
	tm.waitUntil("it to ask", last("by its lifecycle blocked; last heard lifecycle.Asked"))
	hook("PostToolUse", `,"turn_id":"t1","tool_name":"Bash","tool_use_id":"c1","tool_input":{"command":"make"},"tool_response":""`)
	tm.waitUntil("the call to settle that", last("by its lifecycle working; last heard lifecycle.ToolEnded"))
	hook("Stop", `,"turn_id":"t1"`)
	tm.waitUntil("both to agree", last("both say idle"))
}

// tellingAgent says what state it is in, as its terminal tells it to: itself, or
// by a shell that is gone at once.
const tellingAgent = `#!/bin/sh
echo "teller ready"
while read -r how state message; do
	set -- agent report "$state" --kind teller --message "$message"
	case "$how" in
	itself) "$FLOE_BIN" "$@" ;;
	shell) sh -c '"$FLOE_BIN" "$@"; true' sh "$@" ;;
	quit) exit ;;
	esac
	echo "code=$? $state"
done
`

// An agent that floe does not know reports no more than what state it is in.
// After each state a hook that says nothing to the lifecycle tells the old
// tracking that it is idle, so that the log says what the lifecycle makes of it.
func TestAnAgentsReportsOfItsStateReachItsLifecycle(t *testing.T) {
	state := t.TempDir()
	tm := launchWith(t, options{w: 100, h: 40, state: state})
	tm.waitFor(" 1 sh ")
	tm.waitPrompts(1)
	dir, err := os.MkdirTemp("/tmp", "mx")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	if err := os.WriteFile(filepath.Join(dir, "teller"), []byte(tellingAgent), 0o755); err != nil {
		t.Fatal(err)
	}
	tm.typeLine(dir + "/teller")
	tm.waitFor("ready")

	lines, said := 0, 0
	logs := func(want string) {
		t.Helper()
		lines++
		tm.waitUntil(want+" in the log", func(string) bool { return len(agentLog(t, state)) >= lines })
		if got := agentLog(t, state); len(got) != lines || !strings.HasPrefix(got[lines-1], "agent in pane 1: "+want) {
			t.Fatalf("logged %q, want %q last", got, want)
		}
	}
	says := func(how, st string) {
		t.Helper()
		said++
		tm.typeLine(how + " " + st)
		tm.waitUntil("it to say "+st, func(screen string) bool { return strings.Count(screen, "code=0 ") == said })
	}
	is := func(st string) {
		t.Helper()
		tm.session("", "Notification", `,"notification_type":"idle_prompt"`)
		logs("shown as idle, but by its lifecycle " + st + "; last heard lifecycle.NowIs")
	}

	says("itself", "working")
	is("working")
	says("itself", "blocked Allow it?")
	logs("both say blocked")
	is("blocked")
	// The shell it reports by ends long before this is logged.
	says("shell", "working")
	logs("both say working")
	is("working")
	says("shell", "idle")
	logs("both say idle")
	says("itself", "working")
	is("working")
	says("itself", "none")
	logs("both say none")

	// It goes on after all, and then exits without a word.
	says("shell", "working")
	is("working")
	tm.typeLine("quit")
	logs("both say none")
}

// An agent with hooks of floe's can have others of its user's.
func TestAnAgentWithHooksThatAlsoReportsItsStateIsOne(t *testing.T) {
	tm, hook, logged := startHookingAgent(t, "claude", "(HOOKING; cat)")
	hook("SessionStart", `,"source":"startup"`)
	hook("UserPromptSubmit", `,"prompt_id":"p1"`)
	tm.typeLine("report working")
	tm.waitFor("reported working")
	hook("Stop", `,"prompt_id":"p1"`)
	// Too late to say anything, but the old tracking goes by it. A second
	// agent would still work.
	hook("PostToolUse", `,"prompt_id":"p1","tool_name":"Bash","tool_use_id":"t1","tool_input":{}`)
	tm.waitUntil("the difference in the log", func(string) bool { return len(logged()) == 1 })
	if want := "agent in pane 1: shown as working, but by its lifecycle idle"; !strings.HasPrefix(logged()[0], want) {
		t.Fatalf("logged %q, want %q", logged(), want)
	}
}

// What floe shows of an agent and what its lifecycle makes of it are compared
// in the server's log, until the second takes over.
func TestTheServerLogSaysWhereAnAgentsLifecycleDiffers(t *testing.T) {
	// In a subshell, floe does not see that it is an agent.
	tm, hook, logged := startHookingAgent(t, "claude", "(HOOKING; cat)")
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
