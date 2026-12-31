package main

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

// kill-server can come at any moment of a handover, and has to end one server or the other.
func TestASignalToEndIsNeverLost(t *testing.T) {
	ended := make(chan struct{}, 8)
	s := listenForEnd(func() { ended <- struct{}{} })
	told := func() {
		t.Helper()
		select {
		case <-ended:
		case <-time.After(5 * time.Second):
			t.Fatal("the server was not told to end")
		}
	}
	if s.ignore() {
		t.Fatal("a signal came that nobody sent")
	}
	s.listen()
	if err := syscall.Kill(os.Getpid(), syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	told()
	if !s.ignore() {
		t.Error("the handover goes on after the signal")
	}
	told()
}

func TestTheLinkLeadsToTheLastBinary(t *testing.T) {
	t.Parallel()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "bin", "floe")
	manager := filepath.Join(dir, "floe") // as Homebrew has one, which it moves
	for _, version := range []string{"1", "2"} {
		exe := filepath.Join(dir, version)
		if err := os.WriteFile(exe, nil, 0o700); err != nil {
			t.Fatal(err)
		}
		_ = os.Remove(manager)
		if err := os.Symlink(exe, manager); err != nil {
			t.Fatal(err)
		}
		if err := pointTo(link, manager); err != nil {
			t.Fatal(err)
		}
		if got, err := os.Readlink(link); err != nil || got != exe {
			t.Errorf("it leads to %s, %v", got, err)
		}
	}
	if err := pointTo(link, filepath.Join(dir, "gone")); err == nil {
		t.Error("it leads to a binary that is not there")
	}
}
