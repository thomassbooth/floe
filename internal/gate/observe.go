package gate

import (
	"reflect"
	"time"
)

// Observe passes on what an agent's hook or plugin says happened, in order. Which process the
// agent is, the server finds out itself.
type Observe struct {
	// Agent is what the agent is called, such as the name of its program.
	Agent  string  `json:"agent"`
	Events []Event `json:"events"`
	// Dir is the folder that the agent now works in.
	Dir string `json:"dir,omitempty"`
	// Call is what a tool call that begins with these is about, if floe may be able to answer
	// for it.
	Call *Call `json:"call,omitempty"`
	// Question is all that is asked with these, if the sender can pass on an answer: the
	// server then sends it a PassAnswer, for as long as it stays connected.
	Question *Question `json:"question,omitempty"`
}

// What is what happened in an Event.
type What string

const (
	Began          What = "began"
	Ended          What = "ended"
	NowIs          What = "now_is"
	PromptTaken    What = "prompt_taken"
	Prompted       What = "prompted"
	TurnEnded      What = "turn_ended"
	ToolBegan      What = "tool_began"
	ToolEnded      What = "tool_ended"
	Asked          What = "asked"
	StillWaits     What = "still_waits"
	Settled        What = "settled"
	NobodyWaits    What = "nobody_waits"
	ChildAnnounced What = "child_announced"
	ChildDescribed What = "child_described"
	ChildrenLeft   What = "children_left"
)

// Event is one thing that happened to an agent. It has only those of the fields after What
// that go with it: see only.
type Event struct {
	// At is when it happened, or zero for when the server reads it.
	At           time.Time `json:"at,omitzero"`
	Conversation string    `json:"conversation,omitempty"`
	// Child is the subagent that it is about, and Parent the one that started that.
	Child  string `json:"child,omitempty"`
	Parent string `json:"parent,omitempty"`
	Turn   string `json:"turn,omitempty"`
	What   What   `json:"what"`

	// Kind is that of a subagent, or what a question wants: "input", "permission" or "".
	Kind string `json:"kind,omitempty"`
	Call string `json:"call,omitempty"`
	Tool string `json:"tool,omitempty"`
	// Mark is the same in a call and a question about it, for an agent that names neither.
	Mark    string `json:"mark,omitempty"`
	Request string `json:"request,omitempty"`
	Text    string `json:"text,omitempty"`
	// How is how an agent or a turn ended.
	How string `json:"how,omitempty"`
	Why string `json:"why,omitempty"`
	// Failure is the kind of a failure, and Resets when the limit it ran into is lifted.
	Failure string    `json:"failure,omitempty"`
	Resets  time.Time `json:"resets,omitzero"`
	Said    string    `json:"said,omitempty"`
	Waits   bool      `json:"waits,omitempty"`
	State   string    `json:"state,omitempty"`
	// Unsaid is set where the end of a turn, or the answer to a question, can go without
	// a word.
	Unsaid    bool `json:"unsaid,omitempty"`
	Withdrawn bool `json:"withdrawn,omitempty"`
	// Of is the subagent that its parent describes.
	Of         string   `json:"of,omitempty"`
	About      string   `json:"about,omitempty"`
	Background bool     `json:"background,omitempty"`
	Running    []string `json:"running,omitempty"`
}

