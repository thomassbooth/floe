package remote

import (
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/thomassbooth/floe/internal/agent"
	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/gate"
	"github.com/thomassbooth/floe/internal/heard"
	"github.com/thomassbooth/floe/internal/observed"
)

// This file puts what floe's commands say in the words of the gate, and back. The service has
// the other half, as neither side takes the other's word for what it means.

var (
	answeredHow = map[domain.AnswerOutcome]string{domain.AnswerAccepted: "accepted", domain.AnswerRefused: "refused", domain.AnswerLate: "gone"}
	gateExits   = map[agent.ExitReason]string{agent.Finished: "finished", agent.Crashed: "crashed", agent.Stopped: "stopped", agent.ExitUnknown: "unknown"}
	gateEnds    = map[agent.TurnState]string{agent.Completed: "completed", agent.Failed: "failed", agent.Interrupted: "interrupted", agent.EndUnknown: "unknown"}
	gateWants   = map[agent.RequestKind]string{agent.Input: "input", agent.Permission: "permission"}
	gateFailed  = map[agent.FailureKind]string{agent.Passing: "passing", agent.Limited: "limited", agent.NeedsPerson: "needs_person"}
	gateStates  = map[agent.Status]string{
		agent.StatusIdle: "idle", agent.StatusWorking: "working", agent.StatusNeedsInput: "needs_input",
		agent.StatusNeedsPermission: "needs_permission", agent.StatusNeedsSomeone: "needs_someone",
	}
	gateActions = map[domain.CallAction]string{domain.CallAsk: "ask", domain.CallRun: "run", domain.CallCreate: "create", domain.CallEdit: "edit", domain.CallUse: "use"}
)

// reportOf is for a state that an agent reports itself, of which floe does not know whose it is
// but by the window.
func reportOf(cmd domain.ObserveAgent) (gate.Report, bool) {
	if len(cmd.Observations) != 1 || cmd.Call != nil || cmd.Question != nil {
		return gate.Report{}, false
	}
	o := cmd.Observations[0]
	if o.Who.Conversation != "" || o.Who.Process.Known() {
		return gate.Report{}, false
	}
	r := gate.Report{Agent: o.Who.Harness}
	switch what := o.What.(type) {
	case observed.Ended:
		r.State = "none"
	case observed.NowIs:
		switch what.Status {
		case agent.StatusWorking:
			r.State = "working"
		case agent.StatusIdle:
			r.State = "idle"
		case agent.StatusNeedsSomeone:
			r.State, r.Message = "blocked", what.Text
		}
	}
	return r, r.State != ""
}

// observeOf leaves out the window and the processes, which the server finds out itself.
func observeOf(cmd domain.ObserveAgent) gate.Observe {
	out := gate.Observe{Dir: cmd.Dir, Question: toGateQuestion(cmd.Question)}
	if c := cmd.Call; c != nil {
		out.Call = &gate.Call{
			ID: c.ID, Action: gateActions[c.Action], Dir: c.Dir, Items: toGateItems(c.Items), Path: c.Path,
			Old: c.Old, New: c.New, Parts: c.Parts, About: c.About, Note: c.Note,
		}
	}
	for _, o := range cmd.Observations {
		out.Agent = o.Who.Harness
		e := eventOf(o.What)
		e.At, e.Turn = o.At, o.Turn
		e.Conversation, e.Child, e.Parent = o.Who.Conversation, o.Who.Child, o.Who.Parent
		out.Events = append(out.Events, e)
	}
	return out
}

func eventOf(what observed.Claim) gate.Event {
	switch w := what.(type) {
	case observed.Began:
		return gate.Event{What: gate.Began, Kind: w.Kind, Call: string(w.Call)}
	case observed.Ended:
		return gate.Event{What: gate.Ended, How: gateExits[w.Reason]}
	case observed.NowIs:
		return gate.Event{What: gate.NowIs, State: gateStates[w.Status], Text: w.Text}
	case observed.PromptTaken:
		return gate.Event{What: gate.PromptTaken, Unsaid: w.EndUnsaid}
	case observed.Prompted:
		return gate.Event{What: gate.Prompted, Text: w.Text}
	case observed.TurnEnded:
		return gate.Event{What: gate.TurnEnded, How: gateEnds[w.How], Why: w.Why, Failure: gateFailed[w.Kind], Resets: w.Resets, Said: w.Said, Waits: w.Waits}
	case observed.ToolBegan:
		return gate.Event{What: gate.ToolBegan, Call: string(w.Call), Tool: w.Tool, Mark: w.Mark}
	case observed.ToolEnded:
		return gate.Event{What: gate.ToolEnded, Call: string(w.Call)}
	case observed.Asked:
		return gate.Event{What: gate.Asked, Request: string(w.Request), Kind: gateWants[w.Kind], Text: w.Text, Call: string(w.Call), Mark: w.Mark, Unsaid: w.AnswerUnsaid}
	case observed.StillWaits:
		return gate.Event{What: gate.StillWaits, Kind: gateWants[w.Kind], Text: w.Text}
	case observed.Settled:
		return gate.Event{What: gate.Settled, Request: string(w.Request), Call: string(w.Call), Withdrawn: w.Withdrawn}
	case observed.NobodyWaits:
		return gate.Event{What: gate.NobodyWaits}
	case observed.ChildAnnounced:
		return gate.Event{What: gate.ChildAnnounced, Call: string(w.Call), Kind: w.Kind, About: w.About, Background: w.Background}
	case observed.ChildDescribed:
		return gate.Event{What: gate.ChildDescribed, Of: w.Child, Call: string(w.Call), Kind: w.Kind, About: w.About, Background: w.Background}
	case observed.ChildrenLeft:
		// One without an ID is none that floe knows, and the gate would refuse all for it.
		named := slices.DeleteFunc(slices.Clone(w.Running), func(id string) bool { return id == "" })
		return gate.Event{What: gate.ChildrenLeft, Running: named}
	}
	return gate.Event{}
}

