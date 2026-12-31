package queue

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"testing"
)

type modelItem struct {
	n    int
	key  string
	step bool
	gap  bool
}

// The queue is the list of what was pushed, without what a newer item of the same key
// replaced. At most so many steps are in it, and where some were lost there is a gap, and
// nowhere else.
func TestPropertyTheQueueIsAListOfTheNewest(t *testing.T) {
	for seed := range uint64(3000) {
		r := rand.New(rand.NewPCG(seed, 1))
		most := 1 + r.IntN(5)
		q := NewCoalescing(func(i modelItem) (string, bool) { return i.key, i.key != "" }).
			Limit(most, func(i modelItem) bool { return i.step }, modelItem{step: true, gap: true})
		// all has everything pushed that was not replaced or taken, lost steps too.
		var all, taken []modelItem
		var did []string
		take := func() bool {
			got, ok := q.Pop()
			if ok {
				taken = append(taken, got)
			}
			return ok
		}
		for n := range r.IntN(60) {
			switch r.IntN(4) {
			case 0:
				take()
				did = append(did, "pop")
			case 1:
				i := modelItem{n: n, key: []string{"a", "b"}[r.IntN(2)]}
				q.Push(i)
				all = append(all, i)
				did = append(did, "push "+i.key)
			default:
				i := modelItem{n: n, step: true}
				q.Push(i)
				all = append(all, i)
				did = append(did, fmt.Sprintf("step %d", n))
			}
			steps, gaps := 0, 0
			for _, s := range q.items {
				if !s.dropped && s.v.gap {
					gaps++
				} else if !s.dropped && s.v.step {
					steps++
				}
			}
			if steps > most || gaps > most {
				t.Fatalf("seed %d: at most %d steps, but %d and %d gaps after %v", seed, most, steps, gaps, did)
			}
		}
		for take() {
		}
		// Each that was pushed was taken, in order, or replaced by a later one of its key, or
		// lost where there is a gap.
		at, inGap, lost := 0, false, 0
		for _, i := range all {
			for at < len(taken) && taken[at].gap {
				at, inGap, lost = at+1, true, 0
			}
			switch {
			case at < len(taken) && taken[at] == i:
				at++
				if i.step {
					if inGap && lost == 0 {
						t.Fatalf("seed %d: a gap before step %d where nothing was lost: %v gave %v", seed, i.n, did, taken)
					}
					inGap = false
				}
			case i.step && inGap:
				lost++
			case i.step:
				t.Fatalf("seed %d: step %d was lost without a gap: %v gave %v", seed, i.n, did, taken)
			case i.key != "" && !slices.ContainsFunc(all, func(o modelItem) bool { return o.key == i.key && o.n > i.n }):
				t.Fatalf("seed %d: the newest %s was lost: %v gave %v", seed, i.key, did, taken)
			}
		}
		if at != len(taken) {
			t.Fatalf("seed %d: %v came too often or out of order: %v gave %v", seed, taken[at:], did, taken)
		}
	}
}
