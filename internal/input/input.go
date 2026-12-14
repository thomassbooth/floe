// Package input turns key presses into commands. It is a small state machine
// driven by a keymap: keys go to the focused pane until the prefix key is
// pressed, and the key after the prefix picks a binding.
package input

import "github.com/thomassbooth/floe/internal/domain"

// Mode is the state of the input machine.
type Mode int

const (
	// Normal sends keys to the focused pane.
	Normal Mode = iota
	// Prefix waits for a binding after the prefix key.
	Prefix
	// Repeat follows a repeatable binding: further repeatable bindings run
	// without pressing the prefix again, and any other key returns to Normal.
	Repeat
	// Arrange is for moving and resizing windows: keys run the arrange
	// bindings instead of going to the pane, until the mode is left.
	Arrange
)

// Action is something a binding asks the client itself to do, such as
// opening a menu, rather than a command for the server.
type Action int

const (
	ActionNone Action = iota
	// ActionArrange enters arrange mode, or leaves it from inside.
	ActionArrange
	// ActionThemePicker opens the list of themes.
	ActionThemePicker
	// ActionNewWindow opens a window in the middle of the terminal, half its
	// width and height.
	ActionNewWindow
	// ActionSessionSwitcher opens the list of sessions.
	ActionSessionSwitcher
	// ActionRenameSession asks for a new name for the current session.
	ActionRenameSession
	// ActionRenameWindow asks for a new name for the focused window.
	ActionRenameWindow
	// ActionPrevSession and ActionNextSession cycle through sessions.
	ActionPrevSession
	ActionNextSession
	// ActionDetach closes this client; the server keeps everything
	// running.
	ActionDetach
	// ActionReloadConfig reads the config files again now, for when a
	// change to them was not noticed.
	ActionReloadConfig
)

// Result is what a key press produces: a command for the server, an action
// for the client, or neither.
type Result struct {
	Command domain.Command
	Action  Action
}

// Binding maps a key pressed after the prefix to a command or an action.
type Binding struct {
	// Name is how keybinds.conf refers to the binding, such as
	// "split-right". It is unique within its table.
	Name string
	// Keys may be empty: the binding exists but no key runs it.
	Keys []domain.Key
	// Exactly one of Command and Action is set.
	Command domain.Command
	Action  Action
	// Help is a short description, such as "split right".
	Help string
	// Group names the section the binding is listed under in help, such as
	// "Windows".
	Group string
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

// SetKeymap switches to new bindings, staying in the current mode so that
// a reload never drops someone out of arrange mode.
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

// Reset cancels a pending prefix or repeat, for example when focus moves by
// mouse. Arrange mode stays on until it is left on purpose.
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
