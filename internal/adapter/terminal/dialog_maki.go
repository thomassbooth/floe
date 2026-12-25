package terminal

import (
	"regexp"
	"slices"
	"strings"

	"github.com/thomassbooth/floe/internal/domain"
)

const (
	makiQuestionTitle = "Question"
	makiOwnAnswer     = "Type your own answer"
)

// makiAnswers are the keys at the end of a permission prompt: for a folder that
// Maki trusts and for one that it does not.
var makiAnswers = [][]domain.DialogRow{
	{
		{Key: "y", Text: "Allow"}, {Key: "a", Text: "Always (project)"}, {Key: "A", Text: "Always (all projects)"}, {Key: "s", Text: "Session"},
		{Key: "n", Text: "Deny"}, {Key: "d", Text: "Deny-always (project)"}, {Key: "D", Text: "Deny-always (all)"},
	},
	{
		{Key: "y", Text: "Allow"}, {Key: "a", Text: "Project (this session)"}, {Key: "A", Text: "Always (all projects, saved)"}, {Key: "s", Text: "Session"},
		{Key: "n", Text: "Deny"}, {Key: "d", Text: "Deny project (this session)"}, {Key: "D", Text: "Deny-always (all, saved)"},
	},
}

var makiTools = map[string]domain.CallAction{
	"bash":  domain.CallRun,
	"write": domain.CallCreate,
}

var (
	makiFormTop = regexp.MustCompile(`^╭ (Permission Required|Question) ─*╮$`)
	// The version after 0.8.2 adds the key that hides the question.
	makiQuestionKeys = regexp.MustCompile(`^╰─* Enter (submit Tab next Esc dismiss|toggle Tab next Esc dismiss|submit Shift\+Enter newline Esc cancel|submit Shift\+Tab back Esc dismiss)(?: Alt\+Q hide)? ╯$`)
	makiOption       = regexp.MustCompile(`^(▸ |  )(○ |● |✓ |  )(\S.*)$`)
)

// makiDialog reads the form that stands in for Maki's prompt, right above its
// status bar. One that it cannot read in full counts as Clipped, as Maki waits
// all the same.
func makiDialog(rows []string) *domain.Dialog {
	var lines []string
	for _, r := range rows {
		if r = strings.TrimRight(r, " "); r != "" {
			lines = append(lines, r)
		}
	}
	end := len(lines) - 2
	if end < 0 || !strings.HasPrefix(lines[end], "╰") || !strings.HasSuffix(lines[end], "╯") {
		return nil
	}
	var form []string
	for i := end - 1; i >= 0; i-- {
		if m := makiFormTop.FindStringSubmatch(lines[i]); m != nil {
			slices.Reverse(form)
			read := makiPermission
			if m[1] == makiQuestionTitle {
				read = makiQuestion
			}
			if d := read(form, lines[end]); d != nil {
				return d
			}
			return &domain.Dialog{Action: domain.CallRun, Title: m[1], Clipped: true, New: flat(form)}
		}
		row, left := strings.CutPrefix(lines[i], "│")
		row, right := strings.CutSuffix(row, "│")
		if !left || !right {
			return nil
		}
		form = append(form, strings.TrimRight(row, " "))
	}
	return nil
}

// makiPermission reads what a call is about, a label before each part of it,
// then the keys that answer. A row that is wrapped goes on at the edge.
func makiPermission(form []string, _ string) *domain.Dialog {
	form = trimBlank(form)
	last := len(form) - 1
	for last >= 0 && form[last] != "" {
		last--
	}
	if last < 1 {
		return nil
	}
	d := &domain.Dialog{Title: strings.TrimPrefix(form[0], "  tool  ")}
	action, ok := makiTools[d.Title]
	if !ok {
		return nil
	}
	d.Action = action
	guide := []string{}
	var into *[]string
	for _, row := range form[1:last] {
		label, rest := "", row
		if strings.HasPrefix(row, "  ") {
			label, rest = row[:min(8, len(row))], row[min(8, len(row)):]
		}
		switch label {
		case "":
			if into == nil || len(*into) == 0 {
				return nil
			}
			(*into)[len(*into)-1] += "\n" + rest
			continue
		case "  scope ":
			if d.Parts != nil {
				return nil
			}
			into = &d.Parts
		case "  guide ":
			into = &guide
		case "      + ":
			if into == nil {
				return nil
			}
		case "  queue ", "  allow ", "  folder", "  /trust", "  use D ":
			// What an answer for longer than this call would do is not for floe.
			into = new([]string)
		default:
			return nil
		}
		*into = append(*into, rest)
	}
	if len(d.Parts) == 0 {
		return nil
	}
	keys := squashed(form[last+1:])
	if len(guide) == 1 && keys == "EnterDenyEscCancel" {
		d.Typing, d.Text = true, guide[0]
		d.Rows = []domain.DialogRow{{Key: "Enter", Text: "Deny"}, {Key: "Esc", Text: "Cancel"}}
		return d
	}
	for _, answers := range makiAnswers {
		said := ""
		for _, a := range answers {
			said += a.Key + " " + a.Text + " "
		}
		if len(guide) == 0 && keys == squashed([]string{said}) {
			d.Rows = answers
			return d
		}
	}
	return nil
}

