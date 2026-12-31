package main

import (
	"fmt"
	"log"
	"math/rand/v2"
	"strings"
	"sync"
	"testing"
)

// gatedDisk takes no write while someone else holds mu.
type gatedDisk struct {
	mu  sync.Mutex
	got strings.Builder
}

func (d *gatedDisk) Write(p []byte) (int, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.got.Write(p)
}

// However often the disk stalls, the log has the lines in order, and where some are
// missing it says how many. Lines are left out only from the first that does not fit on.
func TestTheLogSaysOfEveryLineThatIsMissing(t *testing.T) {
	const limit = 40
	for seed := range uint64(300) {
		r := rand.New(rand.NewPCG(seed, 1))
		disk := &gatedDisk{}
		logs := newServerLog(disk, limit)
		var want strings.Builder
		for stall := range 1 + r.IntN(4) {
			disk.mu.Lock()
			held, dropped := 0, 0
			for i := range r.IntN(10) {
				line := fmt.Sprintf("%d.%d%s\n", stall, i, strings.Repeat("x", r.IntN(15)))
				if dropped > 0 || held+len(line) > limit {
					dropped++
				} else {
					held += len(line)
					want.WriteString(line)
				}
				_, _ = logs.Write([]byte(line))
			}
			disk.mu.Unlock()
			logs.flush()
			if dropped > 0 {
				fmt.Fprintf(&want, "%d lines dropped here, as the log could not be written\n", dropped)
			}
		}
		disk.mu.Lock()
		got := disk.got.String()
		disk.mu.Unlock()
		// The notes have the time before them, as log's own lines do.
		var plain strings.Builder
		for line := range strings.Lines(got) {
			if strings.Contains(line, " lines dropped here") {
				line = line[len("2006/01/02 15:04:05 "):]
			}
			plain.WriteString(line)
		}
		if log.Flags() == log.LstdFlags && plain.String() != want.String() {
			t.Fatalf("seed %d: the log has\n%s\nwant\n%s", seed, got, want.String())
		}
	}
}
