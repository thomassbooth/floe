package domain

// Scripted is a command from a script rather than from someone at a
// screen. It acts on the session showing Pane and, where the command takes
// a window and names none, on Pane's window. A zero Pane means the most
// recently used session and its focused window. The service decides which
// commands a script may send.
type Scripted struct {
	Pane    PaneID
	Command Command
}