// only is the event with no more than the fields that go with what happened, or false if
// there is no such thing.
func (e Event) only() (Event, bool) {
	out := Event{At: e.At, Conversation: e.Conversation, Child: e.Child, Parent: e.Parent, Turn: e.Turn, What: e.What}
	switch e.What {
	case Began:
		out.Kind, out.Call = e.Kind, e.Call
	case Ended:
		out.How = e.How
	case NowIs:
		out.State, out.Text = e.State, e.Text
	case PromptTaken:
		out.Unsaid = e.Unsaid
	case Prompted:
		out.Text = e.Text
	case TurnEnded:
		out.How, out.Why, out.Failure, out.Resets, out.Said, out.Waits = e.How, e.Why, e.Failure, e.Resets, e.Said, e.Waits
	case ToolBegan:
		out.Call, out.Tool, out.Mark = e.Call, e.Tool, e.Mark
	case ToolEnded:
		out.Call = e.Call
	case Asked:
		out.Request, out.Kind, out.Text, out.Call, out.Mark, out.Unsaid = e.Request, e.Kind, e.Text, e.Call, e.Mark, e.Unsaid
	case StillWaits:
		out.Kind, out.Text = e.Kind, e.Text
	case Settled:
		out.Request, out.Call, out.Withdrawn = e.Request, e.Call, e.Withdrawn
	case NobodyWaits:
	case ChildAnnounced:
		out.Call, out.Kind, out.About, out.Background = e.Call, e.Kind, e.About, e.Background
	case ChildDescribed:
		out.Of, out.Call, out.Kind, out.About, out.Background = e.Of, e.Call, e.Kind, e.About, e.Background
	case ChildrenLeft:
		out.Running = e.Running
	default:
		return Event{}, false
	}
	return out, true
}

func (e Event) check(c *checker) {
	only, known := e.only()
	if !known {
		c.bad("there is no event %q", brief(string(e.What)))
		return
	}
	if !reflect.DeepEqual(e, only) {
		c.bad("the event %q has fields that do not go with it", e.What)
	}
	c.name("conversation", e.Conversation)
	c.name("child", e.Child)
	c.name("parent", e.Parent)
	c.name("turn", e.Turn)
	c.name("kind", e.Kind)
	c.name("call", e.Call)
	c.name("tool", e.Tool)
	c.name("request", e.Request)
	c.name("of", e.Of)
	c.raw("mark", e.Mark)
	c.raw("text", e.Text)
	c.raw("why", e.Why)
	c.raw("said", e.Said)
	c.raw("about", e.About)
	c.names("running", e.Running, maxChildren)
	if e.Child != "" && e.Child == e.Parent {
		c.bad(`"parent" is the "child" itself`)
	}
	switch e.What {
	case Ended:
		oneOf(c, "how", e.How, "finished", "crashed", "stopped", "unknown")
	case TurnEnded:
		oneOf(c, "how", e.How, "completed", "failed", "interrupted", "unknown")
		oneOf(c, "failure", e.Failure, "", "passing", "limited", "needs_person")
	case NowIs:
		oneOf(c, "state", e.State, "idle", "working", "needs_input", "needs_permission", "needs_someone")
	case Asked, StillWaits:
		oneOf(c, "kind", e.Kind, "", "input", "permission")
	case ChildDescribed:
		c.named("of", e.Of)
	}
}

// Call is a tool call that an agent is about to make.
type Call struct {
	ID string `json:"id,omitempty"`
	// Action is "ask", "run", "create", "edit" or "use", for any other tool.
	Action string `json:"action"`
	Dir    string `json:"dir,omitempty"`
	// Items are what an "ask" asks.
	Items []Item `json:"items,omitempty"`
	// Path is the file, or the folder that a "run" names.
	Path string `json:"path,omitempty"`
	// New is the command, what the file gets or what takes the place of Old.
	Old string `json:"old,omitempty"`
	New string `json:"new,omitempty"`
	// Parts are what the agent's own dialog shows of the call, if that may leave some out.
	Parts []string `json:"parts,omitempty"`
	About string   `json:"about,omitempty"`
	// Note is what that dialog does not say.
	Note string `json:"note,omitempty"`
}

func (a Call) check(c *checker) {
	c.name("id", a.ID)
	oneOf(c, "action", a.Action, "ask", "run", "create", "edit", "use")
	if (a.Action == "ask") != (len(a.Items) > 0) {
		c.bad(`"items" are for the action "ask", which needs them`)
	}
	checkItems(c, a.Items)
	// The agent's words, which floe compares with what its window shows.
	c.raw("dir", a.Dir)
	c.raw("path", a.Path)
	c.raw("old", a.Old)
	c.raw("new", a.New)
	c.raws("parts", a.Parts, maxParts)
	c.raw("about", a.About)
	c.raw("note", a.Note)
}

