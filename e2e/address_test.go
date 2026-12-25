package e2e

import (
	"net"
	"regexp"
	"strings"
	"testing"
)

func TestTheListOfKeysShowsTheIPAddressToCopy(t *testing.T) {
	t.Parallel()
	tm := launch(t, 100, 30)
	tm.waitFor(" 1 sh ")
	tm.send("\x02")
	tm.waitFor("i  copy ")
	t.Logf("which-key:\n%s", tm.screen())
	shown := regexp.MustCompile(`i +copy (\d+\.\d+\.\d+\.\d+)`).FindStringSubmatch(tm.screen())
	if shown == nil {
		tm.send("i")
		tm.waitFor("✗ no IP address to copy")
		t.Skip("this machine is not on a network")
	}
	own, err := net.InterfaceAddrs()
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, a := range own {
		found = found || strings.HasPrefix(a.String(), shown[1]+"/")
	}
	if !found {
		t.Errorf("%s is not an address of this machine: %v", shown[1], own)
	}
	tm.send("i")
	tm.waitCopied(shown[1])
	tm.waitFor("✓ copied " + shown[1])
}
