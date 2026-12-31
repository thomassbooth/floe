package ssh

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"sync/atomic"
)

// Parcel is a floe to put on another machine.
type Parcel struct {
	Binary []byte
	// Release is what it calls itself.
	Release string
	// Over is the release it may replace in ~/.local/bin there, or "" if there is
	// no floe. With any but these two there, Install fails with FloeChanged.
	Over string
	// Replace also replaces the server of an older release that runs there, which
	// ends the programs in it. With more than Programs, or AnyNumber, it fails with
	// ServerKept.
	Replace  bool
	Programs int
}

// AnyNumber of programs may be stopped.
const AnyNumber = -1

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
	send    = "send"
	placed  = "placed"
	changed = "changed"
)

// putAndServe reads n bytes, once it says send, into ~/.local/bin/floe, and
// becomes that floe. Until the last step what is there stays, and a connection
// that is cut leaves too few bytes. The quoting is as in findAndServe.
//
// Someone else can install another floe at any time, so it looks what is there
// before anything is sent, and again right before it replaces that.
func putAndServe(n int, release, over, serve string) string {
	if over != "" {
		over = "at floe " + over
	}
	return fmt.Sprintf(`sh -c 'd="$HOME/.local/bin"; f="$d/floe"; t="$d/.floe-new.$$"; `+
		`say() { echo; echo "`+mark+`$*"; }; no() { say "`+failed+`$*"; exit 1; }; drop() { rm -f "$t"; }; `+
		`now() { [ ! -x "$f" ] || echo "at $("$f" version 2>/dev/null </dev/null | head -n 1)"; }; `+
		`look() { [ ! -L "$f" ] || no "~/.local/bin/floe is a link there"; `+
		`[ ! -d "$f" ] || no "~/.local/bin/floe is a directory there"; `+
		`case "$(now)" in "%[3]s"|"at floe %[2]s") ;; *) %[4]ssay `+changed+`; exit 1 ;; esac; }; `+
		`umask 022; mkdir -p "$d" 2>/dev/null || no "~/.local/bin cannot be made there"; `+
		`look; trap drop EXIT; trap "exit 1" HUP INT TERM PIPE; `+
		`rm -f "$d"/.floe-new.*; (: >"$t") 2>/dev/null || no "nothing can be written to ~/.local/bin there"; `+
		`say `+send+`; head -c %[1]d >"$t" 2>/dev/null; s=$(wc -c <"$t"); `+
		`[ "$s" -eq %[1]d ] || no "only $((s)) of %[1]d bytes could be written to ~/.local/bin there; is the disk full?"; `+
		`chmod 755 "$t" && v="$("$t" version 2>&1 </dev/null)"; `+
		`[ "$v" = "floe %[2]s" ] || no "what was sent does not run there as floe %[2]s: $(echo "$v" | head -n 1)"; `+
		`look; mv -f "$t" "$f" || no "~/.local/bin/floe could not be replaced there"; `+
		`trap - EXIT; say `+placed+`; exec "$f" %[5]s'`, n, release, over, tellFloes(places), serve)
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
	if p.Over != "" && !safeRelease.MatchString(p.Over) {
		return nil, &InstallError{Err: fmt.Errorf("floe %q there has no version that can be checked", p.Over)}
	}
	var sent atomic.Bool
	isPlaced := false
	l, err := dial(ctx, host, call{
		command: putAndServe(len(p.Binary), p.Release, p.Over, serveWords(p.Replace, p.Programs)),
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
	refused := errors.As(err, &said) && (said.Cause == FloeFailed || said.Cause == FloeChanged)
	return nil, &InstallError{Placed: isPlaced, Unsure: sent.Load() && !isPlaced && !refused, Err: err}
}

// Replace has the floe that is installed on host replace its server, if that is
// of an older release and runs no more than so many programs, or AnyNumber, and
// connects to the new one. It fails with ServerKept if there are more, and with
// FloeChanged if the floe there is not of release.
func Replace(ctx context.Context, host, release string, programs int, alone bool, stderr io.Writer) (*Link, error) {
	if !safeRelease.MatchString(release) {
		return nil, fmt.Errorf("floe %q has no version that can be checked there", release)
	}
	return dial(ctx, host, call{command: findAndReplace(places, release, serveWords(true, programs)), stderr: stderr, run: inFront(alone)})
}

// replaceWord has floe bridge replace the server of an older release. A number
// after it is how many programs that may stop. Older floes send none, for any.
const replaceWord = "replace"

func serveWords(replace bool, programs int) string {
	switch {
	case !replace:
		return "bridge"
	case programs == AnyNumber:
		return "bridge " + replaceWord
	}
	return fmt.Sprintf("bridge %s %d", replaceWord, programs)
}

// Replaces reads what floe bridge was started with: whether to replace an older
// server, and how many programs that may stop, or AnyNumber.
func Replaces(args []string) (replace bool, programs int, err error) {
	switch {
	case len(args) == 0 || args[0] != replaceWord:
		return false, 0, nil
	case len(args) == 1:
		return true, AnyNumber, nil
	}
	n, err := strconv.ParseUint(args[1], 10, 31)
	if err != nil {
		return false, 0, fmt.Errorf("%q is no number of programs", args[1])
	}
	return true, int(n), nil
}

// KeptError is a server of an older release that floe bridge did not replace, as
// more runs in it than was agreed to stop.
type KeptError struct {
	Release string
	// Programs is how many run, if Known is set.
	Programs int
	Known    bool
}

func (e *KeptError) Error() string {
	return "more programs run in floe " + e.Release + " there than were to be stopped"
}

func (e *KeptError) word() string {
	count := "?"
	if e.Known {
		count = strconv.Itoa(e.Programs)
	}
	return kept + clean(e.Release) + " " + count
}

func keptFrom(word string) *KeptError {
	release, count, _ := strings.Cut(clean(word), " ")
	n, err := strconv.Atoi(count)
	return &KeptError{Release: release, Programs: n, Known: err == nil}
}

func inFront(alone bool) func(*exec.Cmd) (func(), error) {
	if alone {
		return startInFront
	}
	return startBeside
}
