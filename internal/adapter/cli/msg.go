package cli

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

func (a *App) otherCommands() []command {
	return []command{
		{
			name: "agent", group: groupAgents,
			args:    "COMMAND [ARGUMENTS]",
			summary: "see, start, prompt and wait for coding agents",
			run:     a.runAgent,
		},
		{
			name: "task", group: groupAgents,
			args:    "COMMAND [ARGUMENTS]",
			summary: "give agents tasks that follow on from each other",
			run:     a.runTask,
		},
		{
			name: "job", group: groupAgents,
			args:    "COMMAND [ARGUMENTS]",
			summary: "see and wait for all that agents do towards one goal",
			run:     a.runJob,
		},
		{
			name: "keys", group: groupOther,
			summary: "list every key binding, as set in keybinds.conf",
			run:     func([]string) error { return a.listKeys(os.Stdout) },
		},
		{
			name: "msg", group: groupOther,
			args:    "COMMAND [ARGUMENTS]",
			summary: "the same as floe COMMAND, for older scripts",
			run:     a.sendMessage,
		},
		a.profileCommand(),
		{
			name: "version", group: groupOther,
			summary: "show the version",
			run: func([]string) error {
				fmt.Println("floe", a.opts.Release)
				return nil
			},
		},
		{
			name: "help", group: groupOther,
			args:    "[COMMAND]",
			summary: "show this help, or what a command takes",
			run: func([]string) error {
				a.printUsage(os.Stdout)
				return nil
			},
		},
	}
}

// sendMessage runs a scriptable command by name, as floe msg always has.
func (a *App) sendMessage(args []string) error {
	if len(args) == 0 || isHelp(args[0]) {
		return a.listMessages(os.Stdout)
	}
	cmd, ok := a.findCommand(args[0])
	if !ok || !cmd.script {
		return unknownCommand(args[0], "floe msg help lists them")
	}
	return a.Run(args)
}

// gatedWindow stands for the window that a gate is of, until the server says which.
const gatedWindow domain.PaneID = -1

// window is the one that this runs in, or zero outside floe.
func (a *App) window() (domain.PaneID, error) {
	if a.opts.Gate {
		return gatedWindow, nil
	}
	return currentPane()
}

// currentPane is zero outside floe.
func currentPane() (domain.PaneID, error) {
	v := os.Getenv(PaneEnv)
	if v == "" {
		return 0, nil
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < 1 {
		return 0, fmt.Errorf("%s=%q is not a pane; unset it to act on the focused window", PaneEnv, v)
	}
	return domain.PaneID(n), nil
}

func (a *App) listMessages(w io.Writer) error {
	fmt.Fprint(w, msgUsage)
	tw := tabwriter.NewWriter(w, 0, 0, 3, ' ', 0)
	for _, c := range a.commands {
		if c.script && !c.hidden {
			fmt.Fprintf(tw, "  %s\t%s\n", c.name, c.summary)
		}
	}
	return tw.Flush()
}
