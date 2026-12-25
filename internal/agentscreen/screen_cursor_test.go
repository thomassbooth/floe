package agentscreen

import (
	"strings"
	"testing"

	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/harness"
)

func TestCursorScreen(t *testing.T) {
	checkScreens(t, harness.Cursor, []screenCase{
		{name: "cursor asks to run a command", want: domain.AgentBlocked, screen: `
  Waiting for approval...
  Run this command?
  $ make deploy
   → Run (once) (y)
     Skip (esc or n)
`},
		{name: "cursor working", want: domain.AgentWorking, screen: `
  ⬢ Generating  ctrl+c to stop
`},
		{name: "cursor asks to leave the sandbox", want: domain.AgentBlocked, screen: `
  $ make deploy in ~/shop

  Run this command outside the sandbox?
   → Run outside sandbox (once) (y)
     Add Shell(make) to allowlist? (tab)
     Skip & tell the agent what to do instead (esc or n)
`},
		{name: "cursor asks to delete a file", want: domain.AgentBlocked, screen: `
  Delete this file?
   → Delete (y)
     Keep (n)
`},
		{name: "cursor asks to fetch a page", want: domain.AgentBlocked, screen: `
  Allow this web fetch?
   → Fetch (y)
     Always allow example.com (tab)
     Skip (esc or n)
`},
		{name: "cursor asks to build a plan", want: domain.AgentBlocked, screen: `
│ Ready to build?                        │
│                                        │
│  → 1. Yes, build locally (b)           │
│    2. No, propose changes (p or Esc)   │
`},
		{name: "cursor asks a question", want: domain.AgentBlocked, screen: `
  Which database?
  ◉ SQLite
  ◯ Postgres

  ↑/↓ option · ←/→ question · Space select · Enter next/submit · Esc to skip
`},
		{name: "cursor asks to trust a folder", want: domain.AgentBlocked, screen: `
  Workspace Trust Required

  Cursor Agent can execute code and access files in this directory.

  Do you trust the contents of this directory?

  ~/shop

  ▶ [a] Trust this workspace
    [q] Quit

  Use arrow keys to navigate, Enter to select, or press the key shown
`},
		{name: "cursor asks to sign in", want: domain.AgentBlocked, screen: `
  Cursor Agent

  Press any key to log in...
`},
		{name: "cursor working, its hint beside the placeholder", want: domain.AgentWorking, screen: `
  ⠰⠰ Working

 → Add a follow-up                                  ctrl+c to stop
`},
		{name: "cursor working with a draft", want: domain.AgentWorking, screen: `
  ⠘⠆ Composing

 → and then
`},
		{name: "cursor's answer quotes a question", want: domain.AgentIdle, screen: `
  It asks "Delete this file?" and you can pick:
  1. Yes (y)
  2. No (n)

 → Add a follow-up
`},
	})
}

// Only a rule that matches can correct what an agent reports.
func TestCursorAtItsPromptIsSure(t *testing.T) {
	for screen, want := range map[string]bool{
		" → Plan, search, build anything\n\n  Composer 3\n  ~/shop · main": true,
		" → Add a follow-up\n\n  Composer 3":                               true,
		" → Add a follow-up \u2014 /plan to review and build\n":            true,
		" → half typed\n": false,
		"  Select a model\n  → Composer 3\n  Esc to close": false,
	} {
		if state, matched := rulesOf(harness.Cursor).read(strings.Split(screen, "\n"), ""); state != domain.AgentIdle || matched != want {
			t.Errorf("state = %v, matched = %v, want idle, %v, on:\n%s", state, matched, want, screen)
		}
	}
}
