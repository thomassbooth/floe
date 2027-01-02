package lifecycle

import (
	"cmp"
	"fmt"
	"github.com/thomassbooth/floe/internal/observed"
	"slices"
	"time"

	"github.com/thomassbooth/floe/internal/agent"
)

// turnTracker says which turn of one execution an observation is about, and
// whether it still counts. Observations are not put in order first, since
// there is no telling how long to wait: each is judged by when it happened.
type turnTracker struct {
	// last is the number of the latest turn, and active whether it goes on.
	last   int
	active bool
	// label is what others know it by.
	label string
	// name is the harness's ID for it, if it gave one.
	name string
	// conversation is the one it is in, if known.
	conversation string
	// lively is when something last began in it.
	lively time.Time
	// ended is when the latest turn that is over ended.
	ended time.Time
	named map[string]*namedTurn
	// order has the names of named, the longest known first.
	order []string
	// early is a turn without an ID whose end came before its prompt, if any.
	early *namedTurn
	// doubtful is set once the latest turn was ended by early. That may have been
	// the end of the one before, said again, and then the turn goes on.
	doubtful bool
	over     recent
	// tools are the open calls and asks the open requests, oldest first.
	tools []*toolCall
	asks  []*ask
	// answered is when a request was last settled.
	answered time.Time
	// said is when the agent last said what it does.
	said time.Time
	made int
	// waits is what the end of the latest turn said of it.
	waits bool
}

// toolCall is an open call.
type toolCall struct {
	// call is the harness's ID, and id differs from it if that was used before.
	// Several have the same call if it is only the tool's name.
	call, id agent.ToolCallID
	tool     string
	marks    []string
	began    time.Time
}

// ask is an open request. Its ID differs from the harness's name for it if
// that has none, or was used before.
type ask struct {
	id   agent.RequestID
	what observed.Asked
	at   time.Time
	// seen is set for one that nobody but someone who looks at the window told of.
	seen bool
}

// anyRequest is the key for an answer to a request that is yet to be heard of, where
// nothing says which.
const anyRequest = "any request"

// aboutKeys are for a request without a name that says what it is about.
func aboutKeys(a observed.Asked) (keys []string) {
	if a.Call != "" {
		keys = append(keys, "request about call "+string(a.Call))
	}
	if a.Mark != "" {
		keys = append(keys, "request about mark "+a.Mark)
	}
	return keys
}

func wordsKey(a observed.Asked) string { return fmt.Sprintf("request in words %d %s", a.Kind, a.Text) }

// settledBy returns the keys to remember a settled request by, and lateBy those
// that tell that news of one is late. One without a name can be told of with its
// call and without, and either way it is over.
func settledBy(a observed.Asked) []string {
	switch {
	case a.Request != "":
		return []string{requestKey(a.Request)}
	case namelessAsk(a):
		return []string{requestKey(""), wordsKey(a)}
	}
	return append(aboutKeys(a), requestKey(""))
}

func lateBy(a observed.Asked) []string {
	if a.Request != "" || namelessAsk(a) {
		return []string{requestKey(a.Request)}
	}
	return append(aboutKeys(a), wordsKey(a), anyRequest)
}

// namelessAsk is a request that only news of how things are now can settle.
func namelessAsk(a observed.Asked) bool { return a.Request == "" && a.Call == "" && a.Mark == "" }

// namelessCall reports whether nothing tells the call from others of its tool.
func namelessCall(b observed.ToolBegan) bool { return b.Tool != "" && string(b.Call) == b.Tool }

func marksOf(b observed.ToolBegan) []string {
	if b.Mark == "" {
		return nil
	}
	return []string{b.Mark}
}

// namedTurn is what is known of a turn the harness has an ID for. If it goes on
// after its end, it has several numbers, one after the other.
type namedTurn struct {
	// number is 0 while only its end is known.
	number int
	// ended is the latest time it was said to be over, and how the way it was.
	ended time.Time
	how   observed.TurnEnded
}

func newTurnTracker() *turnTracker {
	return &turnTracker{
		named: make(map[string]*namedTurn),
		over:  recent{ended: make(map[string]time.Time)},
	}
}

// place is what to do about an observation's turn before anything else.
type place struct {
	// missed says the active turn is over, though nothing said so.
	missed bool
	// open says a turn starts, which is the active one from then on.
	open bool
	// ended is set for a turn whose end came first, so that it is over at once.
	ended *namedTurn
}

