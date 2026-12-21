// Command floe is a terminal multiplexer.
//
// Running floe attaches to the floe server, starting it first if needed. The
// server runs in the background and owns the sessions and the programs in
// them, so they keep running when the terminal closes.
package main

import (
	"fmt"
	"os"

	"github.com/thomassbooth/floe/internal/domain"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "floe:", err)
		os.Exit(exitCode(err))
	}
}

func run(args []string) error {
	if len(args) == 0 {
		return runClient(domain.AttachSession{})
	}
	switch args[0] {
	case "server":
		// Started by the client; not for people to run.
		return runServer(args[1:])
	case "version", "-v", "--version":
		fmt.Println("floe", release())
		return nil
	}
	return runCommand(args)
}
