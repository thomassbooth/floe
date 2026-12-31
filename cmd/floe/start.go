package main

import (
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/thomassbooth/floe/internal/adapter/socket"
	"github.com/thomassbooth/floe/internal/adapter/store"
)

const (
	startTimeout = 10 * time.Second
	// readyFD is the descriptor a new server reports readiness on.
	readyFD = 3
)

// Readiness reports, one line each, that a new server sent its client.
const (
	readyListening = "listening"
	readyRunning   = "running"
)

// defaultPlace is where floe's server is for all but the programs in its windows.
func defaultPlace() socket.Place {
	at := socket.Place{Path: socket.DefaultPath()}
	if path, err := store.DefaultPath(); err == nil {
		at.State = filepath.Dir(path)
	}
	return at
}

func connect(at socket.Place) (net.Conn, error) {
	conn, err := at.Dial()
	if err == nil || hopeless(err) {
		return conn, err
	}
	if err := startServer(); err != nil {
		return nil, err
	}
	// The server is listening, or another client just started one that
	// is about to; give it a moment.
	deadline := time.Now().Add(startTimeout)
	for {
		conn, err := at.Dial()
		if err == nil || hopeless(err) {
			return conn, err
		}
		if time.Now().After(deadline) {
			if _, findErr := at.Find(); findErr == nil {
				return nil, fmt.Errorf("a floe server is running already, but cannot be reached: %w.\nRun \"floe kill-server\" to end it and the programs in it", err)
			}
			return nil, fmt.Errorf("connect to the floe server: %w", err)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// hopeless reports whether a server of our own would be no easier to reach.
func hopeless(err error) bool {
	return errors.Is(err, socket.ErrUnsafe) || errors.Is(err, socket.ErrBlocked)
}

// startServer runs "floe server" in a session of its own, so closing this
// terminal does not stop it, and waits until it is ready.
func startServer() error {
	exe, err := os.Executable()
	if err != nil {
		return fmt.Errorf("start the floe server: %w", err)
	}
	logPath, err := serverLogPath()
	if err != nil {
		return err
	}
	logFile, err := openServerLog(logPath)
	if err != nil {
		return err
	}
	defer logFile.Close()

	r, w, err := os.Pipe()
	if err != nil {
		return fmt.Errorf("start the floe server: %w", err)
	}
	defer r.Close()

	cmd := exec.Command(exe, "server", fmt.Sprintf("--ready-fd=%d", readyFD))
	cmd.Stdout = logFile
	cmd.Stderr = logFile
	cmd.ExtraFiles = []*os.File{w} // becomes readyFD
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	err = cmd.Start()
	_ = w.Close()
	if err != nil {
		return fmt.Errorf("start the floe server: %w", err)
	}
	// Reap the server if it ends while this client still runs.
	go func() { _ = cmd.Wait() }()

	_ = r.SetReadDeadline(time.Now().Add(startTimeout))
	report, err := io.ReadAll(r)
	if errors.Is(err, os.ErrDeadlineExceeded) {
		return fmt.Errorf("the floe server did not start in time; see %s", logPath)
	}
	switch line := strings.TrimSpace(string(report)); line {
	case readyListening, readyRunning:
		return nil
	case "":
		return fmt.Errorf("the floe server stopped while starting; see %s", logPath)
	default:
		return fmt.Errorf("the floe server could not start: %s", line)
	}
}
