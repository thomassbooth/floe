// Package script holds the words of floe's commands for scripts: the
// actions a key binding can also do from a script, the words they take
// and the commands they make; the keys that floe send-keys reads; and the
// targets that name windows. The actions are named as the key bindings
// are, so what a key does and what a script asks for read the same.
package script

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/input"
)

// Message is something a script can tell floe, such as "split-right" or
// "rename-window logs".
type Message struct {
	Name string
	// Args describes the arguments it takes, such as "NAME", or is empty.
	Args string
	Help string
	// parse builds the command from the arguments after the name.
	parse func(args []string) (domain.Command, error)
}

// Messages lists every message, in the order help shows them.
func Messages() []Message {
	var out []Message
	seen := map[string]bool{}
	add := func(b input.Binding) {
		if seen[b.Name] {
			return
		}
		seen[b.Name] = true
		if m, ok := messageFor(b); ok {
			out = append(out, m)
		}
	}
	km := input.DefaultKeymap()
	for _, b := range km.Bindings {
		add(b)
	}
	// Arrange mode adds the moves, which have no binding outside it.
	for _, b := range km.Arrange {
		add(b)
	}
	return out
}

// Parse turns the words of an action, such as "resize-right 10", into a
// command.
func Parse(args []string) (domain.Command, error) {
	if len(args) == 0 {
		return nil, fmt.Errorf("no message given (floe help lists them)")
	}
	name, rest := args[0], args[1:]
	all := Messages()
	i := slices.IndexFunc(all, func(m Message) bool { return m.Name == name })
	if i < 0 {
		km := input.DefaultKeymap()
		if slices.ContainsFunc(slices.Concat(km.Bindings, km.Arrange), func(b input.Binding) bool { return b.Name == name }) {
			return nil, fmt.Errorf("%s only works from the keyboard", name)
		}
		return nil, fmt.Errorf("unknown message %q (floe help lists them)", name)
	}
	cmd, err := all[i].parse(rest)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	return cmd, nil
}

// messageHelp replaces help written to sit next to a key, which can lean on
// its group or table, where it would be unclear in a list of messages.
var messageHelp = map[string]string{
	"focus-left":     "focus the window on the left",
	"focus-down":     "focus the window below",
	"focus-up":       "focus the window above",
	"focus-right":    "focus the window on the right",
	"focus-next":     "focus the next window",
	"focus-prev":     "focus the previous window",
	"resize-left":    "make the window narrower by CELLS, or 2",
	"resize-right":   "make the window wider by CELLS, or 2",
	"resize-up":      "make the window shorter by CELLS, or 2",
	"resize-down":    "make the window taller by CELLS, or 2",
	"tidy":           "snap every window into a layout that fills the screen",
	"maximize":       "make the window fill the screen, or put it back",
	"minimize":       "hide the window; its program keeps running",
	"restore":        "show the most recently minimized window",
	"pin":            "keep the window above the others, or stop",
	"close":          "close the window and end its program",
	"kill-session":   "end the session and every program in it",
	"rename-session": "rename session",
	"move-left":      "move the window left by CELLS, or 2",
	"move-down":      "move the window down by CELLS, or 1",
	"move-up":        "move the window up by CELLS, or 1",
	"move-right":     "move the window right by CELLS, or 2",
}

// messageFor makes a binding into a message, if a script can send it.
func messageFor(b input.Binding) (Message, bool) {
	m := Message{Name: b.Name, Help: b.Help}
	if h, ok := messageHelp[b.Name]; ok {
		m.Help = h
	}
	switch b.Action {
	case input.ActionRenameWindow:
		m.Args, m.parse = "NAME", named(func(n string) domain.Command { return domain.RenameWindow{Name: n} })
		return m, true
	case input.ActionRenameSession:
		m.Args, m.parse = "NAME", named(func(n string) domain.Command { return domain.RenameSession{Name: n} })
		return m, true
	case input.ActionNone:
	default:
		return Message{}, false
	}

	switch c := b.Command.(type) {
	case domain.CreateSession:
		// A session made by a script would have no screen to size it until
		// someone attached, so new sessions come from the keyboard.
		return Message{}, false
	case domain.CycleSession, domain.FocusAgent:
		// They move the screen they are pressed at, and a script has none.
		return Message{}, false
	case domain.ResizeWindow:
		m.Args, m.parse = "[CELLS]", cells(c.Amount, func(n int) domain.Command { c.Amount = n; return c })
	case domain.MoveWindow:
		m.Args, m.parse = "[CELLS]", cells(c.Amount, func(n int) domain.Command { c.Amount = n; return c })
	default:
		m.parse = func(args []string) (domain.Command, error) {
			if len(args) > 0 {
				return nil, fmt.Errorf("takes no arguments")
			}
			return c, nil
		}
	}
	return m, true
}

// named parses the rest of the words as a name.
func named(build func(string) domain.Command) func([]string) (domain.Command, error) {
	return func(args []string) (domain.Command, error) {
		name := strings.Join(args, " ")
		if strings.TrimSpace(name) == "" {
			return nil, fmt.Errorf("needs a name")
		}
		return build(name), nil
	}
}

// cells parses an optional count of cells, which defaults to def.
func cells(def int, build func(int) domain.Command) func([]string) (domain.Command, error) {
	return func(args []string) (domain.Command, error) {
		switch len(args) {
		case 0:
			return build(def), nil
		case 1:
			n, err := strconv.Atoi(args[0])
			if err != nil || n < 1 {
				return nil, fmt.Errorf("%q is not a number of cells", args[0])
			}
			return build(n), nil
		}
		return nil, fmt.Errorf("takes at most one number of cells")
	}
}
