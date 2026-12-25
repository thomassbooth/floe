package agentscreen

import (
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/thomassbooth/floe/internal/domain"
)

// kimiAllows are the titles of the permission prompts floe can match with what a
// hook said. One with more to it, such as where else it runs, is not among them.
var kimiAllows = map[string]domain.CallAction{
	"Run this command?":  domain.CallRun,
	"Write this file?":   domain.CallCreate,
	"Apply these edits?": domain.CallEdit,
}

var kimiAnswers = []string{"Approve once", "Approve for this session", "Reject", "Reject with feedback"}

const (
	kimiGuide     = "Type your answer, then press Enter to save."
	kimiReview    = "  Review your answer before submit"
	kimiUndecided = "   Some questions are still unanswered."
	kimiReady     = "  Ready to submit your answers?"
)

// The columns are part of the patterns, as they tell a row from text that looks
// like one. A narrow window cuts the hints, but not what these need.
var (
	kimiRule       = regexp.MustCompile(`^ ─{10,}$`)
	kimiAllowHint  = regexp.MustCompile(`^   ↑/↓ select · 1/2/3/4 choose · ↵ confirm(?:$| ·|\.\.\.$)`)
	kimiAllowRow   = regexp.MustCompile(`^   ([▶ ]) (\d)\. (.*)$`)
	kimiNumbered   = regexp.MustCompile(`^   ([ \d]{3}\d)(?:  (.*))?$`)
	kimiEditHead   = regexp.MustCompile(`^   (?:\+\d+ )?(?:-\d+ )?(\S.*)$`)
	kimiDiffRow    = regexp.MustCompile(`^   [ \d]{3}\d(?: ([-+ ])(?: (.*))?)?$`)
	kimiAskHint    = regexp.MustCompile(`^   ↑↓ select  1-(\d) / ↵ (choose|toggle)  `)
	kimiTypingHint = regexp.MustCompile(`^   type answer  ↵ save  `)
	kimiReviewHint = regexp.MustCompile(`^   ↑↓ select  1/2 choose  ↵ confirm  `)
	kimiPickRow    = regexp.MustCompile(`^   ([→ ]) \[(\d)\] (.*)$`)
	kimiTickRow    = regexp.MustCompile(`^   \[([ ✓])\] (.*)$`)
)

// kimiDialog reads a dialog of Kimi Code's, which stands between two rules near
// the end of the screen. The older program of that name has others, and they are
// not read.
func kimiDialog(rows []string) *domain.Dialog {
	var lines []string
	for _, r := range rows {
		lines = append(lines, strings.TrimRight(r, " "))
	}
	end := len(lines) - 1
	below := 0
	for ; end >= 0 && !kimiRule.MatchString(lines[end]); end-- {
		if lines[end] == "" {
			continue
		}
		// Only the status may be there, not a prompt that took its place.
		if below++; below > 3 || strings.ContainsAny(lines[end], "╭╰│") {
			return nil
		}
	}
	start := end - 1
	for ; start >= 0 && !kimiRule.MatchString(lines[start]); start-- {
	}
	if start < 0 {
		return nil
	}
	panel := lines[start+1 : end]
	n := len(panel)
	if n < 6 || panel[1] != "" || panel[n-2] != "" {
		return nil
	}
	if title, ok := strings.CutPrefix(panel[0], "   ▶ "); ok {
		if action, known := kimiAllows[title]; known && kimiAllowHint.MatchString(panel[n-1]) {
			return kimiPermission(action, title, panel[2:n-2])
		}
		return nil
	}
	if panel[0] != "  question" || panel[2] == "" || panel[3] != "" {
		return nil
	}
	return kimiAsk(panel[4:n-2], panel[n-1])
}

func (kimi) Read(rows []string) *domain.Dialog { return kimiDialog(rows) }

