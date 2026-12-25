package terminal

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/thomassbooth/floe/internal/domain"
)

// The columns are part of the patterns: what a model wrote is never as far to
// the left as what it could imitate.
var (
	qwenWaits = regexp.MustCompile(`^  \S Waiting for user confirmation\.\.\.$`)
	// The arrow marks the call that the dialog is about.
	qwenHeader   = regexp.MustCompile(`^  \? (\w+) (.*\S) +←$`)
	qwenCallRow  = regexp.MustCompile(`^  \S \w+ `)
	qwenBar      = regexp.MustCompile(` [│█]$`)
	qwenAllowRow = regexp.MustCompile(`^   ([› ]) (\d)\. (.*)$`)
	qwenAskRow   = regexp.MustCompile(`^   ([❯ ]) (?:\[([ ✓])\] )?(\d)\. (.*)$`)
	// A narrow window squeezes the number of the row that is typed in.
	qwenField   = regexp.MustCompile(`^   (❯) (?:\[([ ✓])\] )?(\d)\.? ?> (.*)$`)
	qwenTabs    = regexp.MustCompile(`^   .*▸ .*Submit$`)
	qwenDiffRow = regexp.MustCompile(`^ *(\d+)(?: (.*))?$`)
	qwenHides   = regexp.MustCompile(`^\.\.\. .*hidden.*\.\.\.$`)
	// What the header says of a command besides itself: where it runs, how, and
	// the model's description. A wrapped row can lack a character, so anything
	// that is not quite like this counts as unknown.
	qwenHow = regexp.MustCompile(`^(?:\[in ([^\[\]]+)\])? ?(\[background\]|\[timeout: ?\d+ms\])? ?(\(.*\))?$`)
)

const qwenAskFooter = "↑/↓: Navigate |"

// qwenDialog reads the dialog below the header of the call that Qwen Code
// asks about. Below it are the calls that wait their turn. Qwen Code lets the
// top scroll out of sight without a sign, so without a header the dialog is
// Clipped, and one for permission is not read at all.
func qwenDialog(rows []string) *domain.Dialog {
	var lines []string
	for _, r := range rows {
		// The scroll bar is in the last column.
		r = qwenBar.ReplaceAllString(strings.TrimRight(r, " "), "")
		lines = append(lines, strings.TrimRight(r, " "))
	}
	lines = trimBlank(lines)
	if len(lines) == 0 || !qwenWaits.MatchString(lines[len(lines)-1]) {
		return nil
	}
	lines = lines[:len(lines)-1]
	tool, about := "", ""
	for i, l := range lines {
		m := qwenHeader.FindStringSubmatch(l)
		if m == nil {
			continue
		}
		tool, about = m[1], m[2]
		lines = lines[i+1:]
		break
	}
	end := slices.IndexFunc(lines, qwenCallRow.MatchString)
	if end < 0 {
		end = len(lines)
	}
	for _, l := range lines {
		// A hint at the edge says that not all of it shows.
		if l != "" && !strings.HasPrefix(l, "   ") && !qwenCallRow.MatchString(l) || qwenHeader.MatchString(l) {
			return nil
		}
	}
	lines = lines[:end]
	switch tool {
	case "", "AskUserQuestion":
		return qwenAsk(trimBlank(lines), tool == "")
	case "Shell", "Edit", "WriteFile":
		return qwenPermission(tool, append([]string{about}, lines...))
	}
	return nil
}

func trimBlank(lines []string) []string {
	for len(lines) > 0 && lines[0] == "" {
		lines = lines[1:]
	}
	for len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	return lines
}

// qwenPermission takes the rows from the header on, the first of which has only
// what it says of the call.
func qwenPermission(tool string, lines []string) *domain.Dialog {
	d := &domain.Dialog{Title: tool}
	lines = trimBlank(lines)
	i := numberedRows(d, lines, qwenAllowRow, "›")
	if i < 4 || lines[i-1] != "" || lines[i-3] != "" {
		return nil
	}
	question, above := strings.TrimSpace(lines[i-2]), trimBlank(lines[:i-3])
	if tool == "Shell" {
		if !strings.HasPrefix(question, "Allow execution of: ") || !qwenCommand(d, above) {
			return nil
		}
	} else if question != "Apply this change?" || !qwenChange(d, above) {
		return nil
	}
	d.Text += "\n\n" + question
	return d
}

