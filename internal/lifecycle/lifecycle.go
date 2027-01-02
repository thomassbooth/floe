package lifecycle

import (
	"cmp"
	"errors"
	"github.com/thomassbooth/floe/internal/observed"
	"slices"
	"time"

	"github.com/thomassbooth/floe/internal/agent"
)

// Why an observation changes nothing.
var (
	// ErrUnknown means the evidence does not say whose it is.
	ErrUnknown = errors.New("no telling which agent this is about")
	// ErrInvalid means it says nothing that can have happened, which only a
	// mistake of whoever observed it explains.
	ErrInvalid = errors.New("the observation says nothing that can be")
	// ErrLate means what it is about is over.
	ErrLate = errors.New("this is news of something that is over")
	// ErrFull means as much goes on in the window as can.
	ErrFull = errors.New("too much goes on in the window to follow more")
)

// Lifecycle keeps the agents as they are observed to be. It is not safe for
// concurrent use.
type Lifecycle struct {
	agents *agent.Roster
	whose  *correlator
	// turns and announced are of the latest execution of each agent.
	turns     map[agent.ID]*turnTracker
	announced map[agent.ID]*announcements
	details   map[agent.ID]observed.Details
	prompts   map[agent.ID]prompt
	taken     map[agent.ID][]Taken
	// most returns how much can go on at once in a window, or 0 for any number, and nil is
	// that for every window.
	most     func(window string) int
	together func(window string) []string
	// horizon is the time before which nothing is remembered to judge news by.
	horizon time.Time
}

// New returns a lifecycle that knows no agents.
func New() *Lifecycle {
	return &Lifecycle{
		agents:    agent.NewRoster(),
		whose:     newCorrelator(),
		turns:     make(map[agent.ID]*turnTracker),
		announced: make(map[agent.ID]*announcements),
		details:   make(map[agent.ID]observed.Details),
		prompts:   make(map[agent.ID]prompt),
		taken:     make(map[agent.ID][]Taken),
	}
}

// Bound sets how many agents, calls and requests can go on at once in a window and all those
// together with it, itself being one, which have the same bound. What begins beyond that is not
// taken in. 0 is any number.
func (l *Lifecycle) Bound(most func(window string) int, together func(window string) []string) {
	l.together = together
	l.most, l.whose.most = most, most
	l.agents.Remember(func(id agent.ID) int {
		if r := l.whose.runs[id]; r != nil && most(r.window) > 0 {
			return maxOver
		}
		return 0
	})
}

// maxOver bounds the calls and requests that are remembered to be over, for each agent of a
// window where only so many can go on. News later than that many others does not come.
const maxOver = 1024

func (l *Lifecycle) full(window string) bool {
	if l.most == nil {
		return false
	}
	most := l.most(window)
	if most == 0 {
		return false
	}
	n := 0
	for _, w := range l.together(window) {
		for _, r := range l.whose.windows[w] {
			t := l.turns[r.id.Agent]
			n += 1 + len(t.tools) + len(t.asks)
		}
	}
	return n >= most
}

// Trim forgets those that ended first of the agents of some windows, until most of them are left
// that are over. Unlike with RetireBefore, nothing of them is remembered, so news that comes
// late can bring one back.
func (l *Lifecycle) Trim(windows []string, most int) {
	var over []*run
	for _, r := range l.whose.runs {
		if r.over && slices.Contains(windows, r.window) {
			over = append(over, r)
		}
	}
	if len(over) <= most {
		return
	}
	slices.SortFunc(over, func(a, b *run) int { return cmp.Or(a.ended.Compare(b.ended), cmp.Compare(a.id.Agent, b.id.Agent)) })
	gone := make(map[agent.ID]bool)
	for _, r := range over[:len(over)-most] {
		_, _ = l.agents.Apply(agent.AgentRetired{Agent: r.id.Agent}) // as in RetireBefore
		gone[r.id.Agent] = true
	}
	l.forget(gone)
	for _, r := range over[:len(over)-most] {
		delete(l.whose.closed, conversation{harness: r.harness, id: r.conversation, sandbox: r.sandbox})
		delete(l.whose.gone, r.seat.process)
	}
}

