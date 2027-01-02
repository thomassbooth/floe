package agent

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
)

// Why an event is refused. Apply wraps these.
var (
	ErrInvalid        = errors.New("the event is incomplete")
	ErrUnknownAgent   = errors.New("no such agent")
	ErrKnownAgent     = errors.New("the agent is already known")
	ErrRetired        = errors.New("the agent is retired")
	ErrRunning        = errors.New("the agent has a live execution")
	ErrExecutionOver  = errors.New("the execution is over")
	ErrNoExecution    = errors.New("no such execution")
	ErrNowhere        = errors.New("what the execution would run inside is not live")
	ErrTurnActive     = errors.New("the execution has an active turn")
	ErrTurnOver       = errors.New("the turn is over")
	ErrNoTurn         = errors.New("no such turn")
	ErrToolOver       = errors.New("the tool call is over")
	ErrNoTool         = errors.New("no such tool call")
	ErrRequestSettled = errors.New("the request is settled")
	ErrNoRequest      = errors.New("no such request")
	ErrDiffers        = errors.New("the same ID was used for something else")
)

// Roster holds every agent and the rules between them. It is not safe for
// concurrent use.
type Roster struct {
	agents map[ID]*record
	// known has the agents not retired and alive those that run, as they came, so
	// answers do not vary by run. Far more can be known than alive, so whatever
	// is asked often goes by the latter.
	known, alive []*record
	// within has those of alive that run directly inside an execution, in the same order, so
	// that what a team does costs no more for all the others.
	within map[ExecutionID][]*record
	came   int
	// most is what Remember was given.
	most func(ID) int
}

// record is an agent and what is over in its execution, so that a late event
// cannot open it again.
type record struct {
	agent Agent
	// came is higher for each new agent.
	came int
	// endedTools are those of the current turn.
	endedTools map[ToolCallID]bool
	toolOrder  []ToolCallID
	// settled holds the event that settled each request.
	settled      map[RequestID]Event
	settledOrder []RequestID
	// most is how many of each there can be, or 0 for any number.
	most func() int
}

// remembers adds id to order, and returns what makes way for it if only so many are kept. With
// 0 all are.
func remembers[T any](order []T, id T, most int) (now, gone []T) {
	order = append(order, id)
	if most == 0 || len(order) <= most {
		return order, nil
	}
	return order[len(order)-most:], order[:len(order)-most]
}

// Remember sets of how many calls, and of how many requests, of an agent it is known that they
// are over, or 0 for all. Later news of one that is forgotten can open it again.
func (r *Roster) Remember(most func(ID) int) { r.most = most }

func (r *Roster) mostOf(id ID) int {
	if r.most == nil {
		return 0
	}
	return r.most(id)
}

// NewRoster returns a roster without agents.
func NewRoster() *Roster {
	return &Roster{agents: make(map[ID]*record), within: make(map[ExecutionID][]*record)}
}

// Agent returns an agent as it is now, even a retired one until it is forgotten.
func (r *Roster) Agent(id ID) (Agent, bool) {
	rec, ok := r.agents[id]
	if !ok {
		return Agent{}, false
	}
	return rec.agent.clone(), true
}

// Forget drops all that is kept of a retired agent. That it never runs again is
// then for whoever names agents to see to, by not using its ID for another.
func (r *Roster) Forget(id ID) {
	if rec, ok := r.agents[id]; ok && rec.agent.Retired {
		delete(r.agents, id)
	}
}

// Agents returns the agents that are not retired, in the order they came.
func (r *Roster) Agents() []Agent {
	var out []Agent
	for _, rec := range r.known {
		out = append(out, rec.agent.clone())
	}
	return out
}

// Came is higher for an agent that came later, or 0 for one that is not known.
func (r *Roster) Came(id ID) int {
	if rec, ok := r.agents[id]; ok {
		return rec.came
	}
	return 0
}

// IDs returns those of the agents that are not retired, in the order they came.
func (r *Roster) IDs() []ID { return ids(r.known) }

// Live returns the IDs of the agents that run, in the order they came.
func (r *Roster) Live() []ID { return ids(r.alive) }

func ids(of []*record) []ID {
	out := make([]ID, len(of))
	for i, rec := range of {
		out[i] = rec.agent.ID
	}
	return out
}

