package lifecycle

import (
	"github.com/thomassbooth/floe/internal/observed"
	"slices"

	"github.com/thomassbooth/floe/internal/agent"
)

// team has the live children in the process that an agent runs in.
func (c *correlator) team(id agent.ID) []*run {
	if r := c.runs[id]; r != nil && r.isChild() {
		id = r.child.lead
	}
	return c.teams[id]
}

// under reports whether r is a child of top, or of one that is.
func (c *correlator) under(r *run, top agent.ID) bool {
	for r != nil && r.isChild() {
		if r.parent == top {
			return true
		}
		r = c.runs[r.parent]
	}
	return false
}

// named returns the parent that the harness says a child has, or nil.
func (c *correlator) named(lead *run, who observed.Origin) *run {
	if who.Parent == "" {
		return nil
	}
	if r := c.runs[c.children[childKey{lead: lead.id.Agent, child: who.Parent}]]; r != nil {
		return r
	}
	if who.Parent == who.Conversation {
		return lead
	}
	return nil
}

// answersFor returns the agent whose word counts on whether a child still runs:
// its parent, or whoever is left above that.
func (c *correlator) answersFor(child *run) *run {
	r := c.runs[child.parent]
	for r != nil && r.over {
		r = c.runs[r.parent]
	}
	return r
}

// startChild starts a child in the process of its lead, and its turn, as it
// works from its beginning to its end. It is taken to be waited for unless said
// to be in the background: if that is wrong, it ends too early and its next sign
// of life brings it back, where the opposite would leave it busy for good.
func (s *step) startChild(lead *run, known agent.ID, o observed.Observation) (*run, error) {
	named, d := s.whose.named(lead, o.Who), s.details[known]
	parent, before := named, s.whose.runs[known]
	if before == nil {
		var err error
		if parent, d, err = s.startedBy(lead, parent, o); err != nil {
			return nil, err
		}
	} else if parent == nil {
		parent = s.whose.runs[before.parent]
	}
	if parent == nil {
		parent = lead
	}
	r := &run{
		id: s.whose.name(known), window: lead.window, harness: lead.harness,
		child: childKey{lead: lead.id.Agent, child: o.Who.Child},
	}
	if before != nil {
		r.since = before.ended
	}
	if !s.whose.setParent(r, parent) {
		// Only one that was known before can have others below it.
		if parent = s.whose.runs[before.parent]; parent == nil {
			parent = lead
		}
		s.whose.setParent(r, parent)
	}
	r.inside = s.placeUnder(parent, lead, d.Background)
	if named == nil {
		r.said = o.Who.Parent
	}
	if err := s.start(r, r.parent, d.Kind); err != nil {
		return nil, err
	}
	if err := s.work(r); err != nil {
		return nil, err
	}
	s.details[r.id.Agent] = d
	for _, id := range s.agents.IDs() {
		if k := s.whose.runs[id]; k.child.lead == lead.id.Agent && k.said == r.child.child {
			if err := s.adopt(k, r); err != nil {
				return nil, err
			}
		}
	}
	return r, nil
}

func (s *step) work(r *run) error {
	return s.apply(agent.TurnStarted{Turn: agent.TurnID{Execution: r.id, Number: 1}})
}

// placeUnder is what a child of parent runs inside. In the background that is
// always the lead, whose process it is: a child is over once its work is, which
// what it left in the background is not.
func (s *step) placeUnder(parent, lead *run, background bool) agent.Place {
	if background || parent.over {
		parent = lead
	}
	in := agent.Place{Execution: parent.id}
	if t := s.turns[parent.id.Agent]; t.active && !background {
		in.Turn = t.last
	}
	return in
}

// startedBy returns the parent of a new child and what that said of it. Without
// a named one, it is the only agent that announced such a child. If there is
// more than one or none, it is the lead.
func (s *step) startedBy(lead, named *run, o observed.Observation) (*run, observed.Details, error) {
	as, _ := o.What.(observed.Began)
	var from []*run
	switch {
	case named != nil:
		from = []*run{named}
	case o.Who.Parent != "":
		if !o.At.After(s.whose.lostAt(childKey{lead: lead.id.Agent, child: o.Who.Parent})) {
			return nil, observed.Details{}, ErrLate
		}
		return lead, observed.Details{Kind: as.Kind}, nil
	default:
		from = []*run{lead}
		for _, r := range s.whose.runs {
			if s.whose.under(r, lead.id.Agent) && !(r.over && o.At.After(r.ended)) {
				from = append(from, r)
			}
		}
	}
	parent, i := s.announcer(from, o.Who.Child, as)
	var d observed.Details
	if i >= 0 {
		d = (*s.announced[parent.id.Agent])[i].Details
	}
	if parent.over && !d.Background && !o.At.After(parent.ended) {
		return nil, observed.Details{}, ErrLate // it ended with its parent
	}
	if i >= 0 {
		s.announced[parent.id.Agent].remove(i)
	}
	if d.Kind == "" {
		d.Kind = as.Kind
	}
	return parent, d, nil
}