// Agents returns the agents that are not retired, in the order they came.
func (l *Lifecycle) Agents() []agent.Agent { return l.agents.Agents() }

// TeamStatus is what an agent and all that runs inside its execution do.
func (l *Lifecycle) TeamStatus(lead agent.ID) agent.TeamStatus { return l.agents.TeamStatus(lead) }

// In returns the live agents in a window that run inside no other, in the order
// they came. More than one can be, as when one of them was put in the background.
func (l *Lifecycle) In(window string) []agent.ID {
	return idsOf(l.whose.windows[window], func(r *run) bool { return r.inside == agent.Place{} })
}

// Children returns the live agents that share their parent's process, and those
// that they started there in turn, in the order they came.
func (l *Lifecycle) Children(parent agent.ID) []agent.ID {
	return idsOf(l.whose.team(parent), func(r *run) bool { return l.whose.under(r, parent) })
}

// IsChild reports whether Children has an agent.
func (l *Lifecycle) IsChild(id, parent agent.ID) bool {
	r := l.whose.runs[id]
	return r != nil && !r.over && l.whose.under(r, parent)
}

func idsOf(runs []*run, which func(*run) bool) []agent.ID {
	var out []agent.ID
	for _, r := range runs {
		if which(r) {
			out = append(out, r.id.Agent)
		}
	}
	return out
}

// Status is what an agent itself does, whatever its children do.
func (l *Lifecycle) Status(id agent.ID) agent.Status {
	a, _ := l.agents.Agent(id)
	return a.Status()
}

// Harness is what an agent runs on.
func (l *Lifecycle) Harness(id agent.ID) string {
	if r := l.whose.runs[id]; r != nil {
		return r.harness
	}
	return ""
}

// Reported tells an agent that something reports on from one known by its
// window alone, of which nothing more will be heard unless someone looks.
func (l *Lifecycle) Reported(id agent.ID) bool {
	r := l.whose.runs[id]
	return r != nil && r.reported()
}

// HasProcess reports whether an agent's process is known, so that its end is
// for that to tell.
func (l *Lifecycle) HasProcess(id agent.ID) bool {
	r := l.whose.runs[id]
	return r != nil && r.seat.process.Known()
}

// Details are what a child's parent said of it.
func (l *Lifecycle) Details(child agent.ID) observed.Details { return l.details[child] }

// Retire forgets an agent that does not run.
func (l *Lifecycle) Retire(id agent.ID) error {
	if _, err := l.agents.Apply(agent.AgentRetired{Agent: id}); err != nil {
		return err
	}
	l.forget(map[agent.ID]bool{id: true})
	return nil
}

// RetireBefore forgets the agents that stopped running before t, and all else
// that was over by then. News from before then is late from now on, as nothing is
// left to tell whether it still counts.
func (l *Lifecycle) RetireBefore(t time.Time) {
	gone := make(map[agent.ID]bool)
	for id, r := range l.whose.runs {
		if r.over && r.ended.Before(t) {
			// It does not run, which is all that could refuse it.
			_, _ = l.agents.Apply(agent.AgentRetired{Agent: id})
			gone[id] = true
		}
	}
	if len(gone) > 0 {
		l.forget(gone)
	}
	l.whose.forgetBefore(t)
	l.horizon = t
}

func (l *Lifecycle) forget(gone map[agent.ID]bool) {
	l.whose.forget(gone)
	for id := range gone {
		l.agents.Forget(id)
		delete(l.turns, id)
		delete(l.announced, id)
		delete(l.details, id)
		delete(l.prompts, id)
		delete(l.taken, id)
	}
}

