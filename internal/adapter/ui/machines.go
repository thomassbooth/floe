package ui

import (
	"cmp"
	"context"
	"errors"
	"runtime"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/thomassbooth/floe/internal/domain"
)

// Machines are the other machines that the user saved, and the connections to
// them. Only a Login waits for anything but the disk.
type Machines interface {
	List() MachineList
	// Changed signals, coalesced, when List returns something else.
	Changed() <-chan struct{}
	// SuggestName is for a machine at address, or an error if that cannot be
	// one.
	SuggestName(address string) (string, error)
	// SuggestUser is whom to log in as at address, or "" if that is settled.
	SuggestUser(address string) string
	// Suggest sends machines that could be added as it finds them. It closes the
	// channel when ctx is done or there are no more to come.
	Suggest(ctx context.Context) <-chan Suggestion
	// Add saves a machine and starts connecting to it.
	Add(address, name string) (id string, err error)
	SetAddress(id, address string) error
	Rename(id, name string) error
	Remove(id string) error
	// Connect tries a machine at once, whose State is MachineConnecting until
	// that is done, unless it is connected already.
	Connect(id string)
	// Login connects to a machine with the terminal its own to ask on.
	Login(id string) tea.ExecCommand
	// Install does what the Question of a machine's Fix asks and connects to it,
	// likewise. It fails with ErrGaveUp if the user ended it, and with
	// ErrAskAnew if they have to be asked again.
	Install(id string) tea.ExecCommand
}

// Suggestion is a machine that is not on the list yet.
type Suggestion struct {
	Address string
	// From is a word or two on where it was found.
	From string
}

// ErrGaveUp is an Install that the user ended, which they know.
var ErrGaveUp = errors.New("given up")

// ErrAskAnew is an Install that did not do what is no longer as the question said.
// The Fix of the machine has what is so now.
var ErrAskAnew = errors.New("not as it was")

// MachineList is what Machines knows.
type MachineList struct {
	Machines []SavedMachine
	// Problem is why the saved list cannot be read, or "".
	Problem string
	// Here is the machine that floe runs on.
	Here domain.MachineID
}

// SavedMachine is a machine on the list.
type SavedMachine struct {
	ID      string
	Machine Machine
	Address string
	State   MachineState
	// Status is a word or two for State, and Problem a line on why it is not
	// connected, or "".
	Status, Problem string
	// Fix is what a MachineStuck takes, if anything is known.
	Fix Fix
	// Same says which other one this turned out to be, or "".
	Same string
	// Host is which machine it is, once a connection has told.
	Host domain.MachineID
	// Backend is nil unless connected, and ClockAhead how far the clock there is
	// ahead of the one here.
	Backend    Backend
	ClockAhead time.Duration
}

// Fix is what it takes to have floe on a machine be what this one needs.
type Fix struct {
	// Question asks whether floe should see to it, or is "" if it cannot. Note
	// says what that means, or what the user can do instead, a line for each
	// thing.
	Question, Note string
	// Verb is what a yes does, such as "install".
	Verb string
}

// MachineState is what selecting a machine would do.
type MachineState int

const (
	MachineConnecting MachineState = iota
	MachineConnected
	// MachineAway is tried again by itself, and at once when selected.
	MachineAway
	MachineNeedsLogin
	// MachineStuck is tried again only when selected.
	MachineStuck
)

type (
	machinesChangedMsg struct{}
	loginDoneMsg       struct{ err error }
	installDoneMsg     struct {
		id      string
		clicked bool
		err     error
	}
)

// machineState is the Model's part in all this.
type machineState struct {
	// machines is nil where there is no list.
	machines Machines
	list     MachineList
	// views has each machine on the list, and under "" the one that floe
	// started with.
	views map[string]*view
	// opening is the machine the user selected and waits for, or "", adding
	// the one that was only just added, and loggingIn set while ssh has the
	// terminal.
	opening, adding string
	loggingIn       bool
	// blurred is set while the terminal lacks desktop focus.
	blurred bool
	// trip is the way to another machine's window, or nil.
	trip *trip
	// left is the trip that the mouse button ended when it went down. The click
	// can turn out to lead to the same place.
	left *trip
	// delivery is set while what was typed on a trip is sent on.
	delivery *delivery
	// search is under way while the prompt for an address is open.
	search *search
	// later has what an overlay started.
	later []tea.Cmd
}

