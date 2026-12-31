package e2e

import (
	"path/filepath"
	"strings"
	"testing"
)

// mysteryAgent is one that floe knows nothing of. It spins for as many tenths of
// a second as it is told, and then asks something in words of its own.
func mysteryAgent(t *testing.T, name string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	writeProgram(t, path, `echo "mystery ready"
while IFS= read -r n; do
	i=0
	while [ $i -lt "$n" ]; do
		printf '\rcrunching %d' $i
		sleep 0.1
		i=$((i+1))
	done
	printf '\nShall I delete it all, or not?\n'
done
`)
	return path
}

func (tm *term) waitMystery(want string) {
	tm.t.Helper()
	tm.waitUntil("the agent to be "+want, func(string) bool {
		return strings.Contains(tm.mustFloe("agent", "list"), "mystery  "+want)
	})
}

func TestAnAgentNamedInTheConfigIsFollowedByItsMovement(t *testing.T) {
	t.Parallel()
	config := t.TempDir()
	tm := launchWith(t, options{w: 100, h: 30, config: config})
	tm.waitFor(" 1 sh ")
	tm.waitPrompts(1)
	tm.typeLine(mysteryAgent(t, "mystery"))
	tm.waitFor("mystery ready")
	if out := tm.mustFloe("agent", "list"); strings.Contains(out, "mystery") {
		t.Fatalf("floe should not know it yet:\n%s", out)
	}

	// It counts as soon as the file is saved, though it runs already.
	writeConfig(t, config, "animations off\nagents mystery\n")
	tm.waitMystery("quiet")

	tm.typeLine("40")
	tm.waitMystery("working")
	tm.expectExit(6, "gone quiet", "agent", "wait", "1:1", "--timeout", patienceFlag)
	tm.waitFor("Shall I delete it all")
	tm.expectExit(6, "nothing was typed", "agent", "prompt", "1:1", "5")
	if s := tm.screen(); strings.Contains(s, "1 mystery ~") || strings.Contains(s, "done") {
		t.Fatalf("someone watched it, and it may not be done:\n%s", s)
	}

	writeConfig(t, config, "animations off\n")
	tm.waitUntil("floe to forget it", func(string) bool {
		return !strings.Contains(tm.mustFloe("agent", "list"), "mystery")
	})
}

func TestAnAgentThatGoesQuietOutOfSightNotifies(t *testing.T) {
	t.Parallel()
	config := t.TempDir()
	writeConfig(t, config, "animations off\nagents mystery\n")
	tm := launchWith(t, options{w: 100, h: 30, config: config, animate: true})
	tm.waitFor(" 1 sh ")
	tm.waitPrompts(1)
	tm.typeLine(mysteryAgent(t, "mystery"))
	tm.waitFor("mystery ready")
	// It begins only once the user looks at another window, and works for long
	// enough that floe tells of its silence.
	tm.prefix("|")
	tm.waitFor(" 2 sh ")
	tm.mustFloe("send-keys", "-t", "1:1", "120", "enter")
	tm.waitMystery("working")
	tm.mustFloe("agent", "wait", "1:1", "--until", "quiet", "--timeout", patienceFlag)
	tm.waitNotification("mystery in 1:1 went quiet: it is done, or waiting for an answer")
	if n := tm.countNotifications("went quiet"); n != 1 {
		t.Errorf("%d notifications: %q", n, tm.shownNotifications())
	}
}
