package service

import (
	"testing"

	"github.com/thomassbooth/floe/internal/domain"
)

// Whether a window will be in a sandbox is settled before a worktree is made for it, by
// the flag or by the user's setting alike. For one that will be, floe makes the worktree
// itself. For one that will not, nothing is made: that is left to whoever asked.
func TestTheWorktreeOfAWindowInASandboxIsMadeByFloe(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		set    domain.Sandboxing
		choice domain.SandboxChoice
		boxed  bool
	}{
		{domain.SandboxingOff, domain.SandboxAsSet, false}, {domain.SandboxingOff, domain.SandboxOn, true},
		{domain.SandboxingAgents, domain.SandboxAsSet, true}, {domain.SandboxingAgents, domain.SandboxOff, false},
		{domain.SandboxingAll, domain.SandboxAsSet, true}, {domain.SandboxingAll, domain.SandboxOff, false},
	} {
		h, user, _, trees := boxedFloe(t)
		count := func() int { trees.mu.Lock(); defer trees.mu.Unlock(); return len(trees.started) }
		h.svc.SetSandboxing(c.set, false)
		replies := user.c.Request(domain.PlantTree{Dir: "/src/lib", Branch: "side", Sandbox: c.choice, Agent: true})
		if !c.boxed {
			if r := result(t, replies); r.Err != nil || r.Tree == nil || *r.Tree != (domain.Planted{}) || count() != 0 {
				t.Errorf("set to %v and asked with %v, it says %+v, %+v after %d requests to git", c.set, c.choice, r, r.Tree, count())
			}
			continue
		}
		made := trees.nth(t, 1)
		if made.Kind != domain.TreeMake || made.Dir != "/src/lib" || made.Branch != "side" {
			t.Fatalf("floe asked git for %+v", made)
		}
		trees.ends.Push(domain.TreeResult{ID: made.ID, Made: "/src-worktrees/side", Created: true, NewBranch: true})
		if r := result(t, replies); r.Err != nil || r.Tree == nil || *r.Tree != (domain.Planted{Boxed: true, Path: "/src-worktrees/side", Created: true, NewBranch: true}) {
			t.Errorf("set to %v and asked with %v, it says %+v, %+v", c.set, c.choice, r, r.Tree)
		}
		// And takes it away again, if the window did not open.
		replies = user.c.Request(domain.PlantTree{Dir: "/src/lib", Branch: "side", Sandbox: domain.SandboxOn, Agent: true, Unmake: true, Made: "/src-worktrees/side", NewBranch: true})
		gone := trees.nth(t, 2)
		if gone.Kind != domain.TreeUnmake || gone.Dir != "/src/lib" || gone.Made != "/src-worktrees/side" || !gone.NewBranch {
			t.Fatalf("to undo it floe asked git for %+v", gone)
		}
		trees.ends.Push(domain.TreeResult{ID: gone.ID, Err: "it has changes"})
		if r := result(t, replies); r.Err == nil {
			t.Error("that git could not remove it is not said")
		}
	}
}
