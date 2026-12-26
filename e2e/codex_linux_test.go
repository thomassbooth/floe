package e2e

import (
	"os/exec"
	"strings"
	"testing"
)

// Codex's sandbox hides the shared server from its commands on Linux, so with
// the network allowed they went to the window that started the server.
func TestTheSandboxedCommandsOfCodexActOnTheirOwnWindow(t *testing.T) {
	t.Parallel()
	if out, err := exec.Command("unshare", "--map-current-user", "--pid", "--fork", "--mount-proc", "true").CombinedOutput(); err != nil {
		t.Skipf("this system lets nobody make a sandbox: %v %s", err, out)
	}
	const two = "01a2a3c3-83a4-78e3-8752-15b9d4f34bca"
	tm := startPlayer(t, "codex", "HOOKING "+plainPlayer, "ready")
	tm.leaveWindow()
	tm.waitPrompts(1)
	tm.typeLine(playerProgram(t, "codex") + " " + plainPlayer)
	tm.waitUntil("a second codex", func(s string) bool { return strings.Count(s, "ready") == 2 })
	tm.startCodexServer("1")
	floe := func(args ...string) playerReply {
		t.Helper()
		return tm.tryPlay(serverPlayer, playerRequest{Args: args, Thread: two, Apart: true})
	}
	for _, args := range [][]string{{"rename-window", "lost"}, {"kill-window"}, {"agent", "report", "blocked"}} {
		if r := floe(args...); !r.Failed || !strings.Contains(r.Err, "which window this Codex is in") {
			t.Fatalf("%v: %+v", args, r)
		}
	}
	tm.does(2, "shows "+two)
	tm.waitUntil("the second window to be known", func(string) bool { return !floe("rename-window", "second").Failed })
	tm.waitFor(" 2 second ")

	// A Codex by itself looks the same in there, but its hooks tell its window from
	// the first prompt on.
	const alone = "01a2a3c4-4544-7f41-a9cb-909d50b597ff"
	const prompted = `{"session_id":"` + alone + `","hook_event_name":"UserPromptSubmit","turn_id":"t1"}`
	tm.waitStatusOf("1:1", "codex")
	rename := playerRequest{Args: []string{"rename-window", "first"}, Thread: alone, Apart: true}
	if r := tm.tryPlay("1", rename); !r.Failed {
		t.Fatalf("before its hooks say anything: %+v", r)
	}
	tm.codexHook(1, prompted)
	tm.play("1", rename)
	tm.waitFor(" 1 first ")
	// Once the shared server goes on with the conversation, that no longer counts.
	tm.play(serverPlayer, playerRequest{Kind: "codex", Input: prompted})
	if r := tm.tryPlay(serverPlayer, rename); !r.Failed {
		t.Fatalf("resumed in a window that is not known: %+v", r)
	}
}
