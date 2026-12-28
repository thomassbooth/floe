package ui

import (
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
)

// busyClient has a clock of its own, and draws that take drawTime of it.
type busyClient struct {
	*client
	now time.Time
	// timers holds when each timer the client asked for goes off.
	timers   []timer
	drawTime time.Duration
	// quiet is set for panes that do not change.
	quiet bool
	// draws is when each draw began.
	draws []time.Time
}

type timer struct {
	at  time.Time
	msg tea.Msg
}

func newBusyClient(t *testing.T, drawTime time.Duration) *busyClient {
	b := &busyClient{client: newClient(t), drawTime: drawTime}
	b.now = time.Now().Add(time.Minute) // well after the last frame
	b.m.now = func() time.Time { return b.now }
	b.m.after = func(d time.Duration, msg tea.Msg) tea.Cmd {
		b.timers = append(b.timers, timer{b.now.Add(d), msg})
		return nil
	}
	b.backend.onGrid = func() { b.now = b.now.Add(b.drawTime) }
	return b
}

func (b *busyClient) deliver(msg tea.Msg) {
	b.t.Helper()
	at, slot := b.now, b.m.nextFrame
	b.send(msg)
	if b.m.nextFrame != slot {
		b.draws = append(b.draws, at)
	}
}

func (b *busyClient) typeKey() {
	b.t.Helper()
	b.deliver(tea.KeyPressMsg{Code: 'a', Text: "a"})
}

// runPastADraw leaves the client a whole frame away from its next slot.
func (b *busyClient) runPastADraw() {
	b.t.Helper()
	b.run(100 * time.Millisecond)
	for b.draws = nil; len(b.draws) == 0; {
		b.run(100 * time.Microsecond)
	}
	b.draws = nil
}

// run lets d pass, with some pane changing all the while.
func (b *busyClient) run(d time.Duration) {
	b.t.Helper()
	const step = 100 * time.Microsecond
	for end := b.now.Add(d); b.now.Before(end); b.now = b.now.Add(step) {
		var due []tea.Msg
		var later []timer
		for _, tm := range b.timers {
			if tm.at.After(b.now) {
				later = append(later, tm)
			} else {
				due = append(due, tm.msg)
			}
		}
		b.timers = later
		for _, msg := range due {
			b.deliver(msg)
		}
		if b.m.listening && !b.quiet {
			b.deliver(changedMsg{})
		}
	}
}

func TestSlowDrawsDoNotLowerTheFrameRate(t *testing.T) {
	t.Parallel()
	b := newBusyClient(t, 2*time.Millisecond)
	b.run(time.Second)
	if n := len(b.draws); n < 59 || n > 61 {
		t.Fatalf("drew %d times in a second, want 60", n)
	}
}

func TestDrawingDoesNotCatchUpAfterAStall(t *testing.T) {
	t.Parallel()
	b := newBusyClient(t, 0)
	b.run(100 * time.Millisecond)
	b.now = b.now.Add(500 * time.Millisecond) // the terminal was suspended, say
	b.draws = nil
	b.run(100 * time.Millisecond)
	if n := len(b.draws); n > 7 {
		t.Fatalf("drew %d times in the 100ms after a stall, want at most 7", n)
	}
}

func TestATypedKeyShowsWithoutWaitingForTheNextFrame(t *testing.T) {
	t.Parallel()
	b := newBusyClient(t, 0)
	b.runPastADraw()

	typed := b.now
	b.typeKey()
	b.backend.screen = "a"
	b.run(50 * time.Millisecond)
	if wait := b.draws[0].Sub(typed); wait > 5*time.Millisecond {
		t.Fatalf("the key showed after %v, want within 5ms", wait)
	}
}

// A program slow to answer must not have its frame spent before it does.
func TestAKeyNotYetAnsweredDoesNotDelayTheNextFrame(t *testing.T) {
	t.Parallel()
	b := newBusyClient(t, 0)
	b.backend.screen = "$"
	b.runPastADraw()
	next := b.m.nextFrame
	b.typeKey()
	b.run(20 * time.Millisecond)
	if late := b.draws[0].Sub(next).Abs(); late > time.Millisecond {
		t.Fatalf("drew %v off the frame that was due", late)
	}
}

func TestTypingNeverDrawsMoreOftenThanTheFrameRate(t *testing.T) {
	t.Parallel()
	b := newBusyClient(t, 0)
	for i := range 200 { // a key every 5ms, each one answered
		b.typeKey()
		b.backend.screen = string(rune('a' + i%2))
		b.run(5 * time.Millisecond)
	}
	if n := len(b.draws); n > 62 {
		t.Fatalf("drew %d times in a second, want no more than 60", n)
	}
}

// The key itself draws before the program has answered, which takes the slot.
func TestAKeyTypedAtRestShowsWithoutWaitingForTheNextFrame(t *testing.T) {
	t.Parallel()
	b := newBusyClient(t, 0)
	b.quiet = true
	typed := b.now
	b.typeKey()
	b.now = b.now.Add(time.Millisecond)
	b.backend.screen = "a"
	b.deliver(changedMsg{})
	b.run(50 * time.Millisecond)
	if len(b.draws) != 2 {
		t.Fatalf("drew %d times, want for the key and for its answer", len(b.draws))
	}
	if wait := b.draws[1].Sub(typed); wait > 5*time.Millisecond {
		t.Fatalf("the key showed after %v, want within 5ms", wait)
	}
}
