package agentscreen

import (
	"regexp"
	"slices"
	"strings"

	"github.com/thomassbooth/floe/internal/domain"
)

var (
	geminiHeader = regexp.MustCompile(`^\? (Shell|Edit|WriteFile) +(\S.*?)(?: +\d+ of \d+)?$`)
	geminiAllow  = regexp.MustCompile(`^([● ]) (\d)\. (.*)$`)
	geminiHides  = regexp.MustCompile(`^\.\.\. .*hidden.*\.\.\.$`)
)

// geminiRedirects is below the question if the command writes to a file.
const geminiRedirects = "Redirection detected. "

// geminiDialog reads the box in which Gemini CLI asks for permission, the last
// thing on the screen: what it is about in a box of its own, the question and the
// options. It counts only if the whole box shows.
func geminiDialog(rows []string) *domain.Dialog {
	rows = slices.Clone(rows)
	for i, r := range rows {
		rows[i] = strings.TrimRight(r, " ")
	}
	rows = trimBlank(rows)
	if len(rows) == 0 || !isBoxEdge(rows[len(rows)-1], "╰", "╯") {
		return nil
	}
	// What stands within it is never at the edge.
	top := len(rows) - 2
	for ; top >= 0 && !isBoxEdge(rows[top], "╭", "╮"); top-- {
	}
	if top < 0 {
		return nil
	}
	lines, ok := boxed(rows[top+1 : len(rows)-1])
	if !ok || len(lines) == 0 {
		return nil
	}
	head := geminiHeader.FindStringSubmatch(lines[0])
	// The rows of a command are in the header too, further in.
	start := slices.IndexFunc(lines, func(l string) bool { return isBoxEdge(l, "╭", "╮") })
	end := slices.IndexFunc(lines, func(l string) bool { return isBoxEdge(l, "╰", "╯") })
	if head == nil || start < 1 || end < start || start > 1 && head[1] != "Shell" {
		return nil
	}
	body, ok := boxed(lines[start+1 : end])
	if !ok || len(body) == 0 || slices.ContainsFunc(body, geminiHides.MatchString) {
		return nil
	}
	d := &domain.Dialog{Title: head[1]}
	first := numberedRows(d, lines[end+1:], geminiAllow, "●")
	if first < 2 || lines[end+first] != "" {
		return nil
	}
	// Whatever else stands between is a warning, which floe does not know.
	question := lines[end+1 : end+first]
	switch {
	case head[1] == "Shell":
		if question[0] != "Allow execution of [Shell]?" || len(question) > 2 || len(question) == 2 && !strings.HasPrefix(question[1], geminiRedirects) {
			return nil
		}
		d.Action, d.New = domain.CallRun, strings.Join(body, "\n")
	case len(question) != 1 || question[0] != "Apply this change?" || !qwenDiffRow.MatchString(body[0]):
		return nil
	default:
		d.Action, d.Path = domain.CallEdit, head[2]
		for _, creates := range []string{"Writing to ", "Create "} {
			if path, ok := strings.CutPrefix(head[2], creates); ok {
				d.Action, d.Path = domain.CallCreate, path
			}
		}
		if d.Action == domain.CallCreate {
			d.New = numberedText(body)
		} else {
			d.Old, d.New = diffSides(slices.DeleteFunc(slices.Clone(body), func(l string) bool { return isRule(l, "═") }))
		}
	}
	d.Text = strings.Join(body, "\n") + "\n\n" + question[0]
	return d
}

func (gemini) Read(rows []string) *domain.Dialog { return geminiDialog(rows) }

func isBoxEdge(row, left, right string) bool {
	return strings.HasPrefix(row, left+"──") && strings.HasSuffix(row, "──"+right)
}

// boxed returns what rows have between the sides of a box.
func boxed(rows []string) ([]string, bool) {
	var out []string
	for _, r := range rows {
		r, left := strings.CutPrefix(r, "│ ")
		r, right := strings.CutSuffix(r, "│")
		if !left || !right {
			return nil, false
		}
		out = append(out, strings.TrimRight(r, " "))
	}
	return out, true
}
