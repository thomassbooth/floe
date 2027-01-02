package service

import (
	"strings"

	"github.com/thomassbooth/floe/internal/agent"
	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/gate"
	"github.com/thomassbooth/floe/internal/heard"
	"github.com/thomassbooth/floe/internal/observed"
	"github.com/thomassbooth/floe/internal/script"
)

// This file puts what the gate says in the words of floe and back. gate has checked that the
// words are ones it knows.

// KeysOf are the keys that a gate names, as floe has them.
func KeysOf(keys []gate.Key) ([]domain.Key, error) {
	var out []domain.Key
	for _, k := range keys {
		if k.Key != "" {
			key, err := domain.ParseKey(k.Key)
			if err != nil {
				return nil, err
			}
			out = append(out, key)
			continue
		}
		typed, err := script.ParseKeys([]string{k.Text}, true)
		if err != nil {
			return nil, err
		}
		out = append(out, typed...)
	}
	return out, nil
}

// ObserveCommand leaves out what only floe can know: the window, and with who the process. A
// time that is not said is left for the actor.
func ObserveCommand(r gate.Observe, who observed.Origin) domain.ObserveAgent {
	out := domain.ObserveAgent{Dir: r.Dir, Call: callOf(r.Call), Question: fromQuestion(r.Question)}
	for _, e := range r.Events {
		by := observed.Origin{
			Harness: r.Agent, Process: who.Process, Outer: who.Outer,
			Conversation: e.Conversation, Child: e.Child, Parent: e.Parent,
		}
		out.Observations = append(out.Observations, observed.Observation{Who: by, At: e.At, Turn: e.Turn, What: claimOf(e)})
	}
	return out
}

var (
	exits    = map[string]agent.ExitReason{"finished": agent.Finished, "crashed": agent.Crashed, "stopped": agent.Stopped, "unknown": agent.ExitUnknown}
	ends     = map[string]agent.TurnState{"completed": agent.Completed, "failed": agent.Failed, "interrupted": agent.Interrupted, "unknown": agent.EndUnknown}
	failures = map[string]agent.FailureKind{"": agent.FailureUnknown, "passing": agent.Passing, "limited": agent.Limited, "needs_person": agent.NeedsPerson}
	wants    = map[string]agent.RequestKind{"input": agent.Input, "permission": agent.Permission}
	statuses = map[string]agent.Status{
		"idle": agent.StatusIdle, "working": agent.StatusWorking, "needs_input": agent.StatusNeedsInput,
		"needs_permission": agent.StatusNeedsPermission, "needs_someone": agent.StatusNeedsSomeone,
	}
)

// cutText keeps what fits of a text, and whole runes of it.
func cutText(s string) string {
	if len(s) > maxConfinedText {
		return strings.ToValidUTF8(s[:maxConfinedText], "")
	}
	return s
}

func claimOf(e gate.Event) observed.Claim {
	e.Text, e.Why, e.About, e.Mark = cutText(e.Text), cutText(e.Why), cutText(e.About), cutText(e.Mark)
	details := observed.Details{Call: agent.ToolCallID(e.Call), Kind: e.Kind, About: e.About, Background: e.Background}
	switch e.What {
	case gate.Began:
		return observed.Began{Kind: e.Kind, Call: agent.ToolCallID(e.Call)}
	case gate.Ended:
		return observed.Ended{Reason: exits[e.How]}
	case gate.NowIs:
		return observed.NowIs{Status: statuses[e.State], Text: e.Text}
	case gate.PromptTaken:
		return observed.PromptTaken{EndUnsaid: e.Unsaid}
	case gate.Prompted:
		return observed.Prompted{Text: e.Text}
	case gate.TurnEnded:
		return observed.TurnEnded{How: ends[e.How], Why: e.Why, Kind: failures[e.Failure], Resets: e.Resets, Said: e.Said, Waits: e.Waits}
	case gate.ToolBegan:
		return observed.ToolBegan{Call: agent.ToolCallID(e.Call), Tool: e.Tool, Mark: e.Mark}
	case gate.ToolEnded:
		return observed.ToolEnded{Call: agent.ToolCallID(e.Call)}
	case gate.Asked:
		return observed.Asked{Request: agent.RequestID(e.Request), Kind: wants[e.Kind], Text: e.Text, Call: agent.ToolCallID(e.Call), Mark: e.Mark, AnswerUnsaid: e.Unsaid}
	case gate.StillWaits:
		return observed.StillWaits{Kind: wants[e.Kind], Text: e.Text}
	case gate.Settled:
		return observed.Settled{Request: agent.RequestID(e.Request), Call: agent.ToolCallID(e.Call), Withdrawn: e.Withdrawn}
	case gate.NobodyWaits:
		return observed.NobodyWaits{}
	case gate.ChildAnnounced:
		return observed.ChildAnnounced{Details: details}
	case gate.ChildDescribed:
		return observed.ChildDescribed{Child: e.Of, Details: details}
	case gate.ChildrenLeft:
		return observed.ChildrenLeft{Running: e.Running}
	}
	return nil
}

func reportClaim(r gate.Report) observed.Claim {
	switch r.State {
	case "working":
		return observed.NowIs{Status: agent.StatusWorking}
	case "blocked":
		return observed.NowIs{Status: agent.StatusNeedsSomeone, Text: cutText(r.Message)}
	case "idle":
		return observed.NowIs{Status: agent.StatusIdle}
	}
	return observed.Ended{Reason: agent.Finished}
}

