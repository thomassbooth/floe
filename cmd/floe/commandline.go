package main

import (
	"os"

	"github.com/thomassbooth/floe/internal/adapter/cli"
	"github.com/thomassbooth/floe/internal/adapter/settings"
	"github.com/thomassbooth/floe/internal/adapter/socket"
)

// commandLine connects floe's commands to the server and the settings.
func commandLine() *cli.App {
	return cli.New(cli.Options{
		Dial:        func() (cli.Server, error) { return dialCommands(giveUp) },
		NotRunning:  socket.ErrNotRunning,
		Apart:       func() bool { return serverPlace().Apart() },
		DialOrStart: func() (cli.Server, error) { return dialCommands(startOne) },
		Attach:      runClient,
		KillServer:  killServer,
		Keybinds:    readKeybinds,
		Machines:    openMachines,
		Profile:     recordProfiles,
		Release:     release(),
		Checks:      func() cli.Checks { return newChecks() },
	})
}

func dialCommands(missing whenNotRunning) (cli.Server, error) {
	client, err := dialServer(serverPlace(), missing)
	if err != nil {
		// A nil *remote.Client would be a Server that is not nil.
		return nil, err
	}
	return client, nil
}

// serverPlace prefers the server that runs this window.
func serverPlace() socket.Place {
	if path := os.Getenv(insideEnv); path != "" {
		return socket.Place{Path: path}
	}
	return defaultPlace()
}

func readKeybinds() (cli.Keybinds, error) {
	path, err := settings.KeybindsPath()
	if err != nil {
		return cli.Keybinds{}, err
	}
	km, problems := settings.ReadKeybinds(path)
	return cli.Keybinds{Path: path, Keymap: km, Problems: problems}, nil
}
