package machines

import "time"

const (
	firstWait = time.Second
	maxWait   = 2 * time.Minute
	// settled is how long a connection has to last for the waits to start
	// over, or one that is lost at once would be tried every second.
	settled = time.Minute
)

// retry decides how long to wait before connecting again.
type retry struct{ failed int }

// next doubles from firstWait to maxWait. roll, from 0 to 1, varies it by a
// quarter either way, so that the floes that lost one machine do not all come
// back to it at once.
func (r *retry) next(roll float64) time.Duration {
	wait := maxWait
	if r.failed < 7 {
		wait = firstWait << r.failed
	}
	r.failed++
	return min(time.Duration(float64(wait)*(0.75+roll/2)), maxWait)
}

// lasted takes how long a connection held.
func (r *retry) lasted(d time.Duration) {
	if d >= settled {
		r.failed = 0
	}
}

// slept reports whether this machine was asleep during a step that should have
// taken no longer than step. Only the time of day tells, as Go's clock stops in
// some kinds of sleep and its timers with it.
func slept(before, after time.Time, step time.Duration) bool {
	return after.Round(0).Sub(before.Round(0)) > step+napTime
}

// napTime is more than a busy machine is ever late.
const napTime = 5 * time.Second
