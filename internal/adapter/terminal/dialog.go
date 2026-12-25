package terminal

import (
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/harness"
)

// dialogReaders read the question an agent's screen shows, for the agents
// whose dialogs floe can answer. They have to be exact: a row they do not
// know means no dialog, since an answer is typed on the strength of what they
// return. Each also needs a driver in internal/agentdialog, which works out
// the answer's keys. ARCHITECTURE.md says where the layouts came from.
var dialogReaders = map[string]func(rows []string) *domain.Dialog{
	harness.Claude:     claudeDialog,
	harness.Codex:      codexDialog,
	harness.Gemini:     geminiDialog,
	harness.Qwen:       qwenDialog,
	harness.Maki:       makiDialog,
	harness.Kimi:       kimiDialog,
	harness.MastraCode: mastraCodeDialog,
	harness.Grok:       grokDialog,
}

// The columns are part of the patterns, as they tell an answer from its
// description.
var (
	claudeAskRow    = regexp.MustCompile(`^  ([❯↑↓ ]) (\d)\. (?:\[([ ✔])\] )?(.*)$`)
	claudeSubmitRow = regexp.MustCompile(`^  ([❯ ])    (?:Next|Submit)$`)
	claudeHidden    = regexp.MustCompile(`^  \+(\d+) more options?(?: · Options? [0-9, and]+ selected)?$`)
	claudeAskFooter = regexp.MustCompile(`^  (?:↑/↓ to |←/→ to |enter to |space to )`)
	claudeScrolled  = regexp.MustCompile(`^ ↑ \d+ more lines?$`)

	claudeAllowRow = regexp.MustCompile(`^ ([❯ ]) (\d)\. (.*)$`)
	// Without the hint someone may be adding a note to an answer, where a
	// digit is text.
	claudeAllowFooter = regexp.MustCompile(`^ tab to amend\b`)
	claudeNumbered    = regexp.MustCompile(`^ *\d+(?: (.*))?$`)
	claudeDiffRow     = regexp.MustCompile(`^ *\d+(?: ([-+ ])(.*))?$`)
	wideGap           = regexp.MustCompile(` {2,}`)
)

// claudeAllows are the titles of the permission prompts floe can match with
// what a hook said. A subagent's has more to it ("Bash command · from the
// Explore agent"), so it never passes for the agent's own.
var claudeAllows = map[string]domain.CallAction{
	"Bash command": domain.CallRun,
	"Create file":  domain.CallCreate,
	"Edit file":    domain.CallEdit,
}

// claudeDialog reads a dialog of Claude Code's, which takes the place of its
// prompt below a rule across the screen.
func claudeDialog(rows []string) *domain.Dialog {
	var lines []string
	for _, r := range rows {
		lines = append(lines, strings.TrimRight(r, " "))
	}
	for len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	ruled := false
	for i := len(lines) - 1; i >= 0; i-- {
		if isRule(lines[i], "─") {
			lines, ruled = lines[i+1:], true
			break
		}
	}
	if len(lines) == 0 || !strings.HasSuffix(flat(lines[max(0, len(lines)-2):]), "esc to cancel") {
		return nil
	}
	if ruled {
		// A wide window has a hint at the end of the title's row.
		title := wideGap.Split(strings.TrimSpace(lines[0]), 2)[0]
		if action, ok := claudeAllows[title]; ok {
			return claudePermission(action, title, lines[1:])
		}
	}
	return claudeAsk(lines, ruled)
}

// isRule goes by the ends alone, since the emulator may not repeat the rune
// in between as Claude Code asked.
func isRule(line, end string) bool {
	return len(line) > 2*len(end) && strings.HasPrefix(line, end) && strings.HasSuffix(line, end)
}

func flat(lines []string) string { return strings.Join(strings.Fields(strings.Join(lines, " ")), " ") }

