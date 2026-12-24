// Package stage names the steps between a program printing and the screen
// showing it, and times them while a profile is recorded.
package stage

import (
	"context"
	"runtime/trace"
	"sync/atomic"
	"time"
)

// Stage is one step of the work, timed by wall clock: a step that waits is as
// slow to the user as one that computes.
type Stage struct {
	name              string
	count, total, max atomic.Int64
}

// The stages, in the order that output passes through them.
var (
	Parse   = &Stage{name: "parse"}
	Handle  = &Stage{name: "handle"}
	Publish = &Stage{name: "publish"}
	Copy    = &Stage{name: "copy"}
	Compare = &Stage{name: "compare"}
	Send    = &Stage{name: "send"}
	Fetch   = &Stage{name: "fetch"}
	Patch   = &Stage{name: "patch"}
	Paint   = &Stage{name: "paint"}
	Render  = &Stage{name: "render"}

	all = []*Stage{Parse, Handle, Publish, Copy, Compare, Send, Fetch, Patch, Paint, Render}
)

// Timing sums up a stage over a recording.
type Timing struct {
	Name       string
	Count      int64
	Total, Max time.Duration
}

// Recording is what one process recorded of itself.
type Recording struct {
	Process string
	// Took is how long it recorded, and CPU the processor time it used.
	Took, CPU time.Duration
	Timings   []Timing
	Files     []string
	// Err says why there is no recording, or only part of one.
	Err string
}

// recording keeps a stage down to one atomic load while nothing is recorded.
var recording atomic.Bool

// Span is a stage under way.
type Span struct {
	stage  *Stage
	start  time.Time
	region *trace.Region
}

// Begin starts timing the stage. The same goroutine must call End.
func (s *Stage) Begin() Span {
	if !recording.Load() {
		return Span{}
	}
	return Span{stage: s, start: time.Now(), region: trace.StartRegion(context.Background(), s.name)}
}

// End counts the span, if it began while recording.
func (sp Span) End() {
	if sp.stage == nil {
		return
	}
	sp.region.End()
	took := int64(time.Since(sp.start))
	sp.stage.count.Add(1)
	sp.stage.total.Add(took)
	for longest := sp.stage.max.Load(); took > longest && !sp.stage.max.CompareAndSwap(longest, took); {
		longest = sp.stage.max.Load()
	}
}

// Start begins a recording. Only one can run at a time.
func Start() {
	for _, s := range all {
		s.count.Store(0)
		s.total.Store(0)
		s.max.Store(0)
	}
	recording.Store(true)
}

// Stop ends the recording and returns the stages this process went through.
func Stop() []Timing {
	recording.Store(false)
	var out []Timing
	for _, s := range all {
		if n := s.count.Load(); n > 0 {
			out = append(out, Timing{Name: s.name, Count: n, Total: time.Duration(s.total.Load()), Max: time.Duration(s.max.Load())})
		}
	}
	return out
}
