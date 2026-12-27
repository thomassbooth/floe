// Package observe reads what any harness's hook or plugin says happened to its
// agents, in floe's own words: docs/observe.md describes them. It turns those
// into the claims of package lifecycle and knows no harness. The answers that go
// back to the plugin are in the same words.
package observe

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/thomassbooth/floe/internal/agent"
	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/observed"
)

// Limits on what one event holds.
const (
	MaxLine = 256 << 10
	maxID   = 256
	maxText = 1000
)

// Event is what one line says.
type Event struct {
	// Observations have no process, window, harness or time, which are for the
	// caller to add.
	Observations []observed.Observation
	// At is when it happened, or zero if the line does not say.
	At time.Time
	// Pane is the window's, or 0 if the line does not say.
	Pane int
	// Dir is the directory the agent works in, or "".
	Dir string
	// Question is all that was asked, if the line says that it can be answered.
	Question *domain.Question
	// Passed is what came of an answer, for a line that says that and nothing else.
	Passed *domain.AnswerPassed
}

type line struct {
	Event        string   `json:"event"`
	Conversation string   `json:"conversation"`
	At           string   `json:"at"`
	Pane         *int     `json:"pane"`
	Dir          string   `json:"dir"`
	Child        string   `json:"child"`
	Parent       string   `json:"parent"`
	Turn         string   `json:"turn"`
	EndUnsaid    bool     `json:"end_unsaid"`
	Call         string   `json:"call"`
	Tool         string   `json:"tool"`
	Request      string   `json:"request"`
	Kind         string   `json:"kind"`
	Text         string   `json:"text"`
	About        string   `json:"about"`
	Background   bool     `json:"background"`
	How          string   `json:"how"`
	Why          string   `json:"why"`
	Failure      string   `json:"failure"`
	Resets       string   `json:"resets"`
	Said         string   `json:"said"`
	Waits        bool     `json:"waits"`
	State        string   `json:"state"`
	Running      []string `json:"running"`
	Answerable   bool     `json:"answerable"`
	Items        []item   `json:"items"`
	Answer       string   `json:"answer"`

	claims   []observed.Observation
	question *domain.Question
	passed   *domain.AnswerPassed
}

type event struct {
	name string
	read func(*line) error
}

// events are in the order to list them.
var events = []event{
	{"started", (*line).started},
	{"ended", (*line).ended},
	{"prompted", (*line).prompted},
	{"turn_started", (*line).turnStarted},
	{"turn_ended", (*line).turnEnded},
	{"tool_started", (*line).toolStarted},
	{"tool_ended", (*line).toolEnded},
	{"asked", (*line).asked},
	{"settled", (*line).settled},
	{"answer_result", (*line).answerResult},
	{"child_announced", (*line).childAnnounced},
	{"child_started", (*line).childStarted},
	{"child_described", (*line).childDescribed},
	{"child_ended", (*line).childEnded},
	{"children_left", (*line).childrenLeft},
	{"state", (*line).state},
}

// Names returns the events there are.
func Names() []string {
	var out []string
	for _, e := range events {
		out = append(out, e.name)
	}
	return out
}

// Read makes sense of one line. Conversation is the one it is about unless it
// names another.
func Read(data []byte, conversation string) (Event, error) {
	var l line
	if err := json.Unmarshal(data, &l); err != nil {
		return Event{}, explain(err)
	}
	l.Conversation = cmp.Or(l.Conversation, conversation)
	if l.Event == "" {
		return Event{}, errors.New(`no "event"`)
	}
	i := slices.IndexFunc(events, func(e event) bool { return e.name == l.Event })
	if i < 0 {
		return Event{}, fmt.Errorf("unknown event %q (want %s)", l.Event, strings.Join(Names(), ", "))
	}
	out, err := l.common()
	if err == nil {
		err = events[i].read(&l)
	}
	if err != nil {
		return Event{}, fmt.Errorf("%s: %w", l.Event, err)
	}
	out.Observations, out.Question, out.Passed = l.claims, l.question, l.passed
	return out, nil
}

func explain(err error) error {
	var kind *json.UnmarshalTypeError
	if !errors.As(err, &kind) {
		return fmt.Errorf("not a JSON object on a line of its own: %w", err)
	}
	if kind.Field == "" {
		return fmt.Errorf("want a JSON object, not %s", kind.Value)
	}
	want := map[string]string{"int": "a whole number", "bool": "true or false", "[]string": "a list of strings", "[]observe.item": "a list of objects", "observe.item": "an object", "[]observe.option": "a list of objects", "observe.option": "an object"}
	return fmt.Errorf("%q must be %s, not %s", kind.Field, cmp.Or(want[kind.Type.String()], "a string"), kind.Value)
}

