// Package agentdialog knows how each agent asks its user something: which of
// its tool calls a dialog in its window is about, and which keys answer it.
// Reading the dialog from the screen is up to adapter/terminal, typing the keys
// to the service.
package agentdialog

import (
	"errors"

	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/harness"
)

// Driver knows the dialogs of one kind of agent.
type Driver interface {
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

// drivers has the agents whose questions floe can answer, by their name
// in internal/harness. Each needs a dialog reader in adapter/terminal too.
var drivers = map[string]Driver{
	harness.Claude: claude{},
	harness.Codex:  codex{},
	harness.Gemini: gemini{},
	harness.Qwen:   qwen{},
}

// omits has the agents whose dialogs leave out some of what a call does, such as
// where it runs. Two open calls can then fit one dialog and still differ.
var omits = map[string]bool{harness.Gemini: true}

// Omits reports whether a call that fits a dialog of this kind of agent only
// counts as the one it is about if no other open call that differs fits too.
func Omits(kind string) bool { return omits[kind] }

// For returns the driver for a kind of agent, if floe can answer its questions.
func For(kind string) (Driver, bool) {
	d, ok := drivers[kind]
	return d, ok
}