// Observe takes in an observation and returns what came of it, which is
// nothing for one that is already known. ErrUnknown and ErrLate are to be
// expected, and worth no more than a line in a log. ErrInvalid is a mistake of
// whoever made the observation, and changes nothing at all.
func (l *Lifecycle) Observe(o observed.Observation) ([]Happening, error) {
	if !observed.Valid(o.What) {
		return nil, ErrInvalid
	}
	if o.At.Before(l.horizon) {
		return nil, ErrLate
	}
	s := &step{Lifecycle: l, at: o.At}
	if s.whose.endsAll(o) {
		err := s.allEnded(o)
		return s.happened, err
	}
	// Its end is left out, as that would be taken for the end of the process.
	if r := s.whose.above(o.Who); r != nil && o.What.Begins() {
		o.Who.Process = r.seat.process
	}
	r, err := s.find(o)
	if err != nil {
		return s.happened, err
	}
	if err = s.take(r, o); err == errOver {
		err = nil
	}
	return s.happened, err
}

// errOver stops work on something that began in a turn already known to be over.
var errOver = errors.New("the turn is over")

// step is the work on one observation.
type step struct {
	*Lifecycle
	at       time.Time
	happened []Happening
	// moving is set while a child goes on elsewhere as another execution.
	moving bool
}

// apply passes an event on and keeps up with all that came of it.
func (s *step) apply(ev agent.Event) error {
	happened, err := s.agents.Apply(ev)
	if err != nil {
		return err
	}
	for _, h := range happened {
		s.happened = append(s.happened, s.happening(h))
		switch h := h.(type) {
		case agent.TurnStarted:
			s.turns[h.Turn.Execution.Agent].started(h.Turn, s.at)
			s.whose.runs[h.Turn.Execution.Agent].worked = true
		case agent.TurnCompleted:
			s.turns[h.Turn.Execution.Agent].stopped(s.at)
		case agent.TurnFailed:
			s.turns[h.Turn.Execution.Agent].stopped(s.at)
		case agent.TurnInterrupted:
			s.turns[h.Turn.Execution.Agent].stopped(s.at)
		case agent.TurnOver:
			s.turns[h.Turn.Execution.Agent].stopped(s.at)
		case agent.ToolEnded:
			s.turns[h.Turn.Execution.Agent].toolOver(h.Call)
		case agent.RequestResolved:
			s.turns[h.Execution.Agent].askOver(h.Request, s.at)
		case agent.RequestWithdrawn:
			s.turns[h.Execution.Agent].askOver(h.Request, s.at)
		case agent.RequestClosed:
			s.turns[h.Execution.Agent].askOver(h.Request, s.at)
		case agent.ExecutionExited:
			s.whose.over(h.Execution, s.at)
		}
	}
	return nil
}

// toolKey has the turn in it, as a harness may count calls anew in each.
func toolKey(turn string, id agent.ToolCallID) string { return "tool " + turn + " " + string(id) }
func markKey(turn, mark string) string                { return "mark " + turn + " " + mark }
func requestKey(id agent.RequestID) string            { return "request " + string(id) }

// onceKey is for news of a call that has only its tool's name for an ID. Its time
// is all that tells the same news from that of another such call.
func onceKey(news, turn string, call agent.ToolCallID, at time.Time) string {
	return news + " " + at.UTC().Format(time.RFC3339Nano) + " " + toolKey(turn, call)
}

// find returns the execution an observation is about, starting it if need be.
func (s *step) find(o observed.Observation) (*run, error) {
	m, err := s.whose.lead(o)
	if err != nil {
		return nil, err
	}
	lead := m.run
	if lead == nil {
		if lead, err = s.startLead(m, o); err != nil {
			return nil, err
		}
	}
	if lead.precedes(o) {
		return nil, ErrLate
	}
	s.whose.learn(lead, o.Who)
	lead.reports.note(o)
	if o.Who.Child == "" {
		return lead, nil
	}

	m, err = s.whose.child(lead.id.Agent, o)
	if err != nil {
		if end, ended := o.What.(observed.Ended); ended {
			// What it started may still seem to run.
			if e := s.endBelow(childKey{lead: lead.id.Agent, child: o.Who.Child}, end.Reason, nil); e != nil {
				return nil, e
			}
		}
		return nil, err
	}
	if m.run == nil {
		return s.startChild(lead, m.agent, o)
	}
	if m.run.precedes(o) {
		return nil, ErrLate
	}
	return s.placed(lead, m.run, o.Who)
}

