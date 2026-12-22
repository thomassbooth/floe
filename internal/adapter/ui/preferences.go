package ui

// Preferences keeps the client's choices across restarts; nil remembers
// nothing. What was saved comes back through the Config.
type Preferences interface {
	SetTheme(name string) error
}