// with returns list, which is in the order its agents came, with rec in its place.
func with(list []*record, rec *record) []*record {
	i, _ := place(list, rec)
	return slices.Insert(list, i, rec)
}

func without(list []*record, rec *record) []*record {
	i, ok := place(list, rec)
	if !ok {
		return list
	}
	return slices.Delete(list, i, i+1)
}

func place(list []*record, rec *record) (int, bool) {
	return slices.BinarySearchFunc(list, rec, func(a, b *record) int { return cmp.Compare(a.came, b.came) })
}

// Apply takes in an event, and is the only thing that changes an agent. It
// returns all that happened, ending with the event itself: what it ends comes
// first, from the inside out. An event that is already true returns nothing.
// One that breaks a rule changes nothing and returns why.
func (r *Roster) Apply(ev Event) ([]Event, error) {
	happened, err := r.apply(ev)
	if err != nil {
		return nil, fmt.Errorf("%T: %w", ev, err)
	}
	return happened, nil
}

func (r *Roster) apply(ev Event) ([]Event, error) {
	switch ev := ev.(type) {
	case AgentStarted:
		return r.agentStarted(ev)
	case ExecutionStarted:
		return r.executionStarted(ev)
	case ExecutionExited:
		return r.executionExited(ev)
	case AgentRetired:
		return r.agentRetired(ev)
	case TurnStarted:
		return r.turnStarted(ev)
	case TurnCompleted:
		return r.turnEnded(ev.Turn, Completed, Failure{})
	case TurnFailed:
		if !ev.Kind.Valid() {
			return nil, ErrInvalid
		}
		return r.turnEnded(ev.Turn, Failed, ev.Failure)
	case TurnInterrupted:
		return r.turnEnded(ev.Turn, Interrupted, Failure{})
	case TurnOver:
		return r.turnEnded(ev.Turn, EndUnknown, Failure{})
	case ToolStarted:
		return r.toolStarted(ev)
	case ToolEnded:
		return r.toolEnded(ev)
	case InputRequested:
		return r.requested(ev, ev.Execution, Request{ID: ev.Request, Kind: Input, Text: ev.Text, Turn: ev.Turn})
	case PermissionRequested:
		return r.requested(ev, ev.Execution, Request{ID: ev.Request, Kind: Permission, Text: ev.Text, Turn: ev.Turn})
	case AttentionRequested:
		return r.requested(ev, ev.Execution, Request{ID: ev.Request, Kind: KindUnknown, Text: ev.Text, Turn: ev.Turn})
	case RequestResolved:
		return r.settled(ev, ev.Execution, ev.Request)
	case RequestWithdrawn:
		return r.settled(ev, ev.Execution, ev.Request)
	case RequestClosed:
		return r.settled(ev, ev.Execution, ev.Request)
	}
	return nil, ErrInvalid
}

func (r *Roster) agentStarted(ev AgentStarted) ([]Event, error) {
	id := ev.Execution.Agent
	if id == "" || ev.Execution.Number < 1 {
		return nil, ErrInvalid
	}
	if rec, ok := r.agents[id]; ok {
		a := rec.agent
		same := a.Name == ev.Name && a.SpawnedBy == ev.SpawnedBy && a.Execution.startedAs(ev.Execution, ev.Harness, ev.Inside)
		if same && a.Execution.Running() {
			return nil, nil
		}
		return nil, ErrKnownAgent
	}
	if ev.SpawnedBy != "" && r.agents[ev.SpawnedBy] == nil {
		return nil, fmt.Errorf("spawned by %q: %w", ev.SpawnedBy, ErrUnknownAgent)
	}
	if !r.live(ev.Inside) {
		return nil, ErrNowhere
	}
	r.came++
	rec := &record{agent: Agent{ID: id, Name: ev.Name, SpawnedBy: ev.SpawnedBy}, came: r.came, most: func() int { return r.mostOf(id) }}
	r.agents[id] = rec
	r.known = with(r.known, rec)
	r.run(rec, ev.Execution, ev.Harness, ev.Inside)
	return []Event{ev}, nil
}

