package input

import "github.com/thomassbooth/floe/internal/domain"

// resizeStep is how many cells one resize key press moves a divider.
const resizeStep = 2

func char(r rune) domain.Key { return domain.Key{Code: r, Text: string(r)} }

func special(r rune, mod domain.KeyMod) domain.Key { return domain.Key{Code: r, Mod: mod} }

// DefaultKeymap returns tmux-like bindings behind ctrl+b. Bindings without
// keys are there to be given some in keybinds.conf.
func DefaultKeymap() Keymap {
	return Keymap{
		Prefix: domain.Key{Code: 'b', Mod: domain.ModCtrl},
		Bindings: []Binding{
			{Name: "answer", Keys: []domain.Key{char('a')}, Action: ActionAnswer, Group: "Go to", Help: "answer agents"},
			{Name: "next-agent", Keys: []domain.Key{char('g')}, Command: domain.FocusAgent{}, Group: "Go to", Help: "next agent waiting"},
			{Name: "agents", Keys: []domain.Key{char('w')}, Action: ActionAgents, Group: "Go to", Help: "all agents"},
			{Name: "earlier", Keys: []domain.Key{char('e')}, Action: ActionPast, Group: "Go to", Help: "while you were away"},
			{Name: "zoom-out", Keys: []domain.Key{char('o')}, Action: ActionZoomOut, Group: "Go to", Help: "zoom out"},
			{Name: "focus-left", Keys: []domain.Key{char('h'), special(domain.KeyLeft, 0)}, Command: domain.FocusDirection{Dir: domain.Left}, Group: "Go to", Help: "focus left"},
			{Name: "focus-down", Keys: []domain.Key{char('j'), special(domain.KeyDown, 0)}, Command: domain.FocusDirection{Dir: domain.Down}, Group: "Go to", Help: "focus down"},
			{Name: "focus-up", Keys: []domain.Key{char('k'), special(domain.KeyUp, 0)}, Command: domain.FocusDirection{Dir: domain.Up}, Group: "Go to", Help: "focus up"},
			{Name: "focus-right", Keys: []domain.Key{char('l'), special(domain.KeyRight, 0)}, Command: domain.FocusDirection{Dir: domain.Right}, Group: "Go to", Help: "focus right"},
			{Name: "focus-next", Command: domain.CycleFocus{Delta: 1}, Group: "Go to", Help: "next window"},
			{Name: "focus-prev", Command: domain.CycleFocus{Delta: -1}, Group: "Go to", Help: "previous window"},
			{Name: "sessions", Keys: []domain.Key{char('s')}, Action: ActionSessionSwitcher, Group: "Go to", Help: "sessions"},
			{Name: "prev-session", Keys: []domain.Key{char('(')}, Command: domain.CycleSession{Delta: -1}, Group: "Go to", Help: "prev session"},
			{Name: "next-session", Keys: []domain.Key{char(')')}, Command: domain.CycleSession{Delta: 1}, Group: "Go to", Help: "next session"},
			{Name: "prev-page", Keys: []domain.Key{char('<')}, Command: domain.CyclePage{Delta: -1}, Group: "Go to", Help: "prev page"},
			{Name: "next-page", Keys: []domain.Key{char('>')}, Command: domain.CyclePage{Delta: 1}, Group: "Go to", Help: "next page"},
			{Name: "machines", Keys: []domain.Key{char('r')}, Action: ActionMachines, Group: "Go to", Help: "machines"},

			{Name: "new-window", Keys: []domain.Key{char('c')}, Command: domain.NewWindow{}, Group: "Open", Help: "new window"},
			{Name: "new-sandboxed", Keys: []domain.Key{char('S')}, Command: domain.NewWindow{Sandbox: domain.SandboxOn}, Group: "Open", Help: "new in a sandbox"},
			{Name: "split-right", Keys: []domain.Key{char('|'), char('%')}, Command: domain.SplitWindow{Dir: domain.Right}, Group: "Open", Help: "split right"},
			{Name: "split-down", Keys: []domain.Key{char('-'), char('"')}, Command: domain.SplitWindow{Dir: domain.Down}, Group: "Open", Help: "split down"},
			{Name: "new-session", Keys: []domain.Key{char('C')}, Command: domain.CreateSession{}, Group: "Open", Help: "new session"},

			{Name: "tidy", Keys: []domain.Key{char('=')}, Command: domain.Tidy{}, Group: "Arrange", Help: "tidy all"},
			{Name: "maximize", Keys: []domain.Key{char('z')}, Command: domain.ToggleMaximize{}, Group: "Arrange", Help: "maximize"},
			{Name: "minimize", Keys: []domain.Key{char('m')}, Command: domain.MinimizeWindow{}, Group: "Arrange", Help: "minimize"},
			{Name: "restore", Keys: []domain.Key{char('M')}, Command: domain.RestoreMinimized{}, Group: "Arrange", Help: "restore"},
			{Name: "pin", Keys: []domain.Key{char('p')}, Command: domain.TogglePin{}, Group: "Arrange", Help: "pin on top"},
			{Name: "resize-left", Keys: []domain.Key{char('H'), special(domain.KeyLeft, domain.ModShift)}, Command: domain.ResizeWindow{Dir: domain.Left, Amount: resizeStep}, Group: "Arrange", Help: "resize left", Repeat: true},
			{Name: "resize-down", Keys: []domain.Key{char('J'), special(domain.KeyDown, domain.ModShift)}, Command: domain.ResizeWindow{Dir: domain.Down, Amount: resizeStep}, Group: "Arrange", Help: "resize down", Repeat: true},
			{Name: "resize-up", Keys: []domain.Key{char('K'), special(domain.KeyUp, domain.ModShift)}, Command: domain.ResizeWindow{Dir: domain.Up, Amount: resizeStep}, Group: "Arrange", Help: "resize up", Repeat: true},
			{Name: "resize-right", Keys: []domain.Key{char('L'), special(domain.KeyRight, domain.ModShift)}, Command: domain.ResizeWindow{Dir: domain.Right, Amount: resizeStep}, Group: "Arrange", Help: "resize right", Repeat: true},
			{Name: "to-prev-page", Keys: []domain.Key{char('{')}, Command: domain.MoveToPage{Page: domain.ToPage{Delta: -1}}, Group: "Arrange", Help: "to prev page"},
			{Name: "to-next-page", Keys: []domain.Key{char('}')}, Command: domain.MoveToPage{Page: domain.ToPage{Delta: 1}}, Group: "Arrange", Help: "to next page"},
			// As in tmux, where it gives a pane a window of its own.
			{Name: "to-new-page", Keys: []domain.Key{char('!')}, Command: domain.MoveToPage{Page: domain.ToPage{New: true}}, Group: "Arrange", Help: "to a new page"},
			{Name: "arrange", Keys: []domain.Key{char('A')}, Action: ActionArrange, Group: "Arrange", Help: "arrange mode"},

			{Name: "rename-window", Keys: []domain.Key{char(',')}, Action: ActionRenameWindow, Group: "Name and close", Help: "name window"},
			{Name: "rename-session", Keys: []domain.Key{char('$')}, Action: ActionRenameSession, Group: "Name and close", Help: "name session"},
			{Name: "close", Keys: []domain.Key{char('x')}, Command: domain.CloseWindow{}, Group: "Name and close", Help: "close window"},
			{Name: "detach", Keys: []domain.Key{char('d')}, Action: ActionDetach, Group: "Name and close", Help: "detach"},
			{Name: "kill-session", Keys: []domain.Key{char('q')}, Command: domain.KillSession{}, Group: "Name and close", Help: "kill session"},

			// Like ctrl+b in many editors, which shows or hides their sidebar.
			{Name: "sidebar", Keys: []domain.Key{char('b')}, Action: ActionSidebar, Group: "Floe", Help: "sidebar"},
			{Name: "theme", Keys: []domain.Key{char('t')}, Action: ActionThemePicker, Group: "Floe", Help: "theme"},
			{Name: "copy-ip", Keys: []domain.Key{char('i')}, Action: ActionCopyAddress, Group: "Floe", Help: "copy IP"},
			{Name: "copy-mode", Keys: []domain.Key{char('[')}, Action: ActionCopyMode, Group: "Floe", Help: "copy mode"},
			{Name: "search", Keys: []domain.Key{char('/')}, Action: ActionSearch, Group: "Floe", Help: "search"},
		},
		Arrange: arrangeBindings(),
		Copy:    copyBindings(),
	}
}