// maxGateText is what shorter leaves of a text. floe shows far less of any.
const maxGateText = 16 << 10

// shorter is an observation without what can make it too long, or that a gate would refuse: a
// question can then only be answered in the agent's window.
func shorter(o gate.Observe) gate.Observe {
	cut := func(s string) string {
		if len(s) > maxGateText {
			s = s[:maxGateText]
		}
		return strings.ToValidUTF8(s, string(utf8.RuneError))
	}
	o.Call, o.Question = nil, nil
	o.Events = slices.Clone(o.Events)
	for i := range o.Events {
		e := &o.Events[i]
		e.Text, e.Said, e.Why, e.About = cut(e.Text), cut(e.Said), cut(e.Why), cut(e.About)
	}
	return o
}

func toGateItems(items []domain.QuestionItem) []gate.Item {
	var out []gate.Item
	for _, it := range items {
		to := gate.Item{Header: it.Header, Text: it.Text, Dir: it.Dir, Parts: it.Parts, Multi: it.Multi, FreeText: it.FreeText, EmptyText: it.EmptyText}
		for _, o := range it.Options {
			to.Options = append(to.Options, gate.Option(o))
		}
		out = append(out, to)
	}
	return out
}

func toGateQuestion(q *domain.Question) *gate.Question {
	if q == nil {
		return nil
	}
	return &gate.Question{Permission: q.Kind == domain.QuestionPermission, Items: toGateItems(q.Items)}
}

func fromGateQuestion(q *gate.Question) *domain.Question {
	if q == nil {
		return nil
	}
	out := &domain.Question{ID: q.ID, Kind: domain.QuestionChoice}
	if q.Permission {
		out.Kind = domain.QuestionPermission
	}
	for _, it := range q.Items {
		to := domain.QuestionItem{Header: it.Header, Text: it.Text, Dir: it.Dir, Parts: it.Parts, Multi: it.Multi, FreeText: it.FreeText, EmptyText: it.EmptyText}
		for _, o := range it.Options {
			to.Options = append(to.Options, domain.QuestionOption(o))
		}
		out.Items = append(out.Items, to)
	}
	return out
}

func toGateAnswers(answers []domain.Answer) []gate.Answer {
	out := []gate.Answer{}
	for _, a := range answers {
		out = append(out, gate.Answer(a))
	}
	return out
}

func fromGateAnswers(answers []gate.Answer) []domain.Answer {
	var out []domain.Answer
	for _, a := range answers {
		out = append(out, domain.Answer(a))
	}
	return out
}

// toGateKeys puts letters that follow one another in one text.
// inRequests splits keys into as many at a time as one request can have.
func inRequests(keys []domain.Key) [][]domain.Key {
	var out [][]domain.Key
	from, presses := 0, 0
	for i, k := range keys {
		press := 0
		if k.Text == "" || k.Mod != 0 {
			press = 1
		}
		if i-from == gate.MaxKeys || presses+press > gate.MaxPresses {
			out, from, presses = append(out, keys[from:i]), i, 0
		}
		presses += press
	}
	return append(out, keys[from:])
}

func toGateKeys(keys []domain.Key) []gate.Key {
	var out []gate.Key
	for _, k := range keys {
		switch {
		case k.Text == "" || k.Mod != 0:
			out = append(out, gate.Key{Key: k.String()})
		case len(out) > 0 && out[len(out)-1].Text != "":
			out[len(out)-1].Text += k.Text
		default:
			out = append(out, gate.Key{Text: k.Text})
		}
	}
	return out
}

// fromGateAgent marks nothing as from a sandbox: whoever reads it is in that one, and the server
// has left out what they may not have.
func fromGateAgent(a *gate.Agent) domain.Agent {
	if a == nil {
		return domain.Agent{}
	}
	out := domain.Agent{
		Kind: a.Kind, State: agentState(a.State), Failed: a.Failed, Resets: a.Resets, Since: a.Since, Message: heard.Outside(a.Message),
		Path: heard.Outside(a.Dir), About: heard.Outside(a.About), Question: heard.Outside(fromGateQuestion(a.Question)),
	}
	out.Failure = failureOf(a.Failure)
	// Which is as much as its status tells besides the state.
	out.Unseen, out.AsksLeader = a.Status == "done", out.State == domain.AgentBlocked && a.Status != a.State
	for _, t := range a.Subagents {
		out.Subagents = append(out.Subagents, domain.Subagent{ID: t.ID, Kind: t.Kind, Description: heard.Outside(t.About), State: agentState(t.State), Failed: t.Failed, Since: t.Since, Message: heard.Outside(t.Message)})
	}
	return out
}

func agentState(name string) domain.AgentState {
	if name == domain.AgentQuiet.String() {
		return domain.AgentQuiet // which ParseAgentState leaves to floe
	}
	s, _ := domain.ParseAgentState(name)
	return s
}

func failureOf(name string) domain.FailureKind {
	for _, k := range []domain.FailureKind{domain.FailurePassing, domain.FailureLimited, domain.FailureNeedsPerson} {
		if k.String() == name {
			return k
		}
	}
	return domain.FailureUnknown
}
