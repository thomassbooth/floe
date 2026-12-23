package lifecycle

import (
	"fmt"
	"slices"
	"time"

	"github.com/thomassbooth/floe/internal/agent"
)

// correlator answers whose an observation is, from what it remembers of each
// execution. It changes no agent: where one has to start, it says so.
type correlator struct {
	// runs holds the latest execution of each agent.
	runs map[agent.ID]*run
	// processes, conversations and children lead to an agent's latest run.
	processes     map[Process]agent.ID
	conversations map[string]agent.ID
	children      map[childKey]agent.ID
	// gone are processes that have exited, some of them never seen to run.
	gone map[Process]bool
	// lost says when children ended that were never seen to begin.
	lost map[childKey]time.Time
	made int
}

type childKey struct {
	lead  agent.ID
	child string
}

// run is an execution and the evidence that tells it.
type run struct {
	id           agent.ExecutionID
	process      Process
	conversation string
	window       string
	harness      string
	// child is set for one in its parent's process.
	child  childKey
	inside agent.Place
	// worked is set once it has had a turn.
	worked bool
	over   bool
	ended  time.Time
}

func (r *run) isChild() bool { return r.child != childKey{} }

// match is whose an observation is.
type match struct {
	// run is a known one, or nil if one has to start.
	run *run
	// agent is the known agent to run again, or "" for a new one.
	agent agent.ID
	// mistaken is an agent taken for a new one that turns out to be agent.
	mistaken *run
}

func newCorrelator() *correlator {
	return &correlator{
		runs:          make(map[agent.ID]*run),
		processes:     make(map[Process]agent.ID),
		conversations: make(map[string]agent.ID),
		children:      make(map[childKey]agent.ID),
		gone:          make(map[Process]bool),
		lost:          make(map[childKey]time.Time),
	}
}

// lead says which agent an observation's process is, whichever of its children
// it may be about. The strongest evidence decides, and none is a guess.
func (c *correlator) lead(o Observation) (match, error) {
	who := o.Who
	if who.Process.known() {
		return c.byProcess(o)
	}
	_, began := o.What.(Began)
	if r := c.runs[c.conversations[who.Conversation]]; r != nil {
		switch {
		case !r.over:
			return match{run: r}, nil
		case began && who.Child == "" && o.At.After(r.ended):
			return match{agent: r.id.Agent}, nil
		}
		return match{}, ErrLate
	}
	here := c.in(who.Window)
	switch {
	case len(here) == 0 && began && who.Child == "" && who.Window != "":
		return match{}, nil
	case len(here) == 1 && (who.Conversation == "" || here[0].conversation == ""):
		return match{run: here[0]}, nil
	}
	return match{}, ErrUnknown
}

func (c *correlator) byProcess(o Observation) (match, error) {
	who := o.Who
	if c.gone[who.Process] {
		return match{}, ErrLate
	}
	_, ended := o.What.(Ended)
	ended = ended && who.Child == ""
	if r := c.runs[c.processes[who.Process]]; r != nil {
		if r.process != who.Process {
			return match{}, ErrLate // the agent runs in another one since
		}
		if !r.over {
			if earlier := c.resumes(who); earlier != "" && r.conversation == "" && r.id.Number == 1 && !r.worked {
				return match{agent: earlier, mistaken: r}, nil
			}
			return match{run: r}, nil
		}
		// It ended along with something else, but its process did not.
		if o.What.begins() && o.At.After(r.ended) {
			return match{agent: r.id.Agent}, nil
		}
		if ended {
			c.gone[who.Process] = true
		}
		return match{}, ErrLate
	}
	if r := c.withoutProcess(who); r != nil {
		return match{run: r}, nil
	}
	if ended {
		c.gone[who.Process] = true
		return match{}, ErrUnknown
	}
	return match{agent: c.resumes(who)}, nil
}

// withoutProcess finds a live execution that who's process may be, one known
// only by weaker evidence so far.
func (c *correlator) withoutProcess(who Origin) *run {
	if r := c.runs[c.conversations[who.Conversation]]; r != nil && !r.over && !r.process.known() {
		return r
	}
	here := c.in(who.Window)
	if len(here) == 1 && !here[0].process.known() && (who.Conversation == "" || here[0].conversation == "") {
		return here[0]
	}
	return nil
}

// resumes returns the agent that had who's conversation and no longer runs.
func (c *correlator) resumes(who Origin) agent.ID {
	if r := c.runs[c.conversations[who.Conversation]]; r != nil && r.over {
		return r.id.Agent
	}
	return ""
}

