package terminal

import (
	"hash/fnv"
	"regexp"
	"time"
)

// motion judges whether a program works by whether its screen keeps changing,
// for agents whose screen no rule can read. What it takes for a program at rest
// may as well be one that waits for an answer.
type motion struct {
	// of is the process it is about, or 0 while nobody asks.
	of      int
	sampled time.Time
	// shown are the last two screens that differed, the latest first. One that
	// goes back and forth between two, as with a blinking cursor, is at rest.
	shown [2]uint64
	// first and last are when the latest stretch of changes began and ended.
	first, last time.Time
	working     bool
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

	echoExcuse   = 500 * time.Millisecond
	resizeExcuse = time.Second
)

// clockTime is a clock that shows seconds. One that does not changes too seldom
// to matter.
var clockTime = regexp.MustCompile(`\d{1,2}:\d{2}:\d{2}`)

// follow starts afresh for another process.
func (m *motion) follow(pid int) {
	if m.of != pid {
		*m = motion{of: pid}
	}
}

// due reports whether it is time to look at the screen again after output.
func (m *motion) due(now time.Time) bool {
	return m.of != 0 && now.Sub(m.sampled) >= motionSample
}

func (m *motion) excuse(now time.Time, d time.Duration) {
	if until := now.Add(d); until.After(m.excused) {
		m.excused = until
	}
}

func (m *motion) see(rows []string, now time.Time) {
	m.sampled = now
	h := fnv.New64a()
	for _, row := range rows {
		_, _ = h.Write([]byte(clockTime.ReplaceAllLiteralString(row, "")))
		_, _ = h.Write([]byte{'\n'})
	}
	switch sum := h.Sum64(); sum {
	case m.shown[0]:
		return
	case m.shown[1]:
		m.shown[0], m.shown[1] = m.shown[1], m.shown[0]
		return
	default:
		m.shown[0], m.shown[1] = sum, m.shown[0]
	}
	switch {
	case now.Before(m.excused):
		// There is no telling who changed it, so work that goes on is not
		// taken to be over either.
		if m.working {
			m.last = now
		}
		return
	case !m.working && now.Sub(m.last) > motionGap:
		m.first = now
	}
	m.last = now
	m.working = m.working || now.Sub(m.first) >= motionStarts
}

func (m *motion) works(now time.Time) bool {
	if m.working && now.Sub(m.last) >= motionStops {
		m.working = false
	}
	return m.working
}
