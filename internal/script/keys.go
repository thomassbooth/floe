package script

import (
	"cmp"
	"errors"
	"fmt"
	"strings"

	"github.com/thomassbooth/floe/internal/domain"
)

// KeysHelp is the help text for how floe send-keys reads its arguments.
const KeysHelp = `Each argument that names a key is sent as that key: enter, esc, tab,
space, backspace, up, down, left, right, home, end, pageup, pagedown,
insert, delete, f1 to f12, and any of them with ctrl+, alt+ or shift+ in
front, or several of these. A character can have ctrl+ or alt+ in front,
such as ctrl+c, but for shift+ give what it types, such as ! and not
shift+1. tmux's names, such as Escape, BTab, DC, C-c and C-M-x, work too.
Any other argument is typed as text, as is every argument with -l.`

// keyAliases are other names of keys, in any case but for DC and IC: small, these
// are more likely text, such as the program dc.
var keyAliases = map[string]string{
	"escape":   "esc",
	"return":   "enter",
	"bspace":   "backspace",
	"pageup":   "pgup",
	"ppage":    "pgup",
	"pagedown": "pgdown",
	"npage":    "pgdown",
	"pgdn":     "pgdown",
	"btab":     "shift+tab",
	"DC":       "delete",
	"IC":       "insert",
	"del":      "delete",
	"ins":      "insert",
}

var tmuxMods = map[string]string{"C-": "ctrl+", "M-": "alt+", "S-": "shift+"}

// ParseKeys turns the arguments of floe send-keys into keys: key names as
// those keys, anything else (or everything, with literal) as text. It
// checks every argument first, so a mistake types nothing.
func ParseKeys(args []string, literal bool) ([]domain.Key, error) {
	if len(args) == 0 {
		return nil, errors.New("give the keys to send")
	}
	var keys []domain.Key
	for _, arg := range args {
		if !literal {
			k, isKey, err := keyNamed(arg)
			if err != nil {
				return nil, err
			}
			if isKey {
				keys = append(keys, k)
				continue
			}
		}
		text, err := textKeys(arg)
		if err != nil {
			return nil, err
		}
		keys = append(keys, text...)
	}
	return keys, nil
}

// keyNamed sets err for an argument that starts with a modifier but names
// no key, and isKey false for plain text.
func keyNamed(arg string) (k domain.Key, isKey bool, err error) {
	before, name := "", arg
	for len(name) > 2 && tmuxMods[name[:2]] != "" {
		before, name = before+tmuxMods[name[:2]], name[2:]
	}
	name = before + name
	mods, last := "", name
	if i := strings.LastIndex(name, "+"); i > 0 && i < len(name)-1 {
		mods, last = name[:i+1], name[i+1:]
	} else if strings.HasSuffix(name, "++") {
		mods, last = name[:len(name)-1], "+"
	}
	if alias := cmp.Or(keyAliases[last], keyAliases[strings.ToLower(last)]); alias != "" {
		last = alias
	}
	if mods != "" {
		first, _, _ := strings.Cut(mods, "+")
		if !isModifier(first) {
			return domain.Key{}, false, nil
		}
		k, err := domain.ParseKey(mods + last)
		if err != nil {
			return domain.Key{}, false, fmt.Errorf("%q is not a key (floe send-keys --help lists them)", arg)
		}
		return k, true, nil
	}
	k, err = domain.ParseKey(last)
	if err != nil || k.Text != "" {
		// A single character types the same as text.
		return domain.Key{}, false, nil
	}
	return k, true, nil
}

func isModifier(name string) bool {
	switch strings.ToLower(name) {
	case "ctrl", "alt", "shift", "super":
		return true
	}
	return false
}

// textKeys maps newline to enter and tab to tab, as a terminal sends them;
// other control characters have to be sent by name.
func textKeys(text string) ([]domain.Key, error) {
	keys := make([]domain.Key, 0, len(text))
	for _, r := range text {
		switch {
		case r == '\n' || r == '\r':
			keys = append(keys, domain.Key{Code: domain.KeyEnter})
		case r == '\t':
			keys = append(keys, domain.Key{Code: domain.KeyTab})
		case r < ' ' || r == 0x7f:
			return nil, fmt.Errorf("%q holds a control character; send it by name, such as ctrl+c", text)
		default:
			keys = append(keys, domain.Key{Code: r, Text: string(r)})
		}
	}
	return keys, nil
}