// common reads what every event can have, and tidies the rest.
func (l *line) common() (Event, error) {
	for name, ids := range map[string][]string{
		"conversation": {l.Conversation}, "child": {l.Child}, "parent": {l.Parent}, "turn": {l.Turn},
		"call": {l.Call}, "tool": {l.Tool}, "request": {l.Request}, "running": l.Running, "answer": {l.Answer},
	} {
		if slices.ContainsFunc(ids, func(id string) bool { return len(id) > maxID }) {
			// Cut short, it could be another's.
			return Event{}, fmt.Errorf("%q is longer than %d bytes", name, maxID)
		}
	}
	if l.Child != "" && l.Parent == l.Child {
		return Event{}, fmt.Errorf(`"parent" is the "child" itself, %q: it must be the subagent that started it, or be left out for the agent's own`, l.Child)
	}
	for _, text := range []*string{&l.Text, &l.About, &l.Why} {
		*text = clean(*text)
	}
	out := Event{Dir: l.Dir}
	if l.Dir != "" && !filepath.IsAbs(l.Dir) {
		return Event{}, fmt.Errorf(`"dir" must be an absolute path, not %q`, l.Dir)
	}
	if l.Pane != nil {
		if out.Pane = *l.Pane; out.Pane < 1 {
			return Event{}, fmt.Errorf(`"pane" must be the FLOE_PANE of a window, not %d`, out.Pane)
		}
	}
	var err error
	if out.At, err = timeIn("at", l.At); err != nil {
		return Event{}, err
	}
	return out, nil
}

// timeIn is zero for a field that is not there.
func timeIn(field, value string) (time.Time, error) {
	if value == "" {
		return time.Time{}, nil
	}
	at, err := time.Parse(time.RFC3339, value)
	if err != nil {
		return time.Time{}, fmt.Errorf("%q must be a time like 2026-01-31T09:30:00.123Z, not %q", field, value)
	}
	return at, nil
}

// clean leaves no control characters, which a terminal could act on.
func clean(s string) string {
	s = strings.Join(strings.FieldsFunc(s, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }), " ")
	if r := []rune(s); len(r) > maxText {
		s = string(r[:maxText-1]) + "…"
	}
	return s
}

// who is the agent that the event is about.
func (l *line) who() observed.Origin {
	return observed.Origin{Conversation: l.Conversation, Child: l.Child, Parent: l.Parent}
}

func (l *line) add(who observed.Origin, turn string, what observed.Claim) {
	l.claims = append(l.claims, observed.Observation{Who: who, Turn: turn, What: what})
}

func (l *line) say(what observed.Claim) { l.add(l.who(), l.Turn, what) }

// runs says that the agent itself runs, as only its own beginning brings in one
// that is known by its window or its conversation.
func (l *line) runs() {
	l.add(observed.Origin{Conversation: l.Conversation}, "", observed.Began{})
}

// sayAsParent has the parent say it. Its turn is not known.
func (l *line) sayAsParent(what observed.Claim) {
	who := observed.Origin{Conversation: l.Conversation}
	if l.Parent != l.Conversation {
		who.Child = l.Parent
	}
	l.add(who, "", what)
}

func (l *line) started() error {
	if l.Child != "" {
		return errors.New(`a "child" has child_started`)
	}
	l.say(observed.Began{})
	return nil
}

func (l *line) ended() error {
	if l.Child != "" {
		return errors.New(`a "child" has child_ended`)
	}
	l.say(observed.Ended{Reason: agent.Finished})
	return nil
}

func (l *line) prompted() error {
	if l.Child != "" {
		return errors.New(`a "child" is given its task in "about"`)
	}
	l.runs()
	l.say(observed.Prompted{Text: l.Text})
	return nil
}

func (l *line) turnStarted() error {
	l.runs()
	l.say(observed.PromptTaken{EndUnsaid: l.EndUnsaid})
	return nil
}

func (l *line) turnEnded() error {
	how, err := l.end()
	l.say(how)
	return err
}

func (l *line) end() (observed.TurnEnded, error) {
	how, err := oneOf("how", l.How, map[string]agent.TurnState{
		"": agent.EndUnknown, "completed": agent.Completed, "failed": agent.Failed, "interrupted": agent.Interrupted,
	})
	out := observed.TurnEnded{How: how, Why: l.Why, Said: l.Said, Waits: l.Waits}
	if err != nil {
		return out, err
	}
	if out.Kind, err = oneOf("failure", l.Failure, map[string]agent.FailureKind{
		"": agent.FailureUnknown, "passing": agent.Passing, "limited": agent.Limited, "needs_person": agent.NeedsPerson,
	}); err != nil {
		return out, err
	}
	out.Resets, err = timeIn("resets", l.Resets)
	return out, err
}

