package agentscreen

import (
	"regexp"
	"slices"
	"strings"

	"github.com/thomassbooth/floe/internal/domain"
)

var (
	mastraTitle = regexp.MustCompile(`^▎ Allow \S+\?$`)
	mastraHint  = regexp.MustCompile(`^ (?:Enter to select|(Space to toggle) · Enter to confirm) · Esc to \S+$`)
	mastraRow   = regexp.MustCompile(`^ ([→ ]) (\S.*)$`)
	// A row where several can be picked, and how one goes on that wraps.
	mastraBox     = regexp.MustCompile(`^ ([→ ]) ([●○]) {3}(\S.*)$`)
	mastraBoxMore = regexp.MustCompile(`^ {7}(\S.*)$`)
	mastraListRow = regexp.MustCompile(`^ ([→ ]) .*\S$`)
	mastraType    = regexp.MustCompile(`^Type your answer below · Esc to \S+$`)
	// The input shows the first character of a command or a mention as its mark.
	mastraInput = regexp.MustCompile(`^ ([→/@!])(?: (.*))?$`)
)

const (
	mastraPick = "Pick an answer below"
	// mastraFull is more rows than the input has in a window that it fills.
	mastraFull = 6
)

// mastraCodeDialog reads what MastraCode asks. That stands in the chat, as a card
// with a bar at its left, and the answers in the panel at the bottom, where its
// input is otherwise.
func mastraCodeDialog(rows []string) *domain.Dialog {
	var lines []string
	for _, r := range rows {
		lines = append(lines, strings.TrimRight(r, " "))
	}
	bottom := lastRule(lines, "▀")
	top := lastRule(lines[:max(bottom, 0)], "▄")
	if top < 0 || bottom-top < 2 {
		return nil
	}
	chat, panel := lines[:top], lines[top+1:bottom]
	if keys, asked := mastraKeys(panel); keys != nil {
		return mastraApproval(chat, keys, asked)
	}
	cards := mastraCards(chat)
	hint := mastraHint.FindStringSubmatch(panel[len(panel)-1])
	if hint == nil {
		if d := mastraTyped(cards, panel); d != nil {
			return d
		}
		if top == 0 {
			return mastraCut(panel)
		}
		return nil
	}
	i := lastCard(cards, func(last string) bool { return last == mastraPick })
	if i < 0 || len(panel) < 3 || panel[len(panel)-2] != "" {
		return nil
	}
	d := &domain.Dialog{Action: domain.CallAsk, Text: mastraText(cards[i]), Multi: hint[1] != ""}
	for _, line := range panel[:len(panel)-2] {
		mark := ""
		if !d.Multi {
			m := mastraRow.FindStringSubmatch(line)
			if m == nil {
				return nil
			}
			mark = m[1]
			d.Rows = append(d.Rows, domain.DialogRow{Text: m[2]})
		} else if m := mastraBox.FindStringSubmatch(line); m != nil {
			mark = m[1]
			d.Rows = append(d.Rows, domain.DialogRow{Text: m[3], Checked: m[2] == "●"})
		} else if m := mastraBoxMore.FindStringSubmatch(line); m != nil && len(d.Rows) > 0 {
			d.Rows[len(d.Rows)-1].Text += "\n" + m[1]
		} else {
			return nil
		}
		if mark == "→" {
			if d.Cursor != 0 {
				return nil
			}
			d.Cursor = len(d.Rows)
		}
	}
	if d.Cursor == 0 {
		return nil
	}
	return d
}

func (mastraCode) Read(rows []string) *domain.Dialog { return mastraCodeDialog(rows) }

func lastRule(lines []string, end string) int {
	for i := len(lines) - 1; i >= 0; i-- {
		if isRule(lines[i], end) {
			return i
		}
	}
	return -1
}

