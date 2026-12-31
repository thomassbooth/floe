package terminal

import (
	"image/color"

	"charm.land/cvt"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"

	"github.com/thomassbooth/floe/internal/domain"
)

var specialKeys = map[rune]rune{
	domain.KeyUp:     cvt.KeyUp,
	domain.KeyDown:   cvt.KeyDown,
	domain.KeyLeft:   cvt.KeyLeft,
	domain.KeyRight:  cvt.KeyRight,
	domain.KeyHome:   cvt.KeyHome,
	domain.KeyEnd:    cvt.KeyEnd,
	domain.KeyPgUp:   cvt.KeyPgUp,
	domain.KeyPgDown: cvt.KeyPgDown,
	domain.KeyInsert: cvt.KeyInsert,
	domain.KeyDelete: cvt.KeyDelete,
	domain.KeyF1:     cvt.KeyF1,
	domain.KeyF2:     cvt.KeyF2,
	domain.KeyF3:     cvt.KeyF3,
	domain.KeyF4:     cvt.KeyF4,
	domain.KeyF5:     cvt.KeyF5,
	domain.KeyF6:     cvt.KeyF6,
	domain.KeyF7:     cvt.KeyF7,
	domain.KeyF8:     cvt.KeyF8,
	domain.KeyF9:     cvt.KeyF9,
	domain.KeyF10:    cvt.KeyF10,
	domain.KeyF11:    cvt.KeyF11,
	domain.KeyF12:    cvt.KeyF12,
}

// toVTKey leaves out modifiers for which there is no code, as terminals do. The
// emulator would send nothing for such a key, or for one with alt the escape that
// stands for alt, which programs take for the escape key.
func toVTKey(k domain.Key) uv.KeyPressEvent {
	switch k.Code {
	case domain.KeyEscape:
		k.Mod &^= domain.ModShift | domain.ModCtrl
	case domain.KeySpace:
		k.Mod &^= domain.ModShift
	case domain.KeyTab:
		k.Mod &^= domain.ModCtrl
	case domain.KeyBackspace:
		k.Mod &^= domain.ModShift
		if k.Mod&domain.ModCtrl != 0 {
			k.Code = 'h' // The same code, with which the emulator does not lose alt.
		}
	}
	if !hasCode(k) {
		k.Mod &^= domain.ModAlt
	}
	code := k.Code
	if special, ok := specialKeys[code]; ok {
		code = special
	}
	return uv.KeyPressEvent{Code: code, Text: k.Text, Mod: toVTMod(k.Mod)}
}

// hasCode reports whether the emulator has a code for a key apart from its alt.
func hasCode(k domain.Key) bool {
	ctrl, shift := k.Mod&domain.ModCtrl != 0, k.Mod&domain.ModShift != 0
	switch {
	case specialKeys[k.Code] != 0, k.Text != "" && !ctrl:
		return true
	case k.Mod&domain.ModSuper != 0:
		return false
	case k.Code == domain.KeyTab, k.Code == domain.KeyEnter:
		return true
	case ctrl:
		return k.Code == domain.KeySpace || k.Code >= '[' && k.Code <= '_' ||
			k.Code >= 'a' && k.Code <= 'z' || shift && k.Code >= 'A' && k.Code <= 'Z'
	}
	return !shift
}

var mouseButtons = map[domain.MouseButton]uv.MouseButton{
	domain.ButtonNone:   uv.MouseNone,
	domain.ButtonLeft:   uv.MouseLeft,
	domain.ButtonMiddle: uv.MouseMiddle,
	domain.ButtonRight:  uv.MouseRight,
	domain.WheelUp:      uv.MouseWheelUp,
	domain.WheelDown:    uv.MouseWheelDown,
}

func toVTMouse(ev domain.MouseEvent) uv.MouseEvent {
	m := uv.Mouse{X: ev.X, Y: ev.Y, Button: mouseButtons[ev.Button], Mod: toVTMod(ev.Mod)}
	switch ev.Action {
	case domain.MouseRelease:
		return uv.MouseReleaseEvent(m)
	case domain.MouseMove:
		return uv.MouseMotionEvent(m)
	case domain.MouseWheel:
		return uv.MouseWheelEvent(m)
	}
	return uv.MouseClickEvent(m)
}

func toVTMod(km domain.KeyMod) uv.KeyMod {
	var mod uv.KeyMod
	if km&domain.ModShift != 0 {
		mod |= uv.ModShift
	}
	if km&domain.ModAlt != 0 {
		mod |= uv.ModAlt
	}
	if km&domain.ModCtrl != 0 {
		mod |= uv.ModCtrl
	}
	if km&domain.ModSuper != 0 {
		mod |= uv.ModSuper
	}
	return mod
}

var attrs = []struct {
	from uint8
	to   domain.Attr
}{
	{uv.AttrBold, domain.AttrBold},
	{uv.AttrFaint, domain.AttrFaint},
	{uv.AttrItalic, domain.AttrItalic},
	{uv.AttrBlink, domain.AttrBlink},
	{uv.AttrRapidBlink, domain.AttrBlink},
	{uv.AttrReverse, domain.AttrReverse},
	{uv.AttrConceal, domain.AttrConceal},
	{uv.AttrStrikethrough, domain.AttrStrikethrough},
}

var underlines = map[uv.Underline]domain.Underline{
	uv.UnderlineSingle: domain.UnderlineSingle,
	uv.UnderlineDouble: domain.UnderlineDouble,
	uv.UnderlineCurly:  domain.UnderlineCurly,
	uv.UnderlineDotted: domain.UnderlineDotted,
	uv.UnderlineDashed: domain.UnderlineDashed,
}

func fromVTCell(c *uv.Cell) domain.Cell {
	if c == nil {
		return domain.Cell{Content: " ", Width: 1}
	}
	out := domain.Cell{
		Content: c.Content,
		Width:   c.Width,
		Style: domain.Style{
			Fg:             fromColor(c.Style.Fg),
			Bg:             fromColor(c.Style.Bg),
			UnderlineColor: fromColor(c.Style.UnderlineColor),
			Underline:      underlines[c.Style.Underline],
		},
	}
	for _, a := range attrs {
		if c.Style.Attrs&a.from != 0 {
			out.Style.Attrs |= a.to
		}
	}
	return out
}

// fromColor keeps palette colors as such, so the outer terminal draws them
// from its own theme.
func fromColor(c color.Color) domain.Color {
	switch c := c.(type) {
	case nil:
		return domain.Color{}
	case ansi.BasicColor:
		return domain.BasicColor(uint8(c))
	case ansi.IndexedColor:
		return domain.IndexedColor(uint8(c))
	}
	r, g, b, a := c.RGBA()
	if a == 0 {
		return domain.Color{}
	}
	// RGBA is premultiplied; undo that for the rare translucent color.
	r, g, b = r*0xffff/a, g*0xffff/a, b*0xffff/a
	return domain.RGBColor(uint8(r>>8), uint8(g>>8), uint8(b>>8))
}
