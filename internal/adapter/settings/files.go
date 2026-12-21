package settings

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sync"

	"github.com/thomassbooth/floe/internal/input"
	"github.com/thomassbooth/floe/internal/theme"
)

// Defaults are what the client uses for a setting floe.conf leaves out.
// They depend on where the client runs, so the caller picks them.
type Defaults struct {
	Animations   bool
	DimUnfocused bool
	FPS          int
	Notify       bool
	Sidebar      bool
}

// Client is what the config files say, with the defaults filled in.
type Client struct {
	Keymap       input.Keymap
	Animations   bool
	DimUnfocused bool
	FPS          int
	Notify       bool
	Sidebar      bool
	// Theme names the theme that was picked, empty if none was.
	Theme string
	// Themes are the custom themes in the themes directory, by name.
	Themes []theme.Theme
	// Notice describes any problem with the files, for the status bar.
	Notice string
}

// Files reads the client's config files: keybinds.conf, floe.conf,
// settings.json and the custom themes in the themes directory. It keeps what it last read from each without a mistake,
// so a slip while editing one never takes away what worked. Its methods
// are safe to call from any goroutine.
type Files struct {
	defaults Defaults
	// dirErr is why the config directory could not be found, if it could
	// not; then there is nothing to read or watch.
	dirErr       error
	keybindsPath string
	configPath   string
	themesPath   string
	prefs        *File
	watcher      *Watcher

	mu     sync.Mutex
	keymap input.Keymap
	conf   Config
	themes themeFiles
	read   bool
}

// OpenFiles finds the config files in Dir and starts watching them.
func OpenFiles(d Defaults) *Files {
	f := &Files{defaults: d, keymap: input.DefaultKeymap(), themes: themeFiles{}}
	dir, err := Dir()
	if err != nil {
		f.dirErr = err
		return f
	}
	prefsPath := filepath.Join(dir, "settings.json")
	f.keybindsPath = filepath.Join(dir, "keybinds.conf")
	f.configPath = filepath.Join(dir, "floe.conf")
	f.themesPath = filepath.Join(dir, ThemesDir)
	// A broken settings.json is reported by Load like the other files.
	f.prefs, _ = Open(prefsPath)
	f.watcher = Watch(WatchInterval, prefsPath, f.keybindsPath, f.configPath, f.themesPath)
	return f
}

// Close stops watching the files.
func (f *Files) Close() {
	if f.watcher != nil {
		f.watcher.Close()
	}
}

// Changed receives after the files change. It never receives when the
// files could not be found.
func (f *Files) Changed() <-chan struct{} {
	if f.watcher == nil {
		return nil
	}
	return f.watcher.Changed()
}

// Prefs is settings.json, where the theme picked is saved; nil when the
// config directory could not be found.
func (f *Files) Prefs() *File { return f.prefs }

// Load reads the files now. Each problem comes back in the notice, and the
// file it is in counts for nothing until it is fixed: on the first read
// that means its defaults, later what it said before.
func (f *Files) Load() Client {
	f.mu.Lock()
	defer f.mu.Unlock()
	var errs []error
	if f.dirErr != nil {
		errs = append(errs, f.dirErr)
	} else {
		if km, kmErrs := ReadKeybinds(f.keybindsPath); len(kmErrs) == 0 {
			f.keymap = km
		} else {
			errs = append(errs, kmErrs...)
		}
		if conf, confErrs := ReadConfig(f.configPath); len(confErrs) == 0 {
			f.conf = conf
		} else {
			errs = append(errs, confErrs...)
		}
	}
	var themes []theme.Theme
	if f.dirErr == nil {
		var themeErrs []error
		themes, themeErrs = f.themes.read(f.themesPath)
		errs = append(errs, themeErrs...)
	}
	var picked string
	if f.prefs != nil {
		if err := f.prefs.Reload(); err != nil {
			errs = append(errs, err)
		}
		picked, _ = f.prefs.Theme()
	}
	problems := notice(errs, f.read)
	f.read = true

	c := Client{
		Keymap:       f.keymap,
		Animations:   f.defaults.Animations,
		DimUnfocused: f.defaults.DimUnfocused,
		FPS:          f.defaults.FPS,
		Notify:       f.defaults.Notify,
		Sidebar:      f.defaults.Sidebar,
		Theme:        picked,
		Themes:       themes,
		Notice:       problems,
	}
	if f.conf.Animations != nil {
		c.Animations = *f.conf.Animations
	}
	if f.conf.DimUnfocused != nil {
		c.DimUnfocused = *f.conf.DimUnfocused
	}
	if f.conf.FPS != nil {
		c.FPS = *f.conf.FPS
	}
	if f.conf.Notify != nil {
		c.Notify = *f.conf.Notify
	}
	if f.conf.Sidebar != nil {
		c.Sidebar = *f.conf.Sidebar
	}
	return c
}

// ReadKeybinds returns the default keymap with the keybinds.conf at path
// applied. A missing file leaves the defaults. A file with any mistake is
// not used at all: the defaults come back with every problem found, each
// naming the file and line.
func ReadKeybinds(path string) (input.Keymap, []error) {
	km := input.DefaultKeymap()
	src, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return km, nil
	}
	if err != nil {
		return km, []error{err}
	}
	km, configErrs := input.ParseConfig(string(src), km)
	errs := make([]error, len(configErrs))
	for i, e := range configErrs {
		errs[i] = fmt.Errorf("%s %w", filepath.Base(path), e)
	}
	return km, errs
}

// notice sums up problems with the config files for the status bar, which
// has room for one line. Until the files have been read once, what is used
// instead of a broken file is its defaults.
func notice(errs []error, readBefore bool) string {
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
