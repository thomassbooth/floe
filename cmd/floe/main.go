// Command floe is a terminal multiplexer.
//
// Running floe attaches to the floe server, starting it first if needed. The
// server runs in the background and owns the sessions and the programs in
// them, so they keep running when the terminal closes.
package main

import (
	"fmt"
	"os"
)

const usage = `usage: floe [command]

With no command, attach to the floe server, starting it if needed.

Commands:
  agent         see, start, prompt and wait for the coding agents in
                floe's windows; floe agent help lists how
  kill-server   stop the server and every program in it; layouts are kept
  keys          list every key binding, as set in keybinds.conf
  msg           tell floe to do something, from a script; floe msg help
                lists what it can do
  version       show the version
  help          show this help
`

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "floe:", err)
		os.Exit(exitCode(err))
	}
}

func run(args []string) error {
	if len(args) == 0 {
		return runClient()
	}
	switch args[0] {
	case "server":
		// Started by the client; not for people to run.
		return runServer(args[1:])
	case "kill-server":
		return killServer()
	case "keys":
		return listKeys(os.Stdout)
	case "msg":
		return sendMessage(args[1:])
	case "agent":
		return runAgent(args[1:])
	case "version", "-v", "--version":
		fmt.Println("floe", release())
		return nil
	case "help", "-h", "--help":
		fmt.Print(usage)
		return nil
	}
	fmt.Fprint(os.Stderr, usage)
	return fmt.Errorf("unknown command %q", args[0])
}
