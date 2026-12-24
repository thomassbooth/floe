package ssh

import (
	"context"
	"strings"
)

// It leaves out what this machine announces.
var finder = []string{"avahi-browse", "--resolve", "--parsable", "--ignore-local", "--no-db-lookup", "_ssh._tcp"}

// announcedOn takes a line such as
//
//	=;eth0;IPv4;Den\032box;_ssh._tcp;local;den-box.local;192.168.1.7;22;
func announcedOn(line string) (name, port string) {
	if f := strings.Split(line, ";"); len(f) >= 9 && f[0] == "=" {
		return f[6], f[8]
	}
	return "", ""
}

func announcedAs(context.Context) []string { return nil }