// makiQuestion reads the question tool's form, only if all of it shows.
func makiQuestion(form []string, bottom string) *domain.Dialog {
	keys := makiQuestionKeys.FindStringSubmatch(bottom)
	if keys == nil || slices.ContainsFunc(form, func(row string) bool { return strings.HasSuffix(row, "▐") }) {
		return nil
	}
	d := &domain.Dialog{Action: domain.CallAsk, Title: makiQuestionTitle}
	form = trimBlank(form)
	if len(form) > 2 && strings.HasSuffix(form[0], "│ Review") && form[1] == "" {
		form = trimBlank(form[2:])
	}
	if strings.HasSuffix(keys[1], "back Esc dismiss") {
		if len(form) < 3 || form[0] != " Review your answers:" {
			return nil
		}
		d.Review = true
		d.Text = strings.TrimSpace(strings.Join(slices.DeleteFunc(form[1:], makiRule), "\n"))
		return d
	}
	about := slices.IndexFunc(form, func(row string) bool { return row == "  (single answer)" || row == "  (multiple answers)" })
	if about < 1 || about+2 >= len(form) || form[about+1] != "" {
		return nil
	}
	d.Multi = form[about] == "  (multiple answers)"
	d.Text = strings.TrimSpace(strings.Join(form[:about], "\n"))
	d.Typing = strings.HasSuffix(keys[1], "Esc cancel")
	if !d.Typing && strings.HasPrefix(keys[1], "toggle") != d.Multi {
		return nil
	}
	return makiOptions(d, form[about+2:])
}

// makiOptions reads the options, which have a rule between them.
func makiOptions(d *domain.Dialog, rows []string) *domain.Dialog {
	var options [][]string
	first := true
	for _, row := range rows {
		switch {
		case makiRule(row):
			first = true
		case row == "":
			return nil
		case first:
			options, first = append(options, []string{row}), false
		default:
			options[len(options)-1] = append(options[len(options)-1], row)
		}
	}
	for i, o := range options {
		if d.Typing && i == len(options)-1 {
			text, ok := strings.CutPrefix(o[0], "  ❯")
			if !ok || d.Cursor != 0 {
				return nil
			}
			text = strings.TrimSpace(strings.Join(append([]string{text}, o[1:]...), "\n"))
			d.Cursor = i + 1
			d.Rows = append(d.Rows, domain.DialogRow{Text: text})
			continue
		}
		m := makiOption.FindStringSubmatch(o[0])
		if m == nil || d.Multi && (m[2] == "○ " || m[2] == "● ") || !d.Multi && (m[2] == "✓ " || m[2] == "  ") {
			return nil
		}
		if m[1] == "▸ " {
			if d.Cursor != 0 {
				return nil
			}
			d.Cursor = i + 1
		}
		text := m[3]
		for _, more := range o[1:] {
			text += "\n" + strings.TrimSpace(more)
		}
		d.Rows = append(d.Rows, domain.DialogRow{Text: text, Checked: m[2] == "✓ " || m[2] == "● "})
	}
	if d.Cursor == 0 || d.Text == "" || len(d.Rows) < 2 || !d.Typing && !strings.HasPrefix(d.Rows[len(d.Rows)-1].Text, makiOwnAnswer) {
		return nil
	}
	return d
}

func makiRule(row string) bool { return row != "" && strings.Trim(row, "─") == "" }

func trimBlank(rows []string) []string {
	for len(rows) > 0 && rows[0] == "" {
		rows = rows[1:]
	}
	for len(rows) > 0 && rows[len(rows)-1] == "" {
		rows = rows[:len(rows)-1]
	}
	return rows
}

func squashed(rows []string) string { return strings.Join(strings.Fields(strings.Join(rows, " ")), "") }
