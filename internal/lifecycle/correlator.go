package lifecycle

import (
	"cmp"
	"fmt"
	"github.com/thomassbooth/floe/internal/observed"
	"maps"
	"slices"
	"time"

	"github.com/thomassbooth/floe/internal/agent"
)

// correlator answers whose an observation is, from what it remembers of each
// execution. It changes no agent: where one has to start, it says so.
type correlator struct {
	// runs holds the latest execution of each agent.
	runs map[agent.ID]*run
	// windows and teams have those of runs that are not over, by their window and children by
	// their lead, so that what one window asks costs no more for all the others.
	windows liveRuns[string]
	teams   liveRuns[agent.ID]
	// seats, conversations and children lead to an agent's latest run.
	seats         map[seat]agent.ID
	conversations map[conversation]agent.ID
	children      map[childKey]agent.ID
	// gone says when processes exited, some of them never seen to run.
	gone map[observed.Process]time.Time
	// closed says when conversations ended whose agents are not known, or no
	// longer. Unlike a process, one can go on after its end.
	closed map[conversation]time.Time
	// lost says when children ended that were never seen to begin, by their lead.
	lost map[agent.ID]*recent
	// most is as in Lifecycle.
	most func(window string) int
	// left says when the last agent that only its window tells said it is gone
	// from there, or was found to be.
	left map[string]time.Time
	made int
}

// seat is what tells an execution for certain: a process of its own, or a
// conversation in a shared one.
type seat struct {
	process      observed.Process
	conversation string
}

func (s seat) own() bool { return s.process.Known() && s.conversation == "" }

func seatOf(o observed.Origin) seat {
	if o.Shared {
		return seat{process: o.Process, conversation: o.Conversation}
	}
	return seat{process: o.Process}
}

type conversation struct{ harness, id, sandbox string }

func conversationOf(o observed.Origin) conversation {
	return conversation{harness: o.Harness, id: o.Conversation, sandbox: o.Sandbox}
}

// childKey has the lead whose process a child shares, however deep it is.
type childKey struct {
	lead  agent.ID
	child string
}

// liveRuns are in the order that their agents came.
type liveRuns[K comparable] map[K][]*run

func (l liveRuns[K]) place(k K, r *run) (int, bool) {
	return slices.BinarySearchFunc(l[k], r, func(a, b *run) int { return cmp.Compare(a.came, b.came) })
}

func (l liveRuns[K]) add(k K, r *run) {
	i, _ := l.place(k, r)
	l[k] = slices.Insert(l[k], i, r)
}

func (l liveRuns[K]) drop(k K, r *run) {
	i, ok := l.place(k, r)
	if !ok {
		return
	}
	if l[k] = slices.Delete(l[k], i, i+1); len(l[k]) == 0 {
		delete(l, k)
	}
}

// run is an execution and the evidence that tells it.
type run struct {
	id agent.ExecutionID
	// came orders the agents, as Roster.Came does.
	came         int
	seat         seat
	conversation string
	window       string
	harness      string
	// sandbox is the one that it was last told of from, or "".
	sandbox string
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
	// since is when the execution before this one ended, or zero. News from up to
	// then is of that one.
	since time.Time
}

func (r *run) isChild() bool { return r.child != childKey{} }

// precedes reports whether o is news from before r. Only that its process is
// gone counts whenever that was, as nothing runs in it any more.
func (r *run) precedes(o observed.Observation) bool {
	_, ended := o.What.(observed.Ended)
	return !o.At.After(r.since) && !(ended && o.Who.Child == "" && o.Who.Process.Known() && !o.Who.Shared)
}

// looksNew reports whether r may yet turn out to be an earlier agent.
func (r *run) looksNew() bool { return r.conversation == "" && r.id.Number == 1 && !r.worked }

// outOfReach reports whether who is in a sandbox that r is not in. One that was only seen may
// be in it.
func (r *run) outOfReach(who observed.Origin) bool {
	return who.Sandbox != "" && r.sandbox != who.Sandbox && r.reported()
}

// reported reports whether the agent, or the end of its process, tells of it.
func (r *run) reported() bool {
	return r.seat.process.Known() || r.conversation != "" || r.reports.states()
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
		windows:       make(liveRuns[string]),
		teams:         make(liveRuns[agent.ID]),
		seats:         make(map[seat]agent.ID),
		conversations: make(map[conversation]agent.ID),
		children:      make(map[childKey]agent.ID),
		gone:          make(map[observed.Process]time.Time),
		closed:        make(map[conversation]time.Time),
		lost:          make(map[agent.ID]*recent),
		left:          make(map[string]time.Time),
	}
}

