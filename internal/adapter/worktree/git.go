package worktree

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/queue"
)

// requestLimit is far longer than it takes to compare a checkout with a commit, and
// scratchLimit than it takes to check one out.
const (
	requestLimit = time.Minute
	scratchLimit = 10 * time.Minute
)

// Git implements service.Worktrees.
type Git struct {
	ended     *queue.Unbounded[domain.TreeResult]
	scratches scratches
	ask       Ask

	mu      sync.Mutex
	stops   map[domain.CheckID]context.CancelFunc
	closed  bool
	running sync.WaitGroup
}

// NewGit returns what asks git about checkouts; Close ends what it runs. Its own
// checkouts go below scratch, which is all floe's: what an earlier run left there is
// removed. Without that folder it makes none. ask is how it gets to a repository for a
// sandbox, and without it there is no git for one.
func NewGit(scratch string, ask Ask) *Git {
	g := &Git{ended: queue.New[domain.TreeResult](), stops: make(map[domain.CheckID]context.CancelFunc), scratches: newScratches(scratch), ask: ask}
	g.scratches.ask = ask
	g.running.Go(g.scratches.sweep)
	return g
}

// Start implements service.Worktrees.
func (g *Git) Start(r domain.TreeRequest) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.closed {
		return
	}
	limit := requestLimit
	if r.Kind == domain.TreeScratch {
		limit = scratchLimit
	}
	ctx, cancel := context.WithTimeout(context.Background(), limit)
	g.stops[r.ID] = cancel
	g.running.Go(func() {
		result := g.answer(ctx, r)
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			result.Err = "git did not answer within " + domain.Took(limit)
		}
		g.mu.Lock()
		delete(g.stops, r.ID)
		g.mu.Unlock()
		cancel()
		g.ended.Push(result)
	})
}

// Stop implements service.Worktrees.
func (g *Git) Stop(id domain.CheckID) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if stop, ok := g.stops[id]; ok {
		stop()
	}
}

// Ended implements service.Worktrees.
func (g *Git) Ended() <-chan struct{} { return g.ended.Ready() }

// TakeEnded implements service.Worktrees.
func (g *Git) TakeEnded() []domain.TreeResult { return g.ended.Drain() }

// Interrupt implements service.Worktrees. What was made for a request nobody hears of
// goes, as it will be made again.
func (g *Git) Interrupt() {
	g.mu.Lock()
	for _, stop := range g.stops {
		stop()
	}
	g.mu.Unlock()
	g.running.Wait()
	for _, r := range g.ended.Drain() {
		if r.Scratch != "" {
			g.scratches.remove(r.Scratch)
		}
	}
	select {
	case <-g.ended.Ready():
	default:
	}
}

// Close gives up all requests and waits until they have ended. The checkouts that it
// made go too, as nothing of this run works in them any more.
func (g *Git) Close() {
	g.mu.Lock()
	g.closed = true
	for _, stop := range g.stops {
		stop()
	}
	g.mu.Unlock()
	g.running.Wait()
	if g.scratches.run != "" {
		_ = removeAll(g.scratches.run)
	}
}

func (g *Git) answer(ctx context.Context, r domain.TreeRequest) domain.TreeResult {
	out := domain.TreeResult{ID: r.ID}
	if r.Sandbox {
		ctx = forSandbox(ctx, g.ask)
	}
	switch r.Kind {
	case domain.TreeScratch:
		return g.scratches.scratch(ctx, r)
	case domain.TreeDiscard:
		return g.scratches.discard(r)
	case domain.TreeMake:
		made, err := EnsureGuarded(g.ask, r.Dir, r.Branch)
		out.Made, out.Created, out.NewBranch = made.Path, made.Created, made.NewBranch
		if err != nil {
			out.Err = err.Error()
		}
		return out
	case domain.TreeUnmake:
		if err := UndoGuarded(g.ask, r.Dir, r.Branch, Result{Path: r.Made, Created: true, NewBranch: r.NewBranch}); err != nil {
			out.Err = err.Error()
		}
		return out
	}
	if r.Kind != domain.TreeHead && (r.Kind != domain.TreeChanges || r.Commit == "") {
		out.Err = "floe does not know what to ask git"
		return out
	}
	l, err := List(ctx, r.Dir, r.Repo, r.Commit)
	if err != nil {
		out.Err = err.Error()
		return out
	}
	out.Head, out.Branch, out.Paths, out.Links = l.Head, l.Branch, l.Paths, l.Links
	if r.Uncommitted {
		loose := l
		if r.Commit != "" {
			if loose, err = List(ctx, r.Dir, r.Repo, ""); err != nil {
				out.Err = err.Error()
				return out
			}
		}
		out.Uncommitted = loose.Paths
	}
	if r.First != "" {
		first, err := List(ctx, r.Dir, r.Repo, r.First)
		if err != nil {
			out.Err = err.Error()
			return out
		}
		out.FirstPaths = first.Paths
	}
	var known []string
	for _, commit := range r.Merged {
		// A commit that git cannot tell of spares the task nothing, which costs it at most.
		if merged, err := List(ctx, r.Dir, r.Repo, commit); err == nil {
			out.Merged = append(out.Merged, domain.TreeMerged{Commits: []string{commit}, Paths: merged.Paths})
			known = append(known, commit)
		} else if ctx.Err() != nil {
			out.Err = err.Error()
			return out
		}
	}
	// And what git itself makes of them together, for a file that more than one changed.
	if paths, ok, err := MergeOf(ctx, r.Dir, r.Repo, known); ok {
		out.Merged = append(out.Merged, domain.TreeMerged{Commits: known, Paths: paths})
	} else if err != nil && ctx.Err() != nil {
		out.Err = err.Error()
	}
	return out
}
