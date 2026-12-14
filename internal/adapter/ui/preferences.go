package ui

// Preferences keeps the client's choices across restarts. The settings file
// implements it; a nil Preferences remembers nothing. What was saved comes
// back through the Config.
type Preferences interface {
	SetTheme(name string) error
}