// Moves and resizes go two columns or one row at a time, about the same
// distance on screen.
func arrangeBindings() []Binding {
	move := func(d domain.Direction) domain.Command {
		return domain.MoveWindow{Dir: d, Amount: nudge(d)}
	}
	resize := func(d domain.Direction) domain.Command {
		return domain.ResizeWindow{Dir: d, Amount: nudge(d)}
	}
	return []Binding{
		{Name: "move-left", Keys: []domain.Key{char('h'), special(domain.KeyLeft, 0)}, Command: move(domain.Left), Help: "move"},
		{Name: "move-down", Keys: []domain.Key{char('j'), special(domain.KeyDown, 0)}, Command: move(domain.Down), Help: "move"},
		{Name: "move-up", Keys: []domain.Key{char('k'), special(domain.KeyUp, 0)}, Command: move(domain.Up), Help: "move"},
		{Name: "move-right", Keys: []domain.Key{char('l'), special(domain.KeyRight, 0)}, Command: move(domain.Right), Help: "move"},

		{Name: "resize-left", Keys: []domain.Key{char('H'), special(domain.KeyLeft, domain.ModShift)}, Command: resize(domain.Left), Help: "resize"},
		{Name: "resize-down", Keys: []domain.Key{char('J'), special(domain.KeyDown, domain.ModShift)}, Command: resize(domain.Down), Help: "resize"},
		{Name: "resize-up", Keys: []domain.Key{char('K'), special(domain.KeyUp, domain.ModShift)}, Command: resize(domain.Up), Help: "resize"},
		{Name: "resize-right", Keys: []domain.Key{char('L'), special(domain.KeyRight, domain.ModShift)}, Command: resize(domain.Right), Help: "resize"},

		{Name: "focus-next", Keys: []domain.Key{special(domain.KeyTab, 0)}, Command: domain.CycleFocus{Delta: 1}, Help: "switch"},
		{Name: "focus-prev", Keys: []domain.Key{special(domain.KeyTab, domain.ModShift)}, Command: domain.CycleFocus{Delta: -1}, Help: "switch"},

		{Name: "done", Keys: []domain.Key{special(domain.KeyEscape, 0), special(domain.KeyEnter, 0), char('A'), char('a'), char('q')}, Action: ActionArrange, Help: "done"},

		{Name: "tidy", Keys: []domain.Key{char('=')}, Command: domain.Tidy{}, Help: "tidy"},
		{Name: "maximize", Keys: []domain.Key{char('z')}, Command: domain.ToggleMaximize{}, Help: "maximize"},
		{Name: "minimize", Keys: []domain.Key{char('m')}, Command: domain.MinimizeWindow{}, Help: "minimize"},
		{Name: "restore", Keys: []domain.Key{char('M')}, Command: domain.RestoreMinimized{}, Help: "restore"},
		{Name: "pin", Keys: []domain.Key{char('p')}, Command: domain.TogglePin{}, Help: "pin"},
		{Name: "new-window", Keys: []domain.Key{char('c')}, Command: domain.NewWindow{}, Help: "new window"},
		{Name: "split-right", Keys: []domain.Key{char('|')}, Command: domain.SplitWindow{Dir: domain.Right}, Help: "split right"},
		{Name: "split-down", Keys: []domain.Key{char('-')}, Command: domain.SplitWindow{Dir: domain.Down}, Help: "split down"},
		{Name: "close", Keys: []domain.Key{char('x')}, Command: domain.CloseWindow{}, Help: "close"},
	}
}

