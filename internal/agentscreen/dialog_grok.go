package agentscreen

import (
	"regexp"
	"strconv"
	"strings"

	"github.com/thomassbooth/floe/internal/domain"
)

const (
	grokRunTitle    = "Run this command?"
	grokPlaceholder = "Type your answer here"
	// grokTypingBar is the bar while someone types an answer.
	grokTypingBar = "Enter:submit  │  Esc:back"
)

var (
	// The bar says who gets the keys. Without these a digit is typed as text,
	// or goes to the conversation.
	grokAllowBar = regexp.MustCompile(`^([1-9])/([1-9]):select  │  Tab:next option(?:  │|$)`)
	grokAskBar   = regexp.MustCompile(`^Tab:next answer(?:  │|$)`)

	grokAllowRow = regexp.MustCompile(`^([1-9 ]) \([○●]\) (.+)$`)
	// The keys that change what an "Always allow" row covers.
	grokScope  = regexp.MustCompile(`^(?:(?:←|→|←/→|← →) (?:widen|narrow|widen/narrow) scope)?(?: +· +)?(?:e edit pattern)?$`)
	grokReview = regexp.MustCompile(`^Auto-review (?:blocked|couldn't review) this action\.$`)

	grokAskRow = regexp.MustCompile(`^([1-9z]) (?:\(([○●])\)|\[([ x])\]) (.*)$`)
	grokNav    = regexp.MustCompile(`^(?:\[\d/\d\] )?↑/↓ navigate\b.* Enter:(submit|select|edit)$`)
	// 1.0.45 has a scroll bar beside the answers.
	grokScroll = regexp.MustCompile(` +█$`)
)

// grokDialog reads the card at the end of Grok Build's screen, above the bar
// with its keys. A window that is too small hides parts of a card without a
// sign, so the reader and the driver ask for signs that all of it is there.
// Nothing here fits grok-dev, the other program of this name.
func grokDialog(rows []string) *domain.Dialog {
	var lines []string
	for _, r := range rows {
		if r = strings.TrimSpace(r); r != "" {
			lines = append(lines, r)
		}
	}
	if len(lines) == 0 {
		return nil
	}
	bar := lines[len(lines)-1]
	lines = lines[:len(lines)-1]
	first := len(lines)
	for first > 0 && strings.HasPrefix(lines[first-1], "┃") {
		first--
	}
	var card []string
	for _, l := range lines[first:] {
		l = strings.TrimPrefix(l, "┃")
		if l != "" && !strings.HasPrefix(l, "  ") {
			return nil
		}
		card = append(card, strings.TrimPrefix(l, "  "))
	}
	if m := grokAllowBar.FindStringSubmatch(bar); m != nil {
		return grokPermission(card, m[1], m[2])
	}
	if bar == grokTypingBar || grokAskBar.MatchString(bar) {
		return grokAsk(card, bar == grokTypingBar)
	}
	return nil
}

func (grok) Read(rows []string) *domain.Dialog { return grokDialog(rows) }

// grokPermission reads the card that asks to run a command. lowest and highest
// are the numbers that the bar says can be typed.
func grokPermission(card []string, lowest, highest string) *domain.Dialog {
	card = trimBlank(card)
	d := &domain.Dialog{Action: domain.CallRun, Title: grokRunTitle}
	i := 0
	for ; i < len(card) && !grokAllowRow.MatchString(card[i]); i++ {
	}
	// Without marks, as in 1.0.45, a command can hold what looks like an
	// answer. The real ones are below the last blank row then.
	marked := len(card) > 0 && strings.HasPrefix(card[0], "›  ")
	if !marked {
		for i = len(card); i > 0 && card[i-1] != ""; i-- {
		}
	}
	about, answers := trimBlank(card[:i]), card[i:]
	for _, l := range answers {
		if m := grokAllowRow.FindStringSubmatch(l); m != nil {
			n, _ := strconv.Atoi(m[1]) // zero for the row without a number
			d.Rows = append(d.Rows, domain.DialogRow{Number: n, Text: strings.TrimSpace(m[2])})
			if strings.Contains(l[:strings.Index(l, ")")], "●") {
				d.Cursor = n
			}
			continue
		}
		rest, wrapped := strings.CutPrefix(l, "      ")
		if !wrapped || len(d.Rows) == 0 {
			return nil
		}
		d.Rows[len(d.Rows)-1].Text += " " + strings.TrimSpace(rest)
	}
	var numbers []string
	for _, r := range d.Rows {
		if r.Number > 0 {
			numbers = append(numbers, strconv.Itoa(r.Number))
		}
	}
	if len(numbers) == 0 || numbers[0] != lowest || numbers[len(numbers)-1] != highest || len(about) < 2 {
		return nil
	}
	why, note, ok := "", "", false
	if marked {
		why, d.New, note, ok = grokMarked(about)
	} else {
		why, d.New, ok = grokUnmarked(about)
	}
	if !ok || strings.TrimSpace(d.New) == "" {
		return nil
	}
	d.Text = why + "\n\n$ " + d.New
	if note != "" {
		d.Text = note + "\n\n" + d.Text
	}
	return d
}

