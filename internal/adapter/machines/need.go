package machines

import (
	"errors"
	"fmt"
	"runtime"
	"strings"

	"github.com/thomassbooth/floe/internal/adapter/release"
	"github.com/thomassbooth/floe/internal/adapter/ssh"
)

// Need is what is wrong with floe on a machine that can be reached: it is not
// there, or it or its server is another build than this one. It says what this
// floe can do about it, if the user agrees, or what they can.
type Need struct {
	// here is this floe's version, and platform what it runs on.
	here     string
	platform release.Platform
	far      ssh.Far
	// server is the version of the server there, or "" if that is not known.
	// programs is how many it runs, if known is set.
	server   string
	programs int
	known    bool
	// news is set if the user agreed to something else, which is no longer so.
	news string
}

func (c Connector) need(far ssh.Far) *Need {
	return &Need{here: c.Release, platform: release.Platform{OS: runtime.GOOS, Arch: runtime.GOARCH}, far: far}
}

// needError is a failure that something can be done about.
type needError struct {
	error
	need *Need
}

func (e *needError) Unwrap() error { return e.error }

// NeedOf returns what an error of Connect takes to go away, or nil if it has
// nothing to do with floe there.
func NeedOf(err error) *Need {
	var e *needError
	if errors.As(err, &e) {
		return e.need
	}
	return nil
}

// Anew reports whether this follows a yes that came too late for what it was
// about. Nothing was done that the question did not say, and it can be asked
// again.
func (n *Need) Anew() bool { return n != nil && n.news != "" }

// agreed is how many programs a yes to the Question stops at most.
func (n *Need) agreed() int {
	if !n.known {
		return ssh.AnyNumber
	}
	return n.programs
}

type action int

const (
	nothing action = iota
	install
	update
	// restart is for a floe that was replaced while its server ran.
	restart
)

// plan decides what can be done, and if that is nothing, why.
func (n *Need) plan(name string) (action, string) {
	to, err := release.PlatformOf(n.far.System, n.far.Processor)
	if err != nil {
		return nothing, err.Error() + "."
	}
	if newest := n.newest(); release.Newer(newest, n.here) {
		return nothing, fmt.Sprintf("floe on %s is %s, which is newer than this one, %s.\nUpdate floe on this machine and try again.", name, newest, n.here)
	}
	if len(n.far.Floes) == 0 {
		return install, n.undeliverable(name, to)
	}
	runs := n.far.Floes[0]
	if runs.Release == n.here {
		if release.Newer(n.here, n.server) {
			return restart, ""
		}
		return nothing, n.unordered(name, runs)
	}
	for _, f := range n.far.Floes {
		switch {
		case f.Release == n.here:
		case !release.Newer(n.here, f.Release):
			return nothing, n.unordered(name, f)
		case f.Own && f.Link != "":
			return nothing, fmt.Sprintf("%s on %s is a link to %s, which is floe %s. Update that one, the way it was installed.", f.Path, name, f.Link, f.Release)
		case !f.Own:
			// One in ~/.local/bin as well would be another floe than this.
			return nothing, n.byHand(name, f, to)
		}
	}
	return update, n.undeliverable(name, to)
}

// newest is the latest release there, of what is installed and what runs.
func (n *Need) newest() string {
	latest := n.server
	for _, f := range n.far.Floes {
		if !release.Released(latest) || release.Newer(f.Release, latest) {
			latest = f.Release
		}
	}
	return latest
}

// undeliverable is why there is no floe to send, or "".
func (n *Need) undeliverable(name string, to release.Platform) string {
	if to == n.platform || release.Released(n.here) {
		return ""
	}
	return fmt.Sprintf("This floe, %s, is not a release, so there is none to download for %s, which is %s. Build it for that and put it in ~/.local/bin there.", n.here, name, to)
}

