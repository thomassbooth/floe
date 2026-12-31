package agentscreen

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"

	"github.com/thomassbooth/floe/internal/domain"
)

// askedLabels are what agents call options, and words that dialogs have of their own.
var askedLabels = []string{
	"Yes", "No", "Yes, always", "Yes always", "1", "2. Two", "Apple", "Apple, Pear", "Pear", "Use 世界", "e\u0301t\u00e9", "Submit", "Next", "Cancel", "a ✔ b", "[x] c", "- d", "One: two",
}

var askedTexts = []string{"Which one?", "Which color?", "And now 世界?", "1. Go on?", "Sure? (y/n)", "→ or ←?"}

// typedAnswers leave out one that ends with a tick: see TestFoundAnAnswerThatEndsWithATick.
var typedAnswers = []string{"mine", "2", "Yes", "1, 2", "世界 e\u0301", "a b  c", "Apple, Pear", "→", "ok: 1", "a rather long answer of many words, which is not all in the row"}

// askedItems are questions with answers to them that pass Check.
func askedItems(r *rand.Rand) ([]domain.QuestionItem, []domain.Answer) {
	texts, labels := slices.Clone(askedTexts), slices.Clone(askedLabels)
	r.Shuffle(len(texts), func(i, j int) { texts[i], texts[j] = texts[j], texts[i] })
	items := make([]domain.QuestionItem, 1+r.IntN(3))
	answers := make([]domain.Answer, len(items))
	for i := range items {
		it := domain.QuestionItem{Header: fmt.Sprintf("H%d", i), Text: texts[i], Multi: r.IntN(2) == 0, FreeText: true}
		r.Shuffle(len(labels), func(i, j int) { labels[i], labels[j] = labels[j], labels[i] })
		for _, l := range labels[:1+r.IntN(5)] {
			it.Options = append(it.Options, domain.QuestionOption{Label: l, Description: []string{"", "it is so", "No"}[r.IntN(3)]})
		}
		items[i] = it
		switch {
		case r.IntN(3) == 0:
			answers[i].Text = typedAnswers[r.IntN(len(typedAnswers))]
			for it.Multi && slices.ContainsFunc(it.Options, func(o domain.QuestionOption) bool { return o.Label == answers[i].Text }) {
				answers[i].Text += "!" // see TestFoundAnAnswerTypedForMakiThatIsAlsoAnOption
			}
		case it.Multi:
			for n := range it.Options {
				if r.IntN(2) == 0 {
					answers[i].Picks = append(answers[i].Picks, n+1)
				}
			}
			if len(answers[i].Picks) == 0 {
				answers[i].Picks = []int{1}
			}
		default:
			answers[i].Picks = []int{1 + r.IntN(len(it.Options))}
		}
	}
	return items, answers
}

// askingWindow is an agent's window with a question in it.
type askingWindow struct {
	driver Driver
	dialog func() domain.Dialog
	take   func(Step)
	// sent is what the agent got, or nil before that.
	sent func() []string
}

func (w askingWindow) answer(items []domain.QuestionItem, answers []domain.Answer) (steps []string, err error) {
	q, ok := w.driver.Question(domain.ToolCall{ID: "c", Action: domain.CallAsk, Items: items}, w.dialog())
	if !ok {
		return nil, fmt.Errorf("no question on %+v", w.dialog())
	}
	if err := q.Check(answers); err != nil {
		return nil, err
	}
	p := w.driver.Plan(q, answers)
	for range 80 {
		step, err := p.Next(w.dialog())
		if err != nil {
			return steps, err
		}
		steps = append(steps, step.Key.String()+step.Text)
		w.take(step)
		if got := w.sent(); (got != nil) != step.Final {
			return steps, fmt.Errorf("the last step submits it: %v, but the agent got %q", step.Final, got)
		}
		if step.Final {
			return steps, nil
		}
		if !step.Done(w.dialog()) {
			return steps, fmt.Errorf("no effect on %+v", w.dialog())
		}
	}
	return steps, fmt.Errorf("it never ends")
}

