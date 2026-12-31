package main

import (
	"errors"
	"fmt"
	"os"
	"os/signal"
	"sync/atomic"
	"syscall"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/term"

	"github.com/thomassbooth/floe/internal/adapter/cli"
	"github.com/thomassbooth/floe/internal/adapter/settings"
	"github.com/thomassbooth/floe/internal/adapter/ui"
	"github.com/thomassbooth/floe/internal/domain"
)

// runClient shows a session of the server on host, or with "" of the one here.
func runClient(host string, first domain.Command) error {
	if os.Getenv(insideEnv) != "" {
		if host != "" {
			return fmt.Errorf("already inside floe, whose keys would come first; use another terminal for floe on %s", host)
		}
		return fmt.Errorf("already inside floe; unset %s to run floe inside itself", insideEnv)
	}
	client, err := attachTo(host, defaultPlace())
	if err != nil {
		return err
	}
	defer client.Close()

	// A process and the files it writes mean something only on this machine.
	if !client.machine.Elsewhere {
		client.Apply(domain.IdentifyClient{PID: os.Getpid()})
		process := fmt.Sprintf("client-%d", os.Getpid())
		client.OfferRecording(process, recordAs(process))
	}
	// Ask before taking over the terminal, so a session that does not
	// exist, or a name that is taken, is said plainly on the way out.
	if err := cli.Request(client, first).Err; err != nil {
		return client.lost(err)
	}
	files := openConfig()
	defer files.Close()
	var saved *savedMachines
	if host == "" {
		if saved = keepMachines(); saved != nil {
			defer saved.Close()
		}
	}
	// The model decides how often to draw, so a change to fps applies at
	// once; frames where nothing was drawn cost next to nothing.
	options := []tea.ProgramOption{tea.WithFPS(settings.MaxFPS), tea.WithFilter(uninterrupted)}
	if term.IsTerminal(os.Stdin.Fd()) { // else Bubble Tea finds the terminal itself
		options = append(options, tea.WithInput(ui.NewKeyboard(os.Stdin)))
	}
	program := tea.NewProgram(ui.New(client, clientOptions(files, client.machine, saved)), options...)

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
			if saved != nil && saved.GiveUpLogin() {
				// Killed while ssh has the terminal, floe would leave it raw.
				program.Quit()
				return
			}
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
			return client.lost(m.Err)
		}
		if m.DetachedFrom != "" {
			where := m.DetachedFrom
			if m.DetachedOn != "" {
				where += " on " + m.DetachedOn
			}
			fmt.Printf("[detached from session %s]\n", where)
		}
	}
	return nil
}

// uninterrupted keeps an interrupt from ending the client. The terminal sends none while
// floe draws, as ctrl+c is a key then. It sends one while floe has let go of the terminal
// for a program that takes it for itself, such as an installation, and Bubble Tea can
// come to hear of it only after that program has ended, when it would end floe for it.
func uninterrupted(_ tea.Model, msg tea.Msg) tea.Msg {
	if _, ok := msg.(tea.InterruptMsg); ok {
		return nil
	}
	return msg
}
