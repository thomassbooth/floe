package main

import (
	"context"
	"errors"
	"io"
	"os/signal"
	"syscall"

	tea "charm.land/bubbletea/v2"

	"github.com/thomassbooth/floe/internal/adapter/cli"
	"github.com/thomassbooth/floe/internal/adapter/machines"
	"github.com/thomassbooth/floe/internal/adapter/ui"
	"github.com/thomassbooth/floe/internal/domain"
)

// savedMachines has the UI use a Keeper.
type savedMachines struct {
	*machines.Keeper
	here domain.MachineID
}

// keepMachines returns nil if there is nowhere to keep a list, which the
// settings have told already.
func keepMachines() *savedMachines {
	file, err := machines.OpenFile()
	if err != nil {
		return nil
	}
	here := thisMachine()
	return &savedMachines{Keeper: machines.Keep(file, connector(), here), here: here}
}

// List implements ui.Machines.
func (s savedMachines) List() ui.MachineList {
	list, err := s.Keeper.List()
	out := ui.MachineList{Here: s.here}
	if err != nil {
		out.Problem = err.Error()
	}
	for _, m := range list {
		saved := ui.SavedMachine{
			ID:      m.ID,
			Machine: ui.Machine{Name: m.Name, Elsewhere: !m.Here},
			Address: m.Address,
			Problem: m.Problem,
			Host:    m.Host,
		}
		saved.State, saved.Status = describe(m.State)
		if m.Need != nil {
			saved.Fix = fixOf(m.Name, m.Need)
		}
		switch {
		case m.Here:
			saved.Same = "the machine floe runs on"
		case m.SameAs != "":
			saved.Same = "the same machine as " + m.SameAs
		}
		if m.Link != nil {
			conn := m.Link.(*machines.Connection)
			saved.Backend, saved.ClockAhead = conn, conn.ClockAhead()
		}
		out.Machines = append(out.Machines, saved)
	}
	return out
}

func describe(s machines.State) (ui.MachineState, string) {
	switch s {
	case machines.Connected:
		return ui.MachineConnected, "connected"
	case machines.Disconnected:
		return ui.MachineAway, "disconnected"
	case machines.Unreachable:
		return ui.MachineAway, "cannot reach"
	case machines.NeedsLogin:
		return ui.MachineNeedsLogin, "needs login"
	case machines.NoFloe:
		return ui.MachineStuck, "no floe"
	case machines.OtherFloe:
		return ui.MachineStuck, "other floe"
	}
	return ui.MachineConnecting, "connecting"
}

// SuggestName implements ui.Machines.
func (savedMachines) SuggestName(address string) (string, error) { return machines.NameFor(address) }

// SuggestUser implements ui.Machines.
func (savedMachines) SuggestUser(address string) string { return machines.UserFor(address) }

// Suggest implements ui.Machines.
func (s savedMachines) Suggest(ctx context.Context) <-chan ui.Suggestion {
	out := make(chan ui.Suggestion)
	go func() {
		defer close(out)
		for found := range s.Keeper.Suggest(ctx) {
			from := "ssh config"
			if found.Announced {
				from = "network"
			}
			select {
			case out <- ui.Suggestion{Address: found.Address, From: from}:
			case <-ctx.Done():
			}
		}
	}()
	return out
}

// Login implements ui.Machines.
func (s savedMachines) Login(id string) tea.ExecCommand { return &login{keeper: s.Keeper, id: id} }

func fixOf(name string, need *machines.Need) ui.Fix {
	question, note := need.Question(name)
	if question == "" {
		return ui.Fix{Note: need.Advice(name)}
	}
	return ui.Fix{Question: question, Note: note, Verb: need.Verb()}
}

// Install implements ui.Machines.
func (s savedMachines) Install(id string) tea.ExecCommand {
	in := &installation{login: login{keeper: s.Keeper, id: id}}
	list, _ := s.Keeper.List()
	for _, m := range list {
		if m.ID == id {
			in.need = m.Need
		}
	}
	return in
}

// installation is like login. While floe works on it alone, ctrl+c has to end
// just that.
type installation struct {
	login
	need *machines.Need
}

// Run implements tea.ExecCommand.
func (i *installation) Run() error {
	if i.need == nil {
		return errors.New("this machine is not what it was; select it again")
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT)
	defer stop()
	_, _ = io.WriteString(i.out, "\r\n")
	err := i.keeper.Install(ctx, i.id, i.need, i.out)
	if errors.Is(err, context.Canceled) {
		return ui.ErrGaveUp
	}
	if machines.NeedOf(err).Anew() {
		return ui.ErrAskAnew
	}
	return err
}

// login runs while the UI has let go of the terminal.
type login struct {
	keeper *machines.Keeper
	id     string
	out    io.Writer
}

// Run implements tea.ExecCommand.
func (l *login) Run() error {
	_, _ = io.WriteString(l.out, "\r\nssh has to ask you something. ctrl+c goes back to floe.\r\n")
	return l.keeper.Login(l.id, l.out)
}

// SetStdin implements tea.ExecCommand. ssh asks on the terminal itself.
func (l *login) SetStdin(io.Reader) {}

// SetStdout implements tea.ExecCommand.
func (l *login) SetStdout(w io.Writer) { l.out = w }

// SetStderr implements tea.ExecCommand.
func (l *login) SetStderr(io.Writer) {}

// machineFile has floe machine use the file, without connecting to anything.
type machineFile struct{ *machines.File }

func openMachines() (cli.Machines, error) {
	file, err := machines.OpenFile()
	if err != nil {
		return nil, err
	}
	return machineFile{file}, nil
}

// List implements cli.Machines.
func (f machineFile) List() ([]cli.Machine, error) {
	list, err := f.Load()
	out := make([]cli.Machine, len(list))
	for i, e := range list {
		out[i] = cli.Machine{ID: e.ID, Name: e.Name, Address: e.Address}
	}
	return out, err
}

// Add implements cli.Machines.
func (f machineFile) Add(address, name string) (cli.Machine, error) {
	if name == "" {
		var err error
		if name, err = machines.NameFor(address); err != nil {
			return cli.Machine{}, err
		}
	}
	e, err := f.File.Add(address, name)
	return cli.Machine{ID: e.ID, Name: e.Name, Address: e.Address}, err
}