// heldWhole reports whether a call or a question is short enough to be kept. What is longer
// shows in no window in full, and half of it could pass for something else, so that it can be
// answered only in its window.
func heldWhole(parts []string, items []domain.QuestionItem) bool {
	long, many := heldSize(parts, items)
	return long <= maxConfinedCall && len(items) <= maxConfinedItems && many <= maxConfinedParts
}

// heldSize is how much text there is in all, and how many parts and options.
func heldSize(parts []string, items []domain.QuestionItem) (long, many int) {
	size := func(all ...string) (n int) {
		for _, s := range all {
			n += len(s)
		}
		return n
	}
	long, many = size(parts...), len(parts)
	for _, it := range items {
		long += size(it.Header, it.Text, it.Dir, it.EmptyText) + size(it.Parts...)
		many += len(it.Parts) + len(it.Options)
		for _, o := range it.Options {
			long += size(o.Label, o.Description)
		}
	}
	return long, many
}

func partsOf(c domain.ToolCall) []string {
	return append([]string{c.Dir, c.Path, c.Old, c.New, c.About, c.Note}, c.Parts...)
}

func callOf(c *gate.Call) *domain.ToolCall {
	if c == nil {
		return nil
	}
	actions := map[string]domain.CallAction{"ask": domain.CallAsk, "run": domain.CallRun, "create": domain.CallCreate, "edit": domain.CallEdit, "use": domain.CallUse}
	call := &domain.ToolCall{
		ID: c.ID, Action: actions[c.Action], Dir: c.Dir, Items: fromItems(c.Items), Path: c.Path,
		Old: c.Old, New: c.New, Parts: c.Parts, About: c.About, Note: c.Note,
	}
	if !heldWhole(partsOf(*call), call.Items) {
		return nil
	}
	return call
}

func fromQuestion(q *gate.Question) *domain.Question {
	if q == nil {
		return nil
	}
	items := fromItems(q.Items)
	if !heldWhole(nil, items) {
		return nil
	}
	kind := domain.QuestionChoice
	if q.Permission {
		kind = domain.QuestionPermission
	}
	return &domain.Question{Kind: kind, Items: items}
}

func fromItems(items []gate.Item) []domain.QuestionItem {
	var out []domain.QuestionItem
	for _, it := range items {
		to := domain.QuestionItem{Header: it.Header, Text: it.Text, Dir: it.Dir, Parts: it.Parts, Multi: it.Multi, FreeText: it.FreeText, EmptyText: it.EmptyText}
		for _, o := range it.Options {
			to.Options = append(to.Options, domain.QuestionOption{Label: o.Label, Description: o.Description, InWindow: o.InWindow})
		}
		out = append(out, to)
	}
	return out
}

func toQuestion(q *domain.Question) *gate.Question {
	if q == nil {
		return nil
	}
	out := &gate.Question{ID: q.ID, Permission: q.Kind == domain.QuestionPermission, Items: []gate.Item{}}
	for _, it := range q.Items {
		to := gate.Item{Header: it.Header, Text: it.Text, Dir: it.Dir, Parts: it.Parts, Multi: it.Multi, FreeText: it.FreeText, EmptyText: it.EmptyText}
		for _, o := range it.Options {
			to.Options = append(to.Options, gate.Option{Label: o.Label, Description: o.Description, InWindow: o.InWindow})
		}
		out.Items = append(out.Items, to)
	}
	return out
}

func toAnswers(answers []domain.Answer) []gate.Answer {
	out := []gate.Answer{}
	for _, a := range answers {
		out = append(out, gate.Answer{Picks: a.Picks, Text: a.Text})
	}
	return out
}

func fromAnswers(answers []gate.Answer) []domain.Answer {
	var out []domain.Answer
	for _, a := range answers {
		out = append(out, domain.Answer{Picks: a.Picks, Text: a.Text})
	}
	return out
}

// GateWindow names a window by its pane, which no other window ever has. reader is the sandbox
// of the caller.
func GateWindow(w domain.WindowInfo, reader heard.Sandbox, caller domain.PaneID) gate.Window {
	return gate.Window{
		ID: int(w.Pane), Session: w.SessionName, Number: int(w.Window), Page: int(w.Page),
		Name: w.Label.Or(reader, ""), Yours: w.Pane == caller, Agent: gateAgent(w.Agent, reader),
	}
}

// gateAgent leaves out the branch: floe reads that from files which the sandbox can write, and
// make lead to others that it cannot read.
func gateAgent(a domain.Agent, reader heard.Sandbox) *gate.Agent {
	if !a.Active() {
		return nil
	}
	out := &gate.Agent{
		Kind: a.Kind, State: a.State.String(), Status: a.Status(), Failed: a.Failed, Resets: a.Resets, Since: a.Since,
		Message: a.Message.Or(reader, ""), Dir: a.Path.Or(reader, ""), About: a.About.Or(reader, ""), Question: toQuestion(a.Question.Or(reader, nil)),
	}
	if a.Failure != domain.FailureUnknown {
		out.Failure = a.Failure.String()
	}
	for _, t := range a.Subagents {
		out.Subagents = append(out.Subagents, gate.Subagent{
			ID: t.ID, Kind: t.Kind, About: t.Description.Or(reader, ""), State: t.State.String(), Failed: t.Failed, Since: t.Since, Message: t.Message.Or(reader, ""),
		})
	}
	return out
}
