package ui

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/thomassbooth/floe/internal/domain"
)

// What shows of a long text fits its room, and is said to be all of it only once
// every line has shown, whichever way the user scrolls, if each step is drawn.
func TestPropertyAQuestionIsReadOnceEveryLineHasShown(t *testing.T) {
	t.Parallel()
	fails, n := propFails{t: t}, 0
	for lines := range 12 {
		for answers := range 6 {
			for room := 1; room < 12; room++ {
				for seed := range uint64(6) {
					n++
					r := rand.New(rand.NewPCG(seed, uint64(lines*1000+answers*100+room)))
					var s said
					s.question = "q"
					for i := range lines {
						s.body = append(s.body, saidLine{text: fmt.Sprint("body ", i)})
					}
					for i := range answers {
						s.answers = append(s.answers, saidLine{text: fmt.Sprint("answer ", i), pick: i + 1})
					}
					var o reading
					seen := map[string]bool{}
					read := false
					now := time.Unix(0, 0)
					for range 500 {
						shown, to := o.fit(now, paneAt{pane: 1}, s, room, lipgloss.NewStyle())
						o.seen(now, to)
						o.handedOver(now, o.drawn)
						now = now.Add(pagePause)
						if len(shown) > max(room, 0) {
							fails.add("%d lines and %d answers in %d rows take %d", lines, answers, room, len(shown))
							break
						}
						for _, l := range shown {
							seen[l.text] = true
						}
						if to.complete {
							read = true
							for _, l := range slices.Concat(s.body, s.answers) {
								if !seen[l.text] {
									fails.add("%d lines and %d answers in %d rows count as read without %q", lines, answers, room, l.text)
									break
								}
							}
							break
						}
						switch r.IntN(4) {
						case 0:
							o.scroll++
						case 1:
							o.scroll = max(o.scroll-1, 0)
						default:
							o.scroll += o.page
						}
					}
					if !read {
						fails.add("%d lines and %d answers in %d rows never count as read", lines, answers, room)
					}
				}
			}
		}
	}
	fails.done(n)
}

// However the user scrolls and resizes, an answer counts only once every word of the
// question and its answers was written to the terminal. Bubble Tea writes the latest
// frame at times of its own, so some are never written, and a slow terminal holds it up.
func TestPropertyAnAnswerCountsOnlyOnceEveryWordWasWritten(t *testing.T) {
	t.Parallel()
	fails, n := propFails{t: t}, 0
	for seed := range uint64(300) {
		n++
		r := rand.New(rand.NewPCG(seed, 3))
		var words []string
		some := func(most int) string {
			from := len(words)
			for range 1 + r.IntN(most) {
				words = append(words, fmt.Sprintf("w%03d", len(words)))
			}
			return strings.Join(words[from:], " ")
		}
		agent := choice("q", some(150))
		item := &agent.Question.ForUser().Items[0]
		agent.Question.ForUser().Kind, item.Header, item.Dir = domain.QuestionPermission, some(3), some(3)
		for range 1 + r.IntN(4) {
			item.Options = append(item.Options, domain.QuestionOption{Label: some(8), Description: some(20)})
		}
		beside := r.IntN(2) == 0
		size := func() (int, int) {
			if beside {
				return 100 + r.IntN(80), 18 + r.IntN(20)
			}
			return 12 + r.IntN(100), 1 + r.IntN(30)
		}
		w, h := size()
		c, now := sheet(t, w, h, choice("before", strings.Repeat("another ", 100), "Yes"), agent)
		c.m.frameInterval = time.Second / 120
		c.m.nextFrame, c.m.framePending = *now, false
		if beside {
			c.m.overlay = newAgentList(&c.m)
		}
		for range r.IntN(4) {
			c.text()
			*now = now.Add(pagePause)
			c.typed(" ")
		}
		if beside {
			c.typed("j")
		} else {
			c.key(tea.Key{Code: tea.KeyTab})
		}
		var seen strings.Builder
		const tick = 20 * time.Millisecond
		next, wrote := now.Add(tick), ""
		write := func(frame string) {
			if frame != wrote {
				wrote = frame
				seen.WriteString(ansi.Strip(frame))
			}
		}
		for step := 0; len(c.answers()) == 0; step++ {
			if step == 3000 {
				fails.add("seed %d: it is never answered", seed)
				break
			}
			had := c.m.frame
			switch r.IntN(12) {
			case 0:
				w, h = size()
				c.send(tea.WindowSizeMsg{Width: w, Height: h})
			case 1:
				c.typed("b")
			case 2, 3:
				c.key(tea.Key{Code: tea.KeyDown})
			default:
				c.typed(" ")
			}
			c.send(frameMsg{})
			if r.IntN(5) == 0 {
				// The terminal takes the last frame slowly, and floe waits to hand over this one.
				write(had)
				*now = now.Add(time.Duration(r.IntN(400)) * time.Millisecond)
				next = now.Add(tick)
			}
			if r.IntN(3) > 0 {
				c.handOver()
			}
			*now = now.Add([]time.Duration{0, 3, 15, 120, 400}[r.IntN(5)] * time.Millisecond)
			for ; !next.After(*now); next = next.Add(tick) {
				write(c.m.frame)
			}
			c.typed("1")
		}
		for _, word := range words {
			if !strings.Contains(seen.String(), word) {
				fails.add("seed %d, %dx%d, in the list %v: read, and %s of %d words was never written", seed, w, h, beside, word, len(words))
				break
			}
		}
	}
	fails.done(n)
}

