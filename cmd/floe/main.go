// Command floe is a terminal multiplexer. It attaches to a background
// server, starting it if needed, which owns the sessions and their programs
// so they keep running when the terminal closes.
package main

import (
	"errors"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/thomassbooth/floe/internal/adapter/cli"
	"github.com/thomassbooth/floe/internal/domain"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		if !errors.As(err, new(toldError)) {
			fmt.Fprintln(os.Stderr, "floe:", err)
		}
		os.Exit(cli.ExitCode(err))
	}
}

func run(args []string) error {
	if len(args) == 0 && gatePath() != "" {
		// It would start a server in the sandbox.
		return cli.ErrInSandbox("without a command")
	}
	if len(args) == 0 {
		return runClient("", domain.AttachSession{})
	}
	switch args[0] {
	case "server":
		// Started by the client; not for people to run.
		return runServer(args[1:])
	case "unboxed":
		// Started by the server in a window that could get no sandbox; not for people to run.
		// Before a word is shown: the signal would end a program that does not expect it.
		asked, resized := make(chan os.Signal, 1), make(chan os.Signal, 1)
		signal.Notify(asked, syscall.SIGUSR1)
		signal.Notify(resized, syscall.SIGWINCH)
		return runUnboxed(args[1:], asked, resized, os.Stdin, os.Stdout)
	case "bridge":
		// Started over ssh by floe --remote; not for people to run.
		return runBridge(args[1:])
	case "version", "-v", "--version":
		fmt.Println("floe", release())
		return nil
	}
	return commandLine().Run(args)
}
