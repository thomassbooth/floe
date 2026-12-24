package theme

import (
	"fmt"
	"image/color"
	"regexp"
	"strconv"
	"strings"
)

// ValidName reports whether a file name can name a custom theme.
func ValidName(name string) bool { return validName.MatchString(name) }

var validName = regexp.MustCompile(`^[a-z][a-z0-9-]{0,39}$`)

var colorSettings = map[string]func(*Theme) *color.Color{
	"accent":            func(t *Theme) *color.Color { return &t.Accent },
	"border":            func(t *Theme) *color.Color { return &t.Border },
	"title":             func(t *Theme) *color.Color { return &t.Title },
	"bar-bg":            func(t *Theme) *color.Color { return &t.BarBg },
	"panel-bg":          func(t *Theme) *color.Color { return &t.PanelBg },
	"bar-fg":            func(t *Theme) *color.Color { return &t.BarFg },
	"bar-dim":           func(t *Theme) *color.Color { return &t.BarDim },
	"badge-fg":          func(t *Theme) *color.Color { return &t.BadgeFg },
	"active-tab-bg":     func(t *Theme) *color.Color { return &t.ActiveTabBg },
	"error":             func(t *Theme) *color.Color { return &t.Error },
	"warn":              func(t *Theme) *color.Color { return &t.Warn },
	"success":           func(t *Theme) *color.Color { return &t.Success },
	"sidebar-bg":        func(t *Theme) *color.Color { return &t.SidebarBg },
	"sidebar-fg":        func(t *Theme) *color.Color { return &t.SidebarFg },
	"sidebar-active-bg": func(t *Theme) *color.Color { return &t.SidebarActiveBg },
	"sidebar-session":   func(t *Theme) *color.Color { return &t.SidebarSession },
}

// Parse reads a custom theme called name from its file: one "setting value"
// per line, # for comments. Colors left out come from the base theme
// (Default if none), except the popups' and the sidebar's, which follow the
// rest of the theme.
// It returns every problem found, each naming its line.
//
//	label       Midnight
//	base        tokyo-night
//	accent      #7AA2F7
func Parse(name, src string) (Theme, []error) {
	var errs []error
	fail := func(line int, format string, args ...any) {
		errs = append(errs, fmt.Errorf("line %d: %s", line, fmt.Sprintf(format, args...)))
	}
	if !ValidName(name) {
		errs = append(errs, fmt.Errorf("%q is not a theme name: use lower case letters, digits and dashes, starting with a letter", name))
	}

	type setting struct {
		line  int
		value string
	}
	settings := map[string]setting{}
	var order []string
	for i, line := range strings.Split(src, "\n") {
		key, value, _ := strings.Cut(strings.TrimSpace(line), " ")
		value = strings.TrimSpace(value)
		if key == "" || strings.HasPrefix(key, "#") {
			continue
		}
		if _, dup := settings[key]; dup {
			fail(i+1, "%s is set twice", key)
			continue
		}
		settings[key] = setting{line: i + 1, value: value}
		order = append(order, key)
	}

	baseName := Default
	if b, ok := settings["base"]; ok {
		baseName = b.value
	}
	t, ok := lookupRaw(baseName)
	if !ok {
		fail(settings["base"].line, "no built-in theme is called %q", baseName)
	}
	t.Name, t.Label = name, name

	for _, key := range order {
		s := settings[key]
		switch key {
		case "base":
		case "label":
			if s.value == "" {
				fail(s.line, "label takes the name to show")
				continue
			}
			t.Label = s.value
		case "dark":
			switch s.value {
			case "on":
				t.Dark = true
			case "off":
				t.Dark = false
			default:
				fail(s.line, "dark takes on or off")
			}
		default:
			field, known := colorSettings[key]
			if !known {
				fail(s.line, "unknown setting %q", key)
				continue
			}
			c, ok := parseColor(s.value)
			if !ok {
				fail(s.line, "%s takes a color written #RGB or #RRGGBB, not %q", key, s.value)
				continue
			}
			*field(&t) = c
		}
	}
	if len(errs) > 0 {
		return Theme{}, errs
	}
	return t.complete(), nil
}

func parseColor(s string) (color.Color, bool) {
	hexDigits, ok := strings.CutPrefix(s, "#")
	if !ok {
		return nil, false
	}
	if len(hexDigits) == 3 {
		hexDigits = strings.Repeat(hexDigits[:1], 2) + strings.Repeat(hexDigits[1:2], 2) + strings.Repeat(hexDigits[2:], 2)
	}
	if len(hexDigits) != 6 {
		return nil, false
	}
	v, err := strconv.ParseUint(hexDigits, 16, 32)
	if err != nil {
		return nil, false
	}
	return color.RGBA{R: uint8(v >> 16), G: uint8(v >> 8), B: uint8(v), A: 0xFF}, true
}
