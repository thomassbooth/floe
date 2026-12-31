package ssh

import (
	"errors"
	"fmt"
	"strings"
	"syscall"
)

// Cause is what has to change before Dial can succeed.
type Cause int

const (
	// Unreachable may be over by itself: ssh could not connect, or what
	// answered was not what it should be.
	Unreachable Cause = iota
	// NeedsLogin takes someone to answer ssh, as for a password or a machine
	// it does not know.
	NeedsLogin
	NoFloe
	OldFloe
	// Interrupted is the user having pressed ctrl+c in ssh.
	Interrupted
	// FloeFailed is a floe there that could not start its server.
	FloeFailed
	// FloeChanged is an Install or Replace that did nothing, as another floe is
	// there than when it was asked for, or none. Far has what is there now.
	FloeChanged
	// ServerKept is a server left as it is, for what Kept says.
	ServerKept
)

// Error is why Dial failed.
type Error struct {
	Cause Cause
	// Said is what ssh, or floe there, had to say about it, on one line, or "".
	Said string
	// Far is what the other end told of its machine before.
	Far Far
	// Kept is set for ServerKept.
	Kept *KeptError
	text string
}

func (e *Error) Error() string { return e.text }

func (l *Link) failure(host, word string, err error) *Error {
	e := l.why(host, word, err)
	e.Far = l.far
	return e
}

func (l *Link) why(host, word string, err error) *Error {
	said := l.said.text()
	if word == missing {
		return &Error{Cause: NoFloe, text: fmt.Sprintf(`floe is not installed on %[1]s, or not where it can be found.
Install it on %[1]s and try again. If it is there already, put it on the PATH that "ssh %[1]s env" shows, or in ~/.local/bin`, host)}
	}
	if why, ok := strings.CutPrefix(word, failed); ok {
		return &Error{Cause: FloeFailed, Said: clean(why), text: fmt.Sprintf("floe on %s: %s", host, clean(why))}
	}
	if word == changed {
		return &Error{Cause: FloeChanged, text: fmt.Sprintf("floe on %s is not what it was", host)}
	}
	if why, ok := strings.CutPrefix(word, kept); ok {
		e := &Error{Cause: ServerKept, Kept: keptFrom(why)}
		e.text = fmt.Sprintf("floe on %s: %v", host, e.Kept)
		return e
	}
	switch {
	case errors.Is(err, errNoise):
		return &Error{Said: "its shell prints too much when it starts", text: fmt.Sprintf("%s prints too much when a command is run there; look at what its shell's startup files print", host)}
	case strings.Contains(said, `unknown command "bridge"`):
		return &Error{Cause: OldFloe, text: fmt.Sprintf("floe on %s is too old to be reached from here; upgrade it there", host)}
	case l.cmd.ProcessState.ExitCode() == 255: // ssh's own failures
		e := &Error{Said: lastWords(said), text: fmt.Sprintf(`ssh could not connect to %[1]s. See what it said above, and whether "ssh %[1]s" works`, host)}
		switch {
		case changedKey(said):
			e.Said = fmt.Sprintf(`its host key is not the one ssh knows; "ssh %s" says more`, host)
		case asks(said):
			e.Cause = NeedsLogin
		}
		return e
	}
	if status, ok := l.cmd.ProcessState.Sys().(syscall.WaitStatus); ok && status.Signaled() && status.Signal() == syscall.SIGINT {
		return &Error{Cause: Interrupted, text: "gave up connecting to " + host}
	}
	return &Error{
		Said: strings.TrimSuffix(fmt.Sprintf("ssh ended with %s: %s", l.cmd.ProcessState, lastWords(said)), ": "),
		text: fmt.Sprintf(`floe did not start on %[1]s: ssh ended with %[2]s. See what it said above, and whether "ssh %[1]s true" works`, host, l.cmd.ProcessState),
	}
}

// asks reports whether ssh failed at something that it asks about when it may.
// All it gives is what it prints, which OpenSSH does not translate.
func asks(said string) bool {
	return strings.Contains(said, "Permission denied (") || strings.Contains(said, "Host key verification failed")
}

// changedKey reports whether a machine showed another host key than it did
// before. ssh refuses that without asking.
func changedKey(said string) bool {
	return strings.Contains(said, "HOST IDENTIFICATION HAS CHANGED")
}

// lastWords is the last line of what ssh said that tells anything. After a jump
// host fails, the ssh that wanted it only adds that its connection closed.
func lastWords(said string) string {
	lines := strings.Split(strings.TrimSpace(said), "\n")
	last := lines[len(lines)-1]
	if len(lines) > 1 && strings.HasPrefix(last, "Connection closed by UNKNOWN") {
		last = lines[len(lines)-2]
	}
	return clean(last)
}
