package ssh

import (
	"bufio"
	"context"
	"io"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// maxAnnounced ends the search on a network that announces more than anyone
// could choose from.
const maxAnnounced = 64

// Announced calls found with each machine of the local network that says it takes
// ssh, as a Mac with Remote Login does, until ctx is done. It connects to none.
// The program that comes with the system asks, as its service hears the answers
// through a firewall too. Without that program there is nothing to find.
func Announced(ctx context.Context, found func(Host)) {
	path, err := exec.LookPath(finder[0])
	if err != nil {
		return
	}
	cmd := exec.CommandContext(ctx, path, finder[1:]...)
	// Apart from the terminal, no ctrl+c meant for another program ends it.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	cmd.WaitDelay = time.Second
	out, err := cmd.StdoutPipe()
	if err != nil || cmd.Start() != nil {
		return
	}
	announcedIn(out, found)
	_ = cmd.Process.Kill()
	_ = cmd.Wait()
}

func announcedIn(out io.Reader, found func(Host)) {
	seen := map[Host]bool{}
	for lines := bufio.NewScanner(out); len(seen) < maxAnnounced && lines.Scan(); {
		name, port := announcedOn(lines.Text())
		h, ok := announcedHost(name, port)
		if ok && !seen[h] {
			seen[h] = true
			found(h)
		}
	}
}

// announcedHost takes only what can be the name of a host. It is from whoever is
// on the network.
func announcedHost(name, port string) (Host, bool) {
	const most = 253 // of DNS
	name = strings.TrimSuffix(name, ".")
	if name == "" || len(name) > most || name[0] == '-' || strings.Trim(name, hostLetters) != "" {
		return Host{}, false
	}
	if n, err := strconv.ParseUint(port, 10, 16); err != nil || n == 0 {
		return Host{}, false
	}
	if port == "22" {
		port = ""
	}
	return Host{Name: name, Port: port}, true
}

const hostLetters = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789-._"

// OwnNames are what this machine is called on the local network.
func OwnNames(ctx context.Context) []string {
	names := []string{"localhost", "127.0.0.1", "::1"}
	if name, err := os.Hostname(); err == nil {
		names = append(names, name)
	}
	return append(names, announcedAs(ctx)...)
}
