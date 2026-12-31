package main

import (
	"fmt"
	"syscall"
	"time"

	"github.com/thomassbooth/floe/internal/adapter/socket"
)

const stopTimeout = 10 * time.Second

// killServer stops the server whatever its build.
func killServer() error {
	server, err := defaultPlace().Find()
	if err != nil {
		return err
	}
	return endServer(server)
}

func endServer(server socket.Running) error {
	if err := syscall.Kill(server.PID, syscall.SIGTERM); err != nil {
		return fmt.Errorf("stop the floe server: %w", err)
	}
	deadline := time.Now().Add(stopTimeout)
	for time.Now().Before(deadline) {
		if server.Ended() {
			return nil
		}
		time.Sleep(20 * time.Millisecond)
	}
	return fmt.Errorf("the floe server (process %d) did not stop", server.PID)
}