// askingWindows are the windows that these tests have for each agent. touched has
// someone begin to answer in it before floe does, and theirs is set if they typed.
func askingWindows(items []domain.QuestionItem, touched *rand.Rand) (out map[string]askingWindow, theirs bool) {
	mess := func(i int) (at int, picks []int, text string) {
		if touched == nil {
			return 0, nil, ""
		}
		for n := range items[i].Options {
			if touched.IntN(3) == 0 && (items[i].Multi || picks == nil) {
				picks = append(picks, n+1)
			}
		}
		if touched.IntN(5) == 0 {
			text = "theirs"
		}
		return touched.IntN(len(items) + 1), picks, text
	}
	cursor := func(at int) int {
		if touched == nil || at == len(items) {
			return 1
		}
		return startRow(touched, items, at)
	}
	several := len(items) > 1

	qw := newQwenWindow(items...)
	km := newFakeKimi(items)
	mk := &makiForm{items: items, cursor: 1, answers: make([][]string, len(items))}
	for i := range items {
		at, picks, text := mess(i)
		qw.picked[i], qw.texts[i] = picks, text
		if at < len(items) || several {
			qw.at, mk.tab = at, at
		}
		km.page = at
		for _, n := range picks {
			km.picked[i][n] = true
			mk.answers[i] = append(mk.answers[i], items[i].Options[n-1].Label)
		}
		if text != "" {
			theirs = true
			km.other[i] = text
			km.picked[i][rowCount(items[i])] = items[i].Multi
		}
	}
	qw.cursor, mk.cursor = cursor(qw.at), cursor(mk.tab)
	out = map[string]askingWindow{
		"qwen": {qwen{}, qw.dialog, qw.press, func() []string {
			if !qw.sent {
				return nil
			}
			var out []string
			for i := range items {
				out = append(out, qw.answer(i))
			}
			return out
		}},
		"kimi": {kimi{}, km.dialog, km.press, func() []string {
			if km.sent == "" {
				return nil
			}
			var out []string
			for i := range items {
				out = append(out, km.answer(i))
			}
			return out
		}},
		"maki": {maki{}, func() domain.Dialog {
			d := mk.shows()
			for i, r := range d.Rows {
				d.Rows[i].Text = strings.TrimSuffix(r.Text, " - ") // of an option without a description
			}
			return d
		}, mk.take, func() []string {
			if !mk.sent {
				return nil
			}
			var out []string
			for i, it := range items {
				var labels []string // in the order of the options, as Maki adds them as picked
				for _, o := range it.Options {
					if slices.Contains(mk.answers[i], o.Label) {
						labels = append(labels, o.Label)
					}
				}
				for _, a := range mk.answers[i] {
					if !slices.Contains(labels, a) {
						labels = append(labels, a)
					}
				}
				out = append(out, strings.Join(labels, ", "))
			}
			return out
		}},
		"claude": newClaudeWindow(items, touched).window(),
	}
	return out, theirs
}

// startRow is where someone left the cursor. In a later question that is not the row to
// type in, as floe does not go back from there.
func startRow(r *rand.Rand, items []domain.QuestionItem, at int) int {
	if at == 0 {
		return 1 + r.IntN(rowCount(items[at]))
	}
	return 1 + r.IntN(len(items[at].Options))
}

// claudeWindow draws the questions of Claude Code as its screens in
// dialog_claude_test.go are, and takes keys as claudePlan says that it does.
type claudeWindow struct {
	items  []domain.QuestionItem
	at     int
	cursor int
	picked []map[int]bool
	texts  []string
	sent   bool
	width  int
}

func newClaudeWindow(items []domain.QuestionItem, touched *rand.Rand) *claudeWindow {
	w := &claudeWindow{items: items, cursor: 1, texts: make([]string, len(items)), width: 100}
	for _, it := range items {
		w.picked = append(w.picked, map[int]bool{})
		if touched == nil {
			continue
		}
		for n := range it.Options {
			if touched.IntN(3) == 0 && (it.Multi || len(w.picked[len(w.picked)-1]) == 0) {
				w.picked[len(w.picked)-1][n+1] = true
			}
		}
	}
	if touched != nil {
		w.width = 40 + touched.IntN(80)
		w.at = touched.IntN(len(items))
		w.cursor = startRow(touched, items, w.at)
	}
	return w
}

func (w *claudeWindow) answer(i int) string {
	a := domain.Answer{Text: w.texts[i]}
	for n := range w.picked[i] {
		a.Picks = append(a.Picks, n)
	}
	return answerText(a, w.items[i])
}

// wrapped breaks text at spaces, with first before the first row and rest before the
// others. The words here are shorter than any width that is tried.
func (w *claudeWindow) wrapped(first, rest, text string) []string {
	rows := []string{first}
	for i, word := range strings.Fields(text) {
		last := &rows[len(rows)-1]
		if i > 0 && len([]rune(*last))+len([]rune(word))+4 > w.width {
			rows = append(rows, rest+word)
			continue
		}
		if i > 0 {
			*last += " "
		}
		*last += word
	}
	return rows
}

