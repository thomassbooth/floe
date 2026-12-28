package terminal

import (
	"strings"
	"testing"
	"time"

	"github.com/thomassbooth/floe/internal/domain"
)

// A program that asked for pastes to be marked takes what follows the end
// mark for keys typed by hand. Text that holds the mark, as a web page handed
// to an agent may, would have the rest of itself typed: into a shell, run.
func TestPastedTextCannotEndThePasteItself(t *testing.T) {
	t.Parallel()
	const end = "\x1b[201~"
	for name, text := range map[string]string{
		"the mark":                  "one" + end + "two",
		"a mark made by taking one": "one\x1b[20" + end + "1~two",
	} {
		t.Run(name, func(t *testing.T) {
			h := newTestHost(t)
			h.Spawn(1, domain.Size{W: 60, H: 10}, "", 0, domain.Program{})
			t.Cleanup(func() { h.Kill(1) })
			h.Paste(1, "clear; printf '\\033[?2004hmode-on\\n'; cat -v\r")
			waitForMode(t, h)

			h.Paste(1, text)
			h.SendKey(1, domain.Key{Code: domain.KeyEnter})

			g := waitForText(t, h, 1, "two")
			if got := gridText(g); !strings.Contains(got, "\n^[[200~onetwo^[[201~ ") {
				t.Fatalf("the program was sent:\n%s", got)
			}
		})
	}
}

// waitForMode waits for what the program prints once it has asked for
// pastes to be marked.
func waitForMode(t *testing.T, h *Host) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		g, _, _ := h.View(1, domain.Live)
		if strings.HasPrefix(gridText(g), "mode-on ") {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("the program never started:\n%s", gridText(g))
		}
		time.Sleep(10 * time.Millisecond)
	}
}
