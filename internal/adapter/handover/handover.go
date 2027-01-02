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
	"slices"
	"time"

	"github.com/thomassbooth/floe/internal/adapter/store"
	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/heard"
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
	// Gates are never in with the listener, as what comes from them is not trusted.
	Gates []Gate
	domain.Handover
}

// Gate is the socket for programs in the sandbox of a pane.
type Gate struct {
	Pane     domain.PaneID
	Path     string
	Listener int
}

// The format is kept apart from the types of the domain, which can then change freely.
// Sessions and jobs are as they are in their files. Only what is held of sessions and agents, and what a
// task has beyond its file, goes by the names of its fields: what changes one that states
// in testdata have fails the test of older versions.
type (
	stateData struct {
		Release, Socket              string
		Lock, StateLock, Listener    int
		SessionsRefused, JobsRefused string
		Sessions, Jobs               []byte
		Orders                       map[string]domain.HeldSession
		Recent                       []string
		Windows                      []windowData
		Bells                        []int
		LastPane                     int
		Panes                        []paneData
		Work                         workData
		Agents                       domain.HeldAgents
		// Since version 2.
		Gates    []gateData
		Confined []confinedData
	}
	gateData struct {
		Pane     int
		Path     string
		Listener int
	}
	confinedData struct {
		Pane              int
		Born, Spoke, Been bool
		By, Group         int
		// Since version 3.
		Run string
		// Gate is the pane whose gate the run has, if that is not Group. A file from
		// before a sandbox could have several runs lacks it.
		Gate int
	}
	// workData is what of the jobs is not in their file.
	workData struct {
		Handed            map[int]int
		LastTask, LastJob int
		Restored          time.Time
		// Sandboxed are the names of jobs that were ever in a sandbox, which a file from
		// before there were such jobs lacks.
		Sandboxed []string
		Envs      map[int][]string
		Tasks     map[int]taskData
		// Recovering and LeaderCut have the jobs of which that is so.
		Recovering, LeaderCut []int
		// Left has the jobs of which the window of the leader or of one of the crew has closed
		// that was in a sandbox.
		Left map[int]leftData
	}
	// leftData has the sandboxes that the closed windows of agents were in, or 0.
	leftData struct {
		Leader int
		// Crew is in the order of the job's.
		Crew []int
	}
	taskData struct {
		Recovery                    int
		AgentSeen, Reminded, Untold bool
		AgentStarted, RetryAt       time.Time
		FailedTurns                 int
		TurnFailure                 string
		// TurnFailureFrom is the sandbox that says so, or 0.
		TurnFailureFrom int
		// AgentLeft is as in leftData.
		AgentLeft int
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
	for _, g := range s.Gates {
		files = append(files, g.Listener)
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
		Orders: s.Orders, Recent: s.Recent, LastPane: int(s.LastPane), Work: toWorkData(s.Jobs), Agents: s.Agents,
	}
	var err error
	if d.Sessions, err = store.EncodeSessions(s.Sessions); err != nil {
		return nil, err
	}
	if d.Jobs, err = store.EncodeJobs(s.Jobs.Jobs); err != nil {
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
	for _, g := range s.Gates {
		d.Gates = append(d.Gates, gateData{Pane: int(g.Pane), Path: g.Path, Listener: g.Listener})
	}
	for _, c := range s.Confined {
		d.Confined = append(d.Confined, confinedData{Pane: int(c.Pane), Born: c.Born, Spoke: c.Spoke, Been: c.Been, By: int(c.By), Group: int(c.Group), Run: c.Run, Gate: int(c.Gate)})
	}
	out := bytes.NewBuffer([]byte{version})
	err = gob.NewEncoder(out).Encode(d)
	return out.Bytes(), err
}

func decode(raw []byte) (State, error) {
	if len(raw) == 0 {
		return State{}, errors.New("it is empty")
	}
	if raw[0] == 0 || raw[0] > version {
		return State{}, fmt.Errorf("unknown version %d", raw[0])
	}
	var d stateData
	if err := gob.NewDecoder(bytes.NewReader(raw[1:])).Decode(&d); err != nil {
		return State{}, err
	}
	s := State{Release: d.Release, Socket: d.Socket, Lock: d.Lock, StateLock: d.StateLock, Listener: d.Listener}
	s.SessionsRefused, s.JobsRefused = d.SessionsRefused, d.JobsRefused
	s.Orders, s.Recent, s.LastPane = d.Orders, d.Recent, domain.PaneID(d.LastPane)
	var err error
	if s.Sessions, err = store.DecodeSessions(d.Sessions); err != nil {
		return State{}, fmt.Errorf("sessions: %w", err)
	}
	if s.Jobs.Jobs, err = store.DecodeJobs(d.Jobs); err != nil {
		return State{}, fmt.Errorf("jobs: %w", err)
	}
	d.Work.addTo(&s.Jobs)
	s.Agents = d.Agents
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
	for _, g := range d.Gates {
		s.Gates = append(s.Gates, Gate{Pane: domain.PaneID(g.Pane), Path: g.Path, Listener: g.Listener})
	}
	for _, c := range d.Confined {
		s.Confined = append(s.Confined, domain.HeldConfined{Pane: domain.PaneID(c.Pane), Born: c.Born, Spoke: c.Spoke, Been: c.Been || c.Spoke, By: domain.PaneID(c.By), Group: domain.PaneID(c.Group), Run: c.Run, Gate: domain.PaneID(c.Gate)})
	}
	return s, nil
}

func toWorkData(h domain.HeldJobs) workData {
	d := workData{
		Handed: make(map[int]int), LastTask: int(h.LastTask), LastJob: int(h.LastJob), Restored: h.Restored, Sandboxed: h.Sandboxed,
		Envs: make(map[int][]string), Tasks: make(map[int]taskData), Left: make(map[int]leftData),
	}
	for pane, task := range h.Handed {
		d.Handed[int(pane)] = int(task)
	}
	for job, env := range h.Envs {
		d.Envs[int(job)] = env
	}
	for _, j := range h.Jobs {
		if j.Recovering {
			d.Recovering = append(d.Recovering, int(j.ID))
		}
		if j.LeaderCut {
			d.LeaderCut = append(d.LeaderCut, int(j.ID))
		}
		left := leftData{Leader: int(j.Leader.Left)}
		for _, p := range j.Crew {
			left.Crew = append(left.Crew, int(p.Left))
		}
		if left.Leader != 0 || slices.ContainsFunc(left.Crew, func(in int) bool { return in != 0 }) {
			d.Left[int(j.ID)] = left
		}
		for _, t := range j.Tasks {
			why, from := t.TurnFailure.ForFile()
			d.Tasks[int(t.ID)] = taskData{
				Recovery: int(t.Recovery), AgentSeen: t.AgentSeen, Reminded: t.Reminded, Untold: t.Untold,
				AgentStarted: t.AgentStarted, RetryAt: t.RetryAt, FailedTurns: t.FailedTurns, TurnFailure: why, TurnFailureFrom: int(from),
				AgentLeft: int(t.Agent.Left),
			}
		}
	}
	return d
}

// addTo adds to jobs from their file what that does not have.
func (d workData) addTo(h *domain.HeldJobs) {
	h.LastTask, h.LastJob, h.Restored = domain.TaskID(d.LastTask), domain.JobID(d.LastJob), d.Restored
	h.Sandboxed = d.Sandboxed
	h.Handed, h.Envs = make(map[domain.PaneID]domain.TaskID), make(map[domain.JobID][]string)
	for pane, task := range d.Handed {
		h.Handed[domain.PaneID(pane)] = domain.TaskID(task)
	}
	for job, env := range d.Envs {
		h.Envs[domain.JobID(job)] = env
	}
	for i := range h.Jobs {
		j := &h.Jobs[i]
		j.Recovering, j.LeaderCut = slices.Contains(d.Recovering, int(j.ID)), slices.Contains(d.LeaderCut, int(j.ID))
		left := d.Left[int(j.ID)]
		j.Leader.Left = heard.Sandbox(left.Leader)
		for k := range min(len(j.Crew), len(left.Crew)) {
			j.Crew[k].Left = heard.Sandbox(left.Crew[k])
		}
		for k := range j.Tasks {
			t := &j.Tasks[k]
			of := d.Tasks[int(t.ID)]
			t.Recovery, t.AgentSeen, t.AgentStarted = domain.Recovery(of.Recovery), of.AgentSeen, of.AgentStarted
			t.Reminded, t.Untold, t.RetryAt = of.Reminded, of.Untold, of.RetryAt
			t.FailedTurns, t.TurnFailure = of.FailedTurns, heard.From(heard.Sandbox(of.TurnFailureFrom), of.TurnFailure)
			t.Agent.Left = heard.Sandbox(of.AgentLeft)
		}
	}
}
