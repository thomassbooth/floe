package terminal

import (
	"testing"
	"time"
)

func TestOnlySmallPiecesInQuickSuccessionAreLeftToGather(t *testing.T) {
	t.Parallel()
	now := time.Now()
	var b burst
	for _, step := range []struct {
		name   string
		after  time.Duration
		n      int
		gather bool
	}{
		{"the first output", 0, 20, false},
		{"more right after", 10 * time.Microsecond, 20, true},
		{"and more once that gathered", 100 * time.Microsecond, 300, true},
		{"a program that prints faster than it is read", 10 * time.Microsecond, 1024, false},
		{"small again", 10 * time.Microsecond, 20, true},
		{"a key's echo", 50 * time.Millisecond, 1, false},
	} {
		now = now.Add(step.after)
		if got := b.wait(step.n, now) > 0; got != step.gather {
			t.Errorf("%s: left to gather = %v, want %v", step.name, got, step.gather)
		}
	}
}
