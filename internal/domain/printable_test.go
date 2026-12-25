package domain

import (
	"strings"
	"testing"
)

func TestTextFromAgentsAndScriptsHoldsNothingATerminalActsOn(t *testing.T) {
	const copies = "\x1b]52;c;cHduZWQ=\x07"
	if got := CleanAgentText("fixing"+copies+" the\tparser\n\x9b31m", 80); got != "fixing]52;c;cHduZWQ= the parser 31m" {
		t.Fatalf("agent text = %q", got)
	}

	s := mustCreate(t, NewServer(), "main")
	s.SetArea(screen)
	s.OpenWindow("sh", 0, Right, 1)
	name := func() string {
		w, _ := s.Window(1)
		return w.Name
	}
	s.RenameWindow(1, "  build"+copies+"logs\n")
	if got := name(); got != "build]52;c;cHduZWQ=logs" {
		t.Fatalf("window name = %q", got)
	}
	s.RenameWindow(1, strings.Repeat("n", 200))
	if got := len([]rune(name())); got != maxWindowName {
		t.Fatalf("a long name was kept at %d runes, want %d", got, maxWindowName)
	}
}
