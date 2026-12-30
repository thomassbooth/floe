package e2e

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestMsgActsOnTheWindowItRunsInNotTheFocusedOne(t *testing.T) {
	t.Parallel()
	tm := launch(t, 100, 30)
	tm.waitFor(" 1 sh ")
	tm.waitPrompts(1)
	tm.prefix("|")
	tm.waitFor(" 2 sh ")
	tm.waitPrompts(2)

	// Window 2 waits for a signal, then renames whichever window it runs
	// in. By then window 1 has focus, so the message must not go there.
	signal := filepath.Join(t.TempDir(), "go")
	tm.typeLine("while [ ! -e " + signal + " ]; do sleep 0.1; done; " + binary + " msg rename-window logs")
	tm.prefix("h")
	tm.typeLine("echo focused-left; touch " + signal)
	tm.waitFor("focused-left")
	for _, l := range tm.lines() {
		if column(l, "focused-left") > 50 {
			t.Fatalf("window 1 should have focus: %q", l)
		}
	}

	tm.waitFor(" 2 logs ")
	if s := tm.screen(); strings.Contains(s, " 1 logs ") {
		t.Fatalf("only window 2 should be renamed:\n%s", s)
	}
}
