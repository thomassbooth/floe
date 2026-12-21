package e2e

import (
	"testing"
)

func TestAnAgentReportShowsOnItsWindow(t *testing.T) {
	tm := launch(t, 100, 30)
	tm.waitFor(" 1 sh ")
	tm.waitPrompts(1)

	tm.typeLine(binary + " agent report working --kind claude; echo code=$?")
	tm.waitFor("code=0")
	tm.typeLine(binary + " agent report asleep; echo code=$?")
	tm.waitFor("code=1")
	tm.waitFor(`unknown agent state "asleep"`)
}