func (s *step) startLead(m match, o observed.Observation) (*run, error) {
	who := o.Who
	if m.mistaken != nil {
		old := m.mistaken.id
		if err := s.apply(agent.ExecutionExited{Execution: old, Reason: agent.ExitUnknown}); err != nil {
			return nil, err
		}
		if err := s.apply(agent.AgentRetired{Agent: old.Agent}); err != nil {
			return nil, err
		}
		s.forget(map[agent.ID]bool{old.Agent: true})
		delete(s.whose.gone, who.Process)
	}
	r := &run{id: s.whose.name(m.agent), window: who.Window, harness: who.Harness}
	if before := s.whose.runs[m.agent]; before != nil {
		// Its hooks are still there, though the first word of it may be a state.
		r.reports.Events, r.reports.EndsUnsaid, r.reports.AnswersUnsaid = before.reports.Events, before.reports.EndsUnsaid, before.reports.AnswersUnsaid
		if o.At.After(before.ended) { // or its new process was heard before the old one was seen to end
			r.since = before.ended
		}
	}
	var by agent.ID
	// One known by its window alone is only found again if it is inside no other.
	if outer := s.whose.outer(who); outer != nil && (who.Process.Known() || who.Conversation != "") {
		// Not inside a turn: its own process says when it ends.
		r.inside = agent.Place{Execution: outer.id}
		by = outer.id.Agent
	}
	return r, s.start(r, by, "")
}

func (s *step) start(r *run, by agent.ID, name string) error {
	if s.full(r.window) {
		return ErrFull
	}
	var ev agent.Event = agent.AgentStarted{Execution: r.id, Name: name, SpawnedBy: by, Harness: r.harness, Inside: r.inside}
	if r.id.Number > 1 {
		ev = agent.ExecutionStarted{Execution: r.id, Harness: r.harness, Inside: r.inside}
	}
	if err := s.apply(ev); err != nil {
		return err
	}
	s.turns[r.id.Agent] = newTurnTracker()
	s.announced[r.id.Agent] = &announcements{}
	r.came = s.agents.Came(r.id.Agent)
	s.whose.started(r)
	// Only now is it known whose execution that is.
	s.happened[len(s.happened)-1] = s.happening(ev)
	return nil
}

