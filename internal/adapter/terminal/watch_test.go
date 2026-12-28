package terminal

import (
	"testing"
	"time"

	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/harness"
)

// Rules that always say something never ask how the screen moves, which costs
// too much to find out for nothing.
func TestOnlyScreensThatRulesMayNotReadAreWatchedForMotion(t *testing.T) {
	t.Parallel()
	for kind, want := range map[string]bool{harness.Claude: false, harness.Codex: false, harness.Pi: true, "mystery": true} {
		t.Run(kind, func(t *testing.T) {
			h := newTestHost(t)
			h.NameAgents([]string{"mystery"}, nil)
			h.Spawn(1, domain.Size{W: 60, H: 10}, "", 0, domain.Program{Args: writeScript(t, kind, "sleep 30")})
			t.Cleanup(func() { h.Kill(1) })
			waitForNotice(t, h, "an agent", func(n domain.PaneNotice) bool { return n.Kind == domain.NoticeAgent && n.Text == kind })
			p, ok := h.pane(1)
			if !ok {
				t.Fatal("the pane has gone")
			}
			p.mu.Lock()
			defer p.mu.Unlock()
			// It is due at some time only while it follows a process.
			if got := p.motion.Due(time.Now().Add(time.Hour)); got != want {
				t.Errorf("watched for motion = %v, want %v", got, want)
			}
		})
	}
}