// late reports whether what begins at a time did so before the latest turn that
// is over ended. Of two things at the same instant, the first one heard came
// first, unless it is what had begun then in the turn that ended.
func (t *turnTracker) late(at time.Time) bool {
	if !at.Equal(t.ended) {
		return at.Before(t.ended)
	}
	if t.active {
		return at.Before(t.lively)
	}
	return !at.After(t.lively)
}

// begin finds the turn that something beginning is in. needsPrompt is set for
// what does not by itself show that a turn without an ID goes on.
func (t *turnTracker) begin(o observed.Observation, needsPrompt bool) (place, error) {
	if o.Turn == "" {
		switch {
		case t.late(o.At):
			return place{}, ErrLate
		case t.active:
			return place{}, nil
		case needsPrompt && !t.doubtful:
			return place{}, ErrLate
		case t.early != nil && o.At.Before(t.early.ended):
			return place{open: true, ended: t.early}, nil
		}
		return place{open: true}, nil
	}
	known := t.named[o.Turn]
	if known != nil && !o.At.After(known.ended) {
		if !o.At.After(t.ended) || t.active && !o.At.After(t.lively) {
			return place{}, ErrLate
		}
		return place{missed: t.active, open: true, ended: known}, nil
	}
	switch {
	case t.active && (known != nil && known.number == t.last || t.name == ""):
		return place{}, nil
	case t.active && !o.At.After(t.lively):
		// Of a turn from before the active one.
		return place{}, ErrLate
	case t.active:
		return place{missed: true, open: true}, nil
	case t.late(o.At):
		return place{}, ErrLate
	}
	return place{open: true}, nil
}

// end reports whether news of the end of a turn ends the active one.
func (t *turnTracker) end(o observed.Observation, how observed.TurnEnded) bool {
	if o.Turn != "" {
		known := t.remember(o.Turn)
		if o.At.After(known.ended) {
			known.ended, known.how = o.At, how
			if known.number != 0 {
				known.how.Said = "" // only for a turn whose start is yet to come
			}
		}
		if known.number != t.last && (t.name != "" || known.number != 0) {
			return false
		}
	} else if !t.active && (t.early == nil || o.At.After(t.early.ended)) {
		t.early = &namedTurn{ended: o.At, how: how}
	}
	// Without an ID, one at the instant of the last end is that one, said again.
	return t.active && !o.At.Before(t.lively) && (o.Turn != "" || o.At.After(t.ended))
}

// endedLast reports whether news of the end of a turn is about the latest one,
// which is over already. Without its ID, news from before that end could be about
// an earlier one, whose next prompt is yet to come.
func (t *turnTracker) endedLast(o observed.Observation) bool {
	switch known := t.named[o.Turn]; {
	case t.active:
		return false
	case o.Turn != "" && o.Turn == t.name:
		return !o.At.Before(t.lively)
	case o.Turn != "" && (t.name != "" || known != nil && known.number != 0):
		return false
	}
	return !o.At.Before(t.ended)
}

// remember returns what is known of the turn with a name. The oldest makes way
// for a new one, as news of it would be older than the last turn's end.
func (t *turnTracker) remember(name string) *namedTurn {
	if t.named[name] == nil {
		if len(t.order) >= maxRecent {
			oldest := slices.IndexFunc(t.order, func(n string) bool { return n != t.name })
			delete(t.named, t.order[oldest])
			t.order = slices.Delete(t.order, oldest, oldest+1)
		}
		t.named[name] = &namedTurn{}
		t.order = append(t.order, name)
	}
	return t.named[name]
}

// current reports whether what ends within a turn is in the active one.
func (t *turnTracker) current(o observed.Observation) bool {
	return t.active && (o.Turn == "" || t.name == "" || o.Turn == t.name)
}

// live notes that something began in the active turn.
func (t *turnTracker) live(o observed.Observation) {
	if o.At.After(t.lively) {
		t.lively = o.At
	}
	if o.Who.Conversation != "" {
		t.conversation = o.Who.Conversation
	}
	if o.Turn != "" && t.name == "" {
		t.name = o.Turn
		t.remember(o.Turn).number = t.last
	}
}

func (t *turnTracker) started(id agent.TurnID, at time.Time) {
	t.label = turnLabel(id)
	t.last, t.active, t.name, t.conversation, t.lively = id.Number, true, "", "", at
	t.doubtful = false
}

func (t *turnTracker) stopped(at time.Time) {
	t.active = false
	if at.After(t.ended) {
		t.ended = at
	}
	if n := t.named[t.name]; n != nil && at.After(n.ended) {
		n.ended = at
	}
}

// toolName returns the tool of the open call with an ID of this package's.
func (t *turnTracker) toolName(id agent.ToolCallID) string {
	for _, c := range t.tools {
		if c.id == id {
			return c.tool
		}
	}
	return ""
}

