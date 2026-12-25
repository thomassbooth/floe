package agentscreen

import (
	"testing"

	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/harness"
)

// The words are those in the program, version 1.5.4. Their layout is a guess.
func TestMuseScreen(t *testing.T) {
	checkScreens(t, harness.Muse, []screenCase{
		{name: "muse asks to run a command", want: domain.AgentBlocked, screen: `
Would you like to run the following command?

  $ rm -rf build

⟩ 1. Yes, proceed
  2. Yes, and don't ask again for this command in this session
  3. No
`},
		{name: "muse asks about one stage, narrow", want: domain.AgentBlocked, screen: `
Would you like to run the
following command?

  $ make && rm -rf build

  Stage 2/2 requires review
⟩ 1. Allow this stage once
  2. Always allow in this
     workspace: rm -rf build
  3. Abort the entire command
`},
		{name: "muse asks for network access", want: domain.AgentBlocked, screen: `
Would you like to allow this network access?

  example.com:443

⟩ 1. Yes, proceed
  2. Yes, don't ask again this session
`},
		{name: "muse asks a question", want: domain.AgentBlocked, screen: `
◆ Question 1/1
Which database should the service use?
⟩ 1. Postgres
  2. SQLite

Enter to select · ↑/↓ to move · Tab for an optional note · Esc to interrupt
`},
		{name: "muse asks a question with several answers, narrow", want: domain.AgentBlocked, screen: `
Which checks should run?
⟩ 1. [x] Lint
  2. [ ] Tests
  Submit

Enter to toggle · Submit row to continue
· ↑/↓ to move · Tab for an optional note
· Esc to interrupt
`},
		{name: "muse asks to trust a folder", want: domain.AgentBlocked, screen: `
  Do you trust this workspace?

  Workspace: /tmp/project

  Trusting allows project-local skills, rules, hooks, and plugin config to load before the model runs.
  Only trust this workspace when you trust its contents.

  › 1. Trust and continue
    2. Quit

  Use Up/Down or 1/2, then Enter. Esc quits.
`},
		{name: "muse asks how to sign in", want: domain.AgentBlocked, screen: `
  › Log in with browser
    Set an API key

  ↓↑ to select · Esc to quit · Enter to choose
`},
		{name: "muse waits for a sign-in", want: domain.AgentBlocked, screen: `
  Sign in at this page:
  https://example.com/device
  and enter this code: ABCD-EFGH

  Waiting for approval…
  Esc cancel
`},
		{name: "muse asks to hear from another machine", want: domain.AgentBlocked, screen: `
  Trust this host? Its messages will reach every app on this machine.

  1. Allow once
  2. Reject

  Enter to confirm · Esc to reject
`},
		{name: "muse working", want: domain.AgentWorking, screen: `
◆ Working (12s · esc to interrupt)

⟩

  muse-spark · high · ~/project
`},
		{name: "muse at its prompt", want: domain.AgentNone, screen: `
◆ Worked for 12s

⟩

  muse-spark · high · ~/project
`},
		{name: "muse's answer asks a question", want: domain.AgentNone, screen: `
◆ Would you like to keep the old endpoint?

  1. Yes, proceed without it
  2. No, keep it

⟩

  muse-spark · high · ~/project
`},
		{name: "muse after an approval", want: domain.AgentNone, screen: `
◆ Ran rm -rf build
└ allowed once

◆ The build directory is gone.

⟩ would you like to run the following command?

  muse-spark · high · ~/project
`},
		{name: "muse with a menu open", want: domain.AgentNone, screen: `
  Choose model
  › Muse Spark
    Muse Wonder

  ↑↓ move · enter confirm · esc go back
`},
	})
}