func propQuestion(r *rand.Rand) domain.Agent {
	text := func(most int) string { return "t" + propText(r, most) }
	var options []string
	for range 1 + r.IntN(4) {
		options = append(options, text(30))
	}
	var lines []string
	for range 1 + r.IntN(6) {
		lines = append(lines, text(60))
	}
	a := choice("q", strings.Join(lines, "\n"), options...)
	for i := range options {
		if r.IntN(2) == 0 {
			a.Question.ForUser().Items[0].Options[i].Description = text(60)
		}
	}
	return a
}

// The sheet fits at every size, and a click on a row of an answer answers with
// the number that is drawn before it.
func TestPropertyAClickOnTheSheetPicksTheAnswerDrawnThere(t *testing.T) {
	t.Parallel()
	fails, n := propFails{t: t}, 0
	for seed := range uint64(100) {
		r := rand.New(rand.NewPCG(seed, 2))
		n++
		w, h := minOverlayWidth+r.IntN(130), 1+r.IntN(40)
		c, now := sheet(t, w, h, propQuestion(r))
		v := c.m.overlay.(*answerSheet).layout(c.m)
		if v.box.H != len(v.lines) || v.box.Y < 0 || v.box.Bottom() != h {
			fails.add("%dx%d: the sheet is at %+v", w, h, v.box)
			continue
		}
		for _, l := range v.lines {
			if ansi.StringWidth(l) != v.box.W {
				fails.add("%dx%d: a line is %d wide, not %d: %q", w, h, ansi.StringWidth(l), v.box.W, ansi.Strip(l))
			}
		}
		if !v.complete {
			continue
		}
		c.text()
		*now = now.Add(time.Second)
		rows := strings.Split(c.text(), "\n")
		margin := min(sheetMargin, w/16)
		number := 0
		for y := v.box.Y; y < h; y++ {
			line := rows[y][min(margin, len(rows[y])):]
			fmt.Sscanf(line, "%d ", &number)
			pick := v.picks[y-v.box.Y]
			if pick == 0 {
				number = 0
				continue
			}
			if number != pick {
				fails.add("%dx%d: row %d says %q and is answer %d", w, h, y, line, pick)
			}
		}
	}
	fails.done(n)
}

// The age of an agent reads the same until the moment that the sidebar waits for,
// and differently from then on.
func TestPropertyAnAgeChangesExactlyWhenItIsDrawnAgain(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	check := func(d time.Duration) {
		t.Helper()
		since := now.Add(-d)
		next := ageChange(since, now)
		was := agentAge(since, now)
		if !next.After(now) || agentAge(since, next.Add(-1)) != was || agentAge(since, next) == was {
			t.Errorf("after %v the age is %q, then %q, and %q when drawn again %v later", d, was, agentAge(since, next.Add(-1)), agentAge(since, next), next.Sub(now))
		}
	}
	for _, unit := range []time.Duration{0, time.Second, time.Minute, time.Hour, 24 * time.Hour} {
		for n := range 70 {
			for _, off := range []time.Duration{-1, 0, 1} {
				check(time.Duration(n)*unit + off)
			}
		}
	}
}