// toolOver drops the call with an ID of this package's.
func (t *turnTracker) toolOver(id agent.ToolCallID) {
	t.tools = slices.DeleteFunc(t.tools, func(c *toolCall) bool { return c.id == id })
}

// open returns the calls with an ID of the harness's.
func (t *turnTracker) open(call agent.ToolCallID) []*toolCall {
	var out []*toolCall
	for _, c := range t.tools {
		if c.call == call {
			out = append(out, c)
		}
	}
	return out
}

// askOver notes that the request with an ID of this package's is settled.
func (t *turnTracker) askOver(id agent.RequestID, at time.Time) {
	t.asks = slices.DeleteFunc(t.asks, func(a *ask) bool {
		if a.id == id {
			for _, key := range settledBy(a.what) {
				t.over.add(key, at)
			}
			if at.After(t.answered) {
				t.answered = at
			}
		}
		return a.id == id
	})
}

// asked finds the open request that what asks again, if it does.
func (t *turnTracker) asked(what observed.Asked) *ask {
	var like *ask
	for _, a := range t.asks {
		switch {
		case what.Request != "":
			if a.what.Request == what.Request {
				return a
			}
		case a.what.Kind != what.Kind || a.what.Text != what.Text:
		case a.what.Call == what.Call && a.what.Mark == what.Mark:
			return a
		case like == nil && t.mayBeSame(a.what, what):
			like = a
		}
	}
	return like
}

// mayBeSame reports whether two requests in the same words can be about the same
// call, as far as they say which. Several calls can ask at once, and a harness can
// tell of one request twice, only once with its call.
func (t *turnTracker) mayBeSame(a, b observed.Asked) bool {
	switch {
	case a.Call != "" && b.Call != "":
		return a.Call == b.Call
	case a.Mark != "" && b.Mark != "":
		return a.Mark == b.Mark
	}
	call, mark := cmp.Or(a.Call, b.Call), cmp.Or(a.Mark, b.Mark)
	if call == "" || mark == "" {
		return true
	}
	open := t.open(call)
	return len(open) == 0 || slices.ContainsFunc(open, func(c *toolCall) bool {
		return len(c.marks) == 0 || slices.Contains(c.marks, mark)
	})
}

// askAbout finds the open request about a call: one that says so, else one that
// does not say what it is about. It returns -1 if there is none.
func (t *turnTracker) askAbout(call agent.ToolCallID) int {
	var marks []string
	for _, c := range t.open(call) {
		marks = append(marks, c.marks...)
	}
	if i := slices.IndexFunc(t.asks, func(a *ask) bool { return a.what.Call == call || slices.Contains(marks, a.what.Mark) }); i >= 0 {
		return i
	}
	return slices.IndexFunc(t.asks, func(a *ask) bool {
		return a.what.Request == "" && a.what.Call == "" && a.what.Mark == ""
	})
}

// another makes up an ID, for something without one or with one used before.
func (t *turnTracker) another(id string) string {
	t.made++
	return fmt.Sprintf("%s-%d", id, t.made)
}

// maxRecent bounds the ends remembered. Their beginnings come within moments,
// if they come late at all.
const maxRecent = 256

// recent remembers when calls and requests ended, so that news of their
// beginning is known to be late, and a later use of the same ID is not.
type recent struct {
	ended map[string]time.Time
	order []string
	// endless is set if all are remembered.
	endless bool
}

// until returns when something with an ID last ended, or zero.
func (r *recent) until(id string) time.Time { return r.ended[id] }

// covers reports whether what began at a time is over.
func (r *recent) covers(id string, began time.Time) bool {
	ended, ok := r.ended[id]
	return ok && !began.After(ended)
}

func newRecent() *recent { return &recent{ended: make(map[string]time.Time)} }

// forgetBefore drops what ended before t, and reports whether that leaves nothing.
func (r *recent) forgetBefore(t time.Time) bool {
	r.order = slices.DeleteFunc(r.order, func(id string) bool {
		old := r.ended[id].Before(t)
		if old {
			delete(r.ended, id)
		}
		return old
	})
	return len(r.order) == 0
}

func (r *recent) add(id string, at time.Time) {
	last, ok := r.ended[id]
	if !ok || at.After(last) {
		r.ended[id] = at
	}
	if ok {
		return
	}
	r.order = append(r.order, id)
	for !r.endless && len(r.order) > maxRecent {
		delete(r.ended, r.order[0])
		r.order = r.order[1:]
	}
}