// take acts on what an observation says of the execution it is about.
func (s *step) take(r *run, o observed.Observation) error {
	t := s.turns[r.id.Agent]
	switch what := o.What.(type) {
	case observed.Began:
		return nil
	case observed.Ended:
		if t.said.After(o.At) && !o.Who.Process.Known() {
			return ErrLate
		}
		// Whoever else says so may be wrong that the process is gone.
		if r.seat.own() && o.Who.Process.Known() {
			s.whose.exited(r.seat.process, o.At)
		}
		return s.ended(r, what)
	case observed.NowIs:
		return s.nowIs(r, o, what)
	case observed.PromptTaken:
		err := s.begin(r, o, false)
		s.took(r, Taken{At: o.At, Late: errors.Is(err, ErrLate)})
		return err
	case observed.Prompted:
		return s.prompted(r, o, what)
	case observed.TurnEnded:
		if t.end(o, what) {
			return s.endTurn(r, what)
		}
		if t.active {
			return ErrLate
		}
		ended, err := s.endWaited(r, what.How)
		if err != nil {
			return err
		}
		a, _ := s.agents.Agent(r.id.Agent)
		if a.Execution.Turn.State != agent.EndUnknown || what.How == agent.EndUnknown || !t.endedLast(o) {
			if ended {
				return nil
			}
			return ErrLate
		}
		t.early = nil // that end is of this turn, not of one to come
		return s.endTurn(r, what)
	case observed.ToolBegan:
		return s.toolBegan(r, o, what)
	case observed.ToolEnded:
		return s.toolEnded(r, o, what.Call)
	case observed.Asked:
		return s.asked(r, o, what)
	case observed.StillWaits:
		return s.stillWaits(r, o, what)
	case observed.Settled:
		return s.settled(r, o, what)
	case observed.ChildAnnounced:
		if err := s.begin(r, o, true); err != nil {
			return err
		}
		if t.over.covers(toolKey(o.Turn, what.Call), o.At) {
			return ErrLate
		}
		s.announced[r.id.Agent].add(announcement{Details: what.Details})
		return nil
	case observed.NobodyWaits:
		return s.nobodyWaits(r, o)
	case observed.ChildDescribed:
		return s.described(r, what)
	case observed.ChildrenLeft:
		return s.childrenLeft(r, o, what)
	}
	return ErrUnknown
}

func (s *step) turn(r *run) agent.TurnID {
	return agent.TurnID{Execution: r.id, Number: s.turns[r.id.Agent].last}
}

// begin sees to it that the turn something begins in is the active one.
func (s *step) begin(r *run, o observed.Observation, needsPrompt bool) error {
	t := s.turns[r.id.Agent]
	p, err := t.begin(o, needsPrompt)
	if err != nil {
		return err
	}
	if p.missed {
		if err := s.endTurn(r, observed.TurnEnded{How: agent.EndUnknown}); err != nil {
			return err
		}
	}
	if p.open {
		if err := s.apply(agent.TurnStarted{Turn: agent.TurnID{Execution: r.id, Number: t.last + 1}}); err != nil {
			return err
		}
	}
	t.live(o)
	if p.ended != nil {
		s.at = p.ended.ended
		if err := s.endTurn(r, p.ended.how); err != nil {
			return err
		}
		t.doubtful = o.Turn == ""
		return errOver
	}
	return nil
}

func (s *step) endTurn(r *run, how observed.TurnEnded) error {
	if s.turns[r.id.Agent].active {
		if _, err := s.endWaited(r, how.How); err != nil {
			return err
		}
	}
	ev := turnEnd(s.turn(r), how.How, agent.Failure{Why: how.Why, Kind: how.Kind, Resets: how.Resets})
	if ev == nil {
		return ErrUnknown
	}
	// One that failed does not go on by itself, whatever it left running.
	s.turns[r.id.Agent].waits = how.Waits && how.How != agent.Failed
	before := len(s.happened)
	err := s.apply(ev)
	if n := len(s.happened); n > before {
		s.happened[n-1].Said = how.Said // what it ended comes before it
	}
	return err
}

// turnEnd is the event of a turn that ended in a way, or nil if that is none.
func turnEnd(turn agent.TurnID, how agent.TurnState, why agent.Failure) agent.Event {
	switch how {
	case agent.Completed:
		return agent.TurnCompleted{Turn: turn}
	case agent.Failed:
		return agent.TurnFailed{Turn: turn, Failure: why}
	case agent.Interrupted:
		return agent.TurnInterrupted{Turn: turn}
	case agent.EndUnknown:
		return agent.TurnOver{Turn: turn}
	}
	return nil
}

// allEnded ends every agent in a process that several share.
func (s *step) allEnded(o observed.Observation) error {
	s.whose.exited(o.Who.Process, o.At)
	err := ErrUnknown
	for _, id := range s.agents.IDs() {
		r := s.whose.runs[id]
		if r.seat.process != o.Who.Process {
			continue
		}
		if err == ErrUnknown {
			err = ErrLate
		}
		if r.over {
			continue // perhaps along with another of them
		}
		if err := s.ended(r, o.What.(observed.Ended)); err != nil {
			return err
		}
		err = nil
	}
	return err
}