// claudeAsk reads the AskUserQuestion tool's dialog.
func claudeAsk(lines []string, ruled bool) *domain.Dialog {
	d := &domain.Dialog{Action: domain.CallAsk}
	var text []string
	i := 0
	for ; i < len(lines) && !claudeAskRow.MatchString(lines[i]); i++ {
		text = append(text, lines[i])
	}
	for ; i < len(lines); i++ {
		line := lines[i]
		if m := claudeAskRow.FindStringSubmatch(line); m != nil {
			n, _ := strconv.Atoi(m[2])
			box := m[3] != ""
			if len(d.Rows) > 0 && box != d.Multi {
				return nil
			}
			d.Multi = box
			label, picked := strings.CutSuffix(m[4], " ✔")
			d.Rows = append(d.Rows, domain.DialogRow{Number: n, Text: label, Checked: picked || m[3] == "✔"})
			if m[1] == "❯" {
				d.Cursor = n
			}
			continue
		}
		if m := claudeSubmitRow.FindStringSubmatch(line); m != nil && d.Multi {
			if m[1] == "❯" {
				d.Cursor = domain.DialogSubmit
			}
			continue
		}
		if m := claudeHidden.FindStringSubmatch(line); m != nil {
			d.Hidden, _ = strconv.Atoi(m[1])
			continue
		}
		if claudeAskFooter.MatchString(line) {
			break
		}
		if claudeScrolled.MatchString(line) {
			d.Clipped = true
			continue
		}
		if line == "" {
			continue
		}
		if !strings.HasPrefix(line, "       ") || len(d.Rows) == 0 {
			return nil
		}
		last := &d.Rows[len(d.Rows)-1]
		label, picked := strings.CutSuffix(strings.TrimSpace(line), " ✔")
		last.Text += " " + label
		last.Checked = last.Checked || picked
	}
	if i == len(lines) || len(d.Rows) == 0 {
		return nil
	}
	// The first row names the questions: "Ask  Library ✔   Submit".
	// It stands apart, which tells it from a question that starts with "Ask".
	named := len(text) > 2 && strings.HasPrefix(text[0], "  Ask ") && text[1] == ""
	if !d.Clipped && !(ruled && named) {
		return nil
	}
	if named {
		text = text[1:]
	}
	for i, t := range text {
		text[i] = strings.TrimPrefix(strings.TrimSpace(t), "│ ")
	}
	d.Text = strings.TrimSpace(strings.Join(text, " "))
	d.Review = len(d.Rows) == 2 && d.Hidden == 0 && !d.Multi && d.Rows[0].Text == "Submit answers" && d.Rows[1].Text == "Cancel"
	if d.Text == "" {
		return nil
	}
	return d
}

// claudePermission reads what follows the title of a permission prompt: what
// it is about, that in full between two dashed rules, and the answers.
func claudePermission(action domain.CallAction, title string, lines []string) *domain.Dialog {
	d := &domain.Dialog{Action: action, Title: title}
	var about, detail, ask []string
	rules, i := 0, 0
	for ; i < len(lines) && !claudeAllowRow.MatchString(lines[i]); i++ {
		line := strings.TrimPrefix(lines[i], " ")
		switch {
		case isRule(line, "╌"):
			rules++
		case line == "" && rules != 1:
		case rules == 0:
			about = append(about, line)
		case rules == 1:
			if rest, barred := strings.CutPrefix(line, "│"); barred {
				line = strings.TrimPrefix(rest, " ")
			}
			detail = append(detail, line)
		default:
			ask = append(ask, line)
		}
	}
	for ; i < len(lines) && !claudeAllowFooter.MatchString(lines[i]); i++ {
		line := lines[i]
		if m := claudeAllowRow.FindStringSubmatch(line); m != nil {
			n, _ := strconv.Atoi(m[2])
			d.Rows = append(d.Rows, domain.DialogRow{Number: n, Text: strings.TrimSpace(m[3])})
			if m[1] == "❯" {
				d.Cursor = n
			}
			continue
		}
		if line == "" {
			continue
		}
		if !strings.HasPrefix(line, "      ") || len(d.Rows) == 0 {
			return nil
		}
		d.Rows[len(d.Rows)-1].Text += " " + strings.TrimSpace(line)
	}
	if i == len(lines) || rules != 2 || len(d.Rows) < 2 || d.Cursor == 0 || !strings.Contains("\n"+strings.Join(ask, "\n"), "\nDo you want to ") {
		return nil
	}
	switch action {
	case domain.CallRun:
		d.New = strings.Join(detail, "\n")
	case domain.CallCreate:
		d.Path = flat(about)
		d.New = unnumbered(detail)
	case domain.CallEdit:
		d.Path = flat(about)
		d.Old, d.New = diffSides(detail)
	}
	d.Text = strings.Join(slices.Concat(about, detail, ask), "\n")
	return d
}

func unnumbered(lines []string) string {
	var out []string
	for _, l := range lines {
		if m := claudeNumbered.FindStringSubmatch(l); m != nil {
			l = m[1]
		}
		out = append(out, l)
	}
	return strings.Join(out, "\n")
}

// diffSides splits a diff into the text before and after it. A line without
// a number carries on the one above.
func diffSides(lines []string) (before, after string) {
	side := " "
	for _, l := range lines {
		if m := claudeDiffRow.FindStringSubmatch(l); m != nil {
			side, l = m[1], m[2]
		}
		if side != "+" {
			before += l + "\n"
		}
		if side != "-" {
			after += l + "\n"
		}
	}
	return before, after
}
