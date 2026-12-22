package ui

import (
	"reflect"
	"slices"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/thomassbooth/floe/internal/input"
	"github.com/thomassbooth/floe/internal/theme"
)

// Config is what the client reads from the config files.
type Config struct {
	Keymap       input.Keymap
	Animations   bool
	DimUnfocused bool
	// Notify sends a desktop notification when a coding agent wants
	// someone.
	Notify  bool
	Sidebar bool
	// FPS caps how often the screen is drawn; DefaultFPS when not above
	// zero.
	FPS int
	// Theme names the theme that was picked, empty if none was.
	Theme  string
	Themes []theme.Theme
	// Notice describes any problem with the files. A file with a problem
	// has no part in the rest of the config.
	Notice string
}

// ConfigSource reads the config files and says when they change.
type ConfigSource interface {
	// Load may block on the disk.
	Load() Config
	Changed() <-chan struct{}
}

type configLoadedMsg struct{ config Config }

const configReloaded = "config reloaded"

// waitConfig runs off the update loop since reading can block.
func (m Model) waitConfig() tea.Msg {
	<-m.source.Changed()
	return configLoadedMsg{config: m.source.Load()}
}

// configLoaded reports a broken file each time it is read, and drops the
// report once it is fixed.
func (m *Model) configLoaded(msg configLoadedMsg) tea.Cmd {
	changed := m.useConfig(msg.config)
	// The sidebar setting may have given the windows room or taken it.
	_, wait := m.placeSession()
	wasBroken := m.configNotice != ""
	switch {
	case msg.config.Notice != "":
		m.notice, m.info = msg.config.Notice, ""
	case changed || wasBroken:
		if wasBroken && m.notice == m.configNotice {
			m.notice = ""
		}
		m.info = configReloaded
	}
	m.configNotice = msg.config.Notice
	return tea.Batch(wait, m.waitConfig)
}

// useConfig reports whether anything changed other than the theme picked,
// which shows for itself. A custom theme added or edited counts, since it
// shows only in the picker.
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
		m.notify != c.Notify ||
		m.sidebarSetting != c.Sidebar ||
		m.frameInterval != interval ||
		!slices.Equal(m.customThemes, c.Themes)

	// The key that shows or hides the sidebar holds until the file says
	// otherwise, so a reload about something else leaves it alone.
	if m.keys == nil || m.sidebarSetting != c.Sidebar {
		m.sidebar = c.Sidebar
	}
	m.sidebarSetting = c.Sidebar

	if m.keys == nil {
		m.keys = input.NewMachine(c.Keymap)
	} else {
		m.keys.SetKeymap(c.Keymap)
	}
	m.animate, m.dim, m.notify, m.frameInterval = c.Animations, c.DimUnfocused, c.Notify, interval

	// Only a theme saved since the last read is taken, so a reload about
	// something else leaves the theme alone. One not found yet, such as a
	// broken custom theme, is tried again on the next read.
	m.customThemes = c.Themes
	if c.Theme != m.savedTheme {
		if t, ok := m.lookupTheme(c.Theme); ok {
			m.theme, m.themeChosen, m.savedTheme = t, true, c.Theme
		}
	} else if t, ok := m.lookupTheme(m.theme.Name); ok && t != m.theme && m.overlay == nil {
		// The custom theme on screen was edited. Not while the picker is
		// open, which is showing a preview.
		m.theme = t
	}
	return changed
}

func (m *Model) lookupTheme(name string) (theme.Theme, bool) {
	if t, ok := theme.Lookup(name); ok {
		return t, true
	}
	i := slices.IndexFunc(m.customThemes, func(t theme.Theme) bool { return t.Name == name })
	if i < 0 {
		return theme.Theme{}, false
	}
	return m.customThemes[i], true
}

func (m *Model) themes() []theme.Theme {
	return append(theme.All(), m.customThemes...)
}
