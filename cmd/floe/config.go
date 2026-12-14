package main

import (
	"fmt"
	"os"
	"sync"

	"github.com/thomassbooth/floe/internal/adapter/opener"
	"github.com/thomassbooth/floe/internal/adapter/settings"
	"github.com/thomassbooth/floe/internal/adapter/ui"
	"github.com/thomassbooth/floe/internal/input"
)

// configFiles reads the client's config files: keybinds.conf, floe.conf
// and settings.json. It keeps what it last read from each without a
// mistake, so a slip while editing one never takes away what worked.
type configFiles struct {
	prefs   *settings.File
	watcher *settings.Watcher

	mu     sync.Mutex
	keymap input.Keymap
	conf   settings.Config
	read   bool
}

// openConfig starts watching the config files.
func openConfig() *configFiles {
	c := &configFiles{keymap: input.DefaultKeymap()}
	var paths []string
	if path, err := settings.DefaultPath(); err == nil {
		// A broken file is reported by Load like the others.
		c.prefs, _ = settings.Open(path)
		paths = append(paths, path)
	}
	if path, err := settings.KeybindsPath(); err == nil {
		paths = append(paths, path)
	}
	if path, err := settings.ConfigPath(); err == nil {
		paths = append(paths, path)
	}
	if len(paths) > 0 {
		c.watcher = settings.Watch(settings.WatchInterval, paths...)
	}
	return c
}

// Close stops watching the files.
func (c *configFiles) Close() {
	if c.watcher != nil {
		c.watcher.Close()
	}
}

// Changed implements ui.ConfigSource.
func (c *configFiles) Changed() <-chan struct{} {
	if c.watcher == nil {
		return nil
	}
	return c.watcher.Changed()
}

// Load implements ui.ConfigSource. Each problem comes back as a notice for
// the status bar, and the file it is in counts for nothing until it is
// fixed: at startup that means its defaults, later what it said before.
func (c *configFiles) Load() ui.Config {
	c.mu.Lock()
	defer c.mu.Unlock()
	var errs []error
	if km, kmErrs := loadKeymap(); len(kmErrs) == 0 {
		c.keymap = km
	} else {
		errs = append(errs, kmErrs...)
	}
	if conf, confErrs := loadConfig(); len(confErrs) == 0 {
		c.conf = conf
	} else {
		errs = append(errs, confErrs...)
	}
	var themeName string
	if c.prefs != nil {
		if err := c.prefs.Reload(); err != nil {
			errs = append(errs, err)
		}
		themeName, _ = c.prefs.Theme()
	}
	notice := configNotice(errs, c.read)
	c.read = true

	cfg := ui.Config{
		Keymap:       c.keymap,
		Animations:   !overSSH(),
		DimUnfocused: true,
		FPS:          ui.DefaultFPS,
		Theme:        themeName,
		Notice:       notice,
	}
	if c.conf.Animations != nil {
		cfg.Animations = *c.conf.Animations
	}
	if c.conf.DimUnfocused != nil {
		cfg.DimUnfocused = *c.conf.DimUnfocused
	}
	if c.conf.FPS != nil {
		cfg.FPS = *c.conf.FPS
	}
	return cfg
}

// clientOptions gathers what the client needs, starting with what the
// config files say now.
func clientOptions(files *configFiles) ui.Options {
	// Over SSH the desktop is at the other end, out of floe's reach.
	var openLink func(string) error
	if !overSSH() {
		openLink = opener.Open
	}
	o := ui.Options{
		Config:   files.Load(),
		Source:   files,
		OpenLink: openLink,
	}
	// A nil *settings.File would be a Preferences that is not nil.
	if files.prefs != nil {
		o.Prefs = files.prefs
	}
	return o
}

// loadConfig reads floe.conf, if there is one.
func loadConfig() (settings.Config, []error) {
	path, err := settings.ConfigPath()
	if err != nil {
		return settings.Config{}, []error{err}
	}
	return settings.ReadConfig(path)
}

// overSSH reports whether floe is being used over SSH, where each frame of
// an animation is a round trip that may arrive late or in a lump.
func overSSH() bool {
	return os.Getenv("SSH_CONNECTION") != "" || os.Getenv("SSH_TTY") != ""
}

// configNotice sums up problems with the config files for the status bar,
// which has room for one line. Until the files have been read once, what
// is used instead of a broken file is its defaults.
func configNotice(errs []error, readBefore bool) string {
	instead := "using the defaults"
	if readBefore {
		instead = "keeping the last good config"
	}
	switch len(errs) {
	case 0:
		return ""
	case 1:
		return fmt.Sprintf("%s · %s until it is fixed", errs[0], instead)
	}
	return fmt.Sprintf("%s · %d more · %s until they are fixed", errs[0], len(errs)-1, instead)
}
