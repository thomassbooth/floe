package main

import (
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// stallingDisk takes no write until it is released.
type stallingDisk struct {
	moving  chan struct{}
	writing chan struct{} // receives when a write has begun

	mu  sync.Mutex
	got strings.Builder
}

func newStallingDisk(t *testing.T) *stallingDisk {
	d := &stallingDisk{moving: make(chan struct{}), writing: make(chan struct{}, 1)}
	t.Cleanup(d.release)
	return d
}

func (d *stallingDisk) release() {
	select {
	case <-d.moving:
	default:
		close(d.moving)
	}
}

func (d *stallingDisk) Write(p []byte) (int, error) {
	select {
	case d.writing <- struct{}{}:
	default:
	}
	<-d.moving
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.got.Write(p)
}

func (d *stallingDisk) String() string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.got.String()
}

// within fails the test, rather than hang it, if f waits for the disk.
func within(t *testing.T, limit time.Duration, f func()) {
	t.Helper()
	done := make(chan struct{})
	go func() {
		defer close(done)
		f()
	}()
	select {
	case <-done:
	case <-time.After(limit):
		t.Fatalf("still waiting after %v", limit)
	}
}

func TestLoggingDoesNotWaitForTheDisk(t *testing.T) {
	disk := newStallingDisk(t)
	logs := newServerLog(disk, maxLogHeld)
	// A logger writes every line from the same buffer.
	logger := log.New(logs, "", 0)
	within(t, 5*time.Second, func() {
		for i := range 100 {
			logger.Printf("line %d", i)
		}
	})
	disk.release()
	logs.flush()

	var want strings.Builder
	for i := range 100 {
		fmt.Fprintf(&want, "line %d\n", i)
	}
	if got := disk.String(); got != want.String() {
		t.Fatalf("wrote:\n%s", got)
	}
}

func TestTheLogSaysHowManyLinesAreMissingAndWhere(t *testing.T) {
	disk := newStallingDisk(t)
	logs := newServerLog(disk, len("line 0\n")*3)
	logger := log.New(logs, "", 0)
	for i := range 10 {
		logger.Printf("line %d", i)
	}
	disk.release()
	logs.flush()
	logger.Print("after")
	logs.flush()

	lines := strings.Split(strings.TrimSpace(disk.String()), "\n")
	if len(lines) != 5 || lines[0] != "line 0" || lines[2] != "line 2" || !strings.Contains(lines[3], "7 lines dropped") || lines[4] != "after" {
		t.Fatalf("wrote %q", lines)
	}
}

func TestFlushingGivesUpOnAStuckDisk(t *testing.T) {
	disk := newStallingDisk(t)
	logs := newServerLog(disk, maxLogHeld)
	log.New(logs, "", 0).Print("stuck")
	<-disk.writing
	within(t, logFlushLimit+5*time.Second, logs.flush)
}

// panicEnv makes this test program log and then panic, as the actor would.
const panicEnv = "FLOE_TEST_PANIC"

func TestAPanicFollowsWhatWasLoggedBeforeIt(t *testing.T) {
	const lines = 5000
	if os.Getenv(panicEnv) != "" {
		logs := newServerLog(os.Stderr, maxLogHeld)
		logger := log.New(logs, "", 0)
		go func() {
			defer logs.flush()
			for i := range lines {
				logger.Printf("line %d", i)
			}
			panic("as asked")
		}()
		select {}
	}
	cmd := exec.Command(os.Args[0], "-test.run=^"+t.Name()+"$")
	cmd.Env = append(os.Environ(), panicEnv+"=1")
	out, err := cmd.CombinedOutput()
	if err == nil {
		t.Fatal("it did not panic")
	}
	last, crash := strings.Index(string(out), fmt.Sprintf("line %d\n", lines-1)), strings.Index(string(out), "panic: as asked")
	if last < 0 || crash < last {
		t.Fatalf("the last line is at %d and the panic at %d of:\n%.2000s", last, crash, out)
	}
}

func TestALogGrownLargeIsPutAsideForANewOne(t *testing.T) {
	path := filepath.Join(t.TempDir(), "server.log")
	if err := os.WriteFile(path, make([]byte, maxServerLog+1), 0o600); err != nil {
		t.Fatal(err)
	}
	f, err := openServerLog(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if info, err := os.Stat(path); err != nil || info.Size() != 0 {
		t.Fatalf("the new log: %v, %v", info, err)
	}
	if info, err := os.Stat(path + ".old"); err != nil || info.Size() != maxServerLog+1 {
		t.Fatalf("the log put aside: %v, %v", info, err)
	}
}