// kimiPermission goes by how many answers there are, as a command can look like
// more of them.
func kimiPermission(action domain.CallAction, title string, lines []string) *domain.Dialog {
	d := &domain.Dialog{Action: action, Title: title}
	first := len(lines) - len(kimiAnswers)
	if first < 2 || lines[first-1] != "" {
		return nil
	}
	for i, want := range kimiAnswers {
		m := kimiAllowRow.FindStringSubmatch(lines[first+i])
		if m == nil || m[2] != strconv.Itoa(i+1) || m[3] != want {
			return nil
		}
		if m[1] != " " {
			if d.Cursor != 0 {
				return nil
			}
			d.Cursor = i + 1
		}
		d.Rows = append(d.Rows, domain.DialogRow{Number: i + 1, Text: want})
	}
	body := lines[:first-1]
	// The bar beside a body that does not fit.
	if d.Cursor == 0 || slices.ContainsFunc(body, kimiBarred) {
		return nil
	}
	ok := false
	switch action {
	case domain.CallRun:
		ok = kimiCommand(d, body)
	case domain.CallCreate:
		ok = kimiFile(d, body)
	case domain.CallEdit:
		ok = kimiDiff(d, body)
	}
	if !ok {
		return nil
	}
	return d
}

func kimiBarred(line string) bool {
	return strings.HasSuffix(line, "┃") || strings.HasSuffix(line, "│")
}

// kimiCommand has Path be where the command runs. New ends with what the command
// is for, which is indented as a wrapped row is, so only the call tells them
// apart.
func kimiCommand(d *domain.Dialog, body []string) bool {
	dir, ok := strings.CutPrefix(body[0], "   cwd: ")
	if !ok {
		return false
	}
	d.Path = dir
	i := slices.IndexFunc(body, func(l string) bool { return strings.HasPrefix(l, "   $ ") })
	if i < 1 {
		return false
	}
	if i > 1 {
		danger := flat(body[1:i])
		if !strings.HasPrefix(body[1], "   Dangerous: ") {
			return false
		}
		d.Title += " " + danger + "."
	}
	var command strings.Builder
	command.WriteString(strings.TrimPrefix(body[i], "   $ "))
	for _, l := range body[i+1:] {
		if rest, next := strings.CutPrefix(l, "   ·"); next {
			command.WriteString("\n" + strings.TrimPrefix(rest, " "))
			continue
		}
		rest, more := strings.CutPrefix(l, "     ")
		if !more && l != "" {
			return false
		}
		command.WriteString("\n" + rest)
	}
	d.New = command.String()
	d.Text = "$ " + d.New
	return true
}

func kimiFile(d *domain.Dialog, body []string) bool {
	d.Path = strings.TrimPrefix(body[0], "   ")
	var out []string
	for i, l := range body[1:] {
		m := kimiNumbered.FindStringSubmatch(l)
		if m == nil || strings.TrimSpace(m[1]) != strconv.Itoa(i+1) {
			return false
		}
		out = append(out, m[2])
	}
	d.New = strings.Join(out, "\n")
	d.Text = d.New
	return len(out) > 0
}

func kimiDiff(d *domain.Dialog, body []string) bool {
	head := kimiEditHead.FindStringSubmatch(body[0])
	if head == nil {
		return false
	}
	d.Path = head[1]
	var before, after, text []string
	for _, l := range body[1:] {
		m := kimiDiffRow.FindStringSubmatch(l)
		if m == nil {
			return false
		}
		if m[1] != "+" {
			before = append(before, m[2])
		}
		if m[1] != "-" {
			after = append(after, m[2])
		}
		side := m[1]
		if side == "" {
			side = " "
		}
		text = append(text, strings.TrimRight(side+" "+m[2], " "))
	}
	d.Old, d.New = strings.Join(before, "\n"), strings.Join(after, "\n")
	d.Text = strings.Join(text, "\n")
	return len(text) > 0
}

