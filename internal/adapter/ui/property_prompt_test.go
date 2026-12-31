package ui

import (
	"math/rand/v2"
	"slices"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/thomassbooth/floe/internal/domain"
)

// Typing in a prompt does to its text what it does to a list of characters with a
// place in it, and the cursor is drawn on the character that typing goes before.
func TestPropertyAPromptEditsWhereItsCursorIs(t *testing.T) {
	t.Parallel()
	fails, n := propFails{t: t}, 0
	// No wide ones: TestFoundThePromptsCursorIsBesideWhereTypingGoes.
	typed := []string{"a", "b", " ", "-", "é"}
	for seed := range propSeeds(100) {
		r := rand.New(rand.NewPCG(seed, 3))
		c := openClient(t, Config{}, minOverlayWidth+r.IntN(60), 1+r.IntN(5))
		label := []string{"rename window", "add machine (user@host)", "x"}[r.IntN(3)]
		p := newPrompt(label, "", func(string) domain.Command { return nil })
		c.m.openOverlay(p)
		var want []rune
		at := 0
		for range r.IntN(60) {
			n++
			k := domain.Key{}
			switch r.IntN(12) {
			case 0:
				k.Code = domain.KeyLeft
				at = max(at-1, 0)
			case 1:
				k.Code = domain.KeyRight
				at = min(at+1, len(want))
			case 2:
				k.Code = domain.KeyHome
				at = 0
			case 3:
				k.Code = domain.KeyEnd
				at = len(want)
			case 4:
				k.Code = domain.KeyBackspace
				if at > 0 {
					at--
					want = slices.Delete(want, at, at+1)
				}
			case 5:
				k.Code = domain.KeyDelete
				if at < len(want) {
					want = slices.Delete(want, at, at+1)
				}
			default:
				k.Text = typed[r.IntN(len(typed))]
				k.Code = []rune(k.Text)[0]
				want = slices.Insert(want, at, k.Code)
				at++
			}
			p.key(&c.m, k)
			if string(p.text) != string(want) || p.at != at {
				fails.add("text %q at %d, want %q at %d", string(p.text), p.at, string(want), at)
				break
			}
			canvas, cursor := c.m.paint()
			if cursor == nil || cursor.Y != c.m.statusBarRow() || cursor.X < 0 || cursor.X >= c.m.width {
				fails.add("cursor %+v on a screen of %d", cursor, c.m.width)
				break
			}
			under := " "
			if at < len(want) {
				under = string(want[at])
			}
			got := canvas.CellAt(cursor.X, cursor.Y)
			if got == nil || got.Content != under {
				fails.add("%d wide, label %q, text %q at %d: the cursor is on %+v, not on %q: %q", c.m.width, label, string(want), at, got, under, row(canvas, cursor.Y))
				break
			}
		}
	}
	fails.done(n)
}

// Whatever the prompt says and has to say, it covers exactly the status bar.
func TestPropertyAPromptIsOneLineOfTheScreen(t *testing.T) {
	t.Parallel()
	fails, n := propFails{t: t}, 0
	for seed := range propSeeds(100) {
		r := rand.New(rand.NewPCG(seed, 4))
		n++
		c := openClient(t, Config{}, minOverlayWidth+r.IntN(100), 3)
		p := newPrompt(propName(r, 20), propText(r, 60), nil)
		p.at = r.IntN(len(p.text) + 1)
		if r.IntN(2) == 0 {
			p.err = propName(r, 40)
		}
		c.m.openOverlay(p)
		canvas, _ := c.m.paint()
		if got := ansi.StringWidth(row(canvas, 2)); got != c.m.width {
			fails.add("%d wide on a screen of %d: %q", got, c.m.width, row(canvas, 2))
		}
		if line := row(canvas, 2); p.err != "" && !strings.Contains(line, "✗") {
			fails.add("%d wide: no reason: %q", c.m.width, line)
		}
	}
	fails.done(n)
}