// numberedRows reads the options that lines end with, whose pattern has the mark
// of the cursor, the number and the label. It returns where they begin, or -1
// unless they count up from 1 and the cursor is on one of them.
func numberedRows(d *domain.Dialog, lines []string, option *regexp.Regexp, cursor string) int {
	for i := len(lines) - 1; i >= 0; i-- {
		m := option.FindStringSubmatch(lines[i])
		if m == nil {
			return -1
		}
		n, _ := strconv.Atoi(m[2])
		if len(d.Rows) > 0 && d.Rows[0].Number != n+1 {
			return -1
		}
		d.Rows = slices.Insert(d.Rows, 0, domain.DialogRow{Number: n, Text: m[3]})
		if m[1] == cursor {
			if d.Cursor != 0 {
				return -1
			}
			d.Cursor = n
		}
		if n == 1 && d.Cursor != 0 {
			return i
		}
	}
	return -1
}

// qwenCommand reads a command, which is there twice: in the header, with how it
// runs, and below it by itself. Either can have blank rows, so the two are where
// they agree. That also tells the command from a warning above it.
func qwenCommand(d *domain.Dialog, lines []string) bool {
	d.Action = domain.CallRun
	found := 0
	for i, l := range lines {
		if l != "" {
			continue
		}
		body, ok := outdented(lines[i+1:], "     ")
		if !ok || len(body) == 0 || body[0] == "" {
			continue
		}
		warning, command := qwenWarning(body)
		text := strings.Join(command, "\n")
		how, ok := afterText(flat(lines[:i]), text)
		m := qwenHow.FindStringSubmatch(how)
		if !ok || m == nil {
			continue
		}
		found++
		d.New, d.Path = text, m[1]
		d.Text = joinParts(warning, text, strings.TrimSpace(how))
	}
	return found == 1
}

// afterText returns what follows the start of s, if that is text but for its
// white space.
func afterText(s, text string) (string, bool) {
	text = strings.Join(strings.Fields(text), "")
	if text == "" {
		return "", false
	}
	for i, r := range s {
		if text == "" {
			return strings.TrimSpace(s[i:]), true
		}
		if unicode.IsSpace(r) {
			continue
		}
		var ok bool
		if text, ok = strings.CutPrefix(text, string(r)); !ok {
			return "", false
		}
	}
	return "", text == ""
}

// qwenChange reads the header's path and the lines that would be in the file.
func qwenChange(d *domain.Dialog, lines []string) bool {
	i := slices.Index(lines, "")
	if i < 0 {
		return false
	}
	about := flat(lines[:i])
	d.Action, d.Path = domain.CallEdit, about
	for _, creates := range []string{"Writing to ", "Create "} {
		if path, ok := strings.CutPrefix(about, creates); ok {
			d.Action, d.Path = domain.CallCreate, path
		}
	}
	body, ok := outdented(lines[i+1:], "   ")
	if !ok || len(body) == 0 {
		return false
	}
	warning, body := qwenWarning(body)
	if len(body) == 0 || !qwenDiffRow.MatchString(body[0]) || slices.ContainsFunc(body, qwenHides.MatchString) {
		return false
	}
	d.Text = joinParts(about, warning, strings.Join(body, "\n"))
	if d.Action == domain.CallCreate {
		d.New = numberedText(body)
		return true
	}
	// A rule stands for the unchanged lines between two changes.
	d.Old, d.New = diffSides(slices.DeleteFunc(body, func(l string) bool { return isRule(l, "═") }))
	return true
}

// qwenWarning splits off a warning above what a dialog is about.
func qwenWarning(body []string) (warning string, rest []string) {
	end := slices.Index(body, "")
	if end < 0 || !strings.HasPrefix(strings.TrimSpace(body[0]), "⚠ ") {
		return "", body
	}
	return flat(body[:end]), trimBlank(body[end:])
}

