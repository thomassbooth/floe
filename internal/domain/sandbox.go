package domain

// SandboxKind says what a window has to do with a sandbox.
type SandboxKind int

const (
	// SandboxNone is a window that nobody in a sandbox speaks from.
	SandboxNone SandboxKind = iota
	// SandboxBorn is a window whose program floe started in a sandbox, so that nothing outside
	// of one ever read its terminal.
	SandboxBorn
	// SandboxGuest is a window in whose shell the user started a sandbox by hand. What is
	// typed there can reach the shell once that sandbox ends.
	SandboxGuest
	// SandboxWithout is a window that was to be in a sandbox and could get none. It runs
	// nothing but a shell that the user asked for there, and is tried in a sandbox again
	// when floe opens it anew.
	SandboxWithout
)

// Sandbox is the sandbox that a window is in. The zero value is none.
type Sandbox struct {
	Kind SandboxKind
	// Group is the pane that stands for the sandbox: that of the window that began its first
	// run. A sandbox has a run for each folder of its project that floe works in, which for
	// a repository are its worktrees, and all their windows have the same Group. It is 0
	// until floe knows which run the window is in.
	Group PaneID
	// Run is the name that the window's run has for the program that keeps the sandbox, and
	// Gate the pane whose gate that run has, or 0 if that is Group.
	Run  string
	Gate PaneID
	// By is the pane of the window from which this one was opened, or 0 if the user opened it.
	By PaneID
}

// Via is the pane whose gate the window's run has.
func (s Sandbox) Via() PaneID {
	if s.Gate != 0 {
		return s.Gate
	}
	return s.Group
}

// Born reports whether floe started the window's program in the sandbox.
func (s Sandbox) Born() bool { return s.Kind == SandboxBorn }

// Wanted reports whether floe is to start the window in a sandbox when it opens it again.
func (s Sandbox) Wanted() bool { return s.Kind == SandboxBorn || s.Kind == SandboxWithout }

// SandboxMark is what a window shows of its sandbox. floe draws it itself, and nothing
// that a program prints or names can set it.
type SandboxMark int

const (
	// MarkNone is a window that has nothing to show.
	MarkNone SandboxMark = iota
	// MarkSandboxed is a window that floe started in a sandbox.
	MarkSandboxed
	// MarkGuest is a window with a sandbox that was started by hand.
	MarkGuest
	// MarkBare is a window whose agent is in no sandbox though the user's setting asks for one,
	// or one that was to be in a sandbox and is in none.
	MarkBare
)

// Sandboxing is the user's setting for which new windows floe starts in a sandbox.
type Sandboxing int

const (
	// SandboxingOff starts none in a sandbox unless asked to.
	SandboxingOff Sandboxing = iota
	// SandboxingAgents starts the windows of agents in one.
	SandboxingAgents
	// SandboxingAll starts every window in one.
	SandboxingAll
)

// SandboxChoice is what whoever opens a window asks for.
type SandboxChoice int

const (
	// SandboxAsSet leaves it to the user's setting.
	SandboxAsSet SandboxChoice = iota
	// SandboxOn asks for a sandbox, and SandboxOff for none.
	SandboxOn
	SandboxOff
)

// Wanted reports whether a window that is opened with a choice is to be in a sandbox, for
// one that is an agent's or not.
func (s Sandboxing) Wanted(choice SandboxChoice, agent bool) bool {
	switch choice {
	case SandboxOn:
		return true
	case SandboxOff:
		return false
	}
	return s == SandboxingAll || s == SandboxingAgents && agent
}

// SetSandboxing takes the user's setting. Windows that are open stay as they are.
func (s *Server) SetSandboxing(to Sandboxing) {
	*s.sandboxing = to
}

// Sandboxing returns the user's setting.
func (s *Server) Sandboxing() Sandboxing { return *s.sandboxing }

// SandboxOf returns the sandbox of the window with a pane.
func (s *Server) SandboxOf(pane PaneID) Sandbox {
	sess, ok := s.SessionForPane(pane)
	if !ok {
		return Sandbox{}
	}
	return sess.windows[sess.panes[pane]].Sandbox
}

// SetSandbox says which sandbox the window with a pane is in, and reports whether that
// changed anything.
func (s *Server) SetSandbox(pane PaneID, to Sandbox) bool {
	sess, ok := s.SessionForPane(pane)
	if !ok {
		return false
	}
	w := sess.windows[sess.panes[pane]]
	if w.Sandbox == to {
		return false
	}
	w.Sandbox = to
	return true
}

// InRun returns the panes of the windows of a run, by its group, lowest first.
func (s *Server) InRun(group PaneID) []PaneID {
	var out []PaneID
	if group == 0 {
		return nil
	}
	for _, w := range s.Windows() {
		if w.Sandbox.Group == group {
			out = append(out, w.Pane)
		}
	}
	return out
}

// mark is what a window shows of its sandbox.
func (s *Session) mark(w *Window) SandboxMark {
	switch {
	case w.Sandbox.Kind == SandboxBorn:
		return MarkSandboxed
	case w.Sandbox.Kind == SandboxGuest:
		return MarkGuest
	case w.Sandbox.Kind == SandboxWithout, *s.sandboxing != SandboxingOff && w.Agent.Active():
		return MarkBare
	}
	return MarkNone
}
