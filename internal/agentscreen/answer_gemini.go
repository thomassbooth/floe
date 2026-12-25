package agentscreen

import (
	"path/filepath"
	"strings"

	"github.com/thomassbooth/floe/internal/domain"
)

// gemini knows the dialogs in which Gemini CLI asks for permission. A digit picks
// an option and submits it.
type gemini struct{}

const (
	geminiYes = "Allow once"
	geminiNo  = "No, suggest changes (esc)"
)

// Question offers only the options that allow or refuse just this. The others
// allow what comes later too, or open an editor.
func (gemini) Question(c domain.ToolCall, d domain.Dialog) (*domain.Question, bool) {
	if c.Dir == "" || c.Action == domain.CallAsk {
		return nil, false
	}
	path := geminiPath(c)
	if !geminiNames(c.Action, path, d.Path) {
		return nil, false
	}
	c.Path, d.Path = "", ""
	d.Text = noted(d.Text, c.Note)
	if path != "" {
		// The dialog can shorten it.
		d.Text = path + "\n\n" + d.Text
	}
	q, ok := permission(c, d)
	if !ok {
		return nil, false
	}
	if c.Action == domain.CallRun {
		q.Items[0].Dir = c.Dir
	}
	options := q.Items[0].Options
	if len(options) < 2 || options[0].Label != geminiYes || options[len(options)-1].Label != geminiNo {
		return nil, false
	}
	for i := 1; i < len(options)-1; i++ {
		options[i].InWindow = true
	}
	return q, true
}

// geminiPath is the file of a call from where Gemini CLI works, if it is below.
func geminiPath(c domain.ToolCall) string {
	if c.Path == "" {
		return ""
	}
	path := c.Path
	if !filepath.IsAbs(path) {
		path = filepath.Join(c.Dir, path)
	}
	if rel, err := filepath.Rel(c.Dir, path); err == nil && rel != ".." && !strings.HasPrefix(rel, "../") {
		return rel
	}
	return filepath.Clean(path)
}

// geminiNames reports whether a dialog's header is of the file at path. It has
// "..." for what a long path lacks, and for an edit the change after a colon.
func geminiNames(action domain.CallAction, path, header string) bool {
	if action == domain.CallRun {
		return path == "" && header == ""
	}
	if action == domain.CallEdit {
		if strings.HasPrefix(header, path+": ") {
			return true
		}
		header, _, _ = strings.Cut(header, ": ")
	}
	start, rest, short := strings.Cut(header, "...")
	if !short {
		return header == path
	}
	path, ok := strings.CutPrefix(path, start)
	for ok && strings.Contains(rest, "...") {
		var part string
		part, rest, _ = strings.Cut(rest, "...")
		_, path, ok = strings.Cut(path, part)
	}
	return ok && strings.HasSuffix(path, rest)
}

func (gemini) Plan(q *domain.Question, answers []domain.Answer) Plan {
	return geminiPlan{question: q, pick: answers[0].Picks[0]}
}

// geminiPlan is permissionPlan for a question that can have the whole path above
// what the dialog shows.
type geminiPlan struct {
	question *domain.Question
	pick     int
}

func (p geminiPlan) Shows(d domain.Dialog) bool {
	q := *p.question
	it := q.Items[0]
	if d.Action != domain.CallRun {
		_, it.Text, _ = strings.Cut(it.Text, "\n\n")
	}
	q.Items = []domain.QuestionItem{it}
	return shownIn(&q, d)
}

func (p geminiPlan) Next(d domain.Dialog) (Step, error) {
	if !p.Shows(d) {
		return Step{}, ErrOtherScreen
	}
	return Step{Key: digit(p.pick), Final: true}, nil
}
