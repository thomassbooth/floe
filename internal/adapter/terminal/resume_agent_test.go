package terminal

import (
	"strings"
	"testing"
	"time"

	"github.com/thomassbooth/floe/internal/domain"
)

func TestResumeTypesOnlyWhatIsSafe(t *testing.T) {
	t.Parallel()
	h := newTestHost(t)
	for id, c := range map[domain.PaneID]domain.Conversation{
		1: {Kind: "claude", ID: "3f2a-11"},
		2: {Kind: "claude", ID: "x; echo bad"},
		3: {Kind: "claude", ID: "--continue"},
		4: {Kind: "mystery", ID: "c1"},
		5: {Kind: "claude", ID: "3f2a-11"},
	} {
		h.Spawn(id, domain.Size{W: 80, H: 10}, "", 0, domain.Program{})
		h.Resume(id, c)
	}
	// Someone was faster than the shell.
	h.Paste(5, "echo mine")
	waitForText(t, h, 1, "claude --resume 3f2a-11")
	time.Sleep(200 * time.Millisecond) // for the others, which waited as long
	for id := domain.PaneID(2); id <= 5; id++ {
		if g, _, _ := h.View(id, domain.Live); strings.Contains(gridText(g), "claude") {
			t.Errorf("pane %d was typed into:\n%s", id, gridText(g))
		}
	}
}