// in returns the live agents in a window that run inside no other.
func (c *correlator) in(window string) []*run {
	var out []*run
	for _, r := range c.runs {
		if window != "" && r.window == window && !r.over && r.inside == (agent.Place{}) {
			out = append(out, r)
		}
	}
	return out
}

// outer returns the nearest live execution that who's process descends from.
func (c *correlator) outer(who Origin) *run {
	for _, p := range who.Outer {
		if r := c.runs[c.processes[p]]; r != nil && r.process == p && !r.over {
			return r
		}
	}
	return nil
}

// child says which child of lead an observation is about.
func (c *correlator) child(lead agent.ID, o Observation) (match, error) {
	key := childKey{lead: lead, child: o.Who.Child}
	r := c.runs[c.children[key]]
	_, ended := o.What.(Ended)
	switch {
	case r != nil && !r.over:
		return match{run: r}, nil
	case r != nil && o.What.begins() && o.At.After(r.ended):
		return match{agent: r.id.Agent}, nil
	case r != nil:
		// Its own end counts even if it was already ended with its parent's
		// turn, or a sign of life from before would bring it back.
		if ended && o.At.After(r.ended) {
			r.ended = o.At
		}
		return match{}, ErrLate
	case o.What.begins() && o.At.After(c.lost[key]):
		return match{}, nil
	}
	if ended && o.At.After(c.lost[key]) {
		c.lost[key] = o.At
	}
	return match{}, ErrLate
}

// name returns the ID of an agent's next execution, or a new agent's first.
func (c *correlator) name(id agent.ID) agent.ExecutionID {
	if r := c.runs[id]; r != nil {
		return agent.ExecutionID{Agent: id, Number: r.id.Number + 1}
	}
	c.made++
	return agent.ExecutionID{Agent: agent.ID(fmt.Sprintf("agent-%d", c.made)), Number: 1}
}

// started remembers a new execution by what is known of it.
func (c *correlator) started(r *run) {
	c.runs[r.id.Agent] = r
	if r.isChild() {
		c.children[r.child] = r.id.Agent
	}
}

// learn adds the evidence in who to its execution.
func (c *correlator) learn(r *run, who Origin) {
	if who.Process.known() {
		r.process = who.Process
		c.processes[who.Process] = r.id.Agent
	}
	if r.window == "" {
		r.window = who.Window
	}
	if who.Conversation == "" {
		return
	}
	r.conversation = who.Conversation
	// One that two run at once stays the first one's.
	if had := c.runs[c.conversations[who.Conversation]]; had == nil || had.over {
		c.conversations[who.Conversation] = r.id.Agent
	}
}

func (c *correlator) over(id agent.ExecutionID, at time.Time) {
	if r := c.runs[id.Agent]; r != nil && r.id == id {
		r.over, r.ended = true, at
	}
}

// forget drops all that leads to an agent.
func (c *correlator) forget(id agent.ID) {
	delete(c.runs, id)
	for p, of := range c.processes {
		if of == id {
			delete(c.processes, p)
			// So that late news of it does not bring in a new agent.
			c.gone[p] = true
		}
	}
	for conversation, of := range c.conversations {
		if of == id {
			delete(c.conversations, conversation)
		}
	}
	for key, of := range c.children {
		if of == id || key.lead == id {
			delete(c.children, key)
		}
	}
	for key := range c.lost {
		if key.lead == id {
			delete(c.lost, key)
		}
	}
}

// maxAnnounced bounds the children announced that never came.
const maxAnnounced = 32

// announcements are the children an execution said it is about to start.
type announcements []announcement

type announcement struct {
	Details
	child string
}

func (a *announcements) add(n announcement) {
	*a = append(*a, n)
	*a = (*a)[max(0, len(*a)-maxAnnounced):]
}

// take finds what was said of a child: by its ID or its call, else the oldest
// of its kind, as children start in the order they were announced.
func (a *announcements) take(child string, as Began) Details {
	i := slices.IndexFunc(*a, func(n announcement) bool {
		return n.child == child || as.Call != "" && n.Call == as.Call
	})
	if i < 0 {
		i = slices.IndexFunc(*a, func(n announcement) bool {
			return n.child == "" && (as.Call == "" || n.Call == "") && (as.Kind == "" || n.Kind == as.Kind)
		})
	}
	if i < 0 {
		return Details{}
	}
	d := (*a)[i].Details
	*a = slices.Delete(*a, i, i+1)
	return d
}

func (a *announcements) drop(call agent.ToolCallID) {
	*a = slices.DeleteFunc(*a, func(n announcement) bool { return call != "" && n.Call == call && n.child == "" })
}