func (n *Need) unordered(name string, f ssh.Floe) string {
	there := f.Release
	if there == n.here {
		there = "another build of that"
	}
	if there == "" {
		there = "one that does not say its version"
	}
	return fmt.Sprintf("This is floe %s, and %s on %s is %s. Which is newer cannot be told, so floe leaves both alone. Have the same one on both, or remove the one there and try again.", n.here, f.Path, name, there)
}

// byHand is for a floe that someone else looks after. Commands are on lines of
// their own.
func (n *Need) byHand(name string, f ssh.Floe, to release.Platform) string {
	does := func(who, command string) string {
		return fmt.Sprintf("floe on %s is %s, in %s%s. This one is %s.\nTo update it, run this there:\n%s", name, f.Release, f.Path, who, n.here, command)
	}
	where := f.Path + " " + f.Link
	kind := map[string]string{"dpkg": "deb", "rpm": "rpm", "apk": "apk"}[n.far.Packager]
	switch {
	case strings.Contains(where, "/Caskroom/") || strings.Contains(where, "/Cellar/") || strings.Contains(where, "/homebrew/") || strings.Contains(where, "/.linuxbrew/"):
		return does(", from Homebrew", "brew update && brew upgrade floe")
	case f.Path == "/usr/bin/floe" && f.Link == "" && kind != "":
		file := release.Package(n.here, to.Arch, kind)
		command := map[string]string{"deb": "sudo apt install ./", "rpm": "sudo dnf install ./", "apk": "sudo apk add --allow-untrusted "}[kind] + file
		return does(", from a Linux package", command) + "\nThe file is on " + release.Page(n.here)
	case f.Path == "/usr/local/bin/floe" && f.Link == "":
		return does("", "curl -fsSL "+release.InstallScript+" | FLOE_VERSION="+n.here+" sh")
	case strings.HasSuffix(f.Path, "/go/bin/floe") && f.Link == "":
		return does(", from Go", "go install github.com/thomassbooth/floe/cmd/floe@"+n.here)
	}
	return fmt.Sprintf("floe on %s is %s, in %s, and this one is %s.\nfloe did not put it there, so update it the way it was installed.", name, f.Release, f.Path, n.here)
}

// Question asks whether to do what this floe can do, with a note on what that
// means. It is "" if it can do nothing (see Advice).
func (n *Need) Question(name string) (question, note string) {
	does, why := n.plan(name)
	if why != "" {
		return "", ""
	}
	if n.news != "" {
		defer func() { note = upper(n.news) + "\n" + note }()
	}
	switch does {
	case install:
		return fmt.Sprintf("Install floe %s on %s?", n.here, name), "It goes in ~/.local/bin. No admin rights needed."
	case update:
		return fmt.Sprintf("Update floe on %s from %s to %s?", name, n.far.Floes[0].Release, n.here), n.stops()
	case restart:
		return fmt.Sprintf("Restart floe on %s, to go from %s to %s?", name, n.server, n.here), "The new one is installed there already.\n" + n.stops()
	}
	return "", ""
}

func (n *Need) stops() string {
	const kept = "\nWindows and layouts are kept."
	switch {
	case !n.known:
		return "Any programs running in floe there stop." + kept
	case n.programs == 0:
		return "No programs are running in floe there."
	case n.programs == 1:
		return "This stops the program running in floe there." + kept
	}
	return fmt.Sprintf("This stops the %d programs running in floe there.%s", n.programs, kept)
}

// Advice is what the user can do about it, or "" if there is a Question.
func (n *Need) Advice(name string) string {
	_, why := n.plan(name)
	return why
}

// Verb is what a yes to the Question does, or "".
func (n *Need) Verb() string {
	does, why := n.plan("")
	if why != "" {
		return ""
	}
	return map[action]string{install: "install", update: "update", restart: "restart"}[does]
}

// ByHand is how to do on the machine itself what the Question offers.
func (n *Need) ByHand() string {
	does, why := n.plan("")
	if why != "" || does != install && does != update || !release.Released(n.here) {
		return ""
	}
	return "curl -fsSL " + release.InstallScript + " | FLOE_INSTALL_DIR=~/.local/bin FLOE_VERSION=" + n.here + " sh"
}
