package lifecycle

import (
	"fmt"
	"maps"
	"time"

	"github.com/thomassbooth/floe/internal/agent"
)

// correlator answers whose an observation is, from what it remembers of each
// execution. It changes no agent: where one has to start, it says so.
type correlator struct {
	// runs holds the latest execution of each agent.
	runs map[agent.ID]*run
	// seats, conversations and children lead to an agent's latest run.
	seats         map[seat]agent.ID
	conversations map[conversation]agent.ID
	children      map[childKey]agent.ID
	// gone says when processes exited, some of them never seen to run.
	gone map[Process]time.Time
	// closed says when conversations ended whose agents are not known, or no
	// longer. Unlike a process, one can go on after its end.
	closed map[conversation]time.Time
	// lost says when children ended that were never seen to begin.
	lost map[childKey]time.Time
	// left says when the last agent that only its window tells said it is gone
	// from there, or was found to be.
	left map[string]time.Time
	made int
}

// seat is what tells an execution for certain: a process of its own, or a
// conversation in a shared one.
type seat struct {
	process      Process
	conversation string
}

func (s seat) own() bool { return s.process.known() && s.conversation == "" }

func (o Origin) seat() seat {
	if o.Shared {
		return seat{process: o.Process, conversation: o.Conversation}
	}
	return seat{process: o.Process}
}

type conversation struct{ harness, id string }

func (o Origin) conversation() conversation {
	return conversation{harness: o.Harness, id: o.Conversation}
}

// childKey has the lead whose process a child shares, however deep it is.
type childKey struct {
	lead  agent.ID
	child string
}

// run is an execution and the evidence that tells it.
type run struct {
	id           agent.ExecutionID
	seat         seat
	conversation string
	window       string
	harness      string
	// child is set for one in its parent's process.
	child childKey
	// parent is whose child it is, as far as is known by now. The agent's
	// SpawnedBy is what was known when it came, which never changes.
	parent agent.ID
	// said is the harness's ID for its parent while that is not known to run.
	said    string
	inside  agent.Place
	reports Reports
	// worked is set once it has had a turn.
	worked bool
	over   bool
	ended  time.Time
}

func (r *run) isChild() bool { return r.child != childKey{} }

// looksNew reports whether r may yet turn out to be an earlier agent.
func (r *run) looksNew() bool { return r.conversation == "" && r.id.Number == 1 && !r.worked }

// reported reports whether the agent, or the end of its process, tells of it.
func (r *run) reported() bool {
	return r.seat.process.known() || r.conversation != "" || r.reports.states()
}

// on reports whether r may be on a harness, as either can be unknown.
func (r *run) on(harness string) bool {
	return harness == "" || r.harness == "" || r.harness == harness
}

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
		seats:         make(map[seat]agent.ID),
		conversations: make(map[conversation]agent.ID),
		children:      make(map[childKey]agent.ID),
		gone:          make(map[Process]time.Time),
		closed:        make(map[conversation]time.Time),
		lost:          make(map[childKey]time.Time),
		left:          make(map[string]time.Time),
	}
}

// lead says which agent an observation's process is, whichever of its children
// it may be about. The strongest evidence decides, and none is a guess.
func (c *correlator) lead(o Observation) (match, error) {
	who := o.Who
	if who.Shared && who.Conversation == "" {
		return match{}, ErrUnknown
	}
	if who.Process.known() {
		return c.bySeat(o)
	}
	if r := c.above(who); r != nil {
		if !r.over {
			return match{run: r}, nil
		}
		r.endedAgain(o)
		return match{}, ErrLate
	}
	_, began := o.What.(Began)
	began = began && who.Child == ""
	if r := c.talking(who); r != nil {
		// Where a process was seen to end, that can be a moment after news from
		// it that comes late.
		again := began || o.What.begins() && !r.seat.process.known()
		switch {
		case !r.over:
			return match{run: r}, nil
		case again && o.At.After(r.ended):
			return match{agent: r.id.Agent}, nil
		}
		r.endedAgain(o)
		return match{}, ErrLate
	}
	if who.Window == "" && who.Conversation != "" {
		return c.byConversation(o)
	}
	here := c.in(who)
	_, says := o.What.(NowIs)
	says = says && who.Child == ""
	if len(here) == 0 && says {
		// One that was only seen is known better by its own word.
		anyone := c.in(Origin{Window: who.Window})
		if len(anyone) == 1 && !anyone[0].reported() {
			here = anyone
		}
	}
	switch {
	case len(here) == 0 && (began || says) && who.Window != "":
		if closed, ok := c.closed[who.conversation()]; ok && !o.At.After(closed) || o.At.Before(c.left[who.Window]) {
			return match{}, ErrLate
		}
		return match{}, nil
	case len(here) == 1 && (who.Conversation == "" || here[0].conversation == ""):
		return match{run: here[0]}, nil
	case len(here) == 0 && who.Child == "" && who.Window != "":
		if _, ended := o.What.(Ended); ended {
			c.leaves(who.Window, o.At)
		}
	}
	return match{}, ErrUnknown
}

