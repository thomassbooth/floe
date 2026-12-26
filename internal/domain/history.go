package domain

import "errors"

// ErrPaneGone means that a pane has closed, and its history with it.
var ErrPaneGone = errors.New("the window has closed")

// ErrSearchReplaced ends a search that its client began another after.
var ErrSearchReplaced = errors.New("another search took its place")

// MaxMatches is how many matches a search finds at most, the newest ones. A
// single letter can match a hundred times as often, which helps no one and is
// slow to send with each key typed.
const MaxMatches = 10_000

// Place is a cell of one of a pane's lines, which are numbered for good.
type Place struct{ Line, X int }

// Before reports whether p comes before q as text runs.
func (p Place) Before(q Place) bool {
	return p.Line < q.Line || p.Line == q.Line && p.X < q.X
}

// Match is where a search found its text: cells From to To of a line, both
// included.
type Match struct{ Line, From, To int }

// History answers what a client asks about the lines of a pane.
type History struct {
	// Text answers Text.
	Text string
	// Matches answers Search, oldest first. More is set if there are older ones
	// still, past MaxMatches.
	Matches []Match
	More    bool
	Err     error
}
