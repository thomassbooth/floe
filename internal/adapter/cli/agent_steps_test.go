package cli

import (
	"strings"
	"testing"
	"time"

	"github.com/thomassbooth/floe/internal/domain"
)

func TestPrintStep(t *testing.T) {
	at := time.Date(2026, 1, 2, 3, 4, 5, 0, time.Local)
	now := at.Add(time.Minute)
	lead := domain.AgentStep{At: at, SessionName: "main", Window: 3, Pane: 7, Kind: "claude", Agent: "agent-1", Turn: "1.2"}
	child := lead
	child.Agent, child.Parent, child.Subagent = "agent-2", "agent-1", "a1"
	with := func(s domain.AgentStep, change func(*domain.AgentStep)) domain.AgentStep {
		change(&s)
		return s
	}
	const (
		head     = `"target":"main:3","session":"main","window":3,"pane":7,`
		leadIs   = head + `"agent":{"id":"agent-1","kind":"claude"},"turn":"1.2"`
		childIs  = head + `"agent":{"id":"agent-2","kind":"claude","parent":"agent-1","subagent":"a1"},"turn":"1.2"`
		childRan = head + `"agent":{"id":"agent-2","kind":"claude","parent":"agent-1"},"turn":"1.2"`
	)
	for _, tc := range []struct {
		step       domain.AgentStep
		line, json string
	}{
		{
			with(lead, func(s *domain.AgentStep) { s.What, s.How, s.Text = domain.StepTurnEnded, "failed", "overloaded" }),
			"03:04:05 main:3 claude turn_ended failed overloaded",
			`"event":"turn_ended",` + leadIs + `,"how":"failed","why":"overloaded"`,
		},
		{
			with(child, func(s *domain.AgentStep) {
				s.What, s.Asks, s.Request, s.Text = domain.StepAsked, "permission", "r1", "Run it?"
			}),
			"03:04:05 main:3 claude/a1 asked permission Run it?",
			`"event":"asked",` + childIs + `,"request":"r1","kind":"permission","message":"Run it?"`,
		},
		{
			with(child, func(s *domain.AgentStep) { s.What, s.Subagent, s.Text = domain.StepChildStarted, "", "Survey" }),
			"03:04:05 main:3 claude/agent-2 child_started Survey",
			`"event":"child_started",` + childRan + `,"description":"Survey"`,
		},
		{
			with(lead, func(s *domain.AgentStep) { s.What, s.Call, s.Tool = domain.StepToolStarted, "t1", "Bash" }),
			"03:04:05 main:3 claude tool_started Bash",
			`"event":"tool_started",` + leadIs + `,"call":"t1","tool":"Bash"`,
		},
		{domain.AgentStep{What: domain.StepsLost}, "03:05:05 steps_lost", `"event":"steps_lost"`},
	} {
		if got := stepLine(tc.step, now); got != tc.line {
			t.Errorf("got  %s\nwant %s", got, tc.line)
		}
		var out strings.Builder
		if err := printStep(&out, tc.step, true, now); err != nil {
			t.Fatal(err)
		}
		_, got, _ := strings.Cut(out.String(), ",")
		if got != tc.json+"}\n" {
			t.Errorf("got  %swant %s}", got, tc.json)
		}
	}
}
