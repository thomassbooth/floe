package domain

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/thomassbooth/floe/internal/heard"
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
	// Dir is where a command would run, if the agent's own dialog does not say.
	Dir string
	// Parts are what the agent's own dialog shows of Text, if it may leave out
	// some of it.
	Parts []string
	// Multi allows picking several options.
	Multi bool
	// FreeText allows typing an answer instead.
	FreeText bool
	// EmptyText is what the row to type in starts with while nothing is typed
	// there, if the agent's dialog shows words of its own then. No typed answer
	// may start with it: the two could not be told apart.
	EmptyText string
	Options   []QuestionOption
}

// QuestionOption is an answer to pick.
type QuestionOption struct {
	Label       string
	Description string
	// InWindow means it can only be picked in the agent's window, as floe cannot
	// tell exactly what it allows.
	InWindow bool
}

// Same reports whether q and o are the same question, or both none.
func (q *Question) Same(o *Question) bool {
	if q == nil || o == nil {
		return q == o
	}
	return q.ID == o.ID
}

// SameQuestion is Same for what was heard.
func SameQuestion(a, b heard.Heard[*Question]) bool {
	p, from := a.ForFile()
	q, of := b.ForFile()
	return from == of && p.Same(q)
}

// AskedAs is the ID and the kind of a question that was heard, which are floe's own, or "" for none.
func AskedAs(h heard.Heard[*Question]) (id string, kind QuestionKind) {
	if q, _ := h.ForFile(); q != nil {
		return q.ID, q.Kind
	}
	return "", ""
}

// Clean is the question without anything that a terminal could act on.
func (q *Question) Clean() *Question {
	if q == nil {
		return nil
	}
	c := Question{ID: q.ID, Kind: q.Kind, Items: slices.Clone(q.Items)}
	for i := range c.Items {
		it := &c.Items[i]
		it.Header, it.Text, it.Dir, it.EmptyText = oneLine(it.Header), CleanAnswer(it.Text), shown(it.Dir), shown(it.EmptyText)
		it.Parts, it.Options = slices.Clone(it.Parts), slices.Clone(it.Options)
		for k := range it.Parts {
			it.Parts[k] = CleanAnswer(it.Parts[k])
		}
		for k := range it.Options {
			it.Options[k].Label, it.Options[k].Description = CleanAnswer(it.Options[k].Label), CleanAnswer(it.Options[k].Description)
		}
	}
	return &c
}

// text has what is asked and what there is to pick from, for an agent to read.
func (q *Question) text() string {
	var b strings.Builder
	for i, it := range q.Items {
		if len(q.Items) > 1 {
			fmt.Fprintf(&b, "Question %d: ", i+1)
		}
		b.WriteString(CleanAnswer(it.Text) + "\n")
		for k, o := range it.Options {
			fmt.Fprintf(&b, "%d. %s", k+1, oneLine(o.Label))
			if about := oneLine(o.Description); about != "" {
				b.WriteString(": " + about)
			}
			if o.InWindow {
				b.WriteString(" (only the user can pick it, in the agent's window)")
			}
			b.WriteString("\n")
		}
	}
	return strings.TrimSpace(b.String())
}

// howToAnswer is the command that answers the question of the agent in target, and
// what goes in it.
func (q *Question) howToAnswer(target string) string {
	var answers, notes []string
	for i, it := range q.Items {
		answer := "ANSWER"
		if len(q.Items) > 1 {
			answer += strconv.Itoa(i + 1)
		}
		answers = append(answers, answer)
		var ways []string
		if len(it.Options) > 0 {
			ways = append(ways, "the number of an option")
		}
		if it.Multi && len(it.Options) > 1 {
			ways = append(ways, "several, such as 1,2")
		}
		if it.FreeText {
			ways = append(ways, `"text:SOME WORDS"`)
		}
		notes = append(notes, answer+" is "+strings.Join(ways, " or "))
	}
	return fmt.Sprintf("floe agent answer %s --id %s %s\n%s.", shellQuote(target), q.ID, strings.Join(answers, " "), strings.Join(notes, "; "))
}

