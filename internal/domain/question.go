package domain

import "slices"

// QuestionKind says what a blocked agent wants.
type QuestionKind string

const (
	// QuestionChoice asks to pick among answers the agent thought of.
	QuestionChoice QuestionKind = "choice"
	// QuestionPermission asks to allow something the agent is about to do.
	QuestionPermission QuestionKind = "permission"
)

// Question is what a blocked agent asks, for answering it from outside its
// window. It is never changed once made, so snapshots may share it.
type Question struct {
	// ID differs for every question, and for a permission also when the
	// window shows anything else to approve.
	ID   string
	Kind QuestionKind
	// Items are the questions asked together, in order.
	Items []QuestionItem
}

// QuestionItem is one question, with the answers to pick from.
type QuestionItem struct {
	Header string
	Text   string
	// Multi allows picking several options.
	Multi bool
	// FreeText allows typing an answer instead.
	FreeText bool
	Options  []QuestionOption
}

// QuestionOption is an answer to pick.
type QuestionOption struct {
	Label       string
	Description string
}

// Same reports whether q and o are the same question, or both none.
func (q *Question) Same(o *Question) bool {
	if q == nil || o == nil {
		return q == o
	}
	return q.ID == o.ID
}

// CallAction is what a tool call that may need an answer does.
type CallAction int

const (
	// CallAsk puts questions to the user.
	CallAsk CallAction = iota
	// CallRun runs a command.
	CallRun
	// CallCreate writes a new file.
	CallCreate
	// CallEdit changes part of a file.
	CallEdit
)

// ToolCall is something an agent is about to do, as its hooks tell. It may or
// may not come to ask the user first.
type ToolCall struct {
	ID     string
	Action CallAction
	// Items are set for CallAsk.
	Items []QuestionItem
	// Path is the file for CallCreate and CallEdit.
	Path string
	// New is the command, the new file's content or, for CallEdit, the text
	// that replaces Old.
	Old, New string
}

// Dialog is a question an agent's window shows, as read from its screen.
type Dialog struct {
	Action CallAction
	// Review is the last page of a CallAsk with several questions, which
	// sums up the answers in Text.
	Review bool
	// Clipped means the start of Text, for a CallAsk, has scrolled off.
	Clipped bool
	// Title heads a permission.
	Title string
	// Text is the question, for a permission below all that it is about.
	Text string
	// Path, Old and New are what a permission is about, as in ToolCall.
	Path, Old, New string
	Multi          bool
	Rows           []DialogRow
	// Hidden is how many more rows the dialog says there are.
	Hidden int
	// Cursor is the number of the selected row, DialogSubmit for the row that
	// ends a Multi dialog, or zero if none is.
	Cursor int
}

// DialogSubmit is the Cursor on the unnumbered last row of a Multi dialog.
const DialogSubmit = -1

// DialogRow is one numbered answer in a dialog. Text holds its label and then
// its description, which cannot be told apart once wrapped.
type DialogRow struct {
	Number  int
	Text    string
	Checked bool
}

// Equal reports whether d and o look the same.
func (d *Dialog) Equal(o *Dialog) bool {
	if d == nil || o == nil {
		return d == o
	}
	return d.Action == o.Action && d.Review == o.Review && d.Title == o.Title && d.Text == o.Text && d.Clipped == o.Clipped && d.Path == o.Path && d.Old == o.Old && d.New == o.New &&
		d.Multi == o.Multi && d.Hidden == o.Hidden && d.Cursor == o.Cursor && slices.Equal(d.Rows, o.Rows)
}

// SetQuestion records what the agent in pane's window asks, nil when nothing
// can be answered from outside, and reports whether the window changed.
func (s *Session) SetQuestion(pane PaneID, q *Question) bool {
	id, ok := s.panes[pane]
	if !ok {
		return false
	}
	w := s.windows[id]
	if w.Agent.State != AgentBlocked {
		q = nil
	}
	if q.Same(w.Agent.Question) {
		return false
	}
	w.Agent.Question = q
	return true
}