func (c *correlator) leaves(window string, at time.Time) {
	if at.After(c.left[window]) {
		c.left[window] = at
	}
}

// endsAll reports whether o is the end of a process that several agents share,
// even if whoever saw it end does not know that they did.
func (c *correlator) endsAll(o Observation) bool {
	who := o.Who
	if _, ended := o.What.(Ended); !ended || who.Child != "" || !who.Process.known() {
		return false
	}
	if who.Shared {
		return who.Conversation == ""
	}
	for _, r := range c.runs {
		if r.seat.process == who.Process && !r.seat.own() {
			return true
		}
	}
	return false
}

// byConversation is for an agent that nothing but its conversation tells, and
// that is not known.
func (c *correlator) byConversation(o Observation) (match, error) {
	who := o.Who
	closed, ok := c.closed[who.conversation()]
	if _, ended := o.What.(Ended); ended && who.Child == "" {
		if o.At.After(closed) {
			c.closed[who.conversation()] = o.At
		}
		return match{}, ErrUnknown
	}
	if ok && !(o.What.begins() && o.At.After(closed)) {
		return match{}, ErrLate
	}
	return match{agent: c.resumes(who)}, nil
}

func (c *correlator) bySeat(o Observation) (match, error) {
	who := o.Who
	if _, gone := c.gone[who.Process]; gone {
		return match{}, ErrLate
	}
	_, ended := o.What.(Ended)
	ended = ended && who.Child == ""
	if r := c.runs[c.seats[who.seat()]]; r != nil {
		if r.seat != who.seat() && !(who.Shared && r.over) {
			if ended && !who.Shared {
				c.exited(who.Process, o.At)
			}
			return match{}, ErrLate // the agent runs elsewhere since
		}
		if !r.over {
			// Whoever only saw the process end names no window, and is right
			// whatever ran in it.
			if who.Window != "" && !r.on(who.Harness) {
				return match{}, ErrUnknown
			}
			if earlier := c.resumes(who); earlier != "" && r.looksNew() {
				return match{agent: earlier, mistaken: r}, nil
			}
			return match{run: r}, nil
		}
		// Its process did not end, only it or something it ran inside.
		if o.What.begins() && o.At.After(r.ended) {
			return match{agent: r.id.Agent}, nil
		}
		if ended && !who.Shared {
			c.exited(who.Process, o.At)
		}
		r.endedAgain(o)
		return match{}, ErrLate
	}
	if r := c.withoutProcess(who); r != nil {
		if earlier := c.resumes(who); earlier != "" && r.looksNew() {
			return match{agent: earlier, mistaken: r}, nil
		}
		return match{run: r}, nil
	}
	if who.Shared {
		return c.byConversation(o)
	}
	if ended {
		c.exited(who.Process, o.At)
		return match{}, ErrUnknown
	}
	return match{agent: c.resumes(who)}, nil
}

// endedAgain takes in the end of a run that already looked over. Its own end
// counts, or a sign of life from before it would bring the agent back.
func (r *run) endedAgain(o Observation) {
	if _, ended := o.What.(Ended); ended && o.Who.Child == r.child.child && o.At.After(r.ended) {
		r.ended = o.At
	}
}

// talking returns the latest run of who's conversation, or nil.
func (c *correlator) talking(who Origin) *run {
	if who.Conversation == "" {
		return nil
	}
	return c.runs[c.conversations[who.conversation()]]
}

