package domain

// Scripted is a command from a script. It acts in Session on its focused
// window, else in Pane's session on Pane's window, else in the most recently
// used session. The service decides which commands a script may send.
type Scripted struct {
	Pane    PaneID
	Session SessionID
	Command Command
}
