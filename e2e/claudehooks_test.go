package e2e

import (
	"encoding/json"
	"strings"
	"testing"
)

// claudeListed is what floe agent list --json says of the only agent.
type claudeListed struct {
	Status    string `json:"status"`
	Message   string `json:"message"`
	Subagents []struct {
		ID    string `json:"id"`
		State string `json:"state"`
	} `json:"subagents"`
}

func (tm *term) waitClaude(desc string, ok func(claudeListed) bool) {
	tm.t.Helper()
	last := ""
	tm.waitUntil(desc, func(string) bool {
		last = tm.mustFloe("agent", "list", "--json")
		var list []claudeListed
		return json.Unmarshal([]byte(last), &list) == nil && len(list) == 1 && ok(list[0])
	})
	tm.t.Logf("%s:\n%s", desc, last)
}

// Hooks shaped after Claude Code's reference and its changelog for 2.1.290: a
// lead's turn ends while the teammate it started still works.
func TestAClaudeTeammateWorksOnWhenItsLeadRests(t *testing.T) {
	t.Parallel()
	tm := launchWith(t, options{w: 120, h: 30, sidebar: true})
	tm.waitFor(" 1 sh ")
	tm.waitPrompts(1)
	tm.typeLine(fakeClaude(t))
	tm.waitClaude("the agent to be known", func(a claudeListed) bool { return a.Status == "idle" })

	// The window counts as at work while anything in it works.
	shows := func(state string) func(claudeListed) bool {
		return func(a claudeListed) bool {
			return a.Status == state && len(a.Subagents) == 1 && a.Subagents[0].ID == "a1f" && a.Subagents[0].State == state
		}
	}
	const call = `"tool_name":"Agent","tool_use_id":"tm","tool_input":{"name":"researcher","description":"Study the cache","prompt":"...","subagent_type":"general-purpose"}`
	tm.hook(1, `{"prompt_id":"p1","hook_event_name":"UserPromptSubmit","prompt":"start a team"}`)
	tm.hook(1, `{"prompt_id":"p1","hook_event_name":"PreToolUse",`+call+`}`)
	tm.hook(1, `{"prompt_id":"p1","hook_event_name":"SubagentStart","agent_id":"a1f","agent_type":"general-purpose"}`)
	tm.hook(1, `{"prompt_id":"p1","hook_event_name":"PostToolUse",`+call+`,"tool_response":{"status":"teammate_spawned","agent_id":"a1f","teammate_id":"researcher@session-a1b2","name":"researcher"}}`)
	tm.waitClaude("a teammate at work", shows("working"))
	tm.hook(1, `{"prompt_id":"p1","hook_event_name":"Stop","last_assistant_message":"The team is at work.","background_tasks":[{"id":"t9k","type":"teammate","status":"running","description":"researcher"}],"session_crons":[]}`)
	// A hook is heard before it returns, so this is what the lead's rest left.
	tm.waitClaude("a lead that rests while its teammate works", shows("working"))
	tm.waitUntil("the teammate in the sidebar", func(s string) bool { return strings.Contains(s, "Study the cache") })

	tm.hook(1, `{"prompt_id":"p1","hook_event_name":"TeammateIdle","agent_id":"a1f","teammate_name":"researcher","team_name":"session-a1b2"}`)
	tm.waitClaude("a teammate that went idle, and with it the window", shows("idle"))
	tm.hook(1, `{"prompt_id":"p1","hook_event_name":"SubagentStart","agent_id":"a1f","agent_type":"general-purpose"}`)
	tm.waitClaude("a teammate that took another message", shows("working"))
}

// A form shows from its own hook, not from the reminder seconds later, and is
// over when it is answered, though its call goes on.
func TestAnMCPFormOfClaudeShowsAtOnceAndIsOverOnceAnswered(t *testing.T) {
	t.Parallel()
	tm := launch(t, 100, 30)
	tm.waitFor(" 1 sh ")
	tm.waitPrompts(1)
	tm.typeLine(fakeClaude(t))
	tm.waitClaude("the agent to be known", func(a claudeListed) bool { return a.Status == "idle" })

	tm.hook(1, `{"prompt_id":"p1","hook_event_name":"UserPromptSubmit","prompt":"find the account"}`)
	tm.hook(1, `{"prompt_id":"p1","hook_event_name":"PreToolUse","tool_name":"mcp__crm__find","tool_use_id":"x","tool_input":{}}`)
	tm.hook(1, `{"prompt_id":"p1","hook_event_name":"Elicitation","mcp_server_name":"crm","message":"Which account?","mode":"form","requested_schema":{"type":"object","properties":{"account":{"type":"string"}}}}`)
	tm.waitClaude("the form", func(a claudeListed) bool { return a.Status == "blocked" && a.Message == "Which account?" })
	tm.hook(1, `{"prompt_id":"p1","hook_event_name":"ElicitationResult","mcp_server_name":"crm","action":"accept","content":{"account":"acme"},"mode":"form"}`)
	tm.waitClaude("the answer", func(a claudeListed) bool { return a.Status == "working" })
}