func (r *Roster) executionStarted(ev ExecutionStarted) ([]Event, error) {
	rec, ok := r.agents[ev.Execution.Agent]
	if !ok {
		return nil, ErrUnknownAgent
	}
	last := rec.agent.Execution
	switch {
	case rec.agent.Retired:
		return nil, ErrRetired
	case ev.Execution.Number < last.ID.Number:
		return nil, ErrExecutionOver
	case ev.Execution == last.ID && !last.Running():
		return nil, ErrExecutionOver
	case ev.Execution == last.ID && !last.startedAs(ev.Execution, ev.Harness, ev.Inside):
		return nil, ErrDiffers
	case ev.Execution == last.ID:
		return nil, nil
	case last.Running():
		return nil, ErrRunning
	case !r.live(ev.Inside):
		return nil, ErrNowhere
	}
	r.run(rec, ev.Execution, ev.Harness, ev.Inside)
	return []Event{ev}, nil
}

func (r *Roster) executionExited(ev ExecutionExited) ([]Event, error) {
	if ev.Reason <= Running || ev.Reason > ExitUnknown {
		return nil, ErrInvalid
	}
	rec, err := r.current(ev.Execution)
	if errors.Is(err, ErrExecutionOver) && rec != nil && rec.agent.Execution.Exit == ev.Reason {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return r.exit(rec, ev.Reason), nil
}

func (r *Roster) agentRetired(ev AgentRetired) ([]Event, error) {
	rec, ok := r.agents[ev.Agent]
	switch {
	case !ok:
		return nil, ErrUnknownAgent
	case rec.agent.Retired:
		return nil, nil
	case rec.agent.Execution.Running():
		return nil, ErrRunning
	}
	rec.agent.Retired = true
	rec.endedTools, rec.toolOrder, rec.settled, rec.settledOrder = nil, nil, nil, nil
	r.known = without(r.known, rec)
	return []Event{ev}, nil
}

func (r *Roster) turnStarted(ev TurnStarted) ([]Event, error) {
	rec, err := r.current(ev.Turn.Execution)
	if err != nil {
		return nil, err
	}
	last := rec.agent.Execution.Turn
	switch {
	case ev.Turn.Number < 1:
		return nil, ErrInvalid
	case ev.Turn.Number < last.Number:
		return nil, ErrTurnOver
	case ev.Turn.Number == last.Number && last.State != Active:
		return nil, ErrTurnOver
	case ev.Turn.Number == last.Number:
		return nil, nil
	case last.State == Active:
		return nil, ErrTurnActive
	}
	rec.agent.Execution.Turn = Turn{Number: ev.Turn.Number, State: Active}
	rec.endedTools, rec.toolOrder = make(map[ToolCallID]bool), nil
	return []Event{ev}, nil
}

func (r *Roster) turnEnded(id TurnID, how TurnState, why Failure) ([]Event, error) {
	rec, err := r.activeTurn(id)
	if errors.Is(err, ErrTurnOver) && rec != nil {
		t := &rec.agent.Execution.Turn
		switch {
		case t.State == how && t.Failure.Equal(why):
			return nil, nil
		case t.State == EndUnknown && rec.agent.Execution.Running():
			// What was inside it has ended already.
			t.State, t.Failure = how, why
			return []Event{turnOver(id, how, why)}, nil
		}
	}
	if err != nil {
		return nil, err
	}
	inner := Stopped
	if how == EndUnknown {
		inner = ExitUnknown
	}
	return r.endTurn(rec, how, why, inner), nil
}

func (r *Roster) toolStarted(ev ToolStarted) ([]Event, error) {
	rec, err := r.activeTurn(ev.Turn)
	if err != nil {
		return nil, err
	}
	t := &rec.agent.Execution.Turn
	i := slices.IndexFunc(t.Tools, func(c ToolCall) bool { return c.ID == ev.Call.ID })
	switch {
	case ev.Call.ID == "":
		return nil, ErrInvalid
	case rec.endedTools[ev.Call.ID]:
		return nil, ErrToolOver
	case i >= 0 && t.Tools[i] != ev.Call:
		return nil, ErrDiffers
	case i >= 0:
		return nil, nil
	}
	t.Tools = append(t.Tools, ev.Call)
	return []Event{ev}, nil
}

func (r *Roster) toolEnded(ev ToolEnded) ([]Event, error) {
	rec, err := r.activeTurn(ev.Turn)
	if err != nil {
		return nil, err
	}
	if rec.endedTools[ev.Call] {
		return nil, nil
	}
	t := &rec.agent.Execution.Turn
	i := slices.IndexFunc(t.Tools, func(c ToolCall) bool { return c.ID == ev.Call })
	if i < 0 {
		return nil, ErrNoTool
	}
	return []Event{rec.endTool(i)}, nil
}

func (r *Roster) requested(ev Event, id ExecutionID, q Request) ([]Event, error) {
	rec, err := r.current(id)
	if err != nil {
		return nil, err
	}
	if q.ID == "" || q.Turn < 0 {
		return nil, ErrInvalid
	}
	if rec.settled[q.ID] != nil {
		return nil, ErrRequestSettled
	}
	e := &rec.agent.Execution
	if i := slices.IndexFunc(e.Requests, func(o Request) bool { return o.ID == q.ID }); i >= 0 {
		if e.Requests[i] != q {
			return nil, ErrDiffers
		}
		return nil, nil
	}
	if q.Turn != 0 {
		if _, err := r.activeTurn(TurnID{Execution: id, Number: q.Turn}); err != nil {
			return nil, err
		}
	}
	e.Requests = append(e.Requests, q)
	return []Event{ev}, nil
}

func (r *Roster) settled(ev Event, id ExecutionID, request RequestID) ([]Event, error) {
	rec, err := r.current(id)
	if err != nil {
		return nil, err
	}
	switch before := rec.settled[request]; {
	case before == ev:
		return nil, nil
	case before != nil:
		return nil, ErrRequestSettled
	}
	i := slices.IndexFunc(rec.agent.Execution.Requests, func(q Request) bool { return q.ID == request })
	if i < 0 {
		return nil, ErrNoRequest
	}
	return []Event{rec.settle(i, ev)}, nil
}

// exit ends a live execution and all inside it. What runs inside crashes
// with it, and is stopped if it ended in good order.
func (r *Roster) exit(rec *record, reason ExitReason) []Event {
	e := &rec.agent.Execution
	inner := Stopped
	if reason == Crashed || reason == ExitUnknown {
		inner = reason
	}
	var happened []Event
	if e.Turn.State == Active {
		how := EndUnknown
		switch reason {
		case Crashed:
			how = Failed
		case Stopped:
			how = Interrupted
		}
		happened = r.endTurn(rec, how, Failure{}, inner)
	}
	for _, in := range r.inside(e.ID) {
		happened = append(happened, r.exit(in, inner)...)
	}
	happened = append(happened, rec.drop(reason == Crashed || reason == Stopped, func(Request) bool { return true })...)
	e.Exit = reason
	r.alive = without(r.alive, rec)
	if in := e.Inside.Execution; in != (ExecutionID{}) {
		if r.within[in] = without(r.within[in], rec); len(r.within[in]) == 0 {
			delete(r.within, in)
		}
	}
	return append(happened, ExecutionExited{Execution: e.ID, Reason: reason})
}

// endTurn ends the active turn and all inside it, executions for the reason
// inner.
func (r *Roster) endTurn(rec *record, how TurnState, why Failure, inner ExitReason) []Event {
	e := &rec.agent.Execution
	id := TurnID{Execution: e.ID, Number: e.Turn.Number}
	var happened []Event
	for _, in := range r.inside(e.ID) {
		if in.agent.Execution.Inside.Turn == id.Number {
			happened = append(happened, r.exit(in, inner)...)
		}
	}
	for len(e.Turn.Tools) > 0 {
		happened = append(happened, rec.endTool(0))
	}
	happened = append(happened, rec.drop(how == Failed || how == Interrupted, func(q Request) bool { return q.Turn == id.Number })...)
	e.Turn.State, e.Turn.Failure = how, why
	return append(happened, turnOver(id, how, why))
}

func turnOver(id TurnID, how TurnState, why Failure) Event {
	switch how {
	case Completed:
		return TurnCompleted{Turn: id}
	case Failed:
		return TurnFailed{Turn: id, Failure: why}
	case Interrupted:
		return TurnInterrupted{Turn: id}
	}
	return TurnOver{Turn: id}
}

func (r *Roster) run(rec *record, id ExecutionID, harness string, inside Place) {
	rec.agent.Execution = Execution{ID: id, Harness: harness, Inside: inside}
	rec.endedTools, rec.toolOrder = nil, nil
	rec.settled, rec.settledOrder = make(map[RequestID]Event), nil
	r.alive = with(r.alive, rec)
	if in := inside.Execution; in != (ExecutionID{}) {
		r.within[in] = with(r.within[in], rec)
	}
}

func (r *record) endTool(i int) Event {
	e := &r.agent.Execution
	id := e.Turn.Tools[i].ID
	e.Turn.Tools = slices.Delete(e.Turn.Tools, i, i+1)
	r.endedTools[id] = true
	order, gone := remembers(r.toolOrder, id, r.most())
	r.toolOrder = order
	for _, old := range gone {
		delete(r.endedTools, old)
	}
	return ToolEnded{Turn: TurnID{Execution: e.ID, Number: e.Turn.Number}, Call: id}
}

func (r *record) settle(i int, ev Event) Event {
	e := &r.agent.Execution
	r.settled[e.Requests[i].ID] = ev
	order, gone := remembers(r.settledOrder, e.Requests[i].ID, r.most())
	r.settledOrder = order
	for _, old := range gone {
		delete(r.settled, old)
	}
	e.Requests = slices.Delete(e.Requests, i, i+1)
	return ev
}

// drop closes the requests that what asked them leaves behind. Only if that was
// cut short is it known that no one answered them.
func (r *record) drop(cutShort bool, which func(Request) bool) []Event {
	e := &r.agent.Execution
	var happened []Event
	for {
		i := slices.IndexFunc(e.Requests, which)
		if i < 0 {
			return happened
		}
		var ev Event = RequestClosed{Execution: e.ID, Request: e.Requests[i].ID}
		if cutShort {
			ev = RequestWithdrawn{Execution: e.ID, Request: e.Requests[i].ID}
		}
		happened = append(happened, r.settle(i, ev))
	}
}

func (e Execution) startedAs(id ExecutionID, harness string, inside Place) bool {
	return e.ID == id && e.Harness == harness && e.Inside == inside
}

// current returns the agent whose live execution id is. With ErrExecutionOver
// it also returns the agent if id is still its last.
func (r *Roster) current(id ExecutionID) (*record, error) {
	rec, ok := r.agents[id.Agent]
	if !ok {
		return nil, ErrUnknownAgent
	}
	e := rec.agent.Execution
	switch {
	case id.Number < 1 || id.Number > e.ID.Number:
		return nil, ErrNoExecution
	case id.Number < e.ID.Number:
		return nil, ErrExecutionOver
	case !e.Running():
		return rec, ErrExecutionOver
	}
	return rec, nil
}

// activeTurn returns the agent whose active turn id is. With ErrTurnOver it
// also returns the agent if id is still its last.
func (r *Roster) activeTurn(id TurnID) (*record, error) {
	rec, err := r.current(id.Execution)
	if rec == nil {
		return nil, err
	}
	t := rec.agent.Execution.Turn
	switch {
	case err != nil && id.Number > t.Number:
		return nil, err
	case id.Number < 1 || id.Number > t.Number:
		return nil, ErrNoTurn
	case id.Number < t.Number:
		return nil, ErrTurnOver
	case t.State != Active:
		return rec, ErrTurnOver
	}
	return rec, nil
}

func (r *Roster) running(id ID) (*record, bool) {
	rec, ok := r.agents[id]
	return rec, ok && rec.agent.Execution.Running()
}

// inside returns the agents whose live executions run directly inside id.
func (r *Roster) inside(id ExecutionID) []*record { return slices.Clone(r.within[id]) }

// live reports whether something can start inside p.
func (r *Roster) live(p Place) bool {
	if p == (Place{}) {
		return true
	}
	rec, err := r.current(p.Execution)
	if err != nil {
		return false
	}
	t := rec.agent.Execution.Turn
	return p.Turn == 0 || p.Turn == t.Number && t.State == Active
}
