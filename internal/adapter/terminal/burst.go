package terminal

import "time"

const (
	// burstGap is the longest pause between two reads of one burst.
	burstGap = time.Millisecond
	// smallRead is what a read returns, at most, when it kept up with the
	// program. macOS holds only about 1 KB for a terminal, so a program that
	// prints a lot must not be made to wait.
	smallRead = 512
	// burstWait lets a few small writes gather. Longer costs less still, but
	// programs that print a lot then take longer: twice as long at 100µs.
	burstWait = 30 * time.Microsecond
)

// burst spots a program that prints many small pieces in quick succession.
// Reading each on its own costs far more than showing it does.
type burst struct {
	last time.Time
}

// wait returns how long to leave the program to it after a read of n bytes
// that ended at now. Output after a pause, such as a key's echo, never waits.
func (b *burst) wait(n int, now time.Time) time.Duration {
	since := now.Sub(b.last)
	b.last = now
	if n > smallRead || since > burstGap {
		return 0
	}
	return burstWait
}
