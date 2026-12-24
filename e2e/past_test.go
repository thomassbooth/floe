package e2e

import (
	"strings"
	"testing"
)

func TestThePageOfWhatAgentsDidOpensAndCloses(t *testing.T) {
	tm := launch(t, 120, 35)
	tm.waitFor(" 1 sh ")
	tm.waitPrompts(1)
	tm.prefix("|")
	tm.waitFor(" 2 sh ")
	tm.waitPrompts(2)
	tm.reportAgent(1, "working", "claude", "")
	tm.waitUntil("an agent at work", func(string) bool { return strings.Contains(tm.mustFloe("agent", "list"), "working") })
	tm.reportAgent(1, "blocked", "claude", "Allow rm -rf build?")
	tm.waitStatus("1 needs you")

	tm.prefix("e")
	tm.waitFor("The last hour")
	tm.waitFor("Allow rm -rf build?")
	t.Logf("the page:\n%s", tm.screen())
	if s := tm.screen(); strings.Contains(s, "╭") || !strings.Contains(s, "1 agent waited") && !strings.Contains(s, "No agent had to wait") {
		t.Errorf("the page should fill the screen:\n%s", s)
	}
	tm.send("\x1b")
	tm.waitFor("╭")

	tm.prefix("e")
	tm.waitFor("Allow rm -rf build?")
	tm.send("\r")
	tm.waitUntil("window 1 to have focus", func(string) bool { return tm.cell(60-3, 0) == "×" || strings.Contains(tm.lines()[0], "× ─╮╭") })
}
