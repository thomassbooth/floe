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

// WatchInterval is how often a Watcher looks at its files. A change is
// reported once a file has stayed the same for one interval, so an editor
// that saves in several steps causes one report.
const WatchInterval = 500 * time.Millisecond

// Watcher reports when any of a few small files changes, or the .conf
// files in a watched directory. It reads them
// rather than asking the OS to notify it, so it behaves the same on every
// platform and file system, and an editor that replaces a file instead of
// writing to it is still seen.
type Watcher struct {
	paths   []string
	every   time.Duration
	changed chan struct{}
	stop    chan struct{}
	once    sync.Once
	done    chan struct{}
}

// Watch starts watching paths, checking them every interval. Files that
// do not exist yet are watched for appearing. A path that is a directory
// stands for the .conf files in it, so adding, changing or removing one
// is a change.
func Watch(every time.Duration, paths ...string) *Watcher {
	w := &Watcher{
		paths:   paths,
		every:   every,
		changed: make(chan struct{}, 1),
		stop:    make(chan struct{}),
		done:    make(chan struct{}),
	}
	// The files as they are now are the starting point, so a change made
	// as soon as Watch returns is still seen.
	go w.run(w.read())
	return w
}

// Changed receives once after the files change. Changes that come before
// it is read are folded into one.
func (w *Watcher) Changed() <-chan struct{} { return w.changed }

// Close stops watching.
func (w *Watcher) Close() {
	w.once.Do(func() { close(w.stop) })
	<-w.done
}

// snapshot is what each watched file held, nil for one that is missing or
// unreadable.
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
			// Unreadable counts as a state of its own, so becoming
			// readable again is a change.
			s[i] = []byte{0}
		}
	}
	return s
}

// readConfDir is what the .conf files in dir hold together: each one's
// name and contents, in order of name.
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
