package agentscreen

import (
	"hash/fnv"
	"regexp"
	"slices"
	"strings"
	"time"
)

// Motion judges whether a program works by whether its screen keeps changing,
// for agents whose screen no rule can read. What it takes for a program at rest
// may as well be one that waits for an answer.
type Motion struct {
	// of is the process it is about, or 0 while nobody asks.
	of      int
	sampled time.Time
	// shown are the last screens that differed, the latest first. One that goes
	// round between so few, as with a blinking cursor or a small animation, is at
	// rest. turned is when it last did, as after a while without that what was
	// shown before says nothing.
	shown  [3]uint64
	turned time.Time
	// rows are those of the latest.
	rows []string
	// first and last are when the latest stretch of changes began and ended.
	first, last time.Time
	// lines counts the moments at which the program wrote lines, each some time
	// after the one before, and lined is when the last was.
	lines   int
	lined   time.Time
	working bool
	// excused is until when changes are put down to someone typing or a resize.
	excused time.Time
}

const (
	// motionSample is shorter than most spinners' frames. Looking only now and
	// then could meet a spinner at the same frame each time.
	motionSample = 50 * time.Millisecond
	// motionStarts keeps a redraw or a menu from counting as work.
	motionStarts = time.Second
	// motionGap is the longest pause within a stretch of changes that has yet to
	// count as work. A timer that counts seconds is to pass for one.
	motionGap = 1500 * time.Millisecond
	// motionStops bridges the pauses of an agent that works without a spinner,
	// as while a command runs.
	motionStops = 5 * time.Second
	// linesStart is how many times lines must come, no more than linesGap apart,
	// for a program that writes one now and then to count as at work. A greeting
	// and a notice after it are not to.
	linesStart = 3
	linesGap   = 10 * time.Second

	echoExcuse   = 500 * time.Millisecond
	resizeExcuse = time.Second
)

// clockTime is a clock or a timer, as many screens have at rest too. A clock
// without seconds is one as well, though it changes too seldom to matter.
var clockTime = regexp.MustCompile(`\d+:\d{2}(?::\d{2})?`)

// Follow starts afresh for another process, or with 0 for none.
func (m *Motion) Follow(pid int) {
	if m.of != pid {
		*m = Motion{of: pid}
	}
}

// AtWork returns the process that is at work, or 0 if the one that is followed rests.
func (m *Motion) AtWork(now time.Time) int {
	if m.Works(now) {
		return m.of
	}
	return 0
}

// GoOn follows a process that was at work just now by what another Motion saw of it.
func (m *Motion) GoOn(pid int, now time.Time) {
	if *m = (Motion{of: pid}); pid != 0 {
		m.working, m.last = true, now
	}
}

// Due reports whether it is time to look at the screen again after output.
func (m *Motion) Due(now time.Time) bool {
	return m.of != 0 && now.Sub(m.sampled) >= motionSample
}

// Typed puts the changes that follow down to what someone typed.
func (m *Motion) Typed(now time.Time) { m.excuse(now, echoExcuse) }

// Resized puts the changes that follow down to the window's new size.
func (m *Motion) Resized(now time.Time) { m.excuse(now, resizeExcuse) }

func (m *Motion) excuse(now time.Time, d time.Duration) {
	if until := now.Add(d); until.After(m.excused) {
		m.excused = until
	}
}

// See takes in the screen as it is now.
func (m *Motion) See(rows []string, now time.Time) {
	m.sampled = now
	h := fnv.New64a()
	timeless := make([]string, len(rows))
	for i, row := range rows {
		timeless[i] = clockTime.ReplaceAllLiteralString(row, "")
		_, _ = h.Write([]byte(timeless[i]))
		_, _ = h.Write([]byte{'\n'})
	}
	sum := h.Sum64()
	seen := slices.Index(m.shown[:], sum)
	if seen == 0 {
		return
	}
	if now.Sub(m.turned) > motionStops {
		seen, m.shown = -1, [3]uint64{m.shown[0]}
	}
	m.turned = now
	last := seen
	if seen < 0 {
		last = len(m.shown) - 1
	}
	copy(m.shown[1:last+1], m.shown[:last])
	m.shown[0] = sum
	before := m.rows
	m.rows = timeless
	if seen < 0 {
		m.changed(addsLines(before, timeless), now)
	}
}

// changed takes in a screen that was not among the last.
func (m *Motion) changed(wrote bool, now time.Time) {
	if now.Before(m.excused) {
		// There is no telling who changed it, so work that goes on is not
		// taken to be over either.
		if m.working {
			m.last = now
		}
		return
	}
	if !m.working && now.Sub(m.last) > motionGap {
		m.first = now
	}
	m.last = now
	if pause := now.Sub(m.lined); wrote {
		if pause > linesGap {
			m.lines = 0
		}
		if pause > motionGap {
			m.lines++
		}
		m.lined = now
	}
	m.working = m.working || now.Sub(m.first) >= motionStarts || m.lines >= linesStart
}

// Works reports whether the program that is followed is at work.
func (m *Motion) Works(now time.Time) bool {
	stops := motionStops
	if m.lines >= linesStart && now.Sub(m.lined) < linesGap {
		stops = linesGap
	}
	if m.working && now.Sub(m.last) >= stops {
		m.working, m.lines = false, 0
	}
	return m.working
}

// addsLines reports whether a screen has new text that did not take the place of
// what was there: it has more lines, or those it had have moved. A status line
// that says something else is no such thing.
func addsLines(before, after []string) bool {
	at := make(map[string]int, len(before))
	had := 0
	for i, row := range before {
		if row = strings.TrimSpace(row); row != "" {
			if _, twice := at[row]; twice {
				i = -1 // no telling which of them moved
			}
			at[row] = i
			had++
		}
	}
	has, fresh, moved := 0, false, false
	for i, row := range after {
		if row = strings.TrimSpace(row); row == "" {
			continue
		}
		has++
		was, known := at[row]
		fresh = fresh || !known
		moved = moved || known && was > i
	}
	return fresh && had > 0 && (has > had || moved)
}