// ended leaves those of spare that r started, if they run on their own.
func (s *step) ended(r *run, how observed.Ended, spare ...string) error {
	// A child's end is all it says of its turn.
	if r.isChild() && how.Reason == agent.Finished && s.turns[r.id.Agent].active {
		if err := s.apply(agent.TurnCompleted{Turn: s.turn(r)}); err != nil {
			return err
		}
	}
	if err := s.apply(agent.ExecutionExited{Execution: r.id, Reason: how.Reason}); err != nil {
		return err
	}
	if !r.isChild() {
		return nil
	}
	return s.endBelow(r.child, how.Reason, spare)
}

func (s *step) toolBegan(r *run, o observed.Observation, what observed.ToolBegan) error {
	if err := s.begin(r, o, true); err != nil {
		return err
	}
	t := s.turns[r.id.Agent]
	if key := toolKey(o.Turn, what.Call); t.over.covers(key, o.At) {
		// Only now is it known which request its end settled.
		return s.callOver(r, o.Turn, "", marksOf(what), t.over.until(key))
	}
	open := t.open(what.Call)
	c := &toolCall{call: what.Call, id: what.Call, tool: what.Tool, marks: marksOf(what)}
	switch {
	case namelessCall(what):
		if t.over.covers(onceKey("began", o.Turn, what.Call, o.At), o.At) ||
			slices.ContainsFunc(open, func(c *toolCall) bool { return c.began.Equal(o.At) }) {
			return nil // said twice
		}
		if len(open) > 0 {
			c.id = agent.ToolCallID(t.another(string(what.Call)))
		}
	case len(open) > 0:
		c = open[0]
	}
	if !slices.Contains(t.tools, c) && s.full(r.window) {
		return ErrFull
	}
	start := func() error {
		return s.apply(agent.ToolStarted{Turn: s.turn(r), Call: agent.ToolCall{ID: c.id, Tool: what.Tool}})
	}
	err := start()
	if errors.Is(err, agent.ErrToolOver) {
		c.id = agent.ToolCallID(t.another(string(what.Call)))
		err = start()
	}
	if err != nil {
		return err
	}
	if !slices.Contains(t.tools, c) {
		t.tools = append(t.tools, c)
	}
	if o.At.After(c.began) {
		c.began = o.At
	}
	return nil
}

func (s *step) toolEnded(r *run, o observed.Observation, call agent.ToolCallID) error {
	t := s.turns[r.id.Agent]
	once := onceKey("ended", o.Turn, call, o.At)
	if t.over.covers(once, o.At) {
		return ErrLate // said twice
	}
	var open []*toolCall
	if t.current(o) {
		open = slices.DeleteFunc(t.open(call), func(c *toolCall) bool { return c.began.After(o.At) })
	}
	if len(open) > 1 {
		// There is no telling which of them it was, so what is asked may still be.
		c, left := open[0], open[1]
		left.marks = append(left.marks, c.marks...)
		t.over.add(once, o.At)
		t.over.add(onceKey("began", o.Turn, call, c.began), c.began)
		return s.apply(agent.ToolEnded{Turn: s.turn(r), Call: c.id})
	}
	s.announced[r.id.Agent].drop(call)
	t.over.add(toolKey(o.Turn, call), o.At)
	if len(open) == 0 {
		return s.callOver(r, o.Turn, call, nil, o.At)
	}
	if err := s.callOver(r, o.Turn, call, open[0].marks, o.At); err != nil && err != ErrLate {
		return err
	}
	return s.apply(agent.ToolEnded{Turn: s.turn(r), Call: open[0].id})
}

