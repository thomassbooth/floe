package remote

import (
	"io"
	"sync"
	"sync/atomic"
	"time"
)

// pingEvery is how often a client on another machine pings. It is a string so
// that the end-to-end tests can build a floe with a shorter one.
var pingEvery = "5s"

const (
	// clientPings and serverPings are how many pings' time without a word
	// from the other side makes it silent. The server waits longer, as its
	// client can tell the user and it cannot.
	clientPings = 2
	serverPings = 3
	// pingSteps is how many times between pings a pulse looks whether
	// anything came, and so how precise it is.
	pingSteps = 5
)

func pingInterval() time.Duration {
	d, err := time.ParseDuration(pingEvery)
	if err != nil || d <= 0 {
		panic("remote: pingEvery is not a duration: " + pingEvery)
	}
	return d
}

// pulse tells a connection that is only quiet from one whose other side no
// longer answers. Anything that arrives counts, even part of a message.
type pulse struct {
	every time.Duration
	pings int
	// changed is told when the other side falls silent, and when it is back.
	changed func(silent bool)

	heard  atomic.Bool
	silent atomic.Bool

	mu sync.Mutex
	// quiet is how many steps passed since something came. It counts steps
	// rather than time, since a clock can run on while this machine sleeps.
	quiet int
}

func (p *pulse) hear() {
	p.heard.Store(true)
	if p.silent.Load() {
		p.mu.Lock()
		defer p.mu.Unlock()
		p.set(false)
	}
}

// set must be called with mu held.
func (p *pulse) set(silent bool) {
	if p.silent.Load() != silent {
		p.silent.Store(silent)
		p.changed(silent)
	}
}

// step takes slept if this machine was asleep, or this process stopped, just
// before. The other side then gets its full time to answer again.
func (p *pulse) step(slept bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	switch {
	case p.heard.Swap(false):
		p.quiet = 0
		p.set(false)
	case slept:
		p.quiet = 0
	default:
		p.quiet++
		if p.quiet >= p.pings*pingSteps {
			p.set(true)
		}
	}
}

// run watches until done is closed, and calls ping, if not nil, as often as it
// is due.
func (p *pulse) run(done <-chan struct{}, ping func()) {
	step := p.every / pingSteps
	ticker := time.NewTicker(step)
	defer ticker.Stop()
	// Go's own clock stops in some kinds of sleep, so only the time of day
	// tells that there was one.
	wall := func() time.Time { return time.Now().Round(0) }
	last := wall()
	for n := 1; ; n++ {
		select {
		case <-done:
			return
		case <-ticker.C:
		}
		now := wall()
		slept := now.Sub(last) > pingSteps*step
		last = now
		p.step(slept)
		if ping != nil && (slept || n >= pingSteps) {
			ping()
			n = 0
		}
	}
}

// hearing tells a pulse of all that arrives.
type hearing struct {
	io.ReadWriteCloser
	pulse *pulse
}

func (h hearing) Read(b []byte) (int, error) {
	n, err := h.ReadWriteCloser.Read(b)
	if n > 0 {
		h.pulse.hear()
	}
	return n, err
}
