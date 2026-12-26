package cli

import (
	"errors"
	"fmt"
	"io"
	"strings"
	"text/tabwriter"

	"github.com/thomassbooth/floe/internal/input"
)

// listKeys fails if keybinds.conf has problems, after listing them.
func (a *App) listKeys(w io.Writer) error {
	kb, err := a.opts.Keybinds()
	if err != nil {
		return err
	}
	if len(kb.Problems) > 0 {
		for _, err := range kb.Problems {
			fmt.Fprintln(w, "floe:", err)
		}
		return errors.New("fix keybinds.conf to see your keys")
	}
	fmt.Fprintf(w, "# Change these in %s.\n\n", kb.Path)
	fmt.Fprintf(w, "prefix %s\n\n", kb.Keymap.Prefix)
	fmt.Fprintln(w, "# After the prefix: bind <key> <action>")
	writeBindings(w, kb.Keymap.Bindings)
	fmt.Fprintln(w)
	fmt.Fprintln(w, "# In arrange mode: bind --arrange <key> <action>")
	writeBindings(w, kb.Keymap.Arrange)
	fmt.Fprintln(w)
	fmt.Fprintln(w, "# In copy mode: bind --copy <key> <action>")
	writeBindings(w, kb.Keymap.Copy)
	return nil
}

func writeBindings(w io.Writer, bindings []input.Binding) {
	tw := tabwriter.NewWriter(w, 0, 0, 3, ' ', 0)
	for _, b := range bindings {
		keys := make([]string, len(b.Keys))
		for i, k := range b.Keys {
			keys[i] = k.String()
		}
		if len(keys) == 0 {
			keys = []string{"(none)"}
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\n", b.Name, strings.Join(keys, " "), b.Help)
	}
	tw.Flush()
}
