package ui

import (
	"image/color"
	"unicode"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"

	"github.com/thomassbooth/floe/internal/domain"
)

var specialKeys = map[rune]rune{
	tea.KeyUp:     domain.KeyUp,
	tea.KeyDown:   domain.KeyDown,
	tea.KeyLeft:   domain.KeyLeft,
	tea.KeyRight:  domain.KeyRight,
	tea.KeyHome:   domain.KeyHome,
	tea.KeyEnd:    domain.KeyEnd,
	tea.KeyPgUp:   domain.KeyPgUp,
	tea.KeyPgDown: domain.KeyPgDown,
	tea.KeyInsert: domain.KeyInsert,
	tea.KeyDelete: domain.KeyDelete,
	tea.KeyF1:     domain.KeyF1,
	tea.KeyF2:     domain.KeyF2,
	tea.KeyF3:     domain.KeyF3,
	tea.KeyF4:     domain.KeyF4,
	tea.KeyF5:     domain.KeyF5,
	tea.KeyF6:     domain.KeyF6,
	tea.KeyF7:     domain.KeyF7,
	tea.KeyF8:     domain.KeyF8,
	tea.KeyF9:     domain.KeyF9,
	tea.KeyF10:    domain.KeyF10,
	tea.KeyF11:    domain.KeyF11,
	tea.KeyF12:    domain.KeyF12,
}

// toDomainKey reports false for keys not supported yet, such as keypad
// keys.
func toDomainKey(k tea.Key) (domain.Key, bool) {
	mod := toDomainMod(k.Mod)

	if special, ok := specialKeys[k.Code]; ok {
		return domain.Key{Code: special, Mod: mod}, true
	}
	if k.Text != "" && mod&domain.ModCtrl == 0 {
		r, _ := utf8.DecodeRuneInString(k.Text)
		return domain.Key{Code: r, Text: k.Text, Mod: mod &^ domain.ModShift}, true
	}
	if k.Code > unicode.MaxRune {
		return domain.Key{}, false
	}
	if mod&domain.ModShift != 0 && mod&domain.ModCtrl == 0 && k.Code > domain.KeySpace && k.Code != domain.KeyBackspace {
		// Alt or super keeps a key from having text, but shift is still part of
		// the character.
		return domain.Key{Code: shifted(k), Mod: mod &^ domain.ModShift}, true
	}
	return domain.Key{Code: k.Code, Mod: mod}, true
}

// shifted is the character that a key types with shift. Without kitty's keyboard
// protocol the code of a sign is that character already.
func shifted(k tea.Key) rune {
	if k.ShiftedCode != 0 {
		return k.ShiftedCode
	}
	return unicode.ToUpper(k.Code)
}

func toDomainMod(m tea.KeyMod) domain.KeyMod {
	var mod domain.KeyMod
	if m.Contains(tea.ModShift) {
		mod |= domain.ModShift
	}
	if m.Contains(tea.ModAlt) {
		mod |= domain.ModAlt
	}
	if m.Contains(tea.ModCtrl) {
		mod |= domain.ModCtrl
	}
	if m.Contains(tea.ModSuper) {
		mod |= domain.ModSuper
	}
	return mod
}

var mouseButtons = map[tea.MouseButton]domain.MouseButton{
	tea.MouseLeft:      domain.ButtonLeft,
	tea.MouseMiddle:    domain.ButtonMiddle,
	tea.MouseRight:     domain.ButtonRight,
	tea.MouseWheelUp:   domain.WheelUp,
	tea.MouseWheelDown: domain.WheelDown,
}

var attrs = []struct {
	from domain.Attr
	to   uint8
}{
	{domain.AttrBold, uv.AttrBold},
	{domain.AttrFaint, uv.AttrFaint},
	{domain.AttrItalic, uv.AttrItalic},
	{domain.AttrBlink, uv.AttrBlink},
	{domain.AttrReverse, uv.AttrReverse},
	{domain.AttrConceal, uv.AttrConceal},
	{domain.AttrStrikethrough, uv.AttrStrikethrough},
}

var underlines = map[domain.Underline]uv.Underline{
	domain.UnderlineSingle: uv.UnderlineSingle,
	domain.UnderlineDouble: uv.UnderlineDouble,
	domain.UnderlineCurly:  uv.UnderlineCurly,
	domain.UnderlineDotted: uv.UnderlineDotted,
	domain.UnderlineDashed: uv.UnderlineDashed,
}

func toUVStyle(s domain.Style) uv.Style {
	out := uv.Style{
		Fg:             toColor(s.Fg),
		Bg:             toColor(s.Bg),
		UnderlineColor: toColor(s.UnderlineColor),
		Underline:      underlines[s.Underline],
	}
	for _, a := range attrs {
		if s.Attrs&a.from != 0 {
			out.Attrs |= a.to
		}
	}
	return out
}

// toColor keeps palette colors as palette colors, so the terminal draws
// them as the program meant.
func toColor(c domain.Color) color.Color {
	switch c.Kind {
	case domain.ColorBasic:
		return ansi.BasicColor(c.Value)
	case domain.ColorIndexed:
		return ansi.IndexedColor(c.Value)
	case domain.ColorRGB:
		r, g, b := c.RGB()
		return color.RGBA{R: r, G: g, B: b, A: 0xff}
	}
	return nil
}
