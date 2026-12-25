package agentscreen

import (
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/thomassbooth/floe/internal/domain"
)

const (
	codexRunTitle    = "Would you like to run the following command?"
	codexAllowFooter = "Press enter to confirm or esc to cancel"
)

var (
	codexRow = regexp.MustCompile(`^([› ]) (\d)\. (.*)$`)
	// "[… 43 lines] ⌃a view all" stands for what does not fit.
	codexCut = regexp.MustCompile(`^  \[… \d+ lines\]`)
	// The key that also picks a row ends it: "Yes, proceed (y)".
	codexRowKey = regexp.MustCompile(`\s\(([^()]+)\)$`)
	codexAbout  = regexp.MustCompile(`^  (?:Environment|Reason): `)
)

// codexDialog reads Codex's prompt for permission to run a command, at the end
// of the screen. All but its answers is indented alike, the command and what
// Codex's model wrote included, so any of that may imitate the rest. So
// the answers are looked for from the end, and everything below the first
// title counts as part of the prompt.
func codexDialog(rows []string) *domain.Dialog {
	var lines []string
	for _, r := range rows {
		lines = append(lines, strings.TrimRight(r, " "))
	}
	for len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	d := &domain.Dialog{Action: domain.CallRun, Title: codexRunTitle}
	lines, ok := codexAnswers(d, lines)
	if !ok {
		return nil
	}
	lines, ok = belowTitle(lines, codexRunTitle)
	if !ok || slices.ContainsFunc(lines, codexCut.MatchString) {
		return nil
	}
	d.Text = unindented(lines)
	for len(lines) > 0 && codexAbout.MatchString(lines[0]) {
		end := slices.Index(lines, "")
		if end < 0 {
			return nil
		}
		lines = lines[end+1:]
	}
	command, ok := strings.CutPrefix(unindented(lines), "$ ")
	if !ok || strings.TrimSpace(command) == "" {
		return nil
	}
	d.New = command
	return d
}

func (codex) Read(rows []string) *domain.Dialog { return codexDialog(rows) }

// codexAnswers puts the numbered rows at the end of lines, which have to be all
// up to the first, in d and returns the lines above them. A list that does not fit
// may be cut without a sign, so whether its last row is there is for the driver
// to check.
func codexAnswers(d *domain.Dialog, lines []string) (above []string, ok bool) {
	end := len(lines) - 1
	if end > 0 && flat(lines[end:]) != codexAllowFooter {
		end-- // wrapped
	}
	if end <= 0 || flat(lines[end:]) != codexAllowFooter {
		return nil, false
	}
	if lines[end-1] == "" {
		end--
	}
	var wrapped []string
	for i := end - 1; i >= 0; i-- {
		if rest, more := strings.CutPrefix(lines[i], "     "); more && rest != "" {
			wrapped = append(wrapped, rest)
			continue
		}
		m := codexRow.FindStringSubmatch(lines[i])
		if m == nil {
			return nil, false
		}
		n, _ := strconv.Atoi(m[2])
		wrapped = append(wrapped, m[3])
		slices.Reverse(wrapped)
		text := strings.Join(wrapped, "\n")
		wrapped = nil
		if key := codexRowKey.FindStringSubmatch(text); key != nil {
			if _, err := strconv.Atoi(key[1]); err == nil {
				// The user's own key for this row comes before a row's number.
				return nil, false
			}
			text = strings.TrimSuffix(text, key[0])
		}
		if len(d.Rows) > 0 && d.Rows[0].Number != n+1 {
			return nil, false
		}
		d.Rows = slices.Insert(d.Rows, 0, domain.DialogRow{Number: n, Text: text})
		if m[1] == "›" {
			if d.Cursor != 0 {
				return nil, false
			}
			d.Cursor = n
		}
		if n == 1 {
			return lines[:i], d.Cursor != 0
		}
	}
	return nil, false
}

// belowTitle returns what is below the first row that has title, which may be
// wrapped, and the blank one after it.
func belowTitle(lines []string, title string) ([]string, bool) {
	for i := range lines {
		if !strings.HasPrefix(lines[i], "  ") || strings.HasPrefix(lines[i], "   ") {
			continue
		}
		end := slices.Index(lines[i:], "")
		if end > 0 && flat(lines[i:i+end]) == title {
			return lines[i+end+1:], true
		}
	}
	return nil, false
}

// unindented is the text of lines as they were before they were indented by two
// columns.
func unindented(lines []string) string {
	var out []string
	for _, l := range lines {
		out = append(out, strings.TrimPrefix(l, "  "))
	}
	return strings.TrimRight(strings.Join(out, "\n"), "\n")
}
