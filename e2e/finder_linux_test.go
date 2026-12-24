package e2e

import "fmt"

const finder = "avahi-browse"

// announced is a line of the finder for a machine that takes ssh.
func announced(host string, port int) string {
	return fmt.Sprintf("=;eth0;IPv4;Den\\032Box;_ssh._tcp;local;%s;192.168.1.7;%d;\n", host, port)
}
