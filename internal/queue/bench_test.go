package queue

import "testing"

// The benchmarks model a client that has fallen behind: every round
// queues a layout for one of a few sessions and an event that must be
// kept, then the consumer takes everything.

const backlog = 256

func BenchmarkUnboundedBacklog(b *testing.B) {
	q := New[item]()
	delivered := 0
	for b.Loop() {
		for i := range backlog {
			q.Push(item{key: sessionKeys[i%len(sessionKeys)], val: i})
			q.Push(item{val: i})
		}
		delivered += len(q.Drain())
	}
	b.ReportMetric(float64(delivered)/float64(b.N), "delivered/op")
}

func BenchmarkCoalescingBacklog(b *testing.B) {
	q := NewCoalescing(itemKey)
	delivered := 0
	for b.Loop() {
		for i := range backlog {
			q.Push(item{key: sessionKeys[i%len(sessionKeys)], val: i})
			q.Push(item{val: i})
		}
		for _, ok := q.Pop(); ok; _, ok = q.Pop() {
			delivered++
		}
	}
	b.ReportMetric(float64(delivered)/float64(b.N), "delivered/op")
}

var sessionKeys = []string{"1", "2", "3"}