// withoutProcess finds a live execution that who's process may be, one known
// only by weaker evidence so far.
func (c *correlator) withoutProcess(who Origin) *run {
	if r := c.talking(who); r != nil && !r.over && !r.seat.process.known() {
		return r
	}
	if who.Shared {
		return nil // the one in the window may be another of its agents
	}
	here := c.in(who)
	if len(here) == 1 && !here[0].seat.process.known() && (who.Conversation == "" || here[0].conversation == "") {
		return here[0]
	}
	return nil
}

// resumes returns the agent that had who's conversation and no longer runs.
func (c *correlator) resumes(who Origin) agent.ID {
	if r := c.talking(who); r != nil && r.over {
		return r.id.Agent
	}
	return ""
}

// in returns the live agents in who's window that run inside no other, of its
// harness if that is given.
func (c *correlator) in(who Origin) []*run {
	var out []*run
	for _, r := range c.runs {
		if who.Window != "" && r.window == who.Window && r.on(who.Harness) && !r.over && r.inside == (agent.Place{}) {
			out = append(out, r)
		}
	}
	return out
}

// above returns the latest run of the nearest agent, live or not, that who may
// be, where only the processes above it are known.
func (c *correlator) above(who Origin) *run {
	if who.Process.known() {
		return nil
	}
	for _, p := range who.Outer {
		r := c.runs[c.seats[seat{process: p}]]
		if r != nil && r.seat.process == p && r.window == who.Window && r.on(who.Harness) {
			return r
		}
	}
	return nil
}

// outer returns the nearest live execution that who's process descends from. A
// shared process is passed over, as it does not say which of its agents it is.
func (c *correlator) outer(who Origin) *run {
	for _, p := range who.Outer {
		if r := c.runs[c.seats[seat{process: p}]]; r != nil && r.seat.process == p && !r.over {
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
		r.endedAgain(o)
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
		r.seat = who.seat()
		c.seats[r.seat] = r.id.Agent
	}
	if r.window == "" {
		r.window = who.Window
	}
	if who.Harness != "" {
		r.harness = who.Harness
	}
	if who.Conversation == "" {
		return
	}
	r.conversation = who.Conversation
	// One that two run at once stays the first one's.
	if had := c.talking(who); had == nil || had.over {
		c.conversations[who.conversation()] = r.id.Agent
	}
}

func (c *correlator) over(id agent.ExecutionID, at time.Time) {
	if r := c.runs[id.Agent]; r != nil && r.id == id {
		r.over, r.ended = true, at
		if r.reports.states() && !r.seat.process.known() {
			c.leaves(r.window, at)
		}
	}
}

// forget drops all that leads to an agent, but not that it is over, so that
// late news of it does not bring in a new one.
func (c *correlator) forget(id agent.ID) {
	ended, parent := c.runs[id].ended, c.runs[id].parent
	delete(c.runs, id)
	for _, r := range c.runs {
		if r.parent == id {
			r.parent = parent
		}
	}
	for s, of := range c.seats {
		if of == id {
			delete(c.seats, s)
			if s.own() {
				c.exited(s.process, ended)
			}
		}
	}
	for talk, of := range c.conversations {
		if of == id {
			delete(c.conversations, talk)
			c.closed[talk] = ended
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

// exited remembers that a process is gone.
func (c *correlator) exited(p Process, at time.Time) {
	if at.After(c.gone[p]) {
		c.gone[p] = at
	}
}

// forgetBefore drops what only tells that news from before t is late, and the
// ways to an agent through processes that it left.
func (c *correlator) forgetBefore(t time.Time) {
	maps.DeleteFunc(c.seats, func(s seat, of agent.ID) bool {
		_, gone := c.gone[s.process]
		return gone && c.runs[of].seat != s
	})
	before := func(at time.Time) bool { return at.Before(t) }
	maps.DeleteFunc(c.gone, func(_ Process, at time.Time) bool { return before(at) })
	maps.DeleteFunc(c.closed, func(_ conversation, at time.Time) bool { return before(at) })
	maps.DeleteFunc(c.lost, func(_ childKey, at time.Time) bool { return before(at) })
	maps.DeleteFunc(c.left, func(_ string, at time.Time) bool { return before(at) })
}
