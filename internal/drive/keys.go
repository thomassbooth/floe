package drive

import (
	"fmt"

	"charm.land/cvt"
	uv "github.com/charmbracelet/ultraviolet"

	"github.com/thomassbooth/floe/internal/domain"
)

// specialKeys is a table of its own rather than the one floe has, so that a mistake
// in that one shows.
var specialKeys = map[rune]rune{
	domain.KeyUp: cvt.KeyUp, domain.KeyDown: cvt.KeyDown, domain.KeyLeft: cvt.KeyLeft, domain.KeyRight: cvt.KeyRight,
	domain.KeyHome: cvt.KeyHome, domain.KeyEnd: cvt.KeyEnd, domain.KeyPgUp: cvt.KeyPgUp, domain.KeyPgDown: cvt.KeyPgDown,
	domain.KeyInsert: cvt.KeyInsert, domain.KeyDelete: cvt.KeyDelete,
	domain.KeyF1: cvt.KeyF1, domain.KeyF2: cvt.KeyF2, domain.KeyF3: cvt.KeyF3, domain.KeyF4: cvt.KeyF4,
	domain.KeyF5: cvt.KeyF5, domain.KeyF6: cvt.KeyF6, domain.KeyF7: cvt.KeyF7, domain.KeyF8: cvt.KeyF8,
	domain.KeyF9: cvt.KeyF9, domain.KeyF10: cvt.KeyF10, domain.KeyF11: cvt.KeyF11, domain.KeyF12: cvt.KeyF12,
}

// CheckKey refuses a key that this terminal, like many, has no way to send. It
// would else arrive as another one.
func CheckKey(k domain.Key) error {
	if k.Mod&domain.ModSuper != 0 || k.Code == domain.KeyEnter && k.Mod&(domain.ModCtrl|domain.ModShift) != 0 {
		return fmt.Errorf("this terminal cannot send %s", k)
	}
	return nil
}

// Press presses a key, as whatever bytes the terminal sends for it.
func (t *Terminal) Press(k domain.Key) {
	event := uv.KeyPressEvent{Code: k.Code, Text: k.Text}
	if special, ok := specialKeys[k.Code]; ok {
		event.Code = special
	}
	for mod, is := range map[domain.KeyMod]uv.KeyMod{domain.ModShift: uv.ModShift, domain.ModAlt: uv.ModAlt, domain.ModCtrl: uv.ModCtrl} {
		if k.Mod&mod != 0 {
			event.Mod |= is
		}
	}
	t.Look(func(emu *cvt.Emulator) { emu.SendKey(event) })
}
