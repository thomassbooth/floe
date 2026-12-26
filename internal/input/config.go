package input

import (
	"fmt"
	"slices"
	"strings"

	"github.com/thomassbooth/floe/internal/domain"
)

// ConfigError is a problem on one line of a keybinds file.
type ConfigError struct {
	Line int
	Msg  string
}

func (e ConfigError) Error() string { return fmt.Sprintf("line %d: %s", e.Line, e.Msg) }

// table is one of a keymap's sets of bindings.
type table struct {
	// flag chooses it after bind and unbind, and mode is where its keys work.
	// The keys after the prefix have neither.
	flag, mode string
	of         func(*Keymap) *[]Binding
	// bound is the line that bound each key, for those the file bound itself.
	bound map[physical]int
}

func tables() []table {
	return []table{
		{of: func(km *Keymap) *[]Binding { return &km.Bindings }, bound: map[physical]int{}},
		{flag: "--arrange", mode: "arrange mode", of: func(km *Keymap) *[]Binding { return &km.Arrange }, bound: map[physical]int{}},
		{flag: "--copy", mode: "copy mode", of: func(km *Keymap) *[]Binding { return &km.Copy }, bound: map[physical]int{}},
	}
}

// physical is a key without its text, to compare key presses by.
type physical struct {
	code rune
	mod  domain.KeyMod
}

func physicalOf(k domain.Key) physical { return physical{k.Code, k.Mod} }

// ParseConfig applies a tmux-style keybinds file to km:
//
//	# A comment
//	prefix ctrl+a
//	bind v split-right
//	unbind %
//	unbind all
//	bind --arrange w move-up
//	bind --copy space page-down
//
// bind takes the key from any other binding in its table, so later lines
// win. If any line is wrong, km comes back unchanged with every problem.
func ParseConfig(src string, km Keymap) (Keymap, []ConfigError) {
	out := Keymap{
		Prefix:   km.Prefix,
		Bindings: cloneBindings(km.Bindings),
		Arrange:  cloneBindings(km.Arrange),
		Copy:     cloneBindings(km.Copy),
	}
	var errs []ConfigError
	all := tables()

	for i, line := range strings.Split(src, "\n") {
		n := i + 1
		fail := func(format string, args ...any) {
			errs = append(errs, ConfigError{Line: n, Msg: fmt.Sprintf(format, args...)})
		}
		fields := strings.Fields(line)
		if len(fields) == 0 || strings.HasPrefix(fields[0], "#") {
			continue
		}
		cmd, args := fields[0], fields[1:]
		in := all[0]
		if (cmd == "bind" || cmd == "unbind") && len(args) > 0 {
			if i := slices.IndexFunc(all[1:], func(t table) bool { return t.flag == args[0] }); i >= 0 {
				in, args = all[1+i], args[1:]
			}
		}
		bindings := *in.of(&out)

		switch cmd {
		case "prefix":
			if len(args) != 1 {
				fail("prefix takes one key, such as: prefix ctrl+a")
				continue
			}
			k, err := domain.ParseKey(args[0])
			if err != nil {
				fail("%v", err)
				continue
			}
			out.Prefix = k

		case "bind":
			if len(args) != 2 {
				fail("bind takes a key and an action, such as: bind v split-right")
				continue
			}
			k, err := domain.ParseKey(args[0])
			if err != nil {
				fail("%v", err)
				continue
			}
			i := slices.IndexFunc(bindings, func(b Binding) bool { return b.Name == args[1] })
			if i < 0 {
				fail("%s", unknownAction(args[1], in, all, out))
				continue
			}
			unbindKey(bindings, k)
			b := &bindings[i]
			b.Keys = append([]domain.Key{k}, b.Keys...)
			in.bound[physicalOf(k)] = n

		case "unbind":
			if len(args) != 1 {
				fail("unbind takes a key or all, such as: unbind %%")
				continue
			}
			if args[0] == "all" {
				for i := range bindings {
					bindings[i].Keys = nil
				}
				clear(in.bound)
				continue
			}
			k, err := domain.ParseKey(args[0])
			if err != nil {
				fail("%v", err)
				continue
			}
			unbindKey(bindings, k)
			delete(in.bound, physicalOf(k))

		default:
			fail("unknown command %q; use prefix, bind or unbind", cmd)
		}
	}

	// After the prefix, the prefix itself and esc send the prefix and
	// cancel, and the prefix works in copy mode too. A default binding quietly
	// loses them, but binding them on purpose is an error.
	after, copying := all[0], all[2]
	for _, taken := range []struct {
		in  table
		key domain.Key
		why string
	}{
		{after, out.Prefix, "is the prefix, so it cannot be bound after it"},
		{after, domain.Key{Code: domain.KeyEscape}, "cancels the prefix, so it cannot be bound after it"},
		{copying, out.Prefix, "is the prefix, which works in copy mode too"},
	} {
		if n, ok := taken.in.bound[physicalOf(taken.key)]; ok {
			errs = append(errs, ConfigError{Line: n, Msg: fmt.Sprintf("%s %s", taken.key, taken.why)})
		}
		unbindKey(*taken.in.of(&out), taken.key)
	}

	if len(errs) > 0 {
		slices.SortStableFunc(errs, func(a, b ConfigError) int { return a.Line - b.Line })
		return km, errs
	}
	return out, nil
}

// unknownAction points to another table when the name is there.
func unknownAction(name string, in table, all []table, km Keymap) string {
	for _, t := range all {
		if t.flag == in.flag || !slices.ContainsFunc(*t.of(&km), func(b Binding) bool { return b.Name == name }) {
			continue
		}
		if t.flag == "" {
			return fmt.Sprintf("unknown action %q: it is not in %s; leave out %s", name, in.mode, in.flag)
		}
		return fmt.Sprintf("unknown action %q: it is only in %s; use bind %s", name, t.mode, t.flag)
	}
	return fmt.Sprintf("unknown action %q (floe keys lists them)", name)
}

func unbindKey(table []Binding, k domain.Key) {
	for i := range table {
		table[i].Keys = slices.DeleteFunc(table[i].Keys, k.Matches)
	}
}

func cloneBindings(bs []Binding) []Binding {
	out := slices.Clone(bs)
	for i := range out {
		out[i].Keys = slices.Clone(out[i].Keys)
	}
	return out
}