// mastraKeys reads the keys that answer a request to approve a tool, which a
// narrow window has on several rows. asked is set if it asks there and not in the
// chat. The key that turns all approvals off is never to be offered, so that is
// left out.
func mastraKeys(panel []string) (keys []domain.DialogRow, asked bool) {
	const between = "  ·  "
	var rows []string
	for _, row := range panel {
		rows = append(rows, strings.TrimPrefix(row, " "))
	}
	text, asked := strings.CutPrefix(strings.Join(rows, between), "Allow?")
	said := strings.Split(strings.TrimLeft(text, between), between)
	if len(said) != 4 || said[0] != "y yes" || !strings.HasPrefix(said[1], "a always allow ") || said[2] != "Y YOLO" || said[3] != "n no" {
		return nil, false
	}
	for _, s := range []string{said[0], said[1], said[3]} {
		keys = append(keys, domain.DialogRow{Key: s[:1], Text: s[2:]})
	}
	return keys, asked
}

// mastraApproval finds what the keys approve: a card with all that the tool was
// given or, for a question that is still to be asked, how that will look.
func mastraApproval(chat []string, keys []domain.DialogRow, asked bool) *domain.Dialog {
	d := &domain.Dialog{Action: domain.CallUse, Rows: keys}
	if asked {
		// More than one can be waiting, and the first comes first.
		for _, card := range mastraCards(chat) {
			if last := len(card) - 1; card[last] == "…" && strings.TrimSpace(strings.Join(card[:last], "")) != "" {
				d.New = "Allow?\n" + strings.Join(card[:last], "\n")
				return d
			}
		}
		return nil
	}
	for i := len(chat) - 1; i >= 0; i-- {
		if mastraTitle.MatchString(chat[i]) {
			card := mastraCards(chat[i:])[0]
			for j, l := range card {
				card[j] = strings.TrimPrefix(l, "  ")
			}
			d.New = strings.Join(card, "\n")
			return d
		}
	}
	return nil
}

// mastraTyped reads a question whose answer is typed into the input. Its row
// holds what is there so far.
func mastraTyped(cards [][]string, panel []string) *domain.Dialog {
	i := lastCard(cards, mastraType.MatchString)
	m := mastraInput.FindStringSubmatch(panel[0])
	if i < 0 || m == nil {
		return nil
	}
	text := strings.TrimPrefix(m[1], "→") + m[2]
	for _, l := range panel[1:] {
		text += "\n" + strings.TrimPrefix(l, "   ")
	}
	return &domain.Dialog{Action: domain.CallAsk, Text: mastraText(cards[i]), Rows: []domain.DialogRow{{Text: text}}}
}

// mastraCut reads a list that does not fit a short window, which cuts off its
// hint as well as the question. That is enough to tell that it asks something.
func mastraCut(panel []string) *domain.Dialog {
	d := &domain.Dialog{Action: domain.CallAsk, Clipped: true}
	for i, line := range panel {
		m := mastraListRow.FindStringSubmatch(line)
		if m == nil {
			return nil
		}
		d.Rows = append(d.Rows, domain.DialogRow{Text: strings.TrimSpace(strings.TrimPrefix(line[1:], m[1]))})
		if m[1] == "→" {
			if d.Cursor != 0 {
				return nil
			}
			d.Cursor = i + 1
		}
	}
	if d.Cursor == 0 || len(panel) < mastraFull {
		return nil
	}
	return d
}

// mastraCards returns the text of each card in the chat, a line for each row.
func mastraCards(chat []string) (cards [][]string) {
	within := false
	for _, line := range chat {
		text, barred := strings.CutPrefix(line, "▎")
		if barred {
			if !within {
				cards = append(cards, nil)
			}
			last := len(cards) - 1
			cards[last] = append(cards[last], strings.TrimPrefix(text, " "))
		}
		within = barred
	}
	return cards
}

func lastCard(cards [][]string, ends func(last string) bool) int {
	for i, card := range slices.Backward(cards) {
		if ends(card[len(card)-1]) {
			return i
		}
	}
	return -1
}

// mastraText is a card's text without the hint that ends it.
func mastraText(card []string) string {
	return strings.TrimSpace(strings.Join(card[:len(card)-1], "\n"))
}
