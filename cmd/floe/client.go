package main

import (
	"errors"
	"fmt"
	"os"
	"os/signal"
	"sync/atomic"
	"syscall"

	tea "charm.land/bubbletea/v2"

	"github.com/thomassbooth/floe/internal/adapter/cli"
	"github.com/thomassbooth/floe/internal/adapter/settings"
	"github.com/thomassbooth/floe/internal/adapter/socket"
	"github.com/thomassbooth/floe/internal/adapter/ui"
	"github.com/thomassbooth/floe/internal/domain"
)

func runClient(first domain.Command) error {
	if os.Getenv(insideEnv) != "" {
		return fmt.Errorf("already inside floe; unset %s to run floe inside itself", insideEnv)
	}
	client, err := dialToAttach(socket.DefaultPath())
	if err != nil {
		return err
	}
	defer client.Close()

	client.Apply(domain.IdentifyClient{PID: os.Getpid()})
	process := fmt.Sprintf("client-%d", os.Getpid())
	client.OfferRecording(process, recordAs(process))
	// Ask before taking over the terminal, so a session that does not
	// exist, or a name that is taken, is said plainly on the way out.
	if err := cli.Request(client, first).Err; err != nil {
		return err
	}
	files := openConfig()
	defer files.Close()
	// The model decides how often to draw, so a change to fps applies at
	// once; frames where nothing was drawn cost next to nothing.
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
