package ui

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"time"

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
				if room == 2 && answers == 1 {
					continue // TestFoundAQuestionOnFourRowsCountsAsReadThoughItNeverShows
				}
				for seed := range propSeeds(6) {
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
					for range 500 {
						shown, complete := o.fit(paneAt{pane: 1}, s, room, lipgloss.NewStyle())
						o.seen(time.Time{}, complete)
						if len(shown) > max(room, 0) {
							fails.add("%d lines and %d answers in %d rows take %d", lines, answers, room, len(shown))
							break
						}
						for _, l := range shown {
							seen[l.text] = true
						}
						if complete {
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
			a.Question.Items[0].Options[i].Description = text(60)
		}
	}
	return a
}

// The sheet fits at every size, and a click on a row of an answer answers with
// the number that is drawn before it.
func TestPropertyAClickOnTheSheetPicksTheAnswerDrawnThere(t *testing.T) {
	t.Parallel()
	fails, n := propFails{t: t}, 0
	for seed := range propSeeds(100) {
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