// grokMarked splits what 1.0.116 shows of a command, where a mark starts each
// of its rows.
func grokMarked(about []string) (why, command, note string, ok bool) {
	why = strings.TrimSpace(strings.TrimPrefix(about[0], "›"))
	i := 1
	for ; i < len(about); i++ {
		if rest, first := strings.CutPrefix(about[i], "│"); first {
			if i > 1 {
				command += "\n"
			}
			command += strings.TrimPrefix(rest, " ")
			continue
		}
		rest, more := strings.CutPrefix(about[i], "┆")
		if !more || i == 1 {
			break
		}
		// A dot stands for the space where a row was wrapped.
		if spaced, dot := strings.CutPrefix(rest, "·"); dot {
			command += " " + spaced
		} else if before, dot := strings.CutSuffix(command, "·"); dot {
			command = before + " " + strings.TrimPrefix(rest, " ")
		} else {
			command += strings.TrimPrefix(rest, " ")
		}
	}
	for _, l := range about[i:] {
		switch {
		case grokReview.MatchString(l) && note == "":
			note = l
		case !grokScope.MatchString(l):
			return "", "", "", false
		}
	}
	return why, command, note, true
}

// grokUnmarked splits what 1.0.45 shows: its title on one row, the command and
// a hint. A command that is not all there does not match its call.
func grokUnmarked(about []string) (why, command string, ok bool) {
	last := len(about) - 1
	if about[last] != "" && grokScope.MatchString(about[last]) {
		about = about[:last]
	}
	if len(about) < 2 {
		return "", "", false
	}
	return about[0], strings.Join(about[1:], "\n"), true
}

// grokAsk reads the card of the ask_user_question tool. The row to type in comes
// last, as if its number were the next, and has no Key while someone types in it.
// Which answer the cursor is on shows only by its color, so Cursor is zero
// there.
func grokAsk(card []string, typing bool) *domain.Dialog {
	card = trimBlank(card)
	d := &domain.Dialog{Action: domain.CallAsk}
	if len(card) == 0 {
		return nil
	}
	nav := grokNav.FindStringSubmatch(card[len(card)-1])
	if nav == nil || typing && nav[1] != "edit" {
		return nil
	}
	var text []string
	typed := false
	for _, l := range trimBlank(card[:len(card)-1]) {
		m := grokAskRow.FindStringSubmatch(l)
		switch {
		case m != nil && typed:
			return nil
		case m != nil:
			multi := m[2] == ""
			if len(d.Rows) > 0 && multi != d.Multi {
				return nil
			}
			d.Multi = multi
			row := domain.DialogRow{Number: len(d.Rows) + 1, Checked: m[2] == "●" || m[3] == "x"}
			if m[1] != "z" {
				if m[1] != strconv.Itoa(row.Number) {
					return nil
				}
				row.Text = strings.TrimSpace(grokScroll.ReplaceAllString(m[4], ""))
				d.Rows = append(d.Rows, row)
				continue
			}
			typed = true
			answer, begun := strings.CutPrefix(m[4], "❯")
			switch {
			case begun:
				row.Text = strings.TrimSpace(answer)
			case m[4] == grokPlaceholder && !typing:
				row.Text = grokPlaceholder
			default:
				return nil
			}
			if !typing {
				row.Key = "z"
			}
			if nav[1] == "edit" {
				d.Cursor = row.Number
			}
			d.Rows = append(d.Rows, row)
		case len(d.Rows) == 0:
			if l != "" {
				text = append(text, l)
			}
		default:
			rest, wrapped := strings.CutPrefix(l, "      ")
			if !wrapped {
				return nil
			}
			d.Rows[len(d.Rows)-1].Text += " " + strings.TrimSpace(grokScroll.ReplaceAllString(rest, ""))
		}
	}
	d.Text = strings.Join(text, " ")
	if !typed || d.Text == "" {
		return nil
	}
	return d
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
