package terminal

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

// film plays a program's screens to a motion, one each time it prints.
type film struct {
	motion
	now time.Time
}

func newFilm() *film {
	f := &film{now: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)}
	f.follow(1)
	return f
}

// play shows a screen every so often for a while.
func (f *film) play(d, every time.Duration, screen func(i int) string) {
	for i := 0; d > 0; d, i = d-every, i+1 {
		f.now = f.now.Add(every)
		if f.due(f.now) {
			f.see(strings.Split(screen(i), "\n"), f.now)
		}
	}
}

func (f *film) rest(d time.Duration) { f.now = f.now.Add(d) }

func (f *film) want(t *testing.T, when string, works bool) {
	t.Helper()
	if got := f.works(f.now); got != works {
		t.Fatalf("%s: works = %v, want %v", when, got, works)
	}
}

func frames(set string) func(int) string {
	runes := []rune(set)
	return func(i int) string { return string(runes[i%len(runes)]) + " Busy\n> " }
}

func TestAScreenThatKeepsChangingIsAtWork(t *testing.T) {
	for name, c := range map[string]struct {
		every  time.Duration
		screen func(int) string
	}{
		"a fast spinner":                 {80 * time.Millisecond, frames("⠋⠙⠹⠸⠼⠴⠦⠧⠇⠏")},
		"a spinner at the watcher's own": {125 * time.Millisecond, frames(`|/-\`)},
		"a very fast one":                {16 * time.Millisecond, frames("⠋⠙⠹⠸⠼⠴⠦⠧⠇⠏")},
		"a timer":                        {time.Second, func(i int) string { return fmt.Sprintf("Working (%ds)", i) }},
		"an answer as it is written":     {200 * time.Millisecond, func(i int) string { return strings.Repeat("word ", i) }},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFilm()
			f.play(3*time.Second, c.every, c.screen)
			f.want(t, "while it changes", true)
			f.rest(motionStops - 2*time.Second)
			f.want(t, "in a pause", true)
			f.rest(2 * time.Second)
			f.want(t, "after a long pause", false)
			f.play(3*time.Second, c.every, c.screen)
			f.want(t, "once it changes again", true)
		})
	}
}

func TestAScreenAtRestIsNotAtWork(t *testing.T) {
	for name, c := range map[string]struct {
		every  time.Duration
		screen func(int) string
	}{
		"a blinking cursor":        {500 * time.Millisecond, frames("█ ")},
		"a clock with seconds":     {time.Second, func(i int) string { return fmt.Sprintf("> \n main  12:%02d:%02d", i/60, i%60) }},
		"the same drawn again":     {100 * time.Millisecond, func(int) string { return "> " }},
		"a status line, sometimes": {4 * time.Second, func(i int) string { return fmt.Sprintf("> \n %d%% left", i) }},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFilm()
			for range 30 {
				f.play(4*time.Second, c.every, c.screen)
				f.want(t, "at rest", false)
			}
		})
	}
}

func TestOneBurstIsNotWork(t *testing.T) {
	f := newFilm()
	f.play(600*time.Millisecond, 100*time.Millisecond, func(i int) string { return fmt.Sprint("line ", i) })
	f.want(t, "after it", false)
}

func TestTypingAndResizesAreNotWork(t *testing.T) {
	f := newFilm()
	typed := func(d time.Duration) {
		for i := 0; d > 0; d, i = d-200*time.Millisecond, i+1 {
			f.rest(200 * time.Millisecond)
			f.excuse(f.now, echoExcuse)
			f.see([]string{"> " + strings.Repeat("x", i)}, f.now.Add(10*time.Millisecond))
		}
	}
	typed(20 * time.Second)
	f.want(t, "while someone types", false)
	f.excuse(f.now, resizeExcuse)
	f.play(resizeExcuse, 100*time.Millisecond, func(i int) string { return fmt.Sprint("redrawn ", i) })
	f.want(t, "after a resize", false)

	f.play(5*time.Second, 100*time.Millisecond, frames("⠋⠙⠹⠸"))
	f.want(t, "at work", true)
	typed(2 * motionStops)
	f.want(t, "at work while someone types", true)
	f.rest(motionStops + time.Second)
	f.want(t, "once all is still", false)
}

func TestAnotherProgramStartsAtRest(t *testing.T) {
	f := newFilm()
	f.play(3*time.Second, 100*time.Millisecond, frames("⠋⠙⠹⠸"))
	f.follow(1)
	f.want(t, "the same program", true)
	f.follow(2)
	f.want(t, "another program", false)
}