// hereName is what the list calls the machine that floe runs on.
func hereName() string {
	if runtime.GOOS == "darwin" {
		return "this mac"
	}
	return "this machine"
}

func (m Model) waitMachines() tea.Msg {
	<-m.machines.Changed()
	return machinesChangedMsg{}
}

// saved returns false for a machine that is not on the list.
func (m Model) saved(id string) (SavedMachine, bool) {
	i := slices.IndexFunc(m.list.Machines, func(s SavedMachine) bool { return s.ID == id })
	if i < 0 {
		return SavedMachine{}, false
	}
	return m.list.Machines[i], true
}

// machinesChanged brings the views in line with the list, and carries on with
// the machine that the user is waiting for.
func (m *Model) machinesChanged() tea.Cmd {
	before := m.list.Problem
	m.list = m.machines.List()
	switch p := m.list.Problem; {
	case p == before:
	case p != "":
		m.notice = p
	case m.notice == before:
		m.notice = ""
	}
	var cmds []tea.Cmd
	for _, s := range m.list.Machines {
		v := m.views[s.ID]
		if v == nil {
			v = newView(s.ID, nowhere{}, s.Machine)
			m.views[s.ID] = v
		}
		v.machine.Name, v.host = s.Machine.Name, s.Host
		if s.Backend == nil {
			continue
		}
		if s.Backend != v.link && s.Backend != v.gone {
			if m.goingTo(v) {
				m.failTrip(m.nameOf(v) + " was disconnected")
			}
			v.link, v.joining = s.Backend, joining{}
			v.machine, v.clockAhead = s.Machine, s.ClockAhead
			// What changed while it was away is no news.
			v.agentsKnown = false
			v.jobs = nil // it tells of them again if there are any
			cmds = append(cmds, watch(v.link))
			if v != m.view {
				m.tellAside(v.link)
			}
		}
		// Also when it answers again, after a silence that this fell in.
		if v == m.view && v.link != nil && v.link != v.backend && !v.asked {
			cmds = append(cmds, m.join(v, v.layout.Name))
		}
	}
	for id, v := range m.views {
		if _, ok := m.saved(id); ok || id == "" {
			continue
		}
		if m.goingTo(v) {
			m.endTrip()
		}
		delete(m.views, id)
		if m.opening == id {
			m.opening = ""
		}
		if v == m.view {
			cmds = append(cmds, m.goHome(v.machine.Name+" is no longer on the list of machines"))
		}
	}
	if a := m.alert; a != nil && (m.views[a.on.id] != a.on || m.troubleOf(a.on) != "") {
		m.alert = nil // nobody can go there
	}
	cmds = append(cmds, m.carryOn())
	// Agents come and go with the connections.
	_, wait := m.placeSession()
	return tea.Batch(append(cmds, wait)...)
}

// openMachine shows a machine once it can. Meanwhile, and if it cannot, the list
// says how it is doing.
func (m *Model) openMachine(id string) tea.Cmd {
	if id == "" {
		m.opening = ""
		m.cancelOverlay()
		return m.show(m.home())
	}
	m.opening = id
	m.machines.Connect(id)
	return m.machinesChanged()
}

// clickMachine goes to a machine without the list. What it takes to connect shows
// in the status bar, unless ssh or floe has to ask the user something.
func (m *Model) clickMachine(v *view) tea.Cmd {
	if m.machines == nil {
		return nil // floe --remote has only this one
	}
	m.stopOpening()
	m.keys.Reset()
	m.notice = ""
	if m.troubleOf(v) == "" && v.link != nil {
		if v == m.view {
			return nil
		}
		return m.goToMachine(v)
	}
	cmd := m.openMachine(v.id)
	if m.opening != "" && !m.loggingIn {
		m.info = connectingTo(v)
	}
	return cmd
}

func connectingTo(v *view) string { return "connecting to " + v.machine.Name }

// stopOpening is for a user who goes on with something else than the machine they
// clicked.
func (m *Model) stopOpening() {
	if v := m.views[m.opening]; v != nil && m.info == connectingTo(v) {
		m.info = ""
	}
	m.opening = ""
}

// goOn is for input while a clicked machine connects: the user is busy here, so
// it must not take the screen from them later. The list has its own ways out.
func (m *Model) goOn() {
	if m.overlay == nil {
		m.stopOpening()
	}
}

