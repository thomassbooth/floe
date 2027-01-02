package domain

import (
	"cmp"
	"time"

	"github.com/thomassbooth/floe/internal/heard"
)

// HeldAgent is an Agent as it is written down for the next server. Its fields have the names
// and the types that they had before floe noted where an agent's words come from, as older
// releases wrote them. From is the sandbox that any of them may come from.
type HeldAgent struct {
	Kind              string
	State             AgentState
	Failed            bool
	Failure           FailureKind
	Resets            time.Time
	Message           string
	Checked, Reviewed bool
	Since             time.Time
	Unseen            bool
	Branch, Dir, Path string
	About, Prompt     string
	Subagents         []HeldSubagent
	Question          *Question
	AsksLeader        bool
	Hushed            bool
	From              heard.Sandbox
}

// HeldSubagent is a Subagent in the same way.
type HeldSubagent struct {
	ID, Kind, Description string
	State                 AgentState
	Failed                bool
	Message               string
	Since                 time.Time
}

// Held is the agent written down.
func (a Agent) Held() HeldAgent {
	h := HeldAgent{
		Kind: a.Kind, State: a.State, Failed: a.Failed, Failure: a.Failure, Resets: a.Resets,
		Checked: a.Checked, Reviewed: a.Reviewed, Since: a.Since, Unseen: a.Unseen, AsksLeader: a.AsksLeader, Hushed: a.Hushed,
	}
	text := func(t heard.Text) string {
		v, from := t.ForFile()
		h.From = cmp.Or(h.From, from)
		return v
	}
	h.Message, h.About, h.Prompt = text(a.Message), text(a.About), text(a.Prompt)
	h.Branch, h.Dir, h.Path = text(a.Branch), text(a.Dir), text(a.Path)
	question, from := a.Question.ForFile()
	h.Question, h.From = question, cmp.Or(h.From, from)
	for _, s := range a.Subagents {
		h.Subagents = append(h.Subagents, HeldSubagent{
			ID: s.ID, Kind: s.Kind, Description: text(s.Description), State: s.State, Failed: s.Failed, Message: text(s.Message), Since: s.Since,
		})
	}
	return h
}

// Agent is the agent that was written down.
func (h HeldAgent) Agent() Agent {
	text := func(v string) heard.Text { return heard.From(h.From, v) }
	a := Agent{
		Kind: h.Kind, State: h.State, Failed: h.Failed, Failure: h.Failure, Resets: h.Resets, Message: text(h.Message),
		Checked: h.Checked, Reviewed: h.Reviewed, Since: h.Since, Unseen: h.Unseen, AsksLeader: h.AsksLeader, Hushed: h.Hushed,
		Branch: text(h.Branch), Dir: text(h.Dir), Path: text(h.Path), About: text(h.About), Prompt: text(h.Prompt),
		Question: heard.From(h.From, h.Question),
	}
	for _, s := range h.Subagents {
		a.Subagents = append(a.Subagents, Subagent{
			ID: s.ID, Kind: s.Kind, Description: text(s.Description), State: s.State, Failed: s.Failed, Message: text(s.Message), Since: s.Since,
		})
	}
	return a
}
