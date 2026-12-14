package main

import (
	"errors"
	"fmt"
	"io"
	"strings"
	"text/tabwriter"

	"github.com/thomassbooth/floe/internal/adapter/settings"
	"github.com/thomassbooth/floe/internal/input"
)

// listKeys prints every binding with its name and keys, as floe keys. It
// fails if keybinds.conf has problems, after listing them.
func listKeys(w io.Writer) error {
	path, err := settings.KeybindsPath()
	if err != nil {
		return err
	}
	km, errs := settings.ReadKeybinds(path)
	if len(errs) > 0 {
		for _, err := range errs {
			fmt.Fprintln(w, "floe:", err)
		}
		return errors.New("fix keybinds.conf to see your keys")
	}
	fmt.Fprintf(w, "# Change these in %s.\n\n", path)
	fmt.Fprintf(w, "prefix %s\n\n", km.Prefix)
	fmt.Fprintln(w, "# After the prefix: bind <key> <action>")
	writeBindings(w, km.Bindings)
	fmt.Fprintln(w)
	fmt.Fprintln(w, "# In arrange mode: bind --arrange <key> <action>")
	writeBindings(w, km.Arrange)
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
