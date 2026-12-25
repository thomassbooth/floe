package e2e

import (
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
