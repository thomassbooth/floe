package main

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/thomassbooth/floe/internal/adapter/handover"
	"github.com/thomassbooth/floe/internal/adapter/remote"
	"github.com/thomassbooth/floe/internal/adapter/socket"
	"github.com/thomassbooth/floe/internal/domain"
)

// The program of a window can end while floe is upgraded, which the next server hears of as it
// takes the windows over.
func TestAGateGoesWithAWindowThatEndsDuringAnUpgrade(t *testing.T) {
	dir, err := os.MkdirTemp("/tmp", "floe-gates") // short, as a socket's path has to be
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	path := filepath.Join(dir, "s")
	sockets, err := socket.NewGates(path)
	if err != nil {
		t.Fatal(err)
	}
	from := &handover.State{}
	for pane := range domain.PaneID(2) {
		gate, err := sockets.Open()
		if err != nil {
			t.Fatal(err)
		}
		defer gate.Listener.Close()
		f, err := gate.Listener.File()
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		fd, err := syscall.Dup(int(f.Fd()))
		if err != nil {
			t.Fatal(err)
		}
		from.Gates = append(from.Gates, handover.Gate{Pane: pane + 1, Path: gate.Path, Listener: fd})
	}

	g := openGates(path, from)
	defer g.shutdown()
	g.close(1)
	early, err := socket.DialGate(from.Gates[1].Path)
	if err != nil {
		t.Fatal(err)
	}
	defer early.Close()
	_ = early.SetReadDeadline(time.Now().Add(50 * time.Millisecond))
	if _, err := early.Read(make([]byte, 1)); !errors.Is(err, os.ErrDeadlineExceeded) {
		t.Errorf("it does not wait for the server to begin: %v", err)
	}
	asks := make(chan domain.PaneID, 1)
	g.begin(func(pane domain.PaneID, _ int) remote.Confined {
		asks <- pane
		panic("the test ends the connection")
	})
	select {
	case pane := <-asks:
		if pane != 2 {
			t.Errorf("window 2's gate is taken for that of %d", pane)
		}
	case <-time.After(5 * time.Second):
		t.Error("one that connected early was forgotten")
	}
	if _, err := os.Stat(from.Gates[0].Path); !os.IsNotExist(err) {
		t.Errorf("the window that ended still has its gate (%v)", err)
	}
}
