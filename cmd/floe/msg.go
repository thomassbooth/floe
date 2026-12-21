package main

import (
	"fmt"
	"io"
	"os"
	"strconv"
	"text/tabwriter"

	"github.com/thomassbooth/floe/internal/domain"
)

const msgUsage = `usage: floe msg COMMAND [ARGUMENTS]

The same as floe COMMAND, for scripts written before the commands below
were commands of their own.

Commands:
`

func otherCommands() []command {
	return []command{
		{
			name: "agent", group: groupAgents,
			args:    "COMMAND [ARGUMENTS]",
			summary: "see, start, prompt and wait for coding agents",
			run:     runAgent,
		},
		{
			name: "keys", group: groupOther,
			summary: "list every key binding, as set in keybinds.conf",
			run:     func([]string) error { return listKeys(os.Stdout) },
		},
		{
			name: "msg", group: groupOther,
			args:    "COMMAND [ARGUMENTS]",
			summary: "the same as floe COMMAND, for older scripts",
			run:     sendMessage,
		},
		{
			name: "version", group: groupOther,
			summary: "show the version",
			run: func([]string) error {
				fmt.Println("floe", release())
				return nil
			},
		},
		{
			name: "help", group: groupOther,
			args:    "[COMMAND]",
			summary: "show this help, or what a command takes",
			run: func([]string) error {
				printUsage(os.Stdout)
				return nil
			},
		},
	}
}

// sendMessage runs floe msg: one of the commands a script can run, by
// its name, as floe msg did before they were commands.
func sendMessage(args []string) error {
	if len(args) == 0 || isHelp(args[0]) {
		return listMessages(os.Stdout)
	}
	cmd, ok := findCommand(args[0])
	if !ok || !cmd.script {
		return unknownCommand(args[0], "floe msg help lists them")
	}
	return runCommand(args)
}

// currentPane is the pane this command runs in, or zero outside floe.
func currentPane() (domain.PaneID, error) {
	v := os.Getenv(paneEnv)
	if v == "" {
		return 0, nil
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < 1 {
		return 0, fmt.Errorf("%s=%q is not a pane; unset it to act on the focused window", paneEnv, v)
	}
	return domain.PaneID(n), nil
}

// listMessages prints the commands floe msg runs.
func listMessages(w io.Writer) error {
	fmt.Fprint(w, msgUsage)
	tw := tabwriter.NewWriter(w, 0, 0, 3, ' ', 0)
	for _, c := range commands {
		if c.script && !c.hidden {
			fmt.Fprintf(tw, "  %s\t%s\n", c.name, c.summary)
		}
	}
	return tw.Flush()
}
