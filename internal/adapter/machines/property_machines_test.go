package machines

import (
	"context"
	"fmt"
	"math/rand/v2"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/thomassbooth/floe/internal/adapter/release"
	"github.com/thomassbooth/floe/internal/adapter/ssh"
)

// fileStep is one change that a user asks for. At picks the machine.
type fileStep struct {
	Kind          string
	At            int
	Name, Address string
}

var (
	stepNames     = []string{"work", "WORK", " work ", "Σ", "ς", "é", "a\xffb", "a\ufffdb", "", "  ", "a\tb", "<&>", strings.Repeat("é", maxName), strings.Repeat("é", maxName+1)}
	stepAddresses = []string{"box", " me@box ", "ssh://me@box:22/", "fe80::1", "", "-V", "a b", "\u00a0box", "<&>"}
)

// fileBroken plays the steps on a file and on a list, and says where they part, or "".
func fileBroken(f *File, steps []fileStep) string {
	_ = os.Remove(f.path)
	var want []Entry
	for i, s := range steps {
		before, _ := os.ReadFile(f.path)
		next := slices.Clone(want)
		at := 0
		id := "gone"
		if len(next) > 0 && s.At%5 > 0 {
			at = s.At % len(next)
			id = next[at].ID
		}
		var err error
		switch s.Kind {
		case "add":
			var e Entry
			if e, err = f.Add(s.Address, s.Name); err == nil {
				next = append(next, Entry{ID: e.ID, Name: strings.TrimSpace(s.Name), Address: strings.TrimSpace(s.Address)})
			}
		case "rename":
			if err = f.Rename(id, s.Name); err == nil {
				next[at].Name = strings.TrimSpace(s.Name)
			}
		case "address":
			if err = f.SetAddress(id, s.Address); err == nil {
				next[at].Address = strings.TrimSpace(s.Address)
			}
		case "remove":
			if err = f.Remove(id); err == nil {
				next = slices.Delete(next, at, at+1)
			}
		}
		if err == nil && id == "gone" && s.Kind != "add" {
			return fmt.Sprintf("step %d changed a machine that is not there", i)
		}
		if after, _ := os.ReadFile(f.path); err != nil && string(after) != string(before) {
			return fmt.Sprintf("step %d failed with %v, but changed the file", i, err)
		}
		for j := range next {
			// JSON has no other text.
			next[j].Name = strings.ToValidUTF8(next[j].Name, "\ufffd")
		}
		got, err := f.Load()
		if err != nil {
			return fmt.Sprintf("after step %d the file cannot be read: %v", i, err)
		}
		if !slices.Equal(got, next) {
			return fmt.Sprintf("after step %d it has %+v, want %+v", i, got, next)
		}
		for j, e := range got {
			if k := slices.IndexFunc(got, func(o Entry) bool { return strings.EqualFold(o.Name, e.Name) }); k != j {
				return fmt.Sprintf("after step %d two machines are called %s: %+v", i, e.Name, got)
			}
		}
		want = next
	}
	return ""
}

// The file has what was asked for and nothing else, floe can always read what it saved,
// and what is refused changes nothing.
func TestTheFileOfMachinesIsAsAListWouldBe(t *testing.T) {
	t.Parallel()
	n := uint64(25)
	if os.Getenv("FLOE_PROPERTY_LONG") != "" {
		n = 2000
	}
	f := newFile(t)
	for seed := range n {
		r := rand.New(rand.NewPCG(seed, 2))
		steps := make([]fileStep, 1+r.IntN(10))
		for i := range steps {
			kind := []string{"add", "add", "add", "rename", "address", "remove"}[r.IntN(6)]
			steps[i] = fileStep{kind, r.IntN(100), stepNames[r.IntN(len(stepNames))], stepAddresses[r.IntN(len(stepAddresses))]}
		}
		if fileBroken(f, steps) == "" {
			continue
		}
		for i := 0; i < len(steps); {
			if less := slices.Delete(slices.Clone(steps), i, i+1); fileBroken(f, less) != "" {
				steps, i = less, 0
			} else {
				i++
			}
		}
		t.Fatalf("seed %d: %+v: %s", seed, steps, fileBroken(f, steps))
	}
}

// A name that is suggested for a host is one that can be saved.
func TestTheNameSuggestedCanBeSaved(t *testing.T) {
	t.Parallel()
	hosts := []string{"box", "box.example.com", "10.0.0.7", "fe80::1", "é.example.com", strings.Repeat("界", 40), "a_b-c.local", "%h"}
	for _, scheme := range []string{"", " ", "ssh://"} {
		for _, user := range []string{"", "me@", "john.doe@", "me@corp.com@"} {
			for _, host := range hosts {
				for _, port := range []string{"", ":22", ":2222"} {
					at := host
					if port != "" && strings.Contains(host, "::") {
						at = "[" + host + "]"
					}
					address := scheme + user + at + port
					name, err := NameFor(address)
					if err == nil {
						err = check(Entry{Name: name, Address: strings.TrimSpace(address)}, nil)
					}
					if err != nil || strings.Contains(name, "@") || !strings.HasPrefix(host, name) {
						t.Errorf("%q is called %q: %v", address, name, err)
					}
				}
			}
		}
	}
}

// resolved is the host and port that ssh ends up at for an address, by what the user's
// configuration says.
func resolved(address string, configured []ssh.Host) ssh.Host {
	_, host, port := ssh.Split(address)
	for _, h := range configured {
		if h.Alias != host {
			continue
		}
		if h.Name != "" {
			host = h.Name
		}
		if port == "" {
			port = h.Port
		}
		break
	}
	return place(host, port)
}

