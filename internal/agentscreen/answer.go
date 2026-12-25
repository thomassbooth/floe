package agentscreen

import (
	"errors"

	"github.com/thomassbooth/floe/internal/domain"
)

// Driver knows the dialogs of one kind of agent: how to read one from the
// screen, which of the agent's tool calls it is about, and which keys answer
// it. ARCHITECTURE.md says where the layouts came from.
type Driver interface {
	// Read returns the question that the screen rows show, or nil. It has to be
	// exact: a row it does not know means no dialog, since an answer is typed on
	// the strength of what it returns.
	Read(rows []string) *domain.Dialog
	// Question returns what d asks if it is c that d asks about. Everything d
	// shows has to fit c, so that no other question passes for it.
	Question(c domain.ToolCall, d domain.Dialog) (*domain.Question, bool)
	// Plan plans answers that pass the question's Check.
	Plan(q *domain.Question, answers []domain.Answer) Plan
}

// Plan works out, from what the window shows, how to answer a question one key
// at a time.
type Plan interface {
	// Shows reports whether d still asks the question.
	Shows(d domain.Dialog) bool
	// Next returns what to type next. Until it is typed, the same dialog gets
	// the same step.
	Next(d domain.Dialog) (Step, error)
}

// Step is one thing to type: Text if set, else Key.
type Step struct {
	Key  domain.Key
	Text string
	// Final submits the answer: after it the question should go.
	Final bool
	// Done says whether a dialog shows that a step that is not Final worked.
	Done func(domain.Dialog) bool
}

// Errors that Next stops at.
var (
	ErrOtherScreen = errors.New("the window does not show the question as expected")
	ErrBegun       = errors.New("someone has begun to type an answer in the window")
)

// DriverFor returns the driver for a kind of agent, if floe can answer its
// questions.
func DriverFor(kind string) (Driver, bool) {
	d := agents[kind].dialogs
	return d, d != nil
}
