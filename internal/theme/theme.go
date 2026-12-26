// Package theme is the catalog of color themes the client draws with, as
// plain data with no dependencies.
package theme

import (
	"fmt"
	"image/color"
	"math"
	"slices"
)

// Theme is the set of colors floe's own chrome is drawn with. Panes keep
// their own colors.
type Theme struct {
	// Name identifies the theme in settings, such as "tokyo-night".
	Name  string
	Label string
	// Dark is set for themes made for dark terminal backgrounds.
	Dark bool

	Accent      color.Color // focused frame, badges, selection
	Border      color.Color // unfocused frames
	Title       color.Color // unfocused titles
	BarFg       color.Color // status bar, sidebar and popup text
	BarDim      color.Color // hints and secondary text
	BadgeFg     color.Color // text on the accent color
	ActiveTabBg color.Color // selected rows
	// BarBg is close to the terminal background the theme was made for. The
	// status bar is drawn on it only in a terminal of the other kind.
	BarBg color.Color
	// Error, Warn and Success are drawn on the terminal's background and on PanelBg.
	Error   color.Color
	Warn    color.Color
	Success color.Color

	// PanelBg is behind popups. Left out, it is between BarBg and ActiveTabBg.
	PanelBg color.Color

	// MatchBg is behind BarFg text that a search found: Warn, toned down.
	MatchBg color.Color

	// SidebarFg follows BarFg if left out. Without the others, the sidebar has
	// no background of its own.
	SidebarBg       color.Color
	SidebarFg       color.Color
	SidebarActiveBg color.Color
	// SidebarSession is for the names of sessions. It is unlike the accent and
	// the colors of states, so that a name passes for neither.
	SidebarSession color.Color
}

func (t Theme) complete() Theme {
	if t.PanelBg == nil && t.BarBg != nil && t.ActiveTabBg != nil {
		t.PanelBg = mix(t.BarBg, t.ActiveTabBg, 0.35)
	}
	if t.BarBg != nil && t.Warn != nil {
		t.MatchBg = mix(t.BarBg, t.Warn, 0.2)
	}
	if t.SidebarFg == nil {
		t.SidebarFg = t.BarFg
	}
	return t
}

// mix goes from a to b by so much of the way.
func mix(a, b color.Color, by float64) color.Color {
	ar, ag, ab, _ := a.RGBA()
	br, bg, bb, _ := b.RGBA()
	at := func(x, y uint32) uint8 {
		return uint8(math.Round((float64(x)*(1-by) + float64(y)*by) / 0x101))
	}
	return color.RGBA{R: at(ar, br), G: at(ag, bg), B: at(ab, bb), A: 0xFF}
}

// Default is the theme used until one is chosen.
const Default = "violet"

// DefaultLight is the theme used until one is chosen, on a light terminal.
const DefaultLight = "catppuccin-latte"