// kimiAsk reads the AskUserQuestion tool's dialog below its tabs. A body that
// does not fit has a bar beside all of it.
func kimiAsk(body []string, hint string) *domain.Dialog {
	barred := !slices.ContainsFunc(body, func(l string) bool { return !kimiBarred(l) })
	if barred {
		body = slices.Clone(body)
		for i, l := range body {
			body[i] = strings.TrimRight(strings.TrimRight(l, "┃│"), " ")
		}
	}
	for len(body) > 0 && body[len(body)-1] == "" {
		body = body[:len(body)-1]
	}
	if kimiReviewHint.MatchString(hint) {
		return kimiSummary(body, barred)
	}
	d := &domain.Dialog{Action: domain.CallAsk, Typing: kimiTypingHint.MatchString(hint)}
	counted := kimiAskHint.FindStringSubmatch(hint)
	gap := slices.Index(body, "")
	if gap < 1 || !strings.HasPrefix(body[0], "  ? ") || counted == nil && !d.Typing {
		return nil
	}
	for _, l := range body[1:gap] {
		if !strings.HasPrefix(l, "    ") {
			return nil
		}
	}
	d.Text = strings.TrimPrefix(flat(body[:gap]), "? ")
	if d.Typing {
		text, guided := strings.CutSuffix(d.Text, " "+kimiGuide)
		if !guided {
			return nil
		}
		d.Text = text
	}
	for _, l := range body[gap+1:] {
		if m := kimiPickRow.FindStringSubmatch(l); m != nil && !d.Multi {
			if m[2] != strconv.Itoa(len(d.Rows)+1) {
				return nil
			}
			d.Rows = append(d.Rows, domain.DialogRow{Number: len(d.Rows) + 1, Text: m[3]})
			if m[1] != " " {
				d.Cursor = len(d.Rows)
			}
			continue
		}
		if m := kimiTickRow.FindStringSubmatch(l); m != nil && (d.Multi || len(d.Rows) == 0) {
			d.Multi = true
			d.Rows = append(d.Rows, domain.DialogRow{Number: len(d.Rows) + 1, Text: m[2], Checked: m[1] == "✓"})
			continue
		}
		if !strings.HasPrefix(l, "       ") || len(d.Rows) == 0 {
			return nil
		}
		d.Rows[len(d.Rows)-1].Text += " " + strings.TrimSpace(l)
	}
	if len(d.Rows) == 0 {
		return nil
	}
	if counted != nil {
		if d.Multi != (counted[2] == "toggle") {
			return nil
		}
		n, _ := strconv.Atoi(counted[1])
		d.Hidden = n - len(d.Rows)
	}
	switch {
	case d.Hidden < 0, d.Hidden > 0 && (!barred || len(d.Rows) == 1):
		return nil
	case d.Hidden > 0:
		// The last one may go on below.
		d.Rows = d.Rows[:len(d.Rows)-1]
		d.Hidden++
	case !strings.HasPrefix(d.Rows[len(d.Rows)-1].Text, "Other"):
		return nil
	}
	return d
}

// kimiSummary reads the last page, which has every question with its answer. One
// that does not fit is scrolled down to where it is submitted.
func kimiSummary(body []string, barred bool) *domain.Dialog {
	d := &domain.Dialog{Action: domain.CallAsk, Review: true}
	ready := slices.Index(body, kimiReady)
	if ready < 1 || ready+2 >= len(body) || body[ready+1] != "" || body[ready-1] != "" {
		return nil
	}
	for i, l := range body[ready+2:] {
		m := kimiPickRow.FindStringSubmatch(l)
		if m == nil || i > 1 || m[2] != strconv.Itoa(i+1) || m[3] != []string{"Submit", "Cancel"}[i] {
			return nil
		}
		d.Rows = append(d.Rows, domain.DialogRow{Number: i + 1, Text: m[3]})
		if m[1] != " " {
			d.Cursor = i + 1
		}
	}
	if d.Hidden = 2 - len(d.Rows); d.Hidden > 0 && !barred {
		return nil
	}
	above := body[:ready-1]
	if len(above) > 0 && above[0] == kimiReview {
		above = above[1:]
	} else if d.Clipped = true; !barred {
		return nil
	}
	if len(above) > 0 && above[0] == kimiUndecided {
		above = above[1:]
	}
	d.Text = flat(above)
	return d
}
