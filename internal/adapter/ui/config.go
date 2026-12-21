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
	Keymap input.Keymap
	// Animations moves windows smoothly when the layout changes.
	Animations bool
	// DimUnfocused draws the text of windows without focus faintly.
	DimUnfocused bool
	// Notify sends a desktop notification through the terminal when a
	// coding agent wants someone.
	Notify bool
	// Sidebar shows the sidebar of the session's windows and their
	// agents, where the screen is wide enough for it.
	Sidebar bool
	// FPS is how many times a second, at most, the screen is drawn;
	// DefaultFPS when not above zero.
	FPS int
	// Theme names the theme that was picked, empty if none was.
	Theme string
	// Themes are the user's own themes, offered after the built-in ones.
	Themes []theme.Theme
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

// configLoadedMsg carries a config read from the files after they changed.
type configLoadedMsg struct{ config Config }

// configReloaded is shown when a reload changed something.
const configReloaded = "config reloaded"

// waitConfig waits for the files to change and reads them, off the update
// loop since reading can block.
func (m Model) waitConfig() tea.Msg {
	<-m.source.Changed()
	return configLoadedMsg{config: m.source.Load()}
}

// configLoaded applies a config read from the files and says how it went.
// A broken file is reported each time it is read; once it is fixed, its
// report goes.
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

// useConfig switches to c and reports whether that changed anything other
// than the theme picked, which shows for itself. A custom theme added or
// edited counts, since it shows only in the picker.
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
	// something else leaves the theme on screen alone. A saved theme that
	// cannot be found yet, such as a custom one with a mistake, is tried
	// again on the next read.
	m.customThemes = c.Themes
	if c.Theme != m.savedTheme {
		if t, ok := m.lookupTheme(c.Theme); ok {
			m.theme, m.themeChosen, m.savedTheme = t, true, c.Theme
		}
	} else if t, ok := m.lookupTheme(m.theme.Name); ok && t != m.theme && m.overlay == nil {
		// The custom theme on screen was edited: show the edit. Not
		// while the picker is open, which is showing a preview.
		m.theme = t
	}
	return changed
}

// lookupTheme finds a theme by name among the built-in themes and the
// user's own.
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

// themes are the themes offered in the picker: the built-in ones, then the
// user's own.
func (m *Model) themes() []theme.Theme {
	return append(theme.All(), m.customThemes...)
}
