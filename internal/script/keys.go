package script

import (
	"errors"
	"fmt"
	"strings"

	"github.com/thomassbooth/floe/internal/domain"
)

// KeysHelp describes how floe send-keys reads its arguments, for help
// text.
const KeysHelp = `Each argument that names a key is sent as that key: enter, esc, tab,
space, backspace, up, down, left, right, home, end, pageup, pagedown,
insert, delete, f1 to f12, and any of them or a character with ctrl+,
alt+ or shift+ in front, such as ctrl+c. tmux's names, such as Escape,
BSpace and C-c, work too. Any other argument is typed as text, as is
every argument with -l.`

// keyAliases are other names for keys, as tmux and people write them.
var keyAliases = map[string]string{
	"escape":   "esc",
	"return":   "enter",
	"bspace":   "backspace",
	"pageup":   "pgup",
	"ppage":    "pgup",
	"pagedown": "pgdown",
	"npage":    "pgdown",
	"del":      "delete",
	"ins":      "insert",
}

// tmuxMods are the modifier prefixes tmux writes keys with, such as C-c.
var tmuxMods = map[string]string{"C-": "ctrl+", "M-": "alt+", "S-": "shift+"}

// ParseKeys turns the arguments of floe send-keys into the keys to type,
// in order: key names as those keys and anything else as the text it
// spells, or with literal every argument as text. It checks every
// argument before returning any key, so a mistake types nothing.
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

// keyNamed reads an argument as a key name. isKey is false for an
// argument that is text; err is set for one that starts like a key name,
// with a modifier, but names no key.
func keyNamed(arg string) (k domain.Key, isKey bool, err error) {
	name := arg
	for prefix, mod := range tmuxMods {
		if len(name) > len(prefix) && strings.HasPrefix(name, prefix) {
			name = mod + name[len(prefix):]
		}
	}
	mods, last := "", name
	if i := strings.LastIndex(name, "+"); i > 0 && i < len(name)-1 {
		mods, last = name[:i+1], name[i+1:]
	} else if strings.HasSuffix(name, "++") {
		mods, last = name[:len(name)-1], "+"
	}
	if alias, ok := keyAliases[strings.ToLower(last)]; ok {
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
		// Not a name, or a single character, which typing as text does
		// just the same.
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

// textKeys spells text as the keys that type it. A newline is enter and
// a tab is tab, as a terminal sends them; other control characters have
// to be sent by name.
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