// announcer returns which of some agents announced a child, and the index of
// the announcement or -1. The first of them stands in where that is in doubt.
func (s *step) announcer(from []*run, child string, as observed.Began) (*run, int) {
	var found []fit
	for _, r := range from {
		f := s.announced[r.id.Agent].find(child, as)
		f.by = r
		if len(found) > 0 && f.how > found[0].how {
			found = nil
		}
		if f.how != fitsNot && (len(found) == 0 || f.how == found[0].how) {
			found = append(found, f)
		}
	}
	switch {
	case len(found) == 0:
		return from[0], -1
	case len(found) == 1 && (found[0].by == from[0] || !found[0].doubtful):
		return found[0].by, found[0].index
	}
	if found[0].how == fitsKind {
		for _, f := range found {
			s.announced[f.by.id.Agent].doubt(as)
		}
	}
	if found[0].by == from[0] {
		return from[0], found[0].index
	}
	return from[0], -1
}

// placed takes in what who says of the parent of a child that runs. It returns
// the child's execution, which is another if it has to move.
func (s *step) placed(lead, child *run, who observed.Origin) (*run, error) {
	if who.Parent == "" {
		return child, nil
	}
	parent := s.whose.named(lead, who)
	if parent == nil {
		child.said = who.Parent
		return child, nil
	}
	if parent.id.Agent == child.parent {
		return child, nil
	}
	err := s.adopt(child, parent)
	return s.whose.runs[child.id.Agent], err
}

// adopt has a child be that of parent, and run where it should by what is known
// of it now.
func (s *step) adopt(child, parent *run) error {
	background := s.details[child.id.Agent].Background
	same := child.parent == parent.id.Agent
	if !s.whose.setParent(child, parent) || child.over || !background && (same || parent.over) {
		return nil
	}
	in := s.placeUnder(parent, s.whose.runs[child.child.lead], background)
	if in == child.inside {
		return nil
	}
	s.moving = true
	defer func() { s.moving = false }()
	m := s.pack(child)
	if err := s.apply(agent.ExecutionExited{Execution: child.id, Reason: agent.Stopped}); err != nil {
		return err
	}
	return s.unpack(m, in)
}

// packed is a child that moves, with all that is open in it, as an execution
// cannot: it has to end and go on as another.
type packed struct {
	run       *run
	was       agent.Execution
	turns     turnTracker
	announced *announcements
	inner     []packed
}

func (s *step) pack(r *run) packed {
	a, _ := s.agents.Agent(r.id.Agent)
	p := packed{run: r, was: a.Execution, turns: *s.turns[r.id.Agent], announced: s.announced[r.id.Agent]}
	p.turns.tools, p.turns.asks = slices.Clone(p.turns.tools), slices.Clone(p.turns.asks)
	for _, k := range s.whose.team(r.id.Agent) {
		if k.inside.Execution == r.id {
			p.inner = append(p.inner, s.pack(k))
		}
	}
	return p
}

func (s *step) unpack(p packed, in agent.Place) error {
	id := p.run.id.Agent
	over := s.turns[id].over
	r := &run{
		id: s.whose.name(id), window: p.run.window, harness: p.run.harness,
		child: p.run.child, parent: p.run.parent, said: p.run.said, inside: in,
		since: p.run.since,
	}
	if err := s.start(r, r.parent, ""); err != nil {
		return err
	}
	if p.turns.active {
		if err := s.work(r); err != nil {
			return err
		}
	}
	s.announced[id] = p.announced
	t := s.turns[id]
	t.label = p.turns.label
	t.over, t.made, t.tools = over, p.turns.made, p.turns.tools
	t.answered, t.said = p.turns.answered, p.turns.said
	if t.active {
		t.live(observed.Observation{Who: observed.Origin{Conversation: p.turns.conversation}, Turn: p.turns.name, At: p.turns.lively})
	}
	for _, c := range p.was.Turn.Tools {
		if err := s.apply(agent.ToolStarted{Turn: s.turn(r), Call: c}); err != nil {
			return err
		}
	}
	for _, a := range p.turns.asks {
		if err := s.apply(s.request(r, a)); err != nil {
			return err
		}
		t.asks = append(t.asks, a)
	}
	for _, inner := range p.inner {
		in := agent.Place{Execution: r.id}
		if inner.run.inside.Turn != 0 {
			in.Turn = t.last
		}
		if err := s.unpack(inner, in); err != nil {
			return err
		}
	}
	return nil
}

// endWaited ends the children that a parent waits for but that began while no
// turn of it was known, so that they are inside none. They end once it is known to
// rest, as they would with a turn: nothing else may tell that they were cut
// short. It passes over those that did something since.
func (s *step) endWaited(parent *run, how agent.TurnState) (ended bool, err error) {
	why := agent.Stopped
	if how == agent.EndUnknown {
		why = agent.ExitUnknown
	}
	for _, id := range idsOf(s.whose.team(parent.id.Agent), func(k *run) bool { return k.inside == agent.Place{Execution: parent.id} }) {
		if s.details[id].Background || s.turns[id].lively.After(s.at) {
			continue
		}
		if err := s.apply(agent.ExecutionExited{Execution: s.whose.runs[id].id, Reason: why}); err != nil {
			return ended, err
		}
		ended = true
	}
	return ended, nil
}