// notOpened ends the wait for a machine. The list says why by itself.
func (m *Model) notOpened(s SavedMachine) {
	m.stopOpening()
	if m.overlay == nil {
		m.notice = s.Machine.Name + ": " + cmp.Or(s.Problem, s.Status)
	}
}

// carryOn does the next thing it takes to open the machine that the user
// selected.
func (m *Model) carryOn() tea.Cmd {
	s, ok := m.saved(m.opening)
	if m.opening == "" || !ok || m.loggingIn {
		return nil
	}
	v := m.views[s.ID]
	switch s.State {
	case MachineConnected:
		switch {
		case v.link == nil: // it was just lost, which the list will say too
		case v.link == v.backend:
			cmd := m.show(v)
			m.opened(v)
			m.cancelOverlay()
			return cmd
		case !v.asked:
			return m.join(v, v.layout.Name)
		}
	case MachineNeedsLogin:
		m.loggingIn = true
		return tea.Exec(m.machines.Login(s.ID), func(err error) tea.Msg { return loginDoneMsg{err: err} })
	case MachineAway:
		m.notOpened(s)
	case MachineStuck:
		_, listed := m.overlay.(*machineList)
		if s.Fix == (Fix{}) || !listed && m.overlay != nil {
			m.notOpened(s)
			break
		}
		m.stopOpening()
		m.openOverlay(&machineFix{id: s.ID, name: s.Machine.Name, fix: s.Fix, clicked: !listed})
	}
	return nil
}

func (m *Model) loggedIn(msg loginDoneMsg) tea.Cmd {
	m.loggingIn = false
	if msg.err != nil {
		m.list = m.machines.List()
		// Or it would ask again at once. One that takes more than a login does not.
		if s, ok := m.saved(m.opening); !ok {
			m.opening = ""
		} else if s.State != MachineStuck {
			m.notOpened(s)
		}
	}
	return m.machinesChanged()
}

func (m *Model) install(id string, clicked bool) tea.Cmd {
	if clicked {
		m.cancelOverlay()
	} else {
		m.openOverlay(&machineList{selected: id})
	}
	m.opening, m.loggingIn = id, true
	return tea.Exec(m.machines.Install(id), func(err error) tea.Msg {
		return installDoneMsg{id: id, clicked: clicked, err: err}
	})
}

func (m *Model) installed(msg installDoneMsg) tea.Cmd {
	m.loggingIn = false
	if msg.err != nil {
		m.opening = ""
	}
	cmd := m.machinesChanged()
	s, ok := m.saved(msg.id)
	if msg.err == nil || errors.Is(msg.err, ErrGaveUp) || !ok || !msg.clicked && !m.onMachines() {
		return cmd
	}
	fix := &machineFix{id: s.ID, name: s.Machine.Name, fix: Fix{Note: msg.err.Error()}, failed: true, clicked: msg.clicked}
	if errors.Is(msg.err, ErrAskAnew) {
		if s.Fix == (Fix{}) {
			return cmd // it is being looked at again, and the list says how it is
		}
		fix.fix, fix.failed = s.Fix, false
	}
	m.openOverlay(fix)
	return cmd
}

// opened ends the wait for a machine that is now on the screen.
func (m *Model) opened(v *view) {
	if m.opening != v.id {
		return
	}
	m.stopOpening()
	if s, ok := m.saved(v.id); ok && m.adding == v.id && s.Same != "" {
		m.info = s.Machine.Name + " is " + s.Same
	}
	m.adding = ""
}

// openMachineList also explains why there is none.
func (m *Model) openMachineList() {
	if m.machines == nil {
		m.notice = "there is no list of machines here"
		if m.machine.Name != "" {
			m.notice = "floe --remote shows only " + m.machine.Name + "; run floe without it for the list of machines"
		}
		return
	}
	m.openMachineListAt(m.view.id)
}

func (m *Model) openMachineListAt(id string) { m.openOverlay(&machineList{selected: id}) }

// onMachines reports whether the overlay is about the list of machines, rather
// than the machine on the screen.
func (m Model) onMachines() bool {
	switch o := m.overlay.(type) {
	case *machineList, *machineFix:
		return true
	case *prompt:
		return o.act != nil
	}
	return false
}

// machineTrouble is the word beside the name of the machine on the screen while
// it is not there, or "".
func (m Model) machineTrouble() string { return m.troubleOf(m.view) }

