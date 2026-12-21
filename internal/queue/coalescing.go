package queue

import "sync"

// Coalescing is a FIFO queue whose Push never blocks and that drops items
// made stale by newer ones. Each item may carry a key; pushing an item with
// a key removes the queued item with the same key, if any, so a slow
// consumer only ever sees the newest one. The newer item keeps its own
// place in line, which leaves the order of everything else as it was
// pushed. A consumer waits on Ready and then takes items with Pop until
// there are none, so items still queued can be superseded while it is busy
// with earlier ones.
type Coalescing[T any, K comparable] struct {
	key   func(T) (K, bool)
	ready chan struct{}

	mu sync.Mutex
	// items holds the queue from its head; dropped items stay as holes
	// until they reach the head, so superseding one costs no copying.
	items []slot[T]
	// popped counts every item ever taken from the head, which turns a
	// position in items into a stable sequence number and back.
	popped int
	// latest maps each key to the sequence number of its queued item.
	latest map[K]int
}

// slot is a queued item, or the hole left by one that was superseded.
type slot[T any] struct {
	v       T
	dropped bool
}

// NewCoalescing returns an empty queue that uses key to tell which items
// supersede each other. key reports false for items that never do.
func NewCoalescing[T any, K comparable](key func(T) (K, bool)) *Coalescing[T, K] {
	return &Coalescing[T, K]{
		key:    key,
		ready:  make(chan struct{}, 1),
		latest: make(map[K]int),
	}
}

// Push appends v to the queue, drops the queued item it supersedes, and
// wakes the consumer.
func (q *Coalescing[T, K]) Push(v T) {
	q.mu.Lock()
	if k, ok := q.key(v); ok {
		if seq, queued := q.latest[k]; queued {
			q.items[seq-q.popped] = slot[T]{dropped: true}
		}
		q.latest[k] = q.popped + len(q.items)
	}
	q.items = append(q.items, slot[T]{v: v})
	q.mu.Unlock()

	select {
	case q.ready <- struct{}{}:
	default:
	}
}

// Ready receives a value whenever the queue may have items. Several pushes
// can collapse into a single signal, so always Pop until the queue is empty
// after receiving.
func (q *Coalescing[T, K]) Ready() <-chan struct{} {
	return q.ready
}

// Pop removes and returns the oldest item still queued, reporting false
// when there is none.
func (q *Coalescing[T, K]) Pop() (T, bool) {
	q.mu.Lock()
	defer q.mu.Unlock()
	for len(q.items) > 0 {
		s := q.items[0]
		// Clearing the slot lets the item be collected even while the
		// backing array lives on.
		q.items[0] = slot[T]{}
		q.items = q.items[1:]
		q.popped++
		if s.dropped {
			continue
		}
		if k, ok := q.key(s.v); ok {
			// Only the newest item for a key is ever left undropped,
			// so this was the one latest pointed at.
			delete(q.latest, k)
		}
		return s.v, true
	}
	var zero T
	return zero, false
}