// callOver settles the requests about a call that ended, by its ID or its
// marks. It returns ErrLate if there are none.
func (s *step) callOver(r *run, turn string, call agent.ToolCallID, marks []string, ended time.Time) error {
	t := s.turns[r.id.Agent]
	for _, m := range marks {
		t.over.add(markKey(turn, m), ended)
	}
	err := ErrLate
	for _, a := range slices.Clone(t.asks) {
		about := call != "" && a.what.Call == call || slices.Contains(marks, a.what.Mark)
		if !about || ended.Before(a.at) {
			continue
		}
		if err := s.apply(agent.RequestClosed{Execution: r.id, Request: a.id}); err != nil {
			return err
		}
		err = nil
	}
	return err
}

// nowIs has happen what must have, for the agent to do what it says.
func (s *step) nowIs(r *run, o observed.Observation, what observed.NowIs) error {
	t := s.turns[r.id.Agent]
	if !o.At.After(t.said) {
		return ErrLate
	}
	t.said = o.At
	switch what.Status {
	case agent.StatusIdle:
		how := observed.TurnEnded{How: agent.EndUnknown}
		if t.end(o, how) {
			if err := s.endTurn(r, how); err != nil {
				return err
			}
		} else if t.active {
			return ErrLate
		} else if _, err := s.endWaited(r, how.How); err != nil {
			return err
		}
		return s.stopsAsking(r, o)
	case agent.StatusWorking:
		if err := s.begin(r, o, false); err != nil {
			return err
		}
		return s.stopsAsking(r, o)
	case agent.StatusNeedsInput:
		return s.nowAsks(r, o, observed.Asked{Kind: agent.Input, Text: what.Text})
	case agent.StatusNeedsPermission:
		return s.nowAsks(r, o, observed.Asked{Kind: agent.Permission, Text: what.Text})
	case agent.StatusNeedsSomeone:
		return s.nowAsks(r, o, observed.Asked{Kind: agent.KindUnknown, Text: what.Text})
	}
	return ErrUnknown
}

// nowAsks adds nothing to a request that something tells more of, whoever's in
// the team it is.
func (s *step) nowAsks(r *run, o observed.Observation, what observed.Asked) error {
	waits, answered := s.waits(r)
	if !waits {
		if !o.At.After(answered) {
			return ErrLate
		}
		return s.asked(r, o, what)
	}
	t := s.turns[r.id.Agent]
	i := slices.IndexFunc(t.asks, func(a *ask) bool { return namelessAsk(a.what) })
	if i < 0 {
		return nil
	}
	old := t.asks[i]
	tellsKind := what.Kind != old.what.Kind && what.Kind != agent.KindUnknown
	if !tellsKind && (what.Text == "" || what.Text == old.what.Text) {
		if o.At.After(old.at) {
			old.at = o.At
		}
		return nil
	}
	if old.what.Kind == agent.KindUnknown {
		what.Text = cmp.Or(what.Text, old.what.Text)
	}
	if err := s.asked(r, o, what); err != nil {
		return err
	}
	return s.apply(agent.RequestClosed{Execution: r.id, Request: old.id})
}

// waits reports whether an agent or one below it has an open request, and when
// one was last settled.
func (s *step) waits(top *run) (waits bool, answered time.Time) {
	team := s.Children(top.id.Agent)
	if !top.over {
		team = append(team, top.id.Agent)
	}
	for _, id := range team {
		t := s.turns[id]
		waits = waits || len(t.asks) > 0
		if t.answered.After(answered) {
			answered = t.answered
		}
	}
	return waits, answered
}

// stillWaits takes the lead for the one that waits if none is known to, as long
// as it works: a harness can remind of a child's request as if it were its own.
func (s *step) stillWaits(r *run, o observed.Observation, what observed.StillWaits) error {
	waits, answered := s.waits(r)
	switch {
	case waits:
		return nil
	case !s.turns[r.id.Agent].current(o) || !o.At.After(answered):
		return ErrLate
	}
	return s.asked(r, o, observed.Asked{Kind: what.Kind, Text: what.Text})
}

