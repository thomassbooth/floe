package lifecycle

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/thomassbooth/floe/internal/agent"
	"github.com/thomassbooth/floe/internal/observed"
)

// agentsMoveOn is to be true once a subagent of the last conversation no longer takes the
// window back to that. Conversations then change.
const agentsMoveOn = false

// agentsWorld is what an agent really does, step by step, and what its harness
// says of that. It has what live leaves out: calls that ask at once in the same
// words, a subagent in the background, and a change of conversation.
type agentsWorld struct {
	turn    int
	how     agent.TurnState // of the last turn, or Active
	conv    int
	calls   []*agentsCall
	made    int
	kid     observed.Origin
	kidRuns bool
	kids    int
	now     time.Time
	said    []observed.Observation
}

type agentsCall struct {
	id   string
	asks bool
	// asked is set for one that has asked, which it does once.
	asked bool
}

// agentsShape is how a harness tells of requests and of turns.
type agentsShape struct {
	name string
	ask  func(call string) observed.Asked
	mark bool
	// answers is set if it says when a request is answered.
	answers bool
	// forgets is set if an answer that comes before its request is not remembered.
	forgets bool
	// only is set for one that gives the ID of a turn with its start and end alone,
	// so that nothing tells which turn late news of a call is of.
	only bool
}

// agentsAsk are the words of every request, as many harnesses name only the tool.
const agentsAsk = "It needs your permission to use shell"

var agentsShapes = []agentsShape{
	{name: "named requests", answers: true, ask: func(c string) observed.Asked {
		return observed.Asked{Kind: agent.Permission, Text: agentsAsk, Request: agent.RequestID("ask " + c), Call: agent.ToolCallID(c)}
	}},
	{name: "requests by their call", answers: true, forgets: true, ask: func(c string) observed.Asked {
		return observed.Asked{Kind: agent.Permission, Text: agentsAsk, Call: agent.ToolCallID(c)}
	}},
	{name: "requests by a mark", mark: true, ask: func(c string) observed.Asked {
		return observed.Asked{Kind: agent.Permission, Text: agentsAsk, Mark: "given " + c}
	}},
	{name: "turn IDs at both ends", only: true, answers: true, ask: func(c string) observed.Asked {
		return observed.Asked{Kind: agent.Permission, Text: agentsAsk, Call: agent.ToolCallID(c)}
	}},
}

func (w *agentsWorld) lead() observed.Origin { return robot(1, fmt.Sprint("c", w.conv)) }

func (w *agentsWorld) say(who observed.Origin, turn string, what observed.Claim) {
	w.now = w.now.Add(time.Second)
	w.said = append(w.said, observed.Observation{Who: who, At: w.now, Turn: turn, What: what})
}

func (w *agentsWorld) clone() *agentsWorld {
	c := *w
	c.said = slices.Clone(w.said)
	c.calls = nil
	for _, k := range w.calls {
		k := *k
		c.calls = append(c.calls, &k)
	}
	return &c
}

// next returns the worlds that one more step can lead to.
func (w *agentsWorld) next(s agentsShape) []*agentsWorld {
	var out []*agentsWorld
	step := func(do func(*agentsWorld)) {
		c := w.clone()
		do(c)
		out = append(out, c)
	}
	turn, inner := fmt.Sprint("t", w.turn), fmt.Sprint("t", w.turn)
	if s.only {
		inner = ""
	}
	if w.how != agent.Active {
		step(func(c *agentsWorld) {
			c.turn, c.how = c.turn+1, agent.Active
			c.say(c.lead(), fmt.Sprint("t", c.turn), observed.PromptTaken{})
		})
		if agentsMoveOn && w.turn > 0 && w.conv == 1 {
			step(func(c *agentsWorld) {
				c.conv, c.how = 2, agent.NoTurn
				c.say(c.lead(), "", observed.Began{})
			})
		}
	} else {
		if len(w.calls) < 2 && w.made < 3 {
			step(func(c *agentsWorld) {
				c.made++
				k := &agentsCall{id: fmt.Sprint("x", c.made)}
				c.calls = append(c.calls, k)
				b := observed.ToolBegan{Call: agent.ToolCallID(k.id), Tool: "shell"}
				if s.mark {
					b.Mark = "given " + k.id
				}
				c.say(c.lead(), inner, b)
			})
		}
		for i, k := range w.calls {
			if !k.asked {
				step(func(c *agentsWorld) {
					c.calls[i].asks, c.calls[i].asked = true, true
					c.say(c.lead(), inner, s.ask(k.id))
				})
			}
			if k.asks && s.answers {
				step(func(c *agentsWorld) {
					c.calls[i].asks = false
					answer := observed.Settled{Request: s.ask(k.id).Request}
					if answer.Request == "" {
						answer.Call = agent.ToolCallID(k.id)
					}
					c.say(c.lead(), inner, answer)
				})
				continue
			}
			step(func(c *agentsWorld) {
				c.calls = slices.Delete(c.calls, i, i+1)
				c.say(c.lead(), inner, observed.ToolEnded{Call: agent.ToolCallID(k.id)})
			})
		}
		for _, how := range []agent.TurnState{agent.Failed, agent.Interrupted} {
			step(func(c *agentsWorld) {
				c.how, c.calls = how, nil
				c.say(c.lead(), turn, observed.TurnEnded{How: how})
			})
		}
		if !w.kidRuns && w.kids == 0 {
			step(func(c *agentsWorld) {
				c.kidRuns, c.kids = true, 1
				c.kid = childOf(c.lead(), "k")
				c.say(c.lead(), turn, observed.ChildDescribed{Child: "k", Details: observed.Details{Background: true}})
				c.say(c.kid, "", observed.Began{})
			})
		}
	}
	if w.kidRuns {
		step(func(c *agentsWorld) { c.say(c.kid, "", observed.ToolBegan{Call: "kx", Tool: "shell"}) })
		step(func(c *agentsWorld) {
			c.kidRuns = false
			c.say(c.kid, "", observed.Ended{Reason: agent.Finished})
		})
	}
	return out
}

