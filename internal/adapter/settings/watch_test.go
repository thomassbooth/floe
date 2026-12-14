package settings

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestWatcherReportsEachChangeOnce(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "keybinds.conf")
	w := Watch(10*time.Millisecond, path, filepath.Join(dir, "floe.conf"))
	defer w.Close()

	// A new file, written in several steps as some editors do.
	os.WriteFile(path, []byte("bind"), 0o644)
	os.WriteFile(path, []byte("bind v split-right\n"), 0o644)
	waitChange(t, w)
	noChange(t, w)

	// Replaced rather than written to, as most editors save.
	tmp := filepath.Join(dir, ".keybinds.conf.swp")
	os.WriteFile(tmp, []byte("bind w split-right\n"), 0o644)
	os.Rename(tmp, path)
	waitChange(t, w)

	os.Remove(path)
	waitChange(t, w)
	noChange(t, w)
}

func waitChange(t *testing.T, w *Watcher) {
	t.Helper()
	select {
	case <-w.Changed():
	case <-time.After(5 * time.Second):
		t.Fatal("no change reported")
	}
}

func noChange(t *testing.T, w *Watcher) {
	t.Helper()
	select {
	case <-w.Changed():
		t.Fatal("a change was reported with nothing changed")
	case <-time.After(100 * time.Millisecond):
	}
}
