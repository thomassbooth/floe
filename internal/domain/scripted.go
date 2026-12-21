package domain

// Scripted is a command from a script rather than from someone at a
// screen. It acts in session Session, on its focused window where the
// command takes a window and names none. With no Session it acts in the
// session showing Pane and on Pane's window. With neither, it acts in the
// most recently used session, on its focused window. The service decides
// which commands a script may send.
type Scripted struct {
	Pane    PaneID
	Session SessionID
	Command Command
}