func oneLine(s string) string { return shown(strings.Join(strings.Fields(s), " ")) }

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
	// CallUse uses any tool, told by all that the agent shows of the call.
	CallUse
)

// ToolCall is something an agent is about to do, as its hooks tell. It may or
// may not come to ask the user first.
type ToolCall struct {
	ID     string
	Action CallAction
	// Dir is where a CallRun would run, if the hook says. For the rest it is
	// where the agent works, if its dialog shows paths from there.
	Dir string
	// Items are set for CallAsk.
	Items []QuestionItem
	// Path is the file for CallCreate and CallEdit. For a CallRun it is the
	// directory the call names, if the agent's dialog shows that.
	Path string
	// New is the command, the new file's content or, for CallEdit, the text
	// that replaces Old. For CallUse it is what the agent asks and shows.
	Old, New string
	// Parts are what the agent's dialog shows of the call, for an agent whose
	// dialog can leave out some of it.
	Parts []string
	// About is what the agent says a CallRun is for, if its dialog shows that
	// below the command.
	About string
	// Note is what the call does that the agent's own dialog leaves out, such as
	// to run in the background, as a sentence to show with the question.
	Note string
}

// Dialog is a question an agent's window shows, as read from its screen.
type Dialog struct {
	Action CallAction
	// Review is the last page of a CallAsk with several questions, which
	// sums up the answers in Text.
	Review bool
	// Clipped means the start of Text, for a CallAsk, has scrolled off, or for
	// a dialog that no call can fit, that it could not be read in full.
	Clipped bool
	// Title heads a permission.
	Title string
	// Text is the question, for a permission below all that it is about.
	Text string
	// Path, Old and New are what a permission is about, as in ToolCall.
	Path, Old, New string
	// Parts are what it shows of a call that it may not show all of, as in
	// ToolCall.
	Parts []string
	Multi bool
	Rows  []DialogRow
	// Hidden is how many more rows the dialog says there are.
	Hidden int
	// Cursor is the number of the selected row, or its place from 1 in Rows if they
	// have none, DialogSubmit for the row that ends a Multi dialog, or zero if none is.
	Cursor int
	// Typing means keys go into the row to type in, where a digit is text, for a
	// dialog where the cursor alone does not tell.
	Typing bool
}

// DialogSubmit is the Cursor on the unnumbered last row of a Multi dialog.
const DialogSubmit = -1

// DialogRow is one answer in a dialog, or one line of the answers where nothing
// shows which of them it belongs to. Text holds its label and then
// its description, which cannot be told apart once wrapped. It has a line break
// where a wrapped row may or may not have had a space.
type DialogRow struct {
	// Number is zero for a row without one.
	Number int
	// Key is what the dialog says picks the row, when that is not its number.
	Key     string
	Text    string
	Checked bool
}

// AsksSame reports whether d and o ask about the same call, wherever their cursor
// is. The questions of one CallAsk cannot be told from those of another.
func (d *Dialog) AsksSame(o *Dialog) bool {
	return d.Action == o.Action && (d.Action == CallAsk || d.Title == o.Title && d.Path == o.Path && d.Old == o.Old && d.New == o.New && slices.Equal(d.Parts, o.Parts))
}

// Equal reports whether d and o look the same.
func (d *Dialog) Equal(o *Dialog) bool {
	if d == nil || o == nil {
		return d == o
	}
	return d.Action == o.Action && d.Review == o.Review && d.Title == o.Title && d.Text == o.Text && d.Clipped == o.Clipped && d.Path == o.Path && d.Old == o.Old && d.New == o.New &&
		slices.Equal(d.Parts, o.Parts) && d.Multi == o.Multi && d.Hidden == o.Hidden && d.Cursor == o.Cursor && d.Typing == o.Typing && slices.Equal(d.Rows, o.Rows)
}
