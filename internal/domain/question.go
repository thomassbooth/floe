package domain

import (
	"crypto/sha256"
	"encoding/hex"
	"slices"
	"strings"
	"unicode"
)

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

func (d Dialog) row(number int) (DialogRow, bool) {
	i := slices.IndexFunc(d.Rows, func(r DialogRow) bool { return r.Number == number })
	if i < 0 {
		return DialogRow{}, false
	}
	return d.Rows[i], true
}

// squash drops all white space, since a dialog wraps text wherever it has to.
func squash(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return -1
		}
		return r
	}, s)
}

// Question returns what d asks if it is c that d asks about. Everything d
// shows has to fit c, so that no other question passes for it.
func (c ToolCall) Question(d Dialog) (*Question, bool) {
	if d.Action != c.Action {
		return nil, false
	}
	if c.Action == CallAsk {
		if !distinct(c.Items) {
			return nil, false
		}
		q := &Question{ID: questionID(c.ID), Kind: QuestionChoice, Items: c.Items}
		return q, q.shownIn(d)
	}
	if len(d.Rows) == 0 || len(d.Rows) > 9 || !c.matches(d) {
		return nil, false
	}
	item := QuestionItem{Header: d.Title, Text: d.Text}
	id := []string{c.ID, squash(d.Text)}
	for i, r := range d.Rows {
		if r.Number != i+1 {
			return nil, false
		}
		item.Options = append(item.Options, QuestionOption{Label: r.Text})
		id = append(id, squash(r.Text))
	}
	return &Question{ID: questionID(id...), Kind: QuestionPermission, Items: []QuestionItem{item}}, true
}

func (c ToolCall) matches(d Dialog) bool {
	path, shown := squash(c.Path), squash(d.Path)
	if path != shown && (shown == "" || !strings.HasSuffix(path, "/"+shown)) {
		return false
	}
	before, after := squash(c.Old), squash(c.New)
	if c.Action == CallEdit {
		// The dialog may show the lines around the change too.
		return before+after != "" && strings.Contains(squash(d.Old), before) && strings.Contains(squash(d.New), after)
	}
	return after != "" && squash(d.New) == after
}

// distinct reports whether the screen can tell the questions apart, even
// with the start of one scrolled off.
func distinct(items []QuestionItem) bool {
	for i, it := range items {
		text := squash(it.Text)
		if text == "" || len(it.Options) == 0 || len(it.Options) > 8 {
			return false
		}
		for j, other := range items {
			if i != j && strings.HasSuffix(squash(other.Text), text) {
				return false
			}
		}
	}
	return len(items) > 0
}

func questionID(parts ...string) string {
	sum := sha256.Sum256([]byte(strings.Join(parts, "\x00")))
	return hex.EncodeToString(sum[:8])
}

func (q *Question) shownIn(d Dialog) bool {
	switch {
	case q.Kind == QuestionPermission:
		it := q.Items[0]
		return d.Action != CallAsk && squash(d.Text) == squash(it.Text) &&
			slices.EqualFunc(d.Rows, it.Options, func(r DialogRow, o QuestionOption) bool {
				return squash(r.Text) == squash(o.Label)
			})
	case d.Review:
		return len(q.Items) > 1 && d.Action == CallAsk && q.reviewShows(d)
	}
	return slices.ContainsFunc(q.Items, func(it QuestionItem) bool { return it.shownIn(d) })
}

// shownIn allows for rows that do not fit, as long as the dialog accounts
// for them, and for the row to type in, whatever it holds.
func (it QuestionItem) shownIn(d Dialog) bool {
	text, want := squash(d.Text), squash(it.Text)
	if d.Action != CallAsk || d.Review || d.Multi != it.Multi || text != want && !(d.Clipped && strings.HasSuffix(want, text)) ||
		len(d.Rows) == 0 || len(d.Rows)+d.Hidden != it.rows() {
		return false
	}
	for i, r := range d.Rows {
		if r.Number != d.Rows[0].Number+i || r.Number > it.rows() {
			return false
		}
		if r.Number > len(it.Options) {
			continue
		}
		if o := it.Options[r.Number-1]; squash(r.Text) != squash(o.Label+o.Description) {
			return false
		}
	}
	return true
}

func (it QuestionItem) rows() int {
	if it.FreeText {
		return len(it.Options) + 1
	}
	return len(it.Options)
}

// reviewShows reports whether d sums up this question, whatever the answers.
func (q *Question) reviewShows(d Dialog) bool {
	text := squash(d.Text)
	if d.Clipped {
		// The headers that scrolled off cannot be checked.
		last := q.Items[len(q.Items)-1]
		return strings.Contains(text, squash(last.Header)+":")
	}
	for _, it := range q.Items {
		_, after, ok := strings.Cut(text, squash(it.Header)+":")
		if !ok {
			return false
		}
		text = after
	}
	return true
}

// reviewed reports whether d sums up exactly these answers.
func (q *Question) reviewed(d Dialog, answers []Answer) bool {
	var want strings.Builder
	for i, it := range q.Items {
		want.WriteString(it.Header + ":" + answers[i].in(it))
	}
	text := squash(d.Text)
	if d.Clipped {
		return text != "" && strings.HasSuffix(squash(want.String()), text)
	}
	return text == squash(want.String())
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
