package settings

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/thomassbooth/floe/internal/theme"
)

// ThemesDir is the directory of custom themes inside the config directory:
// one file per theme, named after it, such as themes/midnight.conf.
const ThemesDir = "themes"

// themeFiles keeps the custom themes last read from a themes directory
// without a mistake, by name, so a slip while editing one keeps the theme
// as it was.
type themeFiles map[string]theme.Theme

// read reads the custom themes in dir, a theme to each .conf file. It
// returns them in order of name, each from its file now if the file has
// no mistake and else as it was last read, with every problem found.
func (kept themeFiles) read(dir string) ([]theme.Theme, []error) {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		clear(kept)
		return nil, nil
	}
	if err != nil {
		return kept.list(), []error{fmt.Errorf("read themes: %w", err)}
	}
	var errs []error
	present := map[string]bool{}
	for _, e := range entries {
		name, ok := strings.CutSuffix(e.Name(), ".conf")
		if e.IsDir() || !ok {
			continue
		}
		present[name] = true
		where := filepath.Join(ThemesDir, e.Name())
		if _, builtIn := theme.Lookup(name); builtIn {
			errs = append(errs, fmt.Errorf("%s: %s is a built-in theme, so give yours another name", where, name))
			continue
		}
		src, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", where, err))
			continue
		}
		t, themeErrs := theme.Parse(name, string(src))
		for _, e := range themeErrs {
			errs = append(errs, fmt.Errorf("%s %w", where, e))
		}
		if len(themeErrs) == 0 {
			kept[name] = t
		}
	}
	for name := range kept {
		if !present[name] {
			delete(kept, name)
		}
	}
	return kept.list(), errs
}

// list returns the themes in order of name.
func (kept themeFiles) list() []theme.Theme {
	out := make([]theme.Theme, 0, len(kept))
	for _, t := range kept {
		out = append(out, t)
	}
	slices.SortFunc(out, func(a, b theme.Theme) int { return strings.Compare(a.Name, b.Name) })
	return out
}
