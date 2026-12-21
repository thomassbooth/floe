package main

import (
	"errors"
	"fmt"
	"os"
	"os/signal"
	"sync/atomic"
	"syscall"

	tea "charm.land/bubbletea/v2"

	"github.com/thomassbooth/floe/internal/adapter/settings"
	"github.com/thomassbooth/floe/internal/adapter/socket"
	"github.com/thomassbooth/floe/internal/adapter/ui"
	"github.com/thomassbooth/floe/internal/domain"
)

// runClient attaches this terminal to the server with first, which
// attaches to a session or makes one, and shows it until the client
// detaches.
func runClient(first domain.Command) error {
	if os.Getenv(insideEnv) != "" {
		return fmt.Errorf("already inside floe; unset %s to run floe inside itself", insideEnv)
	}
	client, err := dialServer(socket.DefaultPath(), startOne)
	if err != nil {
		return err
	}
	defer client.Close()

	// Ask before taking over the terminal, so a session that does not
	// exist, or a name that is taken, is said plainly on the way out.
	if err := request(client, first).Err; err != nil {
		return err
	}
	files := openConfig()
	defer files.Close()
	// The model decides how often to draw, so that a change to fps applies
	// at once. Bubble Tea only needs to keep up with the fastest allowed;
	// when nothing was drawn its frames cost next to nothing.
	program := tea.NewProgram(ui.New(client, clientOptions(files)), tea.WithFPS(settings.MaxFPS))

	// Closing the terminal sends SIGHUP. The server keeps everything
	// running; just stop showing it.
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, syscall.SIGHUP, syscall.SIGTERM)
	defer signal.Stop(signals)
	stopped := make(chan struct{})
	defer close(stopped)
	var signalled atomic.Bool
	go func() {
		select {
		case <-signals:
			signalled.Store(true)
			program.Kill()
		case <-stopped:
		}
	}()

	final, err := program.Run()
	if err != nil && !(signalled.Load() && errors.Is(err, tea.ErrProgramKilled)) {
		return err
	}
	if m, ok := final.(ui.Model); ok {
		if m.Err != nil {
			return m.Err
		}
		if m.DetachedFrom != "" {
			fmt.Printf("[detached from session %s]\n", m.DetachedFrom)
		}
	}
	return nil
}