func (w *claudeWindow) rows() []string {
	names := "  Ask "
	for i, it := range w.items {
		names += " " + it.Header
		if w.answer(i) != "" {
			names += " ✔"
		}
		names += "  "
	}
	rows := []string{"⏺ before", "", "─" + strings.Repeat("l", w.width-2) + "─", names + " Submit", ""}
	point := func(on bool) string {
		if on {
			return "❯"
		}
		return " "
	}
	const footer = "  ↑/↓ to navigate · enter to confirm · esc to cancel"
	if w.at == len(w.items) {
		for i, it := range w.items {
			rows = append(rows, w.wrapped("  "+it.Header+":  ", "       ", w.answer(i))...)
		}
		return append(rows, "", "  "+point(w.cursor == 1)+" 1. Submit answers", "  "+point(w.cursor == 2)+" 2. Cancel", "", footer)
	}
	it, picked := w.items[w.at], w.picked[w.at]
	rows = append(append(rows, w.wrapped("  ", "  ", it.Text)...), "")
	for n := 1; n <= rowCount(it); n++ {
		label, about, box := claudeEmpty+" else", "", ""
		if n <= len(it.Options) {
			label, about = it.Options[n-1].Label, it.Options[n-1].Description
		} else if w.texts[w.at] != "" {
			label = w.texts[w.at]
		}
		on := picked[n] || n > len(it.Options) && w.texts[w.at] != ""
		if it.Multi {
			box = "[ ] "
			if on {
				box = "[✔] "
			}
		} else if on && n <= len(it.Options) {
			label += " ✔"
		}
		rows = append(rows, w.wrapped(fmt.Sprintf("  %s %d. %s", point(w.cursor == n), n, box), "       "+strings.Repeat(" ", len([]rune(box))), label)...)
		if about != "" {
			rows = append(rows, "       "+strings.Repeat(" ", len([]rune(box)))+about)
		}
	}
	if it.Multi {
		rows = append(rows, "  "+point(w.cursor == rowCount(it)+1)+"    Next")
	}
	return append(rows, "", footer)
}

func (w *claudeWindow) next() {
	w.at, w.cursor, w.sent = w.at+1, 1, len(w.items) == 1
}

func (w *claudeWindow) press(s Step) {
	digit := 0
	if len(s.Key.Text) == 1 && s.Key.Text[0] > '0' && s.Key.Text[0] <= '9' {
		digit = int(s.Key.Text[0] - '0')
	}
	if w.at == len(w.items) {
		switch {
		case digit == 1:
			w.sent = true
		case s.Key.Code == domain.KeyLeft:
			w.at, w.cursor = w.at-1, 1
		}
		return
	}
	it, picked := w.items[w.at], w.picked[w.at]
	field := rowCount(it)
	switch {
	case s.Text != "" || w.cursor == field && digit > 0:
		if w.cursor != field {
			panic("text typed at a list")
		}
		w.texts[w.at] += s.Text + s.Key.Text
	case digit > 0 && it.Multi:
		w.cursor = digit
		if picked[digit] {
			delete(picked, digit)
		} else {
			picked[digit] = true
		}
	case digit > 0:
		clear(picked)
		picked[digit], w.texts[w.at] = true, ""
		w.next()
	case s.Key.Code == domain.KeyUp:
		w.cursor--
	case s.Key.Code == domain.KeyDown:
		w.cursor++
	case s.Key.Code == domain.KeyLeft:
		w.at, w.cursor = w.at-1, 1
	case s.Key.Code == domain.KeyEnter && it.Multi && w.cursor == field:
		w.cursor++
	case s.Key.Code == domain.KeyEnter:
		if !it.Multi {
			clear(picked)
		}
		w.next()
	}
}

func (w *claudeWindow) window() askingWindow {
	return askingWindow{claude{}, func() domain.Dialog {
		if d := claudeDialog(w.rows()); d != nil {
			return *d
		}
		return domain.Dialog{}
	}, w.press, func() []string {
		if !w.sent {
			return nil
		}
		var out []string
		for i := range w.items {
			out = append(out, w.answer(i))
		}
		return out
	}}
}

// An agent gets just the answers that were given. In a window that someone has begun
// to type in, it may also get none.
func TestPropertyAnAgentGetsTheAnswersGiven(t *testing.T) {
	t.Parallel()
	failed, gave, answered := map[string]int{}, map[string]int{}, map[string]int{}
	for seed := range uint64(3000) {
		r := rand.New(rand.NewPCG(seed, 11))
		items, answers := askedItems(r)
		var touched *rand.Rand
		if seed%2 == 1 {
			touched = r
		}
		var want []string
		for i, it := range items {
			want = append(want, answerText(answers[i], it))
		}
		windows, theirs := askingWindows(items, touched)
		for name, w := range windows {
			// Picks can be changed, but for Maki's, where floe leaves what was begun.
			yields := touched == nil || name == "claude" || name != "maki" && !theirs
			steps, err := w.answer(items, answers)
			got := w.sent()
			gave[name]++
			if err == nil {
				answered[name]++
			}
			if (got == nil || slices.Equal(got, want)) && (err == nil || !yields) {
				continue
			}
			if failed[name]++; failed[name] < 4 {
				t.Errorf("%s, seed %d: %v\nanswered %+v by %q: %v\nit got %q, want %q", name, seed, items, answers, steps, err, got, want)
			}
		}
	}
	for name, n := range gave {
		if answered[name] < n/2 {
			t.Errorf("%s was answered only %d of %d times", name, answered[name], n)
		}
	}
	if len(failed) > 0 {
		t.Errorf("failed %v", failed)
	}
}