var catalog = []Theme{
	{
		Name: "violet", Label: "Violet", Dark: true,
		Accent: hex("#8B5CF6"), Border: hex("#6B7481"), Title: hex("#9CA3AF"),
		BarBg: hex("#1F2937"), BarFg: hex("#E5E7EB"), BarDim: hex("#9CA3AF"),
		BadgeFg: hex("#FFFFFF"), ActiveTabBg: hex("#374151"), Error: hex("#F87171"),
		Warn: hex("#FBBF24"), Success: hex("#34D399"), SidebarSession: hex("#38BDF8"),
	},
	{
		Name: "catppuccin-mocha", Label: "Catppuccin Mocha", Dark: true,
		Accent: hex("#CBA6F7"), Border: hex("#6C7086"), Title: hex("#A6ADC8"),
		BarBg: hex("#181825"), BarFg: hex("#CDD6F4"), BarDim: hex("#9399B2"),
		BadgeFg: hex("#11111B"), ActiveTabBg: hex("#313244"), Error: hex("#F38BA8"),
		Warn: hex("#F9E2AF"), Success: hex("#A6E3A1"), SidebarSession: hex("#89B4FA"),
	},
	{
		Name: "catppuccin-latte", Label: "Catppuccin Latte", Dark: false,
		Accent: hex("#8839EF"), Border: hex("#787C90"), Title: hex("#6C6F85"),
		BarBg: hex("#DCE0E8"), BarFg: hex("#4C4F69"), BarDim: hex("#5C5F77"),
		BadgeFg: hex("#EFF1F5"), ActiveTabBg: hex("#CCD0DA"), Error: hex("#C40E35"),
		Warn: hex("#985000"), Success: hex("#2A6E1B"), SidebarSession: hex("#1A53C6"),
	},
	{
		Name: "tokyo-night", Label: "Tokyo Night", Dark: true,
		Accent: hex("#7AA2F7"), Border: hex("#5B648E"), Title: hex("#A9B1D6"),
		BarBg: hex("#16161E"), BarFg: hex("#C0CAF5"), BarDim: hex("#737AA2"),
		BadgeFg: hex("#1A1B26"), ActiveTabBg: hex("#292E42"), Error: hex("#F7768E"),
		Warn: hex("#E0AF68"), Success: hex("#9ECE6A"), SidebarSession: hex("#BB9AF7"),
	},
	{
		Name: "gruvbox", Label: "Gruvbox", Dark: true,
		Accent: hex("#FE8019"), Border: hex("#766B60"), Title: hex("#A89984"),
		BarBg: hex("#1D2021"), BarFg: hex("#EBDBB2"), BarDim: hex("#A89984"),
		BadgeFg: hex("#1D2021"), ActiveTabBg: hex("#3C3836"), Error: hex("#FB4934"),
		Warn: hex("#FABD2F"), Success: hex("#B8BB26"), SidebarSession: hex("#D3869B"),
	},
	{
		Name: "nord", Label: "Nord", Dark: true,
		Accent: hex("#88C0D0"), Border: hex("#6B829C"), Title: hex("#81A1C1"),
		BarBg: hex("#2E3440"), BarFg: hex("#ECEFF4"), BarDim: hex("#9AA5B8"),
		BadgeFg: hex("#2E3440"), ActiveTabBg: hex("#434C5E"), Error: hex("#E08D95"),
		Warn: hex("#EBCB8B"), Success: hex("#A3BE8C"), SidebarSession: hex("#C9A0DC"),
	},
	{
		Name: "rose-pine", Label: "Rosé Pine", Dark: true,
		Accent: hex("#EBBCBA"), Border: hex("#6C6983"), Title: hex("#908CAA"),
		BarBg: hex("#1F1D2E"), BarFg: hex("#E0DEF4"), BarDim: hex("#908CAA"),
		BadgeFg: hex("#191724"), ActiveTabBg: hex("#403D52"), Error: hex("#EB6F92"),
		Warn: hex("#F6C177"), Success: hex("#9CCFD8"), SidebarSession: hex("#C4A7E7"),
	},
	{
		Name: "dracula", Label: "Dracula", Dark: true,
		Accent: hex("#BD93F9"), Border: hex("#6272A4"), Title: hex("#9AA5CE"),
		BarBg: hex("#21222C"), BarFg: hex("#F8F8F2"), BarDim: hex("#9AA5CE"),
		BadgeFg: hex("#21222C"), ActiveTabBg: hex("#44475A"), Error: hex("#FF6060"),
		Warn: hex("#FFB86C"), Success: hex("#50FA7B"), SidebarSession: hex("#8BE9FD"),
	},
}

// All returns every built-in theme, in the order they are offered.
func All() []Theme {
	out := make([]Theme, len(catalog))
	for i, t := range catalog {
		out[i] = t.complete()
	}
	return out
}

// Lookup returns the built-in theme with the given name.
func Lookup(name string) (Theme, bool) {
	t, ok := lookupRaw(name)
	return t.complete(), ok
}

// lookupRaw leaves unset colors unset, for a custom theme to fill in.
func lookupRaw(name string) (Theme, bool) {
	i := slices.IndexFunc(catalog, func(t Theme) bool { return t.Name == name })
	if i < 0 {
		return Theme{}, false
	}
	return catalog[i], true
}

// MustLookup is Lookup for names known to be in the catalog.
func MustLookup(name string) Theme {
	t, ok := Lookup(name)
	if !ok {
		panic(fmt.Sprintf("theme %q is not in the catalog", name))
	}
	return t
}

// hex panics on a malformed value, since the catalog is fixed.
func hex(s string) color.Color {
	var r, g, b uint8
	if _, err := fmt.Sscanf(s, "#%02x%02x%02x", &r, &g, &b); err != nil || len(s) != 7 {
		panic(fmt.Sprintf("bad color %q", s))
	}
	return color.RGBA{R: r, G: g, B: b, A: 0xFF}
}