// wrong says in what the lifecycle differs from the world, or "".
func (w *agentsWorld) wrong(s agentsShape, l *Lifecycle) string {
	leads := l.In("w1")
	if len(leads) != 1 {
		return fmt.Sprintf("%d agents, not one", len(leads))
	}
	asks := 0
	for _, k := range w.calls {
		if k.asks {
			asks++
		}
	}
	a, _ := l.Agent(leads[0])
	is := agent.StatusIdle
	switch {
	case asks > 0:
		is = agent.StatusNeedsPermission
	case w.how == agent.Active:
		is = agent.StatusWorking
	case w.how == agent.Failed:
		is = agent.StatusFailed
	}
	for _, k := range w.calls {
		if !slices.ContainsFunc(l.turns[leads[0]].tools, func(c *toolCall) bool { return string(c.call) == k.id }) {
			return "a call that goes on is not open"
		}
		if k.asks && !slices.ContainsFunc(l.turns[leads[0]].asks, func(a *ask) bool { return a.what == s.ask(k.id) }) {
			return "a request that waits is not open"
		}
	}
	kids := 0
	if w.kidRuns {
		kids = 1
	}
	switch _, failed := l.Failure(leads[0]); {
	case a.Execution.Turn.State == agent.Failed && w.how == agent.NoTurn:
		// The failure was in the last conversation.
		if failed {
			return "still shows the failure of the last conversation"
		}
	case a.Status() != is:
		return fmt.Sprintf("status is %d, want %d", a.Status(), is)
	case failed != (w.how == agent.Failed):
		return fmt.Sprintf("shows a failure: %v", failed)
	}
	switch {
	case len(a.Execution.Requests) != asks:
		return fmt.Sprintf("%d requests open, want %d", len(a.Execution.Requests), asks)
	case len(a.Execution.Turn.Tools) != len(w.calls):
		return fmt.Sprintf("%d calls open, want %d", len(a.Execution.Turn.Tools), len(w.calls))
	case len(l.Children(leads[0])) != kids:
		return fmt.Sprintf("%d subagents, want %d", len(l.Children(leads[0])), kids)
	case l.Conversation(leads[0]) != w.lead().Conversation:
		return "in the wrong conversation"
	}
	return ""
}

// agentsAstray has every way that one report arrives late or twice.
func (s agentsShape) astray(said []observed.Observation, hear func(what string, got []observed.Observation)) {
	hear("in order", said)
	for i := range said {
		// The last report before it can be said again, by one who did not hear that it came.
		hear(fmt.Sprintf("with an upgrade after %d", i), slices.Insert(slices.Clone(said), i+1, upgrade, said[i]))
	}
	if s.only {
		return
	}
	for i, o := range said {
		_, described := o.What.(observed.ChildDescribed)
		_, asked := o.What.(observed.Asked)
		for j := i + 1; j <= len(said); j++ {
			twice := slices.Insert(slices.Clone(said), j, o)
			hear(fmt.Sprintf("%d twice, again after %d", i, j-1), twice)
			// A subagent not known to be in the background ends with the turn, and its
			// next sign of life brings it back.
			if j > i+1 && !described && !(asked && s.forgets) {
				hear(fmt.Sprintf("%d late, after %d", i, j-1), slices.Delete(twice, i, i+1))
			}
		}
	}
}

// upgrade says nothing, and stands for floe going on as another server, with what this one passes on.
var upgrade = observed.Observation{Turn: "upgrade"}

func passedOn(t *testing.T, l *Lifecycle) *Lifecycle {
	next := New()
	agents, made := l.Standing()
	if err := next.GoOn(agents, made); err != nil {
		t.Errorf("another cannot go on from %+v: %v", agents, err)
	}
	return next
}

func TestAnyReportOfAnAgentMayComeLateOrTwice(t *testing.T) {
	t.Parallel()
	depth := 6
	for _, s := range agentsShapes {
		t.Run(s.name, func(t *testing.T) {
			t.Parallel()
			histories, orders := 0, 0
			count, first := map[string]int{}, map[string]string{}
			worlds := []*agentsWorld{{conv: 1, now: epoch}}
			worlds[0].say(worlds[0].lead(), "", observed.Began{})
			for range depth {
				var longer []*agentsWorld
				for _, w := range worlds {
					longer = append(longer, w.next(s)...)
				}
				worlds = longer
				for _, w := range worlds {
					histories++
					s.astray(w.said, func(what string, got []observed.Observation) {
						orders++
						l := New()
						for _, o := range got {
							if o.What == nil {
								l = passedOn(t, l)
								continue
							}
							_, _ = l.Observe(o)
						}
						wrong := w.wrong(s, l)
						if wrong == "" {
							return
						}
						if count[wrong]++; count[wrong] == 1 {
							text := what
							for _, o := range got {
								text += fmt.Sprintf("\n  %2.0f %s%s %-3s %#v", o.At.Sub(epoch).Seconds(), o.Who.Conversation, o.Who.Child, o.Turn, o.What)
							}
							first[wrong] = text
						}
					})
				}
			}
			t.Logf("%d histories, %d orders", histories, orders)
			for wrong, n := range count {
				t.Errorf("%s in %d orders, such as %s", wrong, n, first[wrong])
			}
		})
	}
}
