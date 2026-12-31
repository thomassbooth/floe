package machines

import (
	"errors"
	"strings"
	"testing"

	"github.com/thomassbooth/floe/internal/adapter/release"
	"github.com/thomassbooth/floe/internal/adapter/ssh"
)

func TestWhatFloeOffersToDo(t *testing.T) {
	own := ssh.Floe{Path: "/home/me/.local/bin/floe", Own: true, Release: "v0.15.0"}
	at := func(path, link, version string) ssh.Floe { return ssh.Floe{Path: path, Link: link, Release: version} }
	const kept = "\nWindows and layouts are kept."
	for name, tt := range map[string]struct {
		here      string
		system    string
		packager  string
		floes     []ssh.Floe
		server    string
		programs  int
		known     bool
		asks, and string
		advice    []string
	}{
		"nothing there": {asks: "Install floe v0.16.0 on box?", and: "It goes in ~/.local/bin. No admin rights needed."},
		"an older one of ours": {floes: []ssh.Floe{own}, server: "v0.15.0", programs: 3, known: true,
			asks: "Update floe on box from v0.15.0 to v0.16.0?", and: "This stops the 3 programs running in floe there." + kept},
		"with one program": {floes: []ssh.Floe{own}, server: "v0.15.0", programs: 1, known: true,
			asks: "Update floe on box from v0.15.0 to v0.16.0?", and: "This stops the program running in floe there." + kept},
		"with none": {floes: []ssh.Floe{own}, server: "v0.15.0", known: true,
			asks: "Update floe on box from v0.15.0 to v0.16.0?", and: "No programs are running in floe there."},
		"too old to say": {floes: []ssh.Floe{own},
			asks: "Update floe on box from v0.15.0 to v0.16.0?", and: "Any programs running in floe there stop." + kept},
		"an old server": {floes: []ssh.Floe{at("/opt/homebrew/bin/floe", "", "v0.16.0")}, server: "v0.15.0", programs: 2, known: true,
			asks: "Restart floe on box, to go from v0.15.0 to v0.16.0?",
			and:  "The new one is installed there already.\nThis stops the 2 programs running in floe there." + kept},
		"ours is old, Homebrew's is not": {floes: []ssh.Floe{own, at("/opt/homebrew/bin/floe", "", "v0.16.0")},
			asks: "Update floe on box from v0.15.0 to v0.16.0?", and: "Any programs running in floe there stop." + kept},

		"newer there":                   {floes: []ssh.Floe{at("/home/me/.local/bin/floe", "", "v0.17.0")}, advice: []string{"v0.17.0, which is newer than this one, v0.16.0", "Update floe on this machine"}},
		"newer behind ours":             {floes: []ssh.Floe{own, at("/usr/local/bin/floe", "", "v0.17.0")}, advice: []string{"v0.17.0, which is newer"}},
		"a newer server":                {floes: []ssh.Floe{own}, server: "v0.17.0", advice: []string{"v0.17.0, which is newer"}},
		"a local build there":           {floes: []ssh.Floe{{Path: own.Path, Own: true, Release: "v0.15.1-0.2026+dirty"}}, advice: []string{"Which is newer cannot be told", own.Path}},
		"a local build here":            {here: "dev", floes: []ssh.Floe{own}, advice: []string{"This is floe dev", "cannot be told"}},
		"two builds of one":             {floes: []ssh.Floe{at(own.Path, "", "v0.16.0")}, server: "v0.16.0", advice: []string{"another build of that"}},
		"a broken one":                  {floes: []ssh.Floe{{Path: own.Path, Own: true}}, advice: []string{"does not say its version"}},
		"a local build, other platform": {here: "dev", system: "other", advice: []string{"is not a release, so there is none to download for box"}},
		"FreeBSD":                       {system: "FreeBSD", advice: []string{"floe does not run on FreeBSD arm64"}},

		"Homebrew, macOS":   {floes: []ssh.Floe{at("/opt/homebrew/bin/floe", "/opt/homebrew/Caskroom/floe/0.15.0/floe", "v0.15.0")}, advice: []string{"/opt/homebrew/bin/floe, from Homebrew", "\nbrew update && brew upgrade floe"}},
		"Homebrew, Intel":   {floes: []ssh.Floe{at("/usr/local/bin/floe", "/usr/local/Caskroom/floe/0.15.0/floe", "v0.15.0")}, advice: []string{"from Homebrew"}},
		"Homebrew and ours": {floes: []ssh.Floe{own, at("/opt/homebrew/bin/floe", "", "v0.15.0")}, advice: []string{"/opt/homebrew/bin/floe, from Homebrew"}},
		"a package":         {packager: "dpkg", floes: []ssh.Floe{at("/usr/bin/floe", "", "v0.15.0")}, advice: []string{"/usr/bin/floe, from a Linux package", "\nsudo apt install ./floe_0.16.0_arm64.deb", "releases/tag/v0.16.0"}},
		"an Alpine package": {packager: "apk", floes: []ssh.Floe{at("/usr/bin/floe", "", "v0.15.0")}, advice: []string{"\nsudo apk add --allow-untrusted floe_0.16.0_arm64.apk"}},
		"install.sh":        {floes: []ssh.Floe{at("/usr/local/bin/floe", "", "v0.15.0")}, advice: []string{"in /usr/local/bin/floe.", "install.sh | FLOE_VERSION=v0.16.0 sh"}},
		"go install":        {floes: []ssh.Floe{at("/home/me/go/bin/floe", "", "v0.15.0")}, advice: []string{"floe/cmd/floe@v0.16.0"}},
		"somewhere else":    {floes: []ssh.Floe{at("/nix/store/x/bin/floe", "", "v0.15.0")}, advice: []string{"/nix/store/x/bin/floe", "the way it was installed"}},
		"a link of theirs":  {floes: []ssh.Floe{{Path: own.Path, Own: true, Link: "/home/me/src/floe", Release: "v0.15.0"}}, advice: []string{"is a link to /home/me/src/floe"}},
	} {
		t.Run(name, func(t *testing.T) {
			n := &Need{here: "v0.16.0", platform: release.Platform{OS: "darwin", Arch: "arm64"}, server: tt.server, programs: tt.programs, known: tt.known}
			n.far = ssh.Far{System: "Darwin", Processor: "arm64", Packager: tt.packager, Floes: tt.floes}
			if tt.here != "" {
				n.here = tt.here
			}
			switch {
			case tt.system == "other" || tt.packager != "":
				n.far.System = "Linux"
			case tt.system != "":
				n.far.System = tt.system
			}
			question, note := n.Question("box")
			if question != tt.asks || note != tt.and {
				t.Errorf("asks %q, %q\nwant %q, %q", question, note, tt.asks, tt.and)
			}
			advice := n.Advice("box")
			if (advice == "") != (tt.advice == nil) || (n.Verb() == "") != (tt.advice != nil) {
				t.Errorf("advice %q, verb %q", advice, n.Verb())
			}
			for _, want := range tt.advice {
				if !strings.Contains(advice, want) {
					t.Errorf("%q does not say %q", advice, want)
				}
			}
		})
	}
}

