// Package input turns key presses into commands with a small state machine
// driven by a keymap.
package input

import "github.com/thomassbooth/floe/internal/domain"

// Mode is the state of the input Machine.
type Mode int

const (
	// Normal sends keys to the focused pane.
	Normal Mode = iota
	// Prefix waits for a binding after the prefix key.
	Prefix
	// Repeat follows a repeatable binding: further repeatable bindings run
	// without pressing the prefix again, and any other key returns to Normal.
	Repeat
	// Arrange runs the arrange bindings instead of sending keys to the
	// pane, until the mode is left.
	Arrange
)

// Action is something a binding asks the client itself to do, rather than
// a command for the server.
type Action int

const (
	ActionNone Action = iota
	ActionArrange
	ActionThemePicker
	ActionSessionSwitcher
	ActionRenameSession
	ActionRenameWindow
	ActionDetach
	ActionAgents
	// ActionPast shows what agents did while the user was away.
	ActionPast
	// ActionZoomOut fills the screen with the agents of every machine.
	ActionZoomOut
	// ActionAnswer opens the questions of agents, to answer them.
	ActionAnswer
	// ActionMachines lists the other machines whose floe can be shown.
	ActionMachines
	// ActionSidebar toggles the sidebar for this client alone.
	ActionSidebar
	// ActionCopyAddress copies the IP address of the machine the client is on.
	ActionCopyAddress
)

// Result is a command for the server, an action for the client, or neither.
type Result struct {
	Command domain.Command
	Action  Action
}

// Binding maps a key pressed after the prefix to a command or an action.
type Binding struct {
	// Name is how keybinds.conf refers to it, unique within its table.
	Name string
	// Keys may be empty: the binding exists but no key runs it.
	Keys []domain.Key
	// Exactly one of Command and Action is set.
	Command domain.Command
	Action  Action
	Help    string
	Group   string
	// Repeat lets the binding be pressed again without the prefix.
	Repeat bool
}

// Keymap is the full set of bindings.
type Keymap struct {
	Prefix domain.Key
	// Bindings run after the prefix key.
	Bindings []Binding
	// Arrange bindings run directly while in arrange mode.
	Arrange []Binding
}

// Machine tracks the current mode and maps keys to commands.
type Machine struct {
	keymap Keymap
	mode   Mode
}

// NewMachine returns a machine in Normal mode.
func NewMachine(km Keymap) *Machine {
	return &Machine{keymap: km}
}

// Mode returns the current mode.
func (m *Machine) Mode() Mode { return m.mode }

// Keymap returns the bindings the machine uses.
func (m *Machine) Keymap() Keymap { return m.keymap }

// SetKeymap keeps the current mode so a reload never drops someone out of
// arrange mode.
func (m *Machine) SetKeymap(km Keymap) { m.keymap = km }

// Handle processes a key and returns what it produces, if anything.
func (m *Machine) Handle(k domain.Key) (Result, bool) {
	switch m.mode {
	case Prefix:
		m.mode = Normal
		switch {
		case k.Matches(m.keymap.Prefix):
			return Result{Command: domain.SendKey{Key: k}}, true
		case k.Code == domain.KeyEscape && k.Mod == 0:
			return Result{}, false
		}
		b, ok := lookup(m.keymap.Bindings, k)
		if !ok {
			return Result{}, false
		}
		switch {
		case b.Action == ActionArrange:
			m.mode = Arrange
		case b.Repeat:
			m.mode = Repeat
		}
		return b.result(), true

	case Repeat:
		if b, ok := lookup(m.keymap.Bindings, k); ok && b.Repeat {
			return b.result(), true
		}
		m.mode = Normal
		return m.Handle(k)

	case Arrange:
		b, ok := lookup(m.keymap.Arrange, k)
		if !ok {
			return Result{}, false
		}
		if b.Action == ActionArrange {
			m.mode = Normal
		}
		return b.result(), true
	}

	if k.Matches(m.keymap.Prefix) {
		m.mode = Prefix
		return Result{}, false
	}
	return Result{Command: domain.SendKey{Key: k}}, true
}

func (b Binding) result() Result {
	return Result{Command: b.Command, Action: b.Action}
}

// Reset cancels a pending prefix or repeat. Arrange mode stays on until it
// is left on purpose.
func (m *Machine) Reset() {
	if m.mode != Arrange {
		m.mode = Normal
	}
}

// ToggleArrange enters arrange mode, or leaves it.
func (m *Machine) ToggleArrange() {
	if m.mode == Arrange {
		m.mode = Normal
	} else {
		m.mode = Arrange
	}
}

func lookup(bindings []Binding, k domain.Key) (Binding, bool) {
	for _, b := range bindings {
		for _, bk := range b.Keys {
			if k.Matches(bk) {
				return b, true
			}
		}
	}
	return Binding{}, false
}
