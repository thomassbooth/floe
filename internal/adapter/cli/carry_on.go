package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/thomassbooth/floe/internal/observe"
)

// binEnv has the floe that the server of the window is, also once that is a newer one.
const binEnv = "FLOE_BIN"

// carriedEnv is the number of the file with what a floe passed on to the one that took its
// place in the same process.
const carriedEnv = "FLOE_CARRIED"

// carried is what a floe that reports for an agent passes on to the one that the server is
// by now, which alone can talk to that. An older floe can have written it.
type carried struct {
	// At is when a hook began.
	At time.Time
	// Unread was read from stdin and not dealt with.
	Unread []byte
	Asked  []askedLine
	Tally  tally
}

// askedLine is a line about a request that floe can answer, and when it happened.
type askedLine struct {
	Line []byte
	At   time.Time
}

// tally counts the lines there were, those that made no sense and those that did not
// reach the server.
type tally struct{ Lines, Bad, Unsent int }

var errNoOther = errors.New("no other floe can take over")

// carryOn has the floe of the server's build go on in this process. It returns only if
// that failed.
func (a *App) carryOn(c carried) error {
	exe := os.Getenv(binEnv)
	if exe == "" || a.opts.Replace == nil {
		return errNoOther
	}
	data, err := json.Marshal(c)
	if err != nil {
		return err
	}
	f, err := os.CreateTemp("", "floe-carried-")
	if err != nil {
		return err
	}
	defer f.Close()
	if err := os.Remove(f.Name()); err != nil {
		return err
	}
	if _, err := f.WriteAt(data, 0); err != nil {
		return err
	}
	// A copy is not closed as the other floe begins.
	fd, err := syscall.Dup(int(f.Fd()))
	if err != nil {
		return err
	}
	defer syscall.Close(fd)
	return a.opts.Replace(exe, os.Args, append(os.Environ(), fmt.Sprintf("%s=%d", carriedEnv, fd)))
}

// takeCarried returns what another floe passed on to this one, if any did. Whatever that
// was, this one is not to give way to yet another at once.
func takeCarried() (c carried, given bool) {
	value, given := os.LookupEnv(carriedEnv)
	if !given {
		return carried{}, false
	}
	_ = os.Unsetenv(carriedEnv)
	fd, err := strconv.Atoi(value)
	if err != nil || fd <= 2 {
		return carried{}, true
	}
	f := os.NewFile(uintptr(fd), "carried")
	if f == nil {
		return carried{}, true
	}
	defer f.Close()
	if data, err := io.ReadAll(f); err != nil || json.Unmarshal(data, &c) != nil {
		return carried{}, true
	}
	return c, true
}

func (a *App) went(err error) bool { return err != nil && a.opts.Went != nil && a.opts.Went(err) }

func (a *App) otherBuild(err error) bool {
	return err != nil && a.opts.OtherBuild != nil && a.opts.OtherBuild(err)
}

// breakable returns stdin such that a deadline ends a read of it, if it is one that others
// write to as they go. Whoever has stdin next expects reads to wait, which waits is for.
func breakable(stdin *os.File) (in *os.File, waits func(bool)) {
	none := func(bool) {}
	if info, err := stdin.Stat(); err != nil || info.Mode()&(os.ModeNamedPipe|os.ModeSocket) == 0 {
		return stdin, none
	}
	if stdin.SetReadDeadline(time.Time{}) == nil {
		return stdin, none
	}
	fd := int(stdin.Fd())
	if syscall.SetNonblock(fd, true) != nil {
		return stdin, none
	}
	return os.NewFile(uintptr(fd), stdin.Name()), func(on bool) { _ = syscall.SetNonblock(fd, !on) }
}

// lineReader reads lines, and keeps what it has of one if reading was broken off.
type lineReader struct {
	from io.Reader
	most int
	// read is what is yet to be returned, without a newline in its first searched bytes.
	read     []byte
	searched int
	// long is set in the rest of a line that was too long.
	long bool
	err  error
}

func newLineReader(from io.Reader, read []byte) *lineReader {
	return &lineReader{from: from, most: observe.MaxLine, read: read}
}

// next says of a line whether it is too long, in place of what it is. The last one needs
// no newline. An error other than a deadline comes once there is no line left.
func (r *lineReader) next() (line []byte, long bool, err error) {
	for {
		if i := bytes.IndexByte(r.read[r.searched:], '\n'); i >= 0 {
			end := r.searched + i + 1
			line, r.read, r.searched = r.read[:end], r.read[end:], 0
			long, r.long = r.long || len(line) > r.most, false
			return line, long, nil
		}
		if r.searched = len(r.read); r.searched >= r.most {
			r.long, r.read, r.searched = true, nil, 0
		}
		if r.err != nil {
			line, r.read, r.searched = r.read, nil, 0
			long, r.long = r.long, false
			if long || len(line) > 0 {
				return line, long, nil
			}
			return nil, false, r.err
		}
		chunk := make([]byte, 32<<10)
		n, err := r.from.Read(chunk)
		r.read = append(r.read, chunk[:n]...)
		if errors.Is(err, os.ErrDeadlineExceeded) {
			if n == 0 {
				return nil, false, err
			}
			continue
		}
		r.err = err
	}
}

func blank(line []byte) bool { return strings.TrimSpace(string(line)) == "" }
