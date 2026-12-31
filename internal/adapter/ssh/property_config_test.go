package ssh

import (
	"fmt"
	"math/rand/v2"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// sshSays is what ssh itself makes of a host and a configuration: "ssh -G" prints that
// and connects to nothing. With a file named, ssh reads no other, neither the user's nor
// the system's.
func sshSays(t *testing.T, file string, args ...string) (user, host, port string, err error) {
	t.Helper()
	path, err := exec.LookPath("ssh")
	if err != nil {
		t.Skip("there is no ssh to compare with")
	}
	cmd := exec.Command(path, append([]string{"-G", "-F", file}, args...)...)
	cmd.Env = []string{"HOME=" + filepath.Dir(file), "PATH=" + os.Getenv("PATH")}
	out, err := cmd.Output()
	for line := range strings.Lines(string(out)) {
		switch key, value, _ := strings.Cut(strings.TrimSpace(line), " "); key {
		case "user":
			user = value
		case "hostname":
			host = value
		case "port":
			port = value
		}
	}
	return user, host, port, err
}

// configLines are what a configuration is made of here. The settings that ssh takes from
// outside of a plain Host, as before the first or below a pattern, are left out: Hosts
// says that it looks at those of a machine by its name only. Single quotes are left out
// as Hosts does not know them: see TestFoundAHostInSingleQuotes.
var (
	configHosts = []string{
		"Host den", "Host den attic", "Host attic", `Host "den"`, "Host=den", "Host = attic", "HOST den # both",
		"Host !shed attic", "host\tden\t", "Host *.lan attic", "Host shed\r", `Host "attic" den`,
	}
	configSettings = []string{
		"  HostName one", "HostName=two", "hostname = %h.lan", `HostName "three"`, "HostName four # x", "HostName = five",
		"Port 2222", "Port=2201", "\tPort\t2202  ", "PORT 22", `Port "2203"`, "User me", "# Port 1", "", "   ", "ForwardAgent yes",
	}
)

func TestHostsAreAsSSHReadsThem(t *testing.T) {
	t.Parallel()
	n := uint64(40)
	if os.Getenv("FLOE_PROPERTY_LONG") != "" {
		n = 3000
	}
	file := filepath.Join(t.TempDir(), "config")
	for seed := range n {
		r := rand.New(rand.NewPCG(seed, 3))
		lines := []string{configHosts[r.IntN(len(configHosts))]}
		for range r.IntN(7) {
			from := configSettings
			if r.IntN(4) == 0 {
				from = configHosts
			}
			lines = append(lines, from[r.IntN(len(from))])
		}
		if err := os.WriteFile(file, []byte(strings.Join(lines, "\n")), 0o600); err != nil {
			t.Fatal(err)
		}
		for _, h := range Hosts(file) {
			_, host, port, err := sshSays(t, file, h.Alias)
			if err != nil {
				t.Fatalf("seed %d: ssh takes no %q in %q: %v", seed, h.Alias, lines, err)
			}
			got := Host{Name: h.Name, Port: h.Port}
			if got.Name == "" {
				got.Name = h.Alias
			}
			if got.Port == "" {
				got.Port = "22"
			}
			if want := (Host{Name: host, Port: port}); got != want {
				t.Fatalf("seed %d: %q: floe has %s as %+v, and ssh as %+v", seed, lines, h.Alias, got, want)
			}
		}
	}
}

// addresses are those that ssh takes, with the port as floe takes it besides. In a URL ssh
// takes no IPv6 address and only one "@", so those are not among them.
func addresses() (out []string) {
	for _, user := range []string{"", "me@", "me@corp.com@", "john.doe@"} {
		for _, host := range []string{"box", "box.example.com", "10.0.0.7", "BOX", "box."} {
			for _, port := range []string{"", ":22", ":2222", ":65535"} {
				out = append(out, user+host+port)
				if strings.Count(user, "@") < 2 {
					out = append(out, "ssh://"+user+host+port, "ssh://"+user+host+port+"/")
				}
			}
		}
		out = append(out, user+"fe80::1", user+"[fe80::1]:22", user+"[fe80::1]:2222")
	}
	return out
}

func TestAnAddressIsTakenApartAsSSHDoes(t *testing.T) {
	t.Parallel()
	all := addresses()
	if os.Getenv("FLOE_PROPERTY_LONG") == "" {
		r := rand.New(rand.NewPCG(8, 8))
		r.Shuffle(len(all), func(i, j int) { all[i], all[j] = all[j], all[i] })
		all = all[:60]
	}
	file := filepath.Join(t.TempDir(), "config")
	if err := os.WriteFile(file, []byte("User nobody\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, address := range all {
		user, host, port := Split(address)
		if user == "" {
			user = "nobody"
		}
		if port == "" {
			port = "22"
		}
		options, at := target(address)
		u, h, p, err := sshSays(t, file, append(options, "--", at)...)
		if err != nil {
			t.Errorf("%s: ssh does not take %q %q: %v", address, options, at, err)
			continue
		}
		if got, want := fmt.Sprintf("%s %s %s", user, strings.ToLower(strings.TrimSuffix(host, ".")), port), fmt.Sprintf("%s %s %s", u, strings.TrimSuffix(h, "."), p); got != want {
			t.Errorf("%s: floe has %s, and ssh %s", address, got, want)
		}
	}
}

// Whatever another machine says is one line that is fit to print, and says no more when
// that is asked for again.
func TestWhatAnotherMachineSaysIsFitToPrint(t *testing.T) {
	t.Parallel()
	words := []string{"a", " ", "é", "界", "\x1b[31m", "\x00", "\n", "\r\n", "\xff", "\u202e", "\u200b", "\t", strings.Repeat("x", 150)}
	for seed := range uint64(3000) {
		r := rand.New(rand.NewPCG(seed, 5))
		var s strings.Builder
		for range r.IntN(8) {
			s.WriteString(words[r.IntN(len(words))])
		}
		got := clean(s.String())
		if strings.ContainsFunc(got, func(r rune) bool { return r != ' ' && !slices.Contains([]rune("aéx界[31m?."), r) }) || len([]rune(got)) > 303 {
			t.Fatalf("seed %d: %q becomes %q", seed, s.String(), got)
		}
		if len([]rune(got)) <= 300 && clean(got) != got {
			t.Fatalf("seed %d: %q becomes %q, and that %q", seed, s.String(), got, clean(got))
		}
	}
}
