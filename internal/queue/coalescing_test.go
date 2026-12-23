package queue

import (
	"slices"
	"testing"
)

// Items with a non-empty key supersede each other.
type item struct {
	key string
	val int
}

func itemKey(it item) (string, bool) { return it.key, it.key != "" }

func popAll(q *Coalescing[item, string]) []item {
	var got []item
	for it, ok := q.Pop(); ok; it, ok = q.Pop() {
		got = append(got, it)
	}
	return got
}

func TestCoalescingKeepsTheNewestItemPerKeyInItsOwnPlace(t *testing.T) {
	q := NewCoalescing(itemKey)
	q.Push(item{key: "a", val: 1})
	q.Push(item{val: 2})
	q.Push(item{key: "b", val: 3})
	q.Push(item{key: "a", val: 4})
	q.Push(item{val: 5})
	q.Push(item{key: "a", val: 6})
	q.Push(item{val: 7})

	want := []item{{val: 2}, {key: "b", val: 3}, {val: 5}, {key: "a", val: 6}, {val: 7}}
	if got := popAll(q); !slices.Equal(got, want) {
		t.Fatalf("popped %v, want %v", got, want)
	}
}

func TestCoalescingNeverSupersedesWhatWasAlreadyTaken(t *testing.T) {
	q := NewCoalescing(itemKey)
	q.Push(item{key: "a", val: 1})
	if got, ok := q.Pop(); !ok || got.val != 1 {
		t.Fatalf("popped %v, %v", got, ok)
	}
	q.Push(item{key: "a", val: 2})
	q.Push(item{val: 3})
	if got, ok := q.Pop(); !ok || got.val != 2 {
		t.Fatalf("a key taken earlier should not hide the next item for it, popped %v, %v", got, ok)
	}

	// Superseding while some items are taken and others wait must still
	// find the right one.
	q.Push(item{key: "a", val: 4})
	q.Push(item{key: "a", val: 5})
	want := []item{{val: 3}, {key: "a", val: 5}}
	if got := popAll(q); !slices.Equal(got, want) {
		t.Fatalf("popped %v, want %v", got, want)
	}
	if _, ok := q.Pop(); ok {
		t.Fatal("the queue should be empty")
	}
}

func TestCoalescingKeepsOrderAndCoalescesSignals(t *testing.T) {
	q := NewCoalescing(itemKey)
	for i := range 1000 {
		q.Push(item{val: i})
	}

	select {
	case <-q.Ready():
	default:
		t.Fatal("expected a ready signal after pushing")
	}
	got := popAll(q)
	if len(got) != 1000 {
		t.Fatalf("popped %d items, want 1000", len(got))
	}
	for i, it := range got {
		if it.val != i {
			t.Fatalf("item %d is %v, out of order", i, it)
		}
	}
	select {
	case <-q.Ready():
		t.Fatal("pushes should collapse into a single ready signal")
	default:
	}
}

func TestALimitLeavesAGapWhereItemsAreLost(t *testing.T) {
	gap := item{val: -1}
	q := NewCoalescing(itemKey).Limit(4, func(it item) bool { return it.key == "" }, gap)
	push := func(from, to int) {
		for i := from; i <= to; i++ {
			q.Push(item{val: i})
		}
	}
	push(1, 6)
	q.Push(item{key: "a", val: 100}) // which the limit is not for
	push(7, 8)
	for range 2 {
		q.Pop()
	}
	push(9, 9) // one place is not room enough
	q.Pop()
	push(10, 12)
	want := []item{{val: 4}, gap, {key: "a", val: 100}, {val: 10}, {val: 11}, gap}
	if got := popAll(q); !slices.Equal(got, want) {
		t.Fatalf("popped %v, want %v", got, want)
	}
	push(13, 13)
	if got := popAll(q); !slices.Equal(got, []item{{val: 13}}) {
		t.Fatalf("popped %v once there was room", got)
	}
}
