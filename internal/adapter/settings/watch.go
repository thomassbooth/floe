package settings

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

// WatchInterval is how often a Watcher polls. A change is reported once files
// stay the same for one interval, so a save in several steps reports once.
const WatchInterval = 500 * time.Millisecond

// Watcher reports when any of a few small files changes. It polls, so it works
// the same everywhere and sees editors that replace a file.
type Watcher struct {
	paths   []string
	every   time.Duration
	changed chan struct{}
	stop    chan struct{}
	once    sync.Once
	done    chan struct{}
}

// Watch starts watching paths, which need not exist. A directory stands for
// its .conf files.
func Watch(every time.Duration, paths ...string) *Watcher {
	w := &Watcher{
		paths:   paths,
		every:   every,
		changed: make(chan struct{}, 1),
		stop:    make(chan struct{}),
		done:    make(chan struct{}),
	}
	// Read before returning, so a change made right after Watch is seen.
	go w.run(w.read())
	return w
}

// Changed receives once after the files change, folding changes into one.
func (w *Watcher) Changed() <-chan struct{} { return w.changed }

// Close stops watching.
func (w *Watcher) Close() {
	w.once.Do(func() { close(w.stop) })
	<-w.done
}

// snapshot holds each watched file, nil for one that is missing.
type snapshot [][]byte

func (w *Watcher) read() snapshot {
	s := make(snapshot, len(w.paths))
	for i, p := range w.paths {
		if fi, err := os.Stat(p); err == nil && fi.IsDir() {
			s[i] = readConfDir(p)
			continue
		}
		b, err := os.ReadFile(p)
		switch {
		case err == nil:
			s[i] = b
		case !errors.Is(err, fs.ErrNotExist):
			// Unreadable is its own state, so readable again is a change.
			s[i] = []byte{0}
		}
	}
	return s
}

func readConfDir(dir string) []byte {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return []byte{0}
	}
	b := []byte{1} // an empty directory is not a missing one
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".conf") {
			continue
		}
		content, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			content = []byte{0}
		}
		b = append(b, e.Name()...)
		b = append(b, 0)
		b = append(b, strconv.Itoa(len(content))...)
		b = append(b, 0)
		b = append(b, content...)
	}
	return b
}

func (s snapshot) equal(o snapshot) bool {
	for i := range s {
		if (s[i] == nil) != (o[i] == nil) || !bytes.Equal(s[i], o[i]) {
			return false
		}
	}
	return true
}

func (w *Watcher) run(last snapshot) {
	defer close(w.done)
	t := time.NewTicker(w.every)
	defer t.Stop()
	pending := false
	for {
		select {
		case <-w.stop:
			return
		case <-t.C:
		}
		now := w.read()
		if !now.equal(last) {
			last, pending = now, true
			continue
		}
		if pending {
			pending = false
			select {
			case w.changed <- struct{}{}:
			default:
			}
		}
	}
}
