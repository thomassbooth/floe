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
	limit  *limit[T]
}

type slot[T any] struct {
	v       T
	dropped bool
}

// limit is for items that each count, but not at any price.
type limit[T any] struct {
	on     func(T) bool
	max    int
	gap    T
	queued int
	// losing is set from the item that did not fit until there is room again.
	losing bool
}

// admit returns what to queue for v, if anything.
func (l *limit[T]) admit(v T) (T, bool) {
	if l == nil || !l.on(v) {
		return v, true
	}
	switch {
	// Room for one alone would have a slow consumer see little but gaps.
	case l.losing && l.queued > l.max/2:
		return v, false
	case l.queued >= l.max:
		v, l.losing = l.gap, true
	default:
		l.losing = false
	}
	l.queued++
	return v, true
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

// Limit keeps at most max of the items on is true of, which must not supersede
// each other. What does not fit is lost, and one gap, for which on is true as
// well, takes its place in line on top of those. Call it before the first Push.
func (q *Coalescing[T, K]) Limit(max int, on func(T) bool, gap T) *Coalescing[T, K] {
	q.limit = &limit[T]{on: on, max: max, gap: gap}
	return q
}

// Push appends v and drops the queued item it supersedes.
func (q *Coalescing[T, K]) Push(v T) {
	q.mu.Lock()
	v, fits := q.limit.admit(v)
	if !fits {
		q.mu.Unlock()
		return
	}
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
		if q.limit != nil && q.limit.on(s.v) {
			q.limit.queued--
		}
		return s.v, true
	}
	var zero T
	return zero, false
}
