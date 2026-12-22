package queue

import "sync"

// Coalescing is a non-blocking FIFO queue where pushing an item drops the
// queued one with the same key, so a slow consumer sees only the newest.
// The newer item takes its own place in line.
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
	latest map[K]int
}

type slot[T any] struct {
	v       T
	dropped bool
}

// NewCoalescing returns an empty queue. key reports false for items that
// never supersede each other.
func NewCoalescing[T any, K comparable](key func(T) (K, bool)) *Coalescing[T, K] {
	return &Coalescing[T, K]{
		key:    key,
		ready:  make(chan struct{}, 1),
		latest: make(map[K]int),
	}
}

// Push appends v and drops the queued item it supersedes.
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

// Ready receives when the queue may have items. Pushes collapse into one
// signal, so Pop until empty after receiving.
func (q *Coalescing[T, K]) Ready() <-chan struct{} {
	return q.ready
}

// Pop removes and returns the oldest item still queued.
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
