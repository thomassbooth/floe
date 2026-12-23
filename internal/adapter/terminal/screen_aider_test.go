package terminal

import (
	"testing"

	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/harness"
)

func TestAiderScreen(t *testing.T) {
	checkScreens(t, harness.Aider, []screenCase{
		{name: "aider at its prompt", want: domain.AgentIdle, screen: `
Applied edit to main.py
Commit 1a2b3c4 fix: handle empty input
> `},
		{name: "aider in architect mode, typing", want: domain.AgentIdle, screen: `
architect> refactor the parser`},
		{name: "aider with a prompt being typed that wraps", want: domain.AgentWorking, screen: `
Applied edit to main.py
> refactor the parser so that empty input
 is an error`},
		{name: "aider writing an answer that ends in the same rows", want: domain.AgentWorking, screen: `
The issue asks for this:
> refactor the parser so that empty input
 is an error`},
		{name: "aider asks a question", want: domain.AgentBlocked, screen: `
Add main.py to the chat? (Y)es/(N)o/(D)on't ask again [Yes]: `},
		{name: "aider asks in a narrow window", want: domain.AgentBlocked, screen: `
Add main.py to the chat? (Y)es/(N)o/(D)on't
ask again [Yes]: `},
		{name: "aider asks in a window that splits every part", want: domain.AgentBlocked, screen: `
Create new file? (Y)
es/(N)o [Ye
s]: n`},
		{name: "aider after a question in a narrow window", want: domain.AgentWorking, screen: `
Add main.py to the chat? (Y)es/(N)o/(D)on't
ask again [Yes]: y
Added main.py to the chat`},
		{name: "aider after a question", want: domain.AgentWorking, screen: `
Add main.py to the chat? (Y)es/(N)o/(D)on't ask again [Yes]: y
Added main.py to the chat
     ░█    Waiting for claude-sonnet`},
		{name: "aider waiting, the block on its way back", want: domain.AgentWorking, screen: `
> fix the parser
        █░ Waiting for claude-sonnet`},
		{name: "aider waiting, without unicode", want: domain.AgentWorking, screen: `
> fix the parser
 =#        Waiting for claude-sonnet`},
		{name: "aider writing a commit message", want: domain.AgentWorking, screen: `
Applied edit to main.py
░█         Generating commit message with claude-haiku`},
		{name: "aider's answer says what it waits for", want: domain.AgentWorking, screen: `
The loop is stuck:
Waiting for claude-sonnet`},
		{name: "aider taking prompts of several lines", want: domain.AgentIdle, screen: `
architect multi> refactor the parser
architect multi> `},
		{name: "aider listing commands while one is typed", want: domain.AgentWorking, screen: `
> /re
/read-only  /reasoning-effort  /report  /reset`},
	})
}
