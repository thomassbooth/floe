package ssh

import "strings"

// places are where floe may be when it is not on the PATH, which is often short
// for a command that ssh runs: those of install.sh, Homebrew and go install.
var places = []string{
	"/usr/local/bin/floe",
	`"$HOME/.local/bin/floe"`,
	"/opt/homebrew/bin/floe",
	"/home/linuxbrew/.linuxbrew/bin/floe",
	`"$HOME/go/bin/floe"`,
}

// findAndServe says what it finds of the machine and of floe there, and becomes
// the first floe it found, run as serve.
//
// It is for whatever login shell the user has there, which may not be like sh.
// All that such a shell has to know is how to quote, and there is no single quote
// or backslash within these, about which some differ. A "!" has a space after it,
// or csh would look for it in its history.
func findAndServe(places []string, serve string) string {
	return `sh -c '` + tellFloes(places) +
		`[ -n "$g" ] && exec "$g" ` + serve + `; echo; echo "${m}` + missing + `"; exit 127'`
}

// findAndReplace is findAndServe for a floe that must be of release: with any other
// first, or none, nothing is run but its version.
func findAndReplace(places []string, release, serve string) string {
	return `sh -c '` + tellFloes(places) +
		`[ "$v" = "floe ` + release + `" ] && exec "$g" ` + serve + `; echo; echo "${m}` + changed + `"; exit 1'`
}

// tellFloes says the facts that Far has, and leaves the first floe in g and what
// it says of its version in v.
func tellFloes(places []string) string {
	return `m="` + mark + `"; g=; s=; v=; ` +
		`echo; echo "${m}` + factSystem + `$(uname -s) $(uname -m)"; ` +
		`for p in dpkg apk rpm; do command -v $p >/dev/null 2>&1 && echo "${m}` + factPackager + `$p" && break; done; ` +
		`for f in "$(command -v floe)" ` + strings.Join(places, " ") + `; do ` +
		`[ -x "$f" ] && [ ! -d "$f" ] || continue; ` +
		`case "$s" in *":$f:"*) continue ;; esac; s="$s:$f:"; ` +
		`echo "${m}` + factFloe + `$f"; ` +
		`[ "${f%/floe}" -ef "$HOME/.local/bin" ] && echo "${m}` + factOwn + `"; ` +
		`[ -L "$f" ] && echo "${m}` + factLink + `$(readlink "$f")"; ` +
		`r="$("$f" version 2>/dev/null </dev/null | head -n 1)"; echo "${m}` + factRelease + `$r"; ` +
		`[ -n "$g" ] || { g="$f"; v="$r"; }; done; `
}

// What a line of tellFloes tells. All but the first two are about the last
// factFloe.
const (
	factSystem   = "system "
	factPackager = "packager "
	factFloe     = "at "
	factOwn      = "own"
	factLink     = "link "
	factRelease  = "release "
)

// Far is what is known of the machine at the other end, fit to print.
type Far struct {
	// System and Processor are as uname has them, and Packager is dpkg, apk, rpm
	// or "".
	System, Processor, Packager string
	// Floes are those that are installed. The first is the one that runs.
	Floes []Floe
}

// Floe is one that is installed.
type Floe struct {
	Path string
	// Own is set in ~/.local/bin, where Install puts floe.
	Own bool
	// Link is what Path is a link to, or "".
	Link string
	// Release is its version, or "" if it would not say.
	Release string
}

// learn takes what a line tells, and reports whether it was a fact.
func (f *Far) learn(word string) bool {
	if rest, ok := strings.CutPrefix(word, factSystem); ok {
		system, processor, _ := strings.Cut(clean(rest), " ")
		f.System, f.Processor = system, processor
		return true
	}
	if rest, ok := strings.CutPrefix(word, factPackager); ok {
		f.Packager = clean(rest)
		return true
	}
	if rest, ok := strings.CutPrefix(word, factFloe); ok {
		f.Floes = append(f.Floes, Floe{Path: clean(rest)})
		return true
	}
	if len(f.Floes) == 0 {
		return false
	}
	last := &f.Floes[len(f.Floes)-1]
	if word == factOwn {
		last.Own = true
		return true
	}
	if rest, ok := strings.CutPrefix(word, factLink); ok {
		last.Link = clean(rest)
		return true
	}
	if rest, ok := strings.CutPrefix(word, factRelease); ok {

		last.Release, _ = strings.CutPrefix(clean(rest), "floe ")
		return true
	}
	return false
}
