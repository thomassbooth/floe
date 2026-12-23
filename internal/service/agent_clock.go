package service

import "time"

// agentClock tells when things happen to agents. What their hooks say comes with
// the time on the wall, and news is judged by its time, so if that went back all
// news would count as late until it had caught up. This one stands still instead,
// and goes on from there.
type agentClock struct {
	wall func() time.Time
	last time.Time
	// ahead is how far the wall's clock has been put back so far.
	ahead time.Duration
}

func (c *agentClock) Now() time.Time {
	// Without the monotonic reading, which what hooks say does not have.
	now := c.wall().Round(0).Add(c.ahead)
	if back := c.last.Sub(now); back > 0 {
		c.ahead += back
		now = c.last
	}
	c.last = now
	return now
}

// heard is when something happened that is said to have at a time on the wall.
// Nothing is yet to happen: that was said before the clock went back.
func (c *agentClock) heard(at time.Time) time.Time {
	now := c.Now()
	if at = at.Add(c.ahead); at.After(now) {
		return now
	}
	return at
}

// told is the time on the wall for one of this clock's.
func (c *agentClock) told(at time.Time) time.Time { return at.Add(-c.ahead) }
