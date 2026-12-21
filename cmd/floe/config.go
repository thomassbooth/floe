package main

import (
	"os"

	"github.com/thomassbooth/floe/internal/adapter/opener"
	"github.com/thomassbooth/floe/internal/adapter/settings"
	"github.com/thomassbooth/floe/internal/adapter/ui"
)

// configSource hands the client what the config files say.
type configSource struct{ files *settings.Files }

// openConfig starts watching the config files, with defaults that suit
// where this client runs.
func openConfig() configSource {
	return configSource{settings.OpenFiles(settings.Defaults{
		Animations:   !overSSH(),
		DimUnfocused: true,
		FPS:          ui.DefaultFPS,
		Notify:       true,
		Sidebar:      true,
	})}
}

// Close stops watching the files.
func (s configSource) Close() { s.files.Close() }

// Changed implements ui.ConfigSource.
func (s configSource) Changed() <-chan struct{} { return s.files.Changed() }

// Load implements ui.ConfigSource.
func (s configSource) Load() ui.Config {
	c := s.files.Load()
	return ui.Config{
		Keymap:       c.Keymap,
		Animations:   c.Animations,
		DimUnfocused: c.DimUnfocused,
		FPS:          c.FPS,
		Notify:       c.Notify,
		Sidebar:      c.Sidebar,
		Theme:        c.Theme,
		Themes:       c.Themes,
		Notice:       c.Notice,
	}
}

// clientOptions gathers what the client needs, starting with what the
// config files say now.
func clientOptions(src configSource) ui.Options {
	// Over SSH the desktop is at the other end, out of floe's reach.
	var openLink func(string) error
	if !overSSH() {
		openLink = opener.Open
	}
	o := ui.Options{
		Config:   src.Load(),
		Source:   src,
		OpenLink: openLink,
	}
	// A nil *settings.File would be a Preferences that is not nil.
	if prefs := src.files.Prefs(); prefs != nil {
		o.Prefs = prefs
	}
	return o
}

// overSSH reports whether floe is being used over SSH, where each frame of
// an animation is a round trip that may arrive late or in a lump, and the
// desktop is on another machine.
func overSSH() bool {
	return os.Getenv("SSH_CONNECTION") != "" || os.Getenv("SSH_TTY") != ""
}
