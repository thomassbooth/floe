package ui

import (
	"reflect"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/thomassbooth/floe/internal/input"
	"github.com/thomassbooth/floe/internal/theme"
)

// Config is what the client reads from the config files.
type Config struct {
	Keymap input.Keymap
	// Animations moves windows smoothly when the layout changes.
	Animations bool
	// DimUnfocused draws the text of windows without focus faintly.
	DimUnfocused bool
	// FPS is how many times a second, at most, the screen is drawn;
	// DefaultFPS when not above zero.
	FPS int
	// Theme names the theme that was picked, empty if none was.
	Theme string
	// Notice describes any problem with the files, for the status bar. A
	// file with a problem has no part in the rest of the config.
	Notice string
}

// ConfigSource reads the config files and says when they change. The
// client never touches the files itself.
type ConfigSource interface {
	// Load reads the files now. It may block on the disk.
	Load() Config
	// Changed receives after the files change.
	Changed() <-chan struct{}
}

// configLoadedMsg carries a config read from the files. manual is set when
// it was asked for with a key rather than noticed.
type configLoadedMsg struct {
	config Config
	manual bool
}

// configReloaded is shown when a reload changed something, or was asked
// for.
const configReloaded = "config reloaded"

// waitConfig waits for the files to change and reads them, off the update
// loop since reading can block.
func (m Model) waitConfig() tea.Msg {
	<-m.source.Changed()
	return configLoadedMsg{config: m.source.Load()}
}

// reloadConfig reads the files now.
func (m Model) reloadConfig() tea.Cmd {
	if m.source == nil {
		return nil
	}
	return func() tea.Msg {
		return configLoadedMsg{config: m.source.Load(), manual: true}
	}
}

// configLoaded applies a config read from the files and says how it went.
// A broken file is reported each time it is read; once it is fixed, its
// report goes.
func (m *Model) configLoaded(msg configLoadedMsg) tea.Cmd {
	changed := m.useConfig(msg.config)
	wasBroken := m.configNotice != ""
	switch {
	case msg.config.Notice != "":
		m.notice, m.info = msg.config.Notice, ""
	case changed || msg.manual || wasBroken:
		if wasBroken && m.notice == m.configNotice {
			m.notice = ""
		}
		m.info = configReloaded
	}
	m.configNotice = msg.config.Notice
	if msg.manual {
		return nil
	}
	return m.waitConfig
}

// useConfig switches to c and reports whether that changed anything other
// than the theme, which shows for itself.
func (m *Model) useConfig(c Config) bool {
	fps := c.FPS
	if fps <= 0 {
		fps = DefaultFPS
	}
	interval := time.Second / time.Duration(fps)
	changed := m.keys == nil ||
		!reflect.DeepEqual(m.keys.Keymap(), c.Keymap) ||
		m.animate != c.Animations ||
		m.dim != c.DimUnfocused ||
		m.frameInterval != interval

	if m.keys == nil {
		m.keys = input.NewMachine(c.Keymap)
	} else {
		m.keys.SetKeymap(c.Keymap)
	}
	m.animate, m.dim, m.frameInterval = c.Animations, c.DimUnfocused, interval

	// Only a theme saved since the last read is taken, so a reload about
	// something else leaves the theme on screen alone.
	if c.Theme != m.savedTheme {
		m.savedTheme = c.Theme
		if t, ok := theme.Lookup(c.Theme); ok {
			m.theme, m.themeChosen = t, true
		}
	}
	return changed
}