// copyBindings are as in vim and tmux.
func copyBindings() []Binding {
	ctrl := func(r rune) domain.Key { return special(r, domain.ModCtrl) }
	return []Binding{
		{Name: "cursor-left", Keys: []domain.Key{char('h'), special(domain.KeyLeft, 0)}, Action: ActionCursorLeft, Help: "move"},
		{Name: "cursor-down", Keys: []domain.Key{char('j'), special(domain.KeyDown, 0)}, Action: ActionCursorDown, Help: "move"},
		{Name: "cursor-up", Keys: []domain.Key{char('k'), special(domain.KeyUp, 0)}, Action: ActionCursorUp, Help: "move"},
		{Name: "cursor-right", Keys: []domain.Key{char('l'), special(domain.KeyRight, 0)}, Action: ActionCursorRight, Help: "move"},

		{Name: "select", Keys: []domain.Key{char('v')}, Action: ActionSelect, Help: "select"},
		{Name: "copy", Keys: []domain.Key{char('y'), special(domain.KeyEnter, 0)}, Action: ActionCopy, Help: "copy"},
		{Name: "leave", Keys: []domain.Key{special(domain.KeyEscape, 0), char('q')}, Action: ActionLeaveCopy, Help: "leave"},
		{Name: "search", Keys: []domain.Key{char('/')}, Action: ActionSearch, Help: "search"},
		{Name: "search-back", Keys: []domain.Key{char('?')}, Action: ActionSearchBack, Help: "search"},
		{Name: "select-lines", Keys: []domain.Key{char('V')}, Action: ActionSelectLines, Help: "select lines"},
		{Name: "next-match", Keys: []domain.Key{char('n')}, Action: ActionNextMatch, Help: "next, previous match"},
		{Name: "prev-match", Keys: []domain.Key{char('N')}, Action: ActionPrevMatch, Help: "next, previous match"},

		{Name: "next-word", Keys: []domain.Key{char('w')}, Action: ActionNextWord, Help: "word"},
		{Name: "prev-word", Keys: []domain.Key{char('b')}, Action: ActionPrevWord, Help: "word"},
		{Name: "word-end", Keys: []domain.Key{char('e')}, Action: ActionWordEnd, Help: "word"},
		{Name: "line-start", Keys: []domain.Key{char('0'), special(domain.KeyHome, 0)}, Action: ActionLineStart, Help: "line start, end"},
		{Name: "line-end", Keys: []domain.Key{char('$'), special(domain.KeyEnd, 0)}, Action: ActionLineEnd, Help: "line start, end"},
		{Name: "top", Keys: []domain.Key{char('g')}, Action: ActionTop, Help: "top, bottom"},
		{Name: "bottom", Keys: []domain.Key{char('G')}, Action: ActionBottom, Help: "top, bottom"},
		{Name: "half-page-up", Keys: []domain.Key{ctrl('u')}, Action: ActionHalfPageUp, Help: "half a page"},
		{Name: "half-page-down", Keys: []domain.Key{ctrl('d')}, Action: ActionHalfPageDown, Help: "half a page"},
		{Name: "page-up", Keys: []domain.Key{special(domain.KeyPgUp, 0)}, Action: ActionPageUp, Help: "page"},
		{Name: "page-down", Keys: []domain.Key{special(domain.KeyPgDown, 0)}, Action: ActionPageDown, Help: "page"},
	}
}

func nudge(d domain.Direction) int {
	if d.Axis() == domain.AxisX {
		return 2
	}
	return 1
}