// call is the tool's name for a harness without IDs for its calls.
func (l *line) call() agent.ToolCallID { return agent.ToolCallID(cmp.Or(l.Call, l.Tool)) }

var errNoCall = errors.New(`needs a "call", or the "tool" if its calls have no IDs`)

func (l *line) toolStarted() error {
	if l.call() == "" {
		return errNoCall
	}
	l.runs()
	l.say(observed.ToolBegan{Call: l.call(), Tool: l.Tool})
	return nil
}

func (l *line) toolEnded() error {
	if l.call() == "" {
		return errNoCall
	}
	l.say(observed.ToolEnded{Call: l.call()})
	return nil
}

func (l *line) asked() error {
	kind, err := oneOf("kind", l.Kind, map[string]agent.RequestKind{
		"": agent.KindUnknown, "input": agent.Input, "permission": agent.Permission,
	})
	l.runs()
	l.say(observed.Asked{Request: agent.RequestID(l.Request), Kind: kind, Text: l.Text, Call: l.call()})
	if err == nil && l.Answerable {
		l.question, err = l.whole(kind)
	}
	return err
}

func (l *line) settled() error {
	withdrawn, err := oneOf("how", l.How, map[string]bool{"": false, "answered": false, "withdrawn": true})
	l.say(observed.Settled{Request: agent.RequestID(l.Request), Call: l.settles(), Withdrawn: withdrawn})
	return err
}

// settles is the call only where the request has no name, which tells it best.
func (l *line) settles() agent.ToolCallID {
	if l.Request != "" {
		return ""
	}
	return l.call()
}

func (l *line) details() observed.Details {
	return observed.Details{Call: agent.ToolCallID(l.Call), Kind: clean(l.Kind), About: l.About, Background: l.Background}
}

func (l *line) childAnnounced() error {
	if l.Child != "" {
		return errors.New(`a "child" that has its ID already has child_started`)
	}
	l.runs()
	l.sayAsParent(observed.ChildAnnounced{Details: l.details()})
	return nil
}

var errNoChild = errors.New(`needs a "child"`)

func (l *line) childStarted() error {
	if l.Child == "" {
		return errNoChild
	}
	l.runs()
	d := l.details()
	if d.About != "" || d.Background {
		l.sayAsParent(observed.ChildDescribed{Child: l.Child, Details: d})
	}
	l.add(l.who(), "", observed.Began{Kind: d.Kind, Call: d.Call})
	return nil
}

func (l *line) childDescribed() error {
	if l.Child == "" {
		return errNoChild
	}
	l.sayAsParent(observed.ChildDescribed{Child: l.Child, Details: l.details()})
	return nil
}

func (l *line) childEnded() error {
	if l.Child == "" {
		return errNoChild
	}
	turn, err := l.end()
	reason := agent.Finished // one that failed has come to its end as well
	switch turn.How {
	case agent.EndUnknown:
		reason = agent.ExitUnknown
	case agent.Interrupted:
		reason = agent.Stopped
	}
	if turn.How != agent.EndUnknown {
		l.say(turn)
	}
	l.say(observed.Ended{Reason: reason})
	return err
}

func (l *line) childrenLeft() error {
	if l.Running == nil {
		return errors.New(`needs "running", a list of children that may be empty`)
	}
	l.say(observed.ChildrenLeft{Running: l.Running})
	return nil
}

func (l *line) state() error {
	if l.State == "" {
		return errors.New(`needs a "state": idle, working or blocked`)
	}
	status, err := oneOf("state", l.State, map[string]agent.Status{
		"idle": agent.StatusIdle, "working": agent.StatusWorking, "blocked": agent.StatusNeedsSomeone,
	})
	if err == nil && status == agent.StatusNeedsSomeone {
		status, err = oneOf("kind", l.Kind, map[string]agent.Status{
			"": status, "input": agent.StatusNeedsInput, "permission": agent.StatusNeedsPermission,
		})
	}
	l.runs()
	l.say(observed.NowIs{Status: status, Text: l.Text})
	return err
}

func oneOf[T any](field, value string, known map[string]T) (T, error) {
	v, ok := known[value]
	if ok {
		return v, nil
	}
	var names []string
	for name := range known {
		if name != "" {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	return v, fmt.Errorf("unknown %q %q (want %s)", field, value, strings.Join(names, ", "))
}