// Question is what an agent asks. In a request it has no ID, as the server gives it one.
type Question struct {
	ID string `json:"id,omitempty"`
	// Permission says that it asks to allow something, which only the user can.
	Permission bool   `json:"permission,omitempty"`
	Items      []Item `json:"items"`
}

// Item is one of the questions that are asked together.
type Item struct {
	Header string `json:"header,omitempty"`
	Text   string `json:"text"`
	// Dir is where a command would run, if the agent's own dialog does not say.
	Dir   string   `json:"dir,omitempty"`
	Parts []string `json:"parts,omitempty"`
	// Multi allows several options, and FreeText an answer in words.
	Multi    bool `json:"multi,omitempty"`
	FreeText bool `json:"free_text,omitempty"`
	// EmptyText is what shows where such an answer goes while there is none, with which
	// none can begin.
	EmptyText string   `json:"empty_text,omitempty"`
	Options   []Option `json:"options,omitempty"`
}

// Option is an answer to pick. One that is InWindow can only be picked in the agent's window.
type Option struct {
	Label       string `json:"label"`
	Description string `json:"description,omitempty"`
	InWindow    bool   `json:"in_window,omitempty"`
}

func checkItems(c *checker, items []Item) {
	if !c.count("items", len(items), maxItems) {
		return
	}
	for _, it := range items {
		c.raw("header", it.Header)
		c.raw("text", it.Text)
		c.raw("dir", it.Dir)
		c.raws("parts", it.Parts, maxParts)
		c.raw("empty_text", it.EmptyText)
		if !c.count("options", len(it.Options), maxOptions) {
			return
		}
		for _, o := range it.Options {
			c.raw("label", o.Label)
			c.raw("description", o.Description)
		}
	}
}

// Report says what the window's agent does, from one that does not tell of its whole life.
type Report struct {
	// State is "idle", "working", "blocked", or "none" for one that is gone.
	State string `json:"state"`
	Agent string `json:"agent,omitempty"`
	// Message is what a blocked agent asks.
	Message string `json:"message,omitempty"`
}

// Describe says in a sentence what the window's agent is doing, for others to read.
type Describe struct {
	Text string `json:"text"`
}

// Answered says what came of a PassAnswer.
type Answered struct {
	// Answer is the ID of it.
	Answer string `json:"answer"`
	// How is "accepted", "refused" or "gone", for a request that was settled before.
	How string `json:"how"`
	Why string `json:"why,omitempty"`
}

func (Observe) name() string  { return "observe" }
func (Report) name() string   { return "report" }
func (Describe) name() string { return "describe" }
func (Answered) name() string { return "answered" }

func (r Observe) check(c *checker) {
	c.named("agent", r.Agent)
	c.dir("dir", r.Dir)
	if len(r.Events) == 0 {
		c.bad(`"events" is missing or empty`)
	}
	if c.count("events", len(r.Events), maxEvents) {
		for _, e := range r.Events {
			e.check(c)
		}
	}
	if r.Call != nil {
		r.Call.check(c)
	}
	if q := r.Question; q != nil {
		if q.ID != "" {
			c.bad(`the "id" of a question is for floe to give`)
		}
		if len(q.Items) == 0 {
			c.bad(`a question needs "items"`)
		}
		checkItems(c, q.Items)
	}
}

func (r Report) check(c *checker) {
	oneOf(c, "state", r.State, "idle", "working", "blocked", "none")
	c.name("agent", r.Agent)
	c.raw("message", r.Message)
}

func (r Describe) check(c *checker) { c.text("text", r.Text) }

func (r Answered) check(c *checker) {
	c.named("answer", r.Answer)
	oneOf(c, "how", r.How, "accepted", "refused", "gone")
	c.raw("why", r.Why)
}