// endBelow ends what a child that is gone leaves behind: all that waits for
// nobody else now, and unless it finished also what it left in the background.
// It passes over those that did something since or are to be spared.
func (s *step) endBelow(gone childKey, why agent.ExitReason, spare []string) error {
	parent, known := s.whose.children[gone]
	for _, id := range s.agents.IDs() {
		k := s.whose.runs[id]
		if k.child.lead != gone.lead || !(known && k.parent == parent) && k.said != gone.child {
			continue
		}
		if s.details[id].Background && why == agent.Finished {
			continue
		}
		if !k.over {
			if s.turns[id].lively.After(s.at) || s.holds(k, spare) {
				continue
			}
			inner := why
			if why == agent.Finished {
				inner = agent.Stopped
			}
			if err := s.apply(agent.ExecutionExited{Execution: k.id, Reason: inner}); err != nil {
				return err
			}
		}
		if err := s.endBelow(k.child, why, spare); err != nil {
			return err
		}
	}
	return nil
}

// holds reports whether a child or anything inside it is one of some, so that
// it runs as long as they do.
func (s *step) holds(child *run, some []string) bool {
	return slices.Contains(some, child.child.child) ||
		slices.ContainsFunc(s.whose.team(child.id.Agent), func(k *run) bool { return k.inside.Execution == child.id && s.holds(k, some) })
}

func (s *step) childrenLeft(parent *run, o observed.Observation, what observed.ChildrenLeft) error {
	for _, id := range s.Children(parent.id.Agent) {
		r := s.whose.runs[id]
		if r.over || s.whose.answersFor(r) != parent || s.turns[id].lively.After(o.At) || s.holds(r, what.Running) {
			continue
		}
		if err := s.ended(r, observed.Ended{Reason: agent.ExitUnknown}, what.Running...); err != nil {
			return err
		}
	}
	return nil
}

func (s *step) described(parent *run, what observed.ChildDescribed) error {
	key := childKey{lead: parent.id.Agent, child: what.Child}
	if parent.isChild() {
		key.lead = parent.child.lead
	}
	said := s.announced[parent.id.Agent]
	said.drop(what.Call)
	r := s.whose.runs[s.whose.children[key]]
	if r == nil {
		if s.whose.lostAt(key).IsZero() {
			said.add(announcement{Details: what.Details, child: what.Child})
		}
		return nil
	}
	s.details[r.id.Agent] = what.Details
	return s.adopt(r, parent)
}

// maxAnnounced bounds the children announced that never came.
const maxAnnounced = 32

// announcements are the children an execution said it is about to start.
type announcements []announcement

type announcement struct {
	observed.Details
	child string
	// doubtful is set once a child may have been this one or another's, so that
	// it no longer tells whose the next one is.
	doubtful bool
}

// fit is how well what an agent announced fits a child.
type fit struct {
	by       *run
	how      fitness
	index    int
	doubtful bool
}

type fitness int

const (
	fitsNot fitness = iota
	fitsKind
	fitsCall
	fitsID
)

func (a *announcements) add(n announcement) {
	*a = append(*a, n)
	*a = (*a)[max(0, len(*a)-maxAnnounced):]
}

func (a *announcements) remove(i int) { *a = slices.Delete(*a, i, i+1) }

func (a *announcements) drop(call agent.ToolCallID) {
	*a = slices.DeleteFunc(*a, func(n announcement) bool { return call != "" && n.Call == call && n.child == "" })
}

// find looks for what was said of a child: by its ID or its call, else the
// oldest of its kind, as children start in the order they were announced, else
// the only one that may be of its kind. The index is -1 if there are several.
func (a *announcements) find(child string, as observed.Began) fit {
	if i := slices.IndexFunc(*a, func(n announcement) bool { return n.child == child }); i >= 0 {
		return fit{how: fitsID, index: i}
	}
	if i := slices.IndexFunc(*a, func(n announcement) bool { return as.Call != "" && n.Call == as.Call }); i >= 0 {
		return fit{how: fitsCall, index: i}
	}
	f := fit{index: -1}
	fitting := 0
	for i, n := range *a {
		if !n.mayBe(as) {
			continue
		}
		fitting++
		f.how, f.doubtful = fitsKind, f.doubtful || n.doubtful
		if f.index < 0 && (as.Kind == "" || n.Kind == as.Kind) {
			f.index = i
		}
	}
	if fitting == 1 && f.index < 0 {
		f.index = slices.IndexFunc(*a, func(n announcement) bool { return n.mayBe(as) })
	}
	return f
}

func (n announcement) mayBe(as observed.Began) bool {
	return n.child == "" && (as.Call == "" || n.Call == "") && (as.Kind == "" || n.Kind == "" || n.Kind == as.Kind)
}

func (a *announcements) doubt(as observed.Began) {
	for i, n := range *a {
		(*a)[i].doubtful = n.doubtful || n.mayBe(as)
	}
}
