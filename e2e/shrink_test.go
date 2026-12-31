package e2e

import (
	"fmt"
	"strings"
	"testing"
)

// A terminal shows the end of what was printed: when a window gets lower,
// what leaves the screen is the oldest rows, at the top, and never the row
// the cursor is on.
func TestAWindowMadeLowerKeepsItsNewestRows(t *testing.T) {
	t.Parallel()
	tm := launch(t, 80, 30)
	tm.typeLine(`for i in $(seq 1 40); do echo "row-$i-end"; done; echo all-printed`)
	tm.waitFor("│all-printed")

	tm.resize(80, 14)

	tm.waitUntil("the newest rows still showing", func(screen string) bool {
		return strings.Contains(screen, "row-40-end") && strings.Contains(screen, "│all-printed")
	})
}

func TestRowsBehindAFullScreenProgramOutliveItInALowerWindow(t *testing.T) {
	t.Parallel()
	tm := launch(t, 80, 30)
	tm.waitPrompts(1)
	tm.typeLine(`for i in $(seq 1 40); do echo "row-$i-end"; done; printf '\033[?1049h\033[H'; echo full-$((1+1)); read x; printf '\033[?1049l'`)
	tm.waitFor("│full-2")

	tm.resize(80, 14)
	tm.waitUntil("the window to be lower", func(s string) bool {
		return strings.Contains(s, "full-2") && strings.Contains(tm.lines()[12], "╰")
	})
	tm.send("\r")
	tm.waitFor("│row-40-end")

	out := tm.mustFloe("read", "-t", "1:1", "--scrollback")
	for i := 1; i <= 40; i++ {
		if row := fmt.Sprintf("row-%d-end", i); !strings.Contains(out, "\n"+row+"\n") {
			t.Errorf("%s is gone", row)
		}
	}
}
