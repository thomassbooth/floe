package main

import (
	"bytes"
	"io"
	"log"
	"sync"
	"time"

	"github.com/thomassbooth/floe/internal/queue"
)

const (
	// maxLogHeld is how many bytes wait for a disk that takes none, before
	// further lines are dropped.
	maxLogHeld = 1 << 20
	// logFlushLimit is well under the time kill-server gives the server.
	logFlushLimit = time.Second
)

// serverLog writes the log from a goroutine of its own, since the actor logs
// and must not wait for the disk.
type serverLog struct {
	out   io.Writer
	limit int
	queue *queue.Unbounded[logEntry]

	// mu keeps the lines in the queue in step with the counts.
	mu   sync.Mutex
	held int
	// dropped counts the lines left out since the last note of it. Until that
	// is written no line is taken, so it stands where they are missing.
	dropped int
}

// logEntry is a line, or a flush waiting for those before it.
type logEntry struct {
	line    []byte
	flushed chan<- struct{}
}

func newServerLog(out io.Writer, limit int) *serverLog {
	l := &serverLog{out: out, limit: limit, queue: queue.New[logEntry]()}
	go l.run()
	return l
}

// Write takes one line. It never waits and never fails.
func (l *serverLog) Write(line []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.dropped > 0 || l.held+len(line) > l.limit {
		l.dropped++
		return len(line), nil
	}
	l.held += len(line)
	// The logger uses its buffer again for the next line.
	l.queue.Push(logEntry{line: bytes.Clone(line)})
	return len(line), nil
}

// flush waits until everything logged so far is written, but not for long: a
// stuck disk must not keep the server from stopping.
func (l *serverLog) flush() {
	done := make(chan struct{})
	l.queue.Push(logEntry{flushed: done})
	select {
	case <-done:
	case <-time.After(logFlushLimit):
	}
}

func (l *serverLog) run() {
	for range l.queue.Ready() {
		var flushed []chan<- struct{}
		written := 0
		for _, e := range l.queue.Drain() {
			if e.flushed != nil {
				flushed = append(flushed, e.flushed)
				continue
			}
			_, _ = l.out.Write(e.line)
			written += len(e.line)
		}
		if n := l.caughtUp(written); n > 0 {
			log.New(l.out, log.Prefix(), log.Flags()).Printf("%d lines dropped here, as the log could not be written", n)
		}
		for _, done := range flushed {
			close(done)
		}
	}
}

// caughtUp takes written bytes off those held. Once none are left, it returns
// how many lines were dropped after them.
func (l *serverLog) caughtUp(written int) int {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.held -= written
	if l.held > 0 {
		return 0
	}
	n := l.dropped
	l.dropped = 0
	return n
}
