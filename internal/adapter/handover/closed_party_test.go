package handover

import (
	"testing"

	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/heard"
)

// Else a job in a sandbox cannot go on after an upgrade once the window of one of its agents has closed.
func TestTheSandboxOfAClosedWindowComesBack(t *testing.T) {
	t.Parallel()
	s := example()
	s.Jobs.Jobs[0].Tasks[0].Agent = domain.Party{Name: heard.From(3, "helper"), Left: 3}
	s.Jobs.Jobs[0].Leader = domain.Party{Name: heard.From(3, "helper"), Left: 3}
	f, err := Write(t.TempDir(), s)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	got, err := Read(f)
	if err != nil {
		t.Fatal(err)
	}
	j := got.Jobs.Jobs[0]
	if j.Tasks[0].Agent.Left != 3 || j.Leader.Left != 3 {
		t.Errorf("its agent was in sandbox %d and its leader in %d, where both were in 3", j.Tasks[0].Agent.Left, j.Leader.Left)
	}
}