func (s *step) asked(r *run, o observed.Observation, what observed.Asked) error {
	t := s.turns[r.id.Agent]
	// An agent can ask before its first turn, such as to sign in.
	if o.Turn != "" || t.active {
		if err := s.begin(r, o, true); err != nil {
			return err
		}
	} else if !o.At.After(t.ended) {
		return ErrLate
	}
	if slices.ContainsFunc(lateBy(what), func(key string) bool { return t.over.covers(key, o.At) }) || what.Call != "" && t.over.covers(toolKey(o.Turn, what.Call), o.At) ||
		what.Mark != "" && t.over.covers(markKey(o.Turn, what.Mark), o.At) {
		return ErrLate
	}
	_, says := o.What.(observed.NowIs)
	seen := !says && fromWindow(o.Who)
	if a := t.asked(what); a != nil {
		if o.At.After(a.at) {
			a.at = o.At
		}
		a.seen = a.seen && seen
		a.what.Call, a.what.Mark = cmp.Or(a.what.Call, what.Call), cmp.Or(a.what.Mark, what.Mark)
		return nil
	}
	if s.full(r.window) {
		return ErrFull
	}
	a := &ask{id: what.Request, what: what, at: o.At, seen: seen}
	if a.id == "" {
		a.id = agent.RequestID(t.another("request"))
	}
	err := s.apply(s.request(r, a))
	if errors.Is(err, agent.ErrRequestSettled) {
		a.id = agent.RequestID(t.another(string(what.Request)))
		err = s.apply(s.request(r, a))
	}
	if err != nil {
		return err
	}
	t.asks = append(t.asks, a)
	return nil
}

func (s *step) request(r *run, a *ask) agent.Event {
	turn := 0
	if t := s.turns[r.id.Agent]; t.active {
		turn = t.last
	}
	return requestIn(r, a, turn)
}

func requestIn(r *run, a *ask, turn int) agent.Event {
	switch a.what.Kind {
	case agent.Permission:
		return agent.PermissionRequested{Execution: r.id, Turn: turn, Request: a.id, Text: a.what.Text}
	case agent.Input:
		return agent.InputRequested{Execution: r.id, Turn: turn, Request: a.id, Text: a.what.Text}
	}
	return agent.AttentionRequested{Execution: r.id, Turn: turn, Request: a.id, Text: a.what.Text}
}

func (s *step) settled(r *run, o observed.Observation, what observed.Settled) error {
	t := s.turns[r.id.Agent]
	// Without a name it is the oldest, as agents ask one thing at a time.
	i := slices.IndexFunc(t.asks, func(a *ask) bool { return what.Request == "" || a.what.Request == what.Request })
	if what.Call != "" {
		i = t.askAbout(what.Call)
	} else {
		t.over.add(requestKey(what.Request), o.At)
	}
	if i < 0 || o.At.Before(t.asks[i].at) {
		if what.Request == "" && what.Call == "" {
			t.over.add(anyRequest, o.At) // whichever is yet to be heard of
		}
		return ErrLate
	}
	id := t.asks[i].id
	if what.Withdrawn {
		return s.apply(agent.RequestWithdrawn{Execution: r.id, Request: id})
	}
	return s.apply(agent.RequestResolved{Execution: r.id, Request: id})
}

func (s *step) nobodyWaits(lead *run, o observed.Observation) error {
	for _, id := range append([]agent.ID{lead.id.Agent}, s.Children(lead.id.Agent)...) {
		if err := s.stopsAsking(s.whose.runs[id], o); err != nil {
			return err
		}
	}
	return nil
}

func (s *step) stopsAsking(r *run, o observed.Observation) error {
	for _, a := range slices.Clone(s.turns[r.id.Agent].asks) {
		if a.at.After(o.At) {
			continue
		}
		if err := s.apply(agent.RequestClosed{Execution: r.id, Request: a.id}); err != nil {
			return err
		}
	}
	return nil
}
