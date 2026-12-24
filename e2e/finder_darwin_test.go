package e2e

import "fmt"

const finder = "dns-sd"

// announced is a line of the finder for a machine that takes ssh.
func announced(host string, port int) string {
	return fmt.Sprintf("Den\\032Mac._ssh._tcp      SRV     0 0 %d %s. ; Replace with unicast FQDN of target host\n", port, host)
}
