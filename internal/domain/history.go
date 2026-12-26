package domain

import "errors"

// ErrPaneGone means that a pane has closed, and its history with it.
var ErrPaneGone = errors.New("the window has closed")

// Place is a cell of one of a pane's lines, which are numbered for good.
type Place struct{ Line, X int }

// Before reports whether p comes before q as text runs.
func (p Place) Before(q Place) bool {
	return p.Line < q.Line || p.Line == q.Line && p.X < q.X
}

// History answers what a client asks about the lines of a pane.
type History struct {
	// Text answers Text.
	Text string
	Err  error
}