func (m Model) troubleOf(v *view) string {
	s, saved := m.saved(v.id)
	if v == m.view || !saved {
		switch {
		case v.backend.Connected():
			return ""
		case s.State == MachineNeedsLogin || s.State == MachineStuck:
			return s.Status
		}
		return disconnected
	}
	switch {
	case s.State != MachineConnected:
		return s.Status
	case v.link == nil || !v.link.Connected():
		return disconnected
	}
	return ""
}

// promptAddress asks where a new machine is, then whom to log in as there if
// that is open, and then for its name. Escape goes back to the list with back
// selected.
func (m *Model) promptAddress(back string) {
	p := newMachinePrompt("add machine", "", "me@example.com or a host from your ssh config", func(m *Model, address string) error {
		name, err := m.machines.SuggestName(address)
		if err != nil {
			return err
		}
		if user := m.machines.SuggestUser(address); user != "" {
			m.promptUser(address, user, back)
		} else {
			m.promptName(address, name, back)
		}
		return nil
	}, back)
	if m.openOverlay(p) {
		m.later = append(m.later, m.startSearch(p))
	}
}

func (m *Model) promptUser(address, suggested, back string) {
	m.openOverlay(newMachinePrompt("log in as", suggested, "", func(m *Model, user string) error {
		at := address
		// Left as it is, the user's configuration of ssh still has a say.
		if user = strings.TrimSpace(user); user != "" && user != suggested {
			at = asUser(user+"@", address)
		}
		name, err := m.machines.SuggestName(at)
		if err != nil {
			return err
		}
		m.promptName(at, name, back)
		return nil
	}, back))
}

func (m *Model) promptName(address, name, back string) {
	m.openOverlay(newMachinePrompt("machine name", name, "", func(m *Model, name string) error {
		id, err := m.machines.Add(address, name)
		if err != nil {
			return err
		}
		m.openOverlay(&machineList{selected: id})
		m.adding = id
		m.later = append(m.later, m.openMachine(id))
		return nil
	}, back))
}

func (m *Model) promptMachine(label string, s SavedMachine, value string, change func(id, value string) error) {
	m.openOverlay(newMachinePrompt(label, value, "", func(m *Model, value string) error {
		if err := change(s.ID, value); err != nil {
			return err
		}
		m.openOverlay(&machineList{selected: s.ID})
		m.later = append(m.later, m.machinesChanged())
		return nil
	}, s.ID))
}

// newMachinePrompt goes back to the list, with back selected, on escape.
func newMachinePrompt(label, initial, example string, act func(*Model, string) error, back string) *prompt {
	p := newPrompt(label, initial, nil)
	p.act, p.example = act, example
	p.back = func(m *Model) { m.openOverlay(&machineList{selected: back}) }
	return p
}

// watch asks a connection for its sessions and agents as they change, which
// it sends only to those that ask, and waits for the first event.
func watch(from Backend) tea.Cmd {
	from.Apply(domain.Watch{})
	return waitEvent(from)
}

// eventMsg and changedMsg say which connection they are from.
func waitEvent(from Backend) tea.Cmd {
	return func() tea.Msg {
		ev, ok := <-from.Events()
		if !ok {
			return eventsClosedMsg{from: from}
		}
		return eventMsg{from: from, event: ev}
	}
}

func waitChanged(from Backend) tea.Cmd {
	return func() tea.Msg {
		<-from.Changed()
		return changedMsg{from: from}
	}
}

func (m *Model) takeEvent(msg eventMsg) tea.Cmd {
	next := waitEvent(msg.from)
	if _, last := msg.event.(domain.Detached); last {
		next = nil
	}
	v := m.viewOf(msg.from)
	if v == nil {
		return next // so that the connection can end
	}
	travelling := m.goingTo(v) && msg.from == v.link
	if travelling {
		m.trip.hears(msg.event)
	}
	_, layout := msg.event.(domain.LayoutChanged)
	var cmd tea.Cmd
	if v != m.view || msg.from != v.backend || travelling && layout {
		cmd = m.aside(v, msg.event, msg.from)
	} else {
		cmd = m.event(msg.event)
	}
	if travelling && m.trip != nil {
		cmd = tea.Batch(cmd, m.finishTrip())
	}
	return tea.Batch(next, cmd)
}
