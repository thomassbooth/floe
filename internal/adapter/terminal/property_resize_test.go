package terminal

import (
	"fmt"
	"math/rand/v2"
	"strings"
	"testing"

	"github.com/thomassbooth/floe/internal/domain"
)

// A line that is in the history keeps its number and its text until it is
// dropped, whatever the program prints and however the window is resized.
func TestPropertyLinesKeepTheirNumbers(t *testing.T) {
	t.Parallel()
	const kept = 12
	sizes := map[string]domain.Size{"lower": {W: 10, H: 2}, "one row": {W: 10, H: 1}, "taller": {W: 10, H: 9}, "narrower": {W: 5, H: 4}, "wider": {W: 20, H: 4}}
	parts := []string{
		"\r\n", "\r\n", "\n\n\n", "世界", "\t\t", "\x1b[200b", "\x1b[41m", "\x1b[m",
		"\x1b[2;3H", "\x1b[K", "\x1b[2J", "\x1b[3J", "\x1b[3S", "\x1b[2T", "\x1b[H\x1b[2L", "\x1b[H\x1b[2M", "\x1b[2;4r", "\x1b[r",
		"\x1bM", "\x1bc", "\x1b[?1049h", "\x1b[?1049l", "\x1b[?1047h", "\x1b[?1047l", "\x1b7", "\x1b8", "\x1b[?69h\x1b[2;5s", "\x1b[?69l", "\x1b[?6h", "\x1b[?6l",
		"lower", "one row", "taller", "narrower", "wider",
	}
	broken := func(steps []string) (why string) {
		defer func() {
			if v := recover(); v != nil {
				why = fmt.Sprint("panic: ", v)
			}
		}()
		size := domain.Size{W: 10, H: 5}
		p := quietPane(size)
		p.emu.SetScrollbackSize(kept)
		seen := map[int]string{}
		liveTop := 0
		for _, step := range steps {
			if to, ok := sizes[step]; ok {
				size = to
				p.resize(size)
			} else {
				p.print(step)
			}
			state := p.state()
			if state.Dropped < 0 || state.Scrollback > kept || state.LiveTop() < liveTop {
				return fmt.Sprintf("after %q the state is %+v, with the screen at %d before", step, state, liveTop)
			}
			liveTop = state.LiveTop()
			now := map[int]string{}
			for i := range state.Scrollback {
				var b strings.Builder
				for x := range 20 {
					if c := p.emu.ScrollbackCellAt(x, i); c != nil {
						b.WriteString(c.Content)
					}
				}
				line := state.Dropped + i
				now[line] = b.String()
				if was, ok := seen[line]; ok && was != now[line] {
					return fmt.Sprintf("after %q line %d went from %q to %q", step, line, was, now[line])
				}
			}
			seen = now
			if g, _ := p.view(domain.Live); g.Size != size || len(g.Cells) != size.W*size.H {
				return fmt.Sprintf("after %q the grid is %v, want %v", step, g.Size, size)
			}
		}
		return ""
	}
	for seed := range uint64(400) {
		steps := drawSteps(rand.New(rand.NewPCG(seed, 4)), parts, 50)
		if broken(steps) != "" {
			steps = fewestSteps(steps, broken)
			t.Fatalf("seed %d: %q: %s", seed, steps, broken(steps))
		}
	}
}

// Nothing a program printed is lost by changing the height of its window, with
// the cursor at the end of the text, nor by running a full-screen program. One
// that is resized until the rows before it no longer fit is left out, for
// TestFoundLinesAreLostWhenTheWindowOfAFullScreenProgramGetsLower.
func TestPropertyAWindowsHeightLosesNoLine(t *testing.T) {
	t.Parallel()
	for seed := range uint64(500) {
		r := rand.New(rand.NewPCG(seed, 5))
		p := quietPane(domain.Size{W: 20, H: 6})
		var want, did []string
		for i := range r.IntN(20) {
			switch height := 1 + r.IntN(9); r.IntN(4) {
			case 0:
				did = append(did, fmt.Sprint("height ", height))
				p.resize(domain.Size{W: 20, H: height})
			case 1:
				lowest := p.emu.CursorPosition().Y + 1
				height = max(height, lowest)
				did = append(did, fmt.Sprint("full-screen program made ", height))
				p.print("\x1b[?1049h\x1b[2J\x1b[Hfull")
				p.resize(domain.Size{W: 20, H: height})
				p.print("\x1b[?1049l")
			default:
				line := fmt.Sprintf("line-宽-%d", i)
				did = append(did, line)
				want = append(want, line)
				p.print(line + "\r\n")
			}
			if got := strings.TrimRight(everyLine(p), "\n"); got != strings.Join(want, "\n") {
				t.Fatalf("seed %d: after %q there is\n%s\nwant\n%s", seed, did, got, strings.Join(want, "\n"))
			}
			if g, _ := p.view(domain.Live); g.Cursor.Y >= g.Size.H {
				t.Fatalf("seed %d: after %q the cursor is at %v of %v", seed, did, g.Cursor, g.Size)
			}
		}
	}
}