func TestHowToInstallByHandLeadsToTheSameFloe(t *testing.T) {
	n := &Need{here: "v0.16.0", platform: release.Platform{OS: "darwin", Arch: "arm64"}, far: ssh.Far{System: "Linux", Processor: "x86_64"}}
	if got := n.ByHand(); !strings.Contains(got, "FLOE_INSTALL_DIR=~/.local/bin FLOE_VERSION=v0.16.0 sh") {
		t.Errorf("by hand: %q", got)
	}
	n.here = "dev"
	if got := n.ByHand(); got != "" {
		t.Errorf("a build that nobody can download: %q", got)
	}
}

func TestAYesThatCameTooLateIsAskedAnew(t *testing.T) {
	c := Connector{Release: "v0.16.0"}
	own := func(version string) []ssh.Floe {
		return []ssh.Floe{{Path: "/home/me/.local/bin/floe", Own: true, Release: version}}
	}
	at := func(floes []ssh.Floe) ssh.Far { return ssh.Far{System: "Linux", Processor: "x86_64", Floes: floes} }
	agreed := &Need{here: c.Release, far: at(own("v0.15.0")), server: "v0.15.0", known: true}
	for name, tt := range map[string]struct {
		err       error
		state     State
		asks, and string
		advice    string
		agreed    int
	}{
		"a newer floe": {err: &ssh.InstallError{Err: &ssh.Error{Cause: ssh.FloeChanged, Far: at(own("v0.17.0"))}}, state: OtherFloe,
			advice: "v0.17.0, which is newer than this one", agreed: ssh.AnyNumber},
		"no floe": {err: &ssh.InstallError{Err: &ssh.Error{Cause: ssh.FloeChanged, Far: at(nil)}}, state: NoFloe,
			asks: "Install floe v0.16.0 on box?", and: "changed meanwhile", agreed: ssh.AnyNumber},
		"more programs, once it is installed": {err: &ssh.InstallError{Placed: true, Err: &ssh.Error{Cause: ssh.ServerKept, Kept: &ssh.KeptError{Release: "v0.15.0", Programs: 2, Known: true}}}, state: OtherFloe,
			asks: "Restart floe on box, to go from v0.15.0 to v0.16.0?", and: "More programs run there by now, so none was stopped.\nThe new one is installed there already.\nThis stops the 2 programs", agreed: 2},
		"programs that cannot be told": {err: &ssh.InstallError{Placed: true, Err: &ssh.Error{Cause: ssh.ServerKept, Kept: &ssh.KeptError{Release: "v0.15.0"}}}, state: OtherFloe,
			asks: "Restart floe on box, to go from v0.15.0 to v0.16.0?", and: "Any programs running in floe there stop.", agreed: ssh.AnyNumber},
	} {
		t.Run(name, func(t *testing.T) {
			err := c.again(tt.err, agreed)
			need := NeedOf(err)
			if !need.Anew() {
				t.Fatalf("err = %v", err)
			}
			if state, _ := judge(err); state != tt.state {
				t.Errorf("state %d, want %d", state, tt.state)
			}
			question, note := need.Question("box")
			if question != tt.asks || !strings.Contains(note, tt.and) || !strings.Contains(need.Advice("box"), tt.advice) {
				t.Errorf("asks %q, %q; advice %q", question, note, need.Advice("box"))
			}
			if need.agreed() != tt.agreed {
				t.Errorf("a yes stops %d programs at most, want %d", need.agreed(), tt.agreed)
			}
		})
	}
	for _, err := range []error{nil, errors.New("the disk is full"), &ssh.Error{Cause: ssh.FloeFailed}} {
		if got := c.again(err, agreed); got != nil {
			t.Errorf("%v has it asked again: %v", err, got)
		}
	}
}
