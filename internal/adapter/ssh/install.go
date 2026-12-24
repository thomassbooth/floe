package ssh

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"regexp"
	"strings"
	"sync/atomic"
)

// Parcel is a floe to put on another machine.
type Parcel struct {
	Binary []byte
	// Release is what it calls itself.
	Release string
	// Replace also replaces the server of an older release that runs there, which
	// ends the programs in it.
	Replace bool
}

// InstallError is why Install failed.
type InstallError struct {
	// Placed is set if the new floe is in place there, and Unsure if the
	// connection was lost once all of it was sent. With neither, all there is as
	// it was.
	Placed, Unsure bool
	Err            error
}

func (e *InstallError) Error() string { return e.Err.Error() }
func (e *InstallError) Unwrap() error { return e.Err }

// What putAndServe says besides what Serve does.
const (
	send   = "send"
	placed = "placed"
)

// putAndServe reads n bytes, once it says send, into ~/.local/bin/floe, and
// becomes that floe. Until the last step what is there stays, and a connection
// that is cut leaves too few bytes. The quoting is as in findAndServe.
func putAndServe(n int, release, serve string) string {
	return fmt.Sprintf(`sh -c 'd="$HOME/.local/bin"; f="$d/floe"; t="$d/.floe-new.$$"; `+
		`say() { echo; echo "`+mark+`$*"; }; no() { say "`+failed+`$*"; exit 1; }; drop() { rm -f "$t"; }; `+
		`umask 022; mkdir -p "$d" 2>/dev/null || no "~/.local/bin cannot be made there"; `+
		`[ ! -L "$f" ] || no "~/.local/bin/floe is a link there"; `+
		`[ ! -d "$f" ] || no "~/.local/bin/floe is a directory there"; `+
		`trap drop EXIT; trap "exit 1" HUP INT TERM PIPE; `+
		`rm -f "$d"/.floe-new.*; (: >"$t") 2>/dev/null || no "nothing can be written to ~/.local/bin there"; `+
		`say `+send+`; head -c %[1]d >"$t" 2>/dev/null; s=$(wc -c <"$t"); `+
		`[ "$s" -eq %[1]d ] || no "only $((s)) of %[1]d bytes could be written to ~/.local/bin there; is the disk full?"; `+
		`chmod 755 "$t" && v="$("$t" version 2>&1 </dev/null)"; `+
		`[ "$v" = "floe %[2]s" ] || no "what was sent does not run there as floe %[2]s: $(echo "$v" | head -n 1)"; `+
		`mv -f "$t" "$f" || no "~/.local/bin/floe could not be replaced there"; `+
		`trap - EXIT; say `+placed+`; exec "$f" %[3]s'`, n, release, serve)
}

// safeRelease is what can stand in putAndServe as it is.
var safeRelease = regexp.MustCompile(`^[A-Za-z0-9.+_-]+$`)

// Install puts floe on host, for its user alone, and connects to its server as
// Dial does, all over one connection. alone is for a floe that goes on if the user
// gives up, as with DialAlone. progress hears how much was sent. A failure is an
// *InstallError.
func Install(ctx context.Context, host string, p Parcel, alone bool, stderr io.Writer, progress func(sent int)) (*Link, error) {
	if !safeRelease.MatchString(p.Release) {
		return nil, &InstallError{Err: fmt.Errorf("floe %q has no version that can be checked there", p.Release)}
	}
	var sent atomic.Bool
	isPlaced := false
	l, err := dial(ctx, host, call{
		command: putAndServe(len(p.Binary), p.Release, serveWords(p.Replace)),
		stderr:  stderr,
		run:     inFront(alone),
		meet: func(l *Link) (string, error) {
			word, err := l.await()
			if err != nil || word != send {
				return word, err
			}
			l.free()
			// It may refuse before it has read all.
			go func() {
				const chunk = 32 << 10
				for at := 0; at < len(p.Binary); at += chunk {
					if _, err := l.in.Write(p.Binary[at:min(at+chunk, len(p.Binary))]); err != nil {
						return
					}
					progress(min(at+chunk, len(p.Binary)))
				}
				sent.Store(true)
			}()
			if word, err = l.await(); err != nil || word != placed {
				return word, err
			}
			isPlaced = true
			return l.await()
		},
	})
	if err == nil {
		return l, nil
	}
	// Whoever refuses says so. Silence can also be the end of the connection.
	var said *Error
	refused := errors.As(err, &said) && said.Cause == FloeFailed
	return nil, &InstallError{Placed: isPlaced, Unsure: sent.Load() && !isPlaced && !refused, Err: err}
}

// Replace has the floe that is installed on host replace its server, if that is
// of an older release, and connects to the new one.
func Replace(ctx context.Context, host string, alone bool, stderr io.Writer) (*Link, error) {
	return dial(ctx, host, call{command: findAndServe(places, serveWords(true)), stderr: stderr, run: inFront(alone)})
}

// ReplaceWord has floe bridge replace the server of an older release.
const ReplaceWord = "replace"

func serveWords(replace bool) string {
	return strings.TrimSpace("bridge " + map[bool]string{true: ReplaceWord}[replace])
}

func inFront(alone bool) func(*exec.Cmd) (func(), error) {
	if alone {
		return startInFront
	}
	return startBeside
}
