package socket

// Apart is always false: a sandbox on macOS hides no process IDs.
func (Place) Apart() bool { return false }
