// Package handover has a newer floe take the place of a running server in the same
// process, so that the programs in its windows stay its children: it writes down what
// the server passes on, has the new one say that it can read it, and replaces the
// program that the process runs.
package handover

import (
	"bytes"
	"encoding/gob"
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/thomassbooth/floe/internal/adapter/store"
	"github.com/thomassbooth/floe/internal/domain"
)

// State is what a server passes on. The numbers are of its open files, which stay open.
type State struct {
	// Release is that of the server that passes it on.
	Release string
	// Socket is where it listens.
	Socket string
	// StateLock is -1 if it holds none.
	Lock, StateLock, Listener int
	// SessionsRefused and JobsRefused are why their files must not be saved over, or empty.
	SessionsRefused, JobsRefused string
	domain.Handover
}

// The format is kept apart from the types of the domain, which can then change freely.
// Sessions and jobs are as they are in their files.
type (
	stateData struct {
		Release, Socket              string
		Lock, StateLock, Listener    int
		SessionsRefused, JobsRefused string
		Sessions, Jobs               []byte
		Recent                       []string
		Windows                      []windowData
		Bells                        []int
		LastPane                     int
		Panes                        []paneData
	}
	// windowData says which pane is in a window, which the file of the sessions does not.
	windowData struct {
		Session      string
		Window, Pane int
	}
	paneData struct {
		ID       int
		State    []byte
		Terminal int
	}
)

// Files returns the numbers of the open files that a state speaks of.
func (s State) Files() []int {
	files := []int{s.Lock, s.Listener}
	if s.StateLock >= 0 {
		files = append(files, s.StateLock)
	}
	for _, p := range s.Panes {
		files = append(files, p.Terminal)
	}
	return files
}

// Write puts a state in a file without a name in dir. It holds what is on people's
// screens, so only who is given the open file can read it, and it is gone with that.
func Write(dir string, s State) (*os.File, error) {
	raw, err := encode(s)
	if err != nil {
		return nil, fmt.Errorf("write down the server: %w", err)
	}
	f, err := os.CreateTemp(dir, "handover-*")
	if err != nil {
		return nil, fmt.Errorf("write down the server: %w", err)
	}
	if err := os.Remove(f.Name()); err != nil {
		_ = f.Close()
		return nil, fmt.Errorf("write down the server: %w", err)
	}
	if _, err := f.Write(raw); err != nil {
		_ = f.Close()
		return nil, fmt.Errorf("write down the server: %w", err)
	}
	return f, nil
}

// Read returns the state in an open file, wherever in it whoever shares it has read to.
func Read(f *os.File) (State, error) {
	info, err := f.Stat()
	if err != nil {
		return State{}, fmt.Errorf("read what the server before passed on: %w", err)
	}
	raw := make([]byte, info.Size())
	if _, err := f.ReadAt(raw, 0); err != nil && !errors.Is(err, io.EOF) {
		return State{}, fmt.Errorf("read what the server before passed on: %w", err)
	}
	s, err := decode(raw)
	if err != nil {
		return State{}, fmt.Errorf("read what the server before passed on: %w", err)
	}
	return s, nil
}

func encode(s State) ([]byte, error) {
	d := stateData{
		Release: s.Release, Socket: s.Socket, Lock: s.Lock, StateLock: s.StateLock, Listener: s.Listener,
		SessionsRefused: s.SessionsRefused, JobsRefused: s.JobsRefused,
		Recent: s.Recent, LastPane: int(s.LastPane),
	}
	var err error
	if d.Sessions, err = store.EncodeSessions(s.Sessions); err != nil {
		return nil, err
	}
	if d.Jobs, err = store.EncodeJobs(s.Jobs); err != nil {
		return nil, err
	}
	for _, sess := range s.Sessions {
		for _, w := range sess.Windows {
			d.Windows = append(d.Windows, windowData{Session: sess.Name, Window: int(w.ID), Pane: int(w.Pane)})
		}
	}
	for _, pane := range s.Bells {
		d.Bells = append(d.Bells, int(pane))
	}
	for _, p := range s.Panes {
		d.Panes = append(d.Panes, paneData{ID: int(p.ID), State: p.State, Terminal: p.Terminal})
	}
	out := bytes.NewBuffer([]byte{version})
	err = gob.NewEncoder(out).Encode(d)
	return out.Bytes(), err
}

func decode(raw []byte) (State, error) {
	if len(raw) == 0 {
		return State{}, errors.New("it is empty")
	}
	if raw[0] != version {
		return State{}, fmt.Errorf("unknown version %d", raw[0])
	}
	var d stateData
	if err := gob.NewDecoder(bytes.NewReader(raw[1:])).Decode(&d); err != nil {
		return State{}, err
	}
	s := State{Release: d.Release, Socket: d.Socket, Lock: d.Lock, StateLock: d.StateLock, Listener: d.Listener}
	s.SessionsRefused, s.JobsRefused = d.SessionsRefused, d.JobsRefused
	s.Recent, s.LastPane = d.Recent, domain.PaneID(d.LastPane)
	var err error
	if s.Sessions, err = store.DecodeSessions(d.Sessions); err != nil {
		return State{}, fmt.Errorf("sessions: %w", err)
	}
	if s.Jobs, err = store.DecodeJobs(d.Jobs); err != nil {
		return State{}, fmt.Errorf("jobs: %w", err)
	}
	panes := make(map[domain.SavedPlace]domain.PaneID, len(d.Windows))
	for _, w := range d.Windows {
		panes[domain.SavedPlace{Session: w.Session, Window: domain.WindowID(w.Window)}] = domain.PaneID(w.Pane)
	}
	for i, sess := range s.Sessions {
		for k := range sess.Windows {
			w := &s.Sessions[i].Windows[k]
			w.Pane = panes[domain.SavedPlace{Session: sess.Name, Window: w.ID}]
		}
	}
	for _, pane := range d.Bells {
		s.Bells = append(s.Bells, domain.PaneID(pane))
	}
	for _, p := range d.Panes {
		s.Panes = append(s.Panes, domain.HeldPane{ID: domain.PaneID(p.ID), State: p.State, Terminal: p.Terminal})
	}
	return s, nil
}
