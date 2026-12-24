package ssh

import (
	"context"
	"os/exec"
	"strings"
)

// As a zone file, it has the host of each service, not only its title.
var finder = []string{"dns-sd", "-Z", "_ssh._tcp", "local"}

// announcedOn takes a line such as
//
//	Den\032Mac._ssh._tcp  SRV  0 0 22 den-mac.local. ; Replace with ...
func announcedOn(line string) (name, port string) {
	if f := strings.Fields(line); len(f) >= 6 && f[1] == "SRV" {
		return f[5], f[4]
	}
	return "", ""
}

// announcedAs is for a hostname that the user or the network has set otherwise.
func announcedAs(ctx context.Context) []string {
	out, err := exec.CommandContext(ctx, "scutil", "--get", "LocalHostName").Output()
	if err != nil {
		return nil
	}
	return []string{strings.TrimSpace(string(out))}
}