// lead says which agent an observation's process is, whichever of its children
// it may be about. The strongest evidence decides, and none is a guess.
func (c *correlator) lead(o observed.Observation) (match, error) {
	who := o.Who
	if who.Shared && who.Conversation == "" {
		return match{}, ErrUnknown
	}
	if who.Process.Known() {
		return c.bySeat(o)
	}
	if r := c.above(who); r != nil {
		if !r.over {
			return match{run: r}, nil
		}
		r.endedAgain(o)
		return match{}, ErrLate
	}
	_, began := o.What.(observed.Began)
	began = began && who.Child == ""
	if r := c.talking(who); r != nil {
		// Where a process was seen to end, that can be a moment after news from
		// it that comes late.
		again := began || o.What.Begins() && !r.seat.process.Known()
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
	_, says := o.What.(observed.NowIs)
	says = says && who.Child == ""
	if len(here) == 0 && says {
		// One that was only seen is known better by its own word.
		anyone := c.in(observed.Origin{Window: who.Window})
		if len(anyone) == 1 && !anyone[0].reported() {
			here = anyone
		}
	}
	switch {
	case len(here) == 0 && (began || says) && who.Window != "":
		if closed, ok := c.closed[conversationOf(who)]; ok && !o.At.After(closed) || o.At.Before(c.left[who.Window]) {
			return match{}, ErrLate
		}
		return match{}, nil
	case len(here) == 1 && (who.Conversation == "" || here[0].conversation == ""):
		return match{run: here[0]}, nil
	case len(here) == 0 && who.Child == "" && who.Window != "":
		if _, ended := o.What.(observed.Ended); ended {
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
func (c *correlator) endsAll(o observed.Observation) bool {
	who := o.Who
	if _, ended := o.What.(observed.Ended); !ended || who.Child != "" || !who.Process.Known() {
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
func (c *correlator) byConversation(o observed.Observation) (match, error) {
	who := o.Who
	closed, ok := c.closed[conversationOf(who)]
	if _, ended := o.What.(observed.Ended); ended && who.Child == "" {
		if o.At.After(closed) {
			c.closed[conversationOf(who)] = o.At
		}
		return match{}, ErrUnknown
	}
	if ok && !(o.What.Begins() && o.At.After(closed)) {
		return match{}, ErrLate
	}
	return match{agent: c.resumes(who)}, nil
}

func (c *correlator) bySeat(o observed.Observation) (match, error) {
	who := o.Who
	if _, gone := c.gone[who.Process]; gone {
		return match{}, ErrLate
	}
	_, ended := o.What.(observed.Ended)
	ended = ended && who.Child == ""
	if r := c.runs[c.seats[seatOf(who)]]; r != nil {
		if r.outOfReach(who) {
			return match{}, ErrUnknown
		}
		if r.seat != seatOf(who) && !(who.Shared && r.over) {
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
		if o.What.Begins() && o.At.After(r.ended) {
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
func (r *run) endedAgain(o observed.Observation) {
	if _, ended := o.What.(observed.Ended); ended && o.Who.Child == r.child.child && o.At.After(r.ended) {
		r.ended = o.At
	}
}

// talking returns the latest run of who's conversation, or nil.
func (c *correlator) talking(who observed.Origin) *run {
	if who.Conversation == "" {
		return nil
	}
	return c.runs[c.conversations[conversationOf(who)]]
}

// withoutProcess finds a live execution that who's process may be, one known
// only by weaker evidence so far.
func (c *correlator) withoutProcess(who observed.Origin) *run {
	if r := c.talking(who); r != nil && !r.over && !r.seat.process.Known() {
		return r
	}
	if who.Shared {
		return nil // the one in the window may be another of its agents
	}
	here := c.in(who)
	if len(here) == 1 && !here[0].seat.process.Known() && (who.Conversation == "" || here[0].conversation == "") {
		return here[0]
	}
	return nil
}

// resumes returns the agent that had who's conversation and no longer runs.
func (c *correlator) resumes(who observed.Origin) agent.ID {
	if r := c.talking(who); r != nil && r.over {
		return r.id.Agent
	}
	return ""
}

// in returns the live agents in who's window that run inside no other, of its
// harness if that is given.
func (c *correlator) in(who observed.Origin) []*run {
	var out []*run
	for _, r := range c.windows[who.Window] {
		if who.Window != "" && r.on(who.Harness) && r.inside == (agent.Place{}) && !r.outOfReach(who) {
			out = append(out, r)
		}
	}
	return out
}

// above returns the latest run of the nearest agent, live or not, that who may
// be, where only the processes above it are known.
func (c *correlator) above(who observed.Origin) *run {
	if who.Process.Known() {
		return nil
	}
	for _, p := range who.Outer {
		r := c.runs[c.seats[seat{process: p}]]
		if r != nil && r.seat.process == p && r.window == who.Window && r.on(who.Harness) && !r.outOfReach(who) {
			return r
		}
	}
	return nil
}

// outer returns the nearest live execution that who's process descends from. A
// shared process is passed over, as it does not say which of its agents it is.
func (c *correlator) outer(who observed.Origin) *run {
	for _, p := range who.Outer {
		if r := c.runs[c.seats[seat{process: p}]]; r != nil && r.seat.process == p && !r.over {
			return r
		}
	}
	return nil
}

// child says which child of lead an observation is about.
func (c *correlator) child(lead agent.ID, o observed.Observation) (match, error) {
	key := childKey{lead: lead, child: o.Who.Child}
	r := c.runs[c.children[key]]
	_, ended := o.What.(observed.Ended)
	switch {
	case r != nil && !r.over:
		return match{run: r}, nil
	case r != nil && o.What.Begins() && o.At.After(r.ended):
		return match{agent: r.id.Agent}, nil
	case r != nil:
		r.endedAgain(o)
		return match{}, ErrLate
	case o.What.Begins() && o.At.After(c.lostAt(key)):
		return match{}, nil
	}
	if ended {
		if c.lost[lead] == nil {
			c.lost[lead] = newRecent()
		}
		r := c.runs[lead]
		c.lost[lead].endless = r == nil || c.most == nil || c.most(r.window) == 0
		c.lost[lead].add(key.child, o.At)
	}
	return match{}, ErrLate
}

// lostAt returns when a child ended that was never seen to begin, or zero.
func (c *correlator) lostAt(key childKey) time.Time {
	if r := c.lost[key.lead]; r != nil {
		return r.until(key.child)
	}
	return time.Time{}
}

// name returns the ID of an agent's next execution, or a new agent's first.
func (c *correlator) name(id agent.ID) agent.ExecutionID {
	if r := c.runs[id]; r != nil {
		return agent.ExecutionID{Agent: id, Number: r.id.Number + 1}
	}
	c.made++
	return agent.ExecutionID{Agent: agent.ID(fmt.Sprintf("agent-%d", c.made)), Number: 1}
}

// runsIn reports whether r is a live execution inside top, however deep.
func (c *correlator) runsIn(r *run, top agent.ExecutionID) bool {
	for r != nil && !r.over && r.inside != (agent.Place{}) {
		if r.inside.Execution == top {
			return true
		}
		r = c.runs[r.inside.Execution.Agent]
	}
	return false
}

// setParent makes child that of parent. A parent that is the child itself, below
// it or inside it is not believed, whoever says so, as agents have to stay a tree.
func (c *correlator) setParent(child, parent *run) bool {
	child.said = ""
	if child.id.Agent == parent.id.Agent || c.under(parent, child.id.Agent) || c.runsIn(parent, child.id) {
		return false
	}
	child.parent = parent.id.Agent
	return true
}

// started remembers a new execution by what is known of it.
func (c *correlator) started(r *run) {
	c.runs[r.id.Agent] = r
	c.windows.add(r.window, r)
	if r.isChild() {
		c.teams.add(r.child.lead, r)
		c.children[r.child] = r.id.Agent
	}
}

// learn adds the evidence in who to its execution.
func (c *correlator) learn(r *run, who observed.Origin) {
	if who.Process.Known() {
		r.seat = seatOf(who)
		c.seats[r.seat] = r.id.Agent
		r.sandbox = "" // unless it says so from inside
	}
	if who.Sandbox != "" {
		r.sandbox = who.Sandbox
	}
	if r.window == "" && who.Window != "" {
		if !r.over {
			c.windows.drop("", r)
			c.windows.add(who.Window, r)
		}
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
		c.conversations[conversationOf(who)] = r.id.Agent
	}
}

func (c *correlator) over(id agent.ExecutionID, at time.Time) {
	if r := c.runs[id.Agent]; r != nil && r.id == id {
		r.over, r.ended = true, at
		c.windows.drop(r.window, r)
		if r.isChild() {
			c.teams.drop(r.child.lead, r)
		}
		if r.reports.states() && !r.seat.process.Known() {
			c.leaves(r.window, at)
		}
	}
}

// forget drops all that leads to agents that are over, but not that they are, so
// that late news of them does not bring in new ones. It takes them all at once,
// as it has to look through everything.
func (c *correlator) forget(gone map[agent.ID]bool) {
	for _, r := range c.runs {
		for gone[r.parent] {
			r.parent = c.runs[r.parent].parent
		}
	}
	for s, of := range c.seats {
		if gone[of] {
			delete(c.seats, s)
			if s.own() {
				c.exited(s.process, c.runs[of].ended)
			}
		}
	}
	for talk, of := range c.conversations {
		if gone[of] {
			delete(c.conversations, talk)
			c.closed[talk] = c.runs[of].ended
		}
	}
	for key, of := range c.children {
		if gone[of] || gone[key.lead] {
			delete(c.children, key)
		}
	}
	for id := range gone {
		delete(c.lost, id)
		delete(c.runs, id)
	}
}

// exited remembers that a process is gone.
func (c *correlator) exited(p observed.Process, at time.Time) {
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
	maps.DeleteFunc(c.gone, func(_ observed.Process, at time.Time) bool { return before(at) })
	maps.DeleteFunc(c.closed, func(_ conversation, at time.Time) bool { return before(at) })
	maps.DeleteFunc(c.lost, func(_ agent.ID, r *recent) bool { return r.forgetBefore(t) })
	maps.DeleteFunc(c.left, func(_ string, at time.Time) bool { return before(at) })
}