// No machine is suggested that is saved already or is this one, and none of the network
// that is among the others.
//
// Left out are hosts of the configuration with a port and no HostName, see
// TestFoundAHostWithAPortIsSuggestedTwice, and two names there for one host, which a user
// can have for two ways to log in.
func TestNoMachineIsSuggestedThatIsThereAlready(t *testing.T) {
	t.Parallel()
	hostNames := []string{"den", "den.local", "Den.local", "attic", "10.0.0.7", "mine"}
	ports := []string{"", "22", "2222"}
	for seed := range suggestRuns() {
		r := rand.New(rand.NewPCG(seed, 4))
		pick := func(from []string) string { return from[r.IntN(len(from))] }
		var configured, announced []ssh.Host
		for i := range r.IntN(3) {
			h := ssh.Host{Alias: fmt.Sprint(pick([]string{"den", "attic", "x"}), i), Name: pick(hostNames), Port: pick(ports)}
			if r.IntN(3) == 0 {
				h = ssh.Host{Alias: pick(hostNames)}
			}
			same := func(o ssh.Host) bool {
				return o.Alias == h.Alias || resolved(o.Alias, configured) == resolved(h.Alias, []ssh.Host{h})
			}
			if !slices.ContainsFunc(configured, same) {
				configured = append(configured, h)
			}
		}
		for range r.IntN(4) {
			port := pick(ports)
			if port == "22" {
				port = ""
			}
			announced = append(announced, ssh.Host{Name: pick([]string{"den.local", "Den.local", "attic.local", "mine.local"}), Port: port})
		}
		var saved []Machine
		there := []ssh.Host{place("mine", "")}
		for range r.IntN(3) {
			address := pick([]string{"", "me@"}) + pick(hostNames)
			if len(configured) > 0 && r.IntN(2) == 0 {
				address = configured[r.IntN(len(configured))].Alias
			} else if port := pick(ports); port != "" {
				address += ":" + port
			}
			saved = append(saved, Machine{Entry: Entry{Address: address}})
			there = append(there, resolved(address, configured))
		}
		f := finders{
			own:        func(context.Context) []string { return []string{"Mine.local"} },
			configured: func() []ssh.Host { return configured },
			announced: func(_ context.Context, found func(ssh.Host)) {
				for _, h := range announced {
					found(h)
				}
			},
		}
		f.suggest(t.Context(), saved, func(s Suggestion) {
			at := resolved(s.Address, configured)
			if slices.Contains(there, at) {
				t.Errorf("seed %d: %s is suggested, with %+v configured, %+v announced and %+v there", seed, s.Address, configured, announced, there)
			}
			if s.Announced {
				there = append(there, at)
			}
		})
		if t.Failed() {
			return
		}
		for _, h := range configured {
			there = append(there, resolved(h.Alias, configured))
		}
	}
}

// Whatever is on the other machine, floe either asks one question or says what the user
// can do, never both. What it asks for never goes back to an older release or replaces a
// floe that it did not put there.
func TestFloeOffersOnlyWhatItMayDo(t *testing.T) {
	t.Parallel()
	versions := []string{"", "v0.9.0", "v0.10.0", "v0.10.1", "dev"}
	var floes []ssh.Floe
	for _, v := range versions {
		floes = append(floes,
			ssh.Floe{Path: "/home/me/.local/bin/floe", Own: true, Release: v},
			ssh.Floe{Path: "/home/me/.local/bin/floe", Own: true, Link: "/src/floe", Release: v},
			ssh.Floe{Path: "/usr/local/bin/floe", Release: v},
			ssh.Floe{Path: "/opt/homebrew/bin/floe", Release: v})
	}
	lists := [][]ssh.Floe{nil}
	for _, a := range floes {
		lists = append(lists, []ssh.Floe{a})
		for _, b := range floes {
			if a.Path != b.Path {
				lists = append(lists, []ssh.Floe{a, b})
			}
		}
	}
	for _, list := range lists {
		for _, here := range versions[1:] {
			for _, server := range versions {
				for _, processor := range []string{"arm64", "x86_64", "riscv64"} {
					n := &Need{here: here, server: server, platform: release.Platform{OS: "linux", Arch: "arm64"},
						far: ssh.Far{System: "Linux", Processor: processor, Floes: list}}
					question, _ := n.Question("box")
					advice, verb := n.Advice("box"), n.Verb()
					where := fmt.Sprintf("floe %s here, server %q and %+v on %s", here, server, list, processor)
					if (question == "") == (advice == "") || (question == "") != (verb == "") {
						t.Fatalf("%s: asks %q, advises %q, does %q", where, question, advice, verb)
					}
					if verb == "" {
						continue
					}
					if release.Newer(server, here) {
						t.Fatalf("%s: %q goes back to an older release", where, question)
					}
					for _, f := range list {
						if release.Newer(f.Release, here) || verb == "update" && f.Release != here && (!f.Own || f.Link != "") {
							t.Fatalf("%s: %q is not for floe to do", where, question)
						}
					}
				}
			}
		}
	}
}

// floe tries less and less often, at most some 2 minutes apart, whatever the dice say.
func TestTheWaitsGrowToTwoMinutes(t *testing.T) {
	t.Parallel()
	for seed := range uint64(1000) {
		r := rand.New(rand.NewPCG(seed, 6))
		var again retry
		last := time.Duration(0)
		for i := range 40 {
			wait := again.next(r.Float64())
			if wait > maxWait || wait < firstWait*3/4 || i < 7 && wait < last || i >= 7 && wait < maxWait*3/4 {
				t.Fatalf("seed %d: wait %d is %v, after %v", seed, i, wait, last)
			}
			last = wait
		}
	}
}

func suggestRuns() uint64 {
	if os.Getenv("FLOE_PROPERTY_LONG") != "" {
		return 500_000
	}
	return 5000
}
