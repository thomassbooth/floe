package e2e

import (
	"bytes"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// slowLink returns a runtime directory whose server is the one in runtime, as
// far away as over a network that takes delay each way.
func slowLink(t *testing.T, runtime string, delay time.Duration) string {
	t.Helper()
	far := runtimeDir(t)
	dir := filepath.Join(far, "floe")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	l, err := net.Listen("unix", filepath.Join(dir, "default.sock"))
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	t.Cleanup(func() {
		l.Close()
		wg.Wait()
	})
	wg.Go(func() {
		for {
			near, err := l.Accept()
			if err != nil {
				return
			}
			server, err := net.Dial("unix", filepath.Join(runtime, "floe", "default.sock"))
			if err != nil {
				near.Close()
				continue
			}
			wg.Go(func() { carry(server, near, delay) })
			wg.Go(func() { carry(near, server, delay) })
		}
	})
	return far
}

// carry copies from one side to the other, each piece delay after it was sent,
// however many are on their way. It closes both once either ends.
func carry(to, from net.Conn, delay time.Duration) {
	type piece struct {
		at   time.Time
		data []byte
	}
	pieces := make(chan piece, 1<<16)
	go func() {
		defer close(pieces)
		for {
			buf := make([]byte, 64*1024)
			n, err := from.Read(buf)
			if n > 0 {
				pieces <- piece{time.Now().Add(delay), buf[:n]}
			}
			if err != nil {
				return
			}
		}
	}()
	for p := range pieces {
		time.Sleep(time.Until(p.at))
		if _, err := to.Write(p.data); err != nil {
			break
		}
	}
	to.Close()
	from.Close()
	for range pieces {
	}
}

// Each update once took a round trip for every window that changed.
func TestAFarServersWindowsKeepMoving(t *testing.T) {
	near := launch(t, 100, 30)
	near.waitPrompts(1)
	near.prefix("|")
	near.waitPrompts(2)
	flood := filepath.Join(benchPrograms(t), floodProgram)
	near.typeLine("clear; " + flood)
	near.waitFor("line 0")
	near.click(10, 10)
	near.typeLine("clear; " + flood)
	near.waitUntil("both windows printing", func(string) bool {
		return strings.Count(near.lines()[5], "line 0") == 2
	})
	near.prefix("d")
	near.waitExit()

	far := launchWith(t, options{w: 100, h: 30, runtime: slowLink(t, near.runtime(), 100*time.Millisecond)})
	far.waitFor("line 0")
	const updates = 40
	var seen atomic.Int64
	done := make(chan struct{})
	far.tapOutput(func(out []byte) {
		n := int64(bytes.Count(out, []byte(frameStart)))
		if was := seen.Add(n) - n; was < updates && was+n >= updates {
			close(done)
		}
	})
	defer far.tapOutput(nil)
	select {
	case <-done: // in about a second
	case <-time.After(6 * time.Second):
		t.Fatalf("drew %d updates in 6 seconds, want %d", seen.Load(), updates)
	}
}