// numberedText drops the numbers of lines. A row that does not have the next one
// carries on the line above.
func numberedText(rows []string) string {
	var b strings.Builder
	next := 1
	for _, l := range rows {
		if m := qwenDiffRow.FindStringSubmatch(l); m != nil && m[1] == strconv.Itoa(next) {
			next++
			l = m[2]
		}
		b.WriteString(l + "\n")
	}
	return b.String()
}

func outdented(lines []string, by string) ([]string, bool) {
	var out []string
	for _, l := range lines {
		rest, ok := strings.CutPrefix(l, by)
		if !ok && l != "" {
			return nil, false
		}
		out = append(out, rest)
	}
	return out, true
}

func joinParts(parts ...string) string {
	return strings.Join(slices.DeleteFunc(parts, func(p string) bool { return p == "" }), "\n\n")
}

// qwenAsk reads the dialog of the ask_user_question tool. Its rows are looked for
// from the end, as the question may have some like them.
func qwenAsk(lines []string, clipped bool) *domain.Dialog {
	foot := slices.IndexFunc(lines, func(l string) bool { return strings.HasPrefix(l, "   "+qwenAskFooter) })
	if foot < 0 {
		return nil
	}
	footer := flat(lines[foot:])
	d := &domain.Dialog{Action: domain.CallAsk, Clipped: clipped, Multi: strings.Contains(footer, "| Space: Toggle |")}
	if !strings.HasSuffix(footer, "| Enter: Select") && !strings.HasSuffix(footer, "| Esc: Cancel") {
		return nil
	}
	lines = trimBlank(lines[:foot])
	last := len(lines)
	for i := len(lines) - 1; i >= 0; i-- {
		var m []string
		if len(d.Rows) == 0 {
			m = qwenField.FindStringSubmatch(lines[i])
		}
		if m == nil {
			m = qwenAskRow.FindStringSubmatch(lines[i])
		}
		if m == nil {
			continue
		}
		n, _ := strconv.Atoi(m[3])
		if (m[2] != "") != d.Multi || len(d.Rows) > 0 && d.Rows[0].Number != n+1 {
			return nil
		}
		row := domain.DialogRow{Number: n, Checked: m[2] == "✓"}
		// Descriptions are further in than the rest of a wrapped label.
		label, about := []string{m[4]}, i+1
		for ; about < last && !strings.HasPrefix(lines[about], "       "); about++ {
			label = append(label, lines[about])
		}
		row.Text = flat(label)
		if text, ok := strings.CutSuffix(row.Text, " ✓"); ok && !d.Multi {
			row.Text, row.Checked = text, true
		}
		if m[1] == "❯" {
			if d.Cursor != 0 {
				return nil
			}
			d.Cursor = n
		}
		row.Text = strings.TrimSpace(row.Text + " " + flat(lines[about:last]))
		d.Rows = slices.Insert(d.Rows, 0, row)
		last = i
		if n == 1 {
			break
		}
	}
	if len(d.Rows) == 0 || d.Rows[0].Number != 1 || d.Cursor == 0 {
		return nil
	}
	text := trimBlank(lines[:last])
	// The header of a question, or those of them all, stands apart from it.
	if head := slices.Index(text, ""); head >= 0 && (!clipped || qwenTabs.MatchString(text[0])) {
		text = trimBlank(text[head:])
	}
	if len(d.Rows) == 2 {
		if d.Rows[0].Text != "Submit answers" || d.Rows[1].Text != "Cancel" || len(text) == 0 || text[len(text)-1] != "   Ready to submit your answers?" {
			return nil
		}
		d.Review = true
		text = text[:len(text)-1]
		d.Clipped = len(text) == 0 || text[0] != "   Your answers:"
		if !d.Clipped {
			text = text[1:]
		}
	}
	d.Text = flat(text)
	if d.Text == "" && !d.Clipped {
		return nil
	}
	return d
}
