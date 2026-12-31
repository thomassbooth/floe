package socket

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

// Place is where to look for a server, and where one that is started goes.
type Place struct {
	// Path is the socket of a server started from here.
	Path string
	// State is the directory the server keeps its files in. The one server that
	// uses it is found by it, wherever its socket is. Without it only Path counts.
	State string
}

// record is what the server writes to the file in the state directory that it
// holds locked. After a crash it is still there, so it says nothing of whether
// that server runs.
type record struct {
	PID    int    `json:"pid"`
	Socket string `json:"socket"`
	Host   string `json:"host"`
}

// flock is replaced in tests, by one of a file system without locks.
var flock = syscall.Flock

// sleep is replaced in tests that have something happen meanwhile.
var sleep = time.Sleep

// recordPath has a name of its own for each time a computer runs. So computers
// that share a home directory never meet each other's, whether or not locks work
// between them, and none is left from before a restart.
func (p Place) recordPath() (string, error) {
	id, err := computer()
	if err != nil {
		return "", fmt.Errorf("tell which computer this is: %w", err)
	}
	sum := sha256.Sum256([]byte(id))
	return filepath.Join(p.State, "server-"+hex.EncodeToString(sum[:8])+".lock"), nil
}

// Dir is a directory for what has to stay in one place while this computer runs, in the
// state directory and beside the lock there. It need not exist.
func (p Place) Dir() (string, error) {
	if p.State == "" {
		return "", errors.New("there is no state directory")
	}
	record, err := p.recordPath()
	return strings.TrimSuffix(record, ".lock"), err
}

func readRecord(path string) (record, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return record{}, err
	}
	var r record
	if err := json.Unmarshal(raw, &r); err != nil {
		return record{}, fmt.Errorf("read %s: %w", path, err)
	}
	if r.PID <= 0 || !filepath.IsAbs(r.Socket) {
		return record{}, fmt.Errorf("%s names no server", path)
	}
	return r, nil
}

// Dial connects to the server that uses the state directory, or else to one at
// Path.
func (p Place) Dial() (net.Conn, error) {
	r, err := p.findByState()
	switch {
	case errors.Is(err, ErrNotRunning):
		return Dial(p.Path)
	case err != nil:
		return nil, err
	case r.displaced():
		return nil, fmt.Errorf("another floe has %s, where server %d was", r.socket, r.PID)
	}
	return Dial(r.socket)
}

// Running is a server that holds its locks.
type Running struct {
	PID int
	// record is the file it holds in the state directory, or "".
	record string
	socket string
}

// displaced reports whether another server has the socket that this one recorded.
// So it is if its files were removed, or for the instant until a new server has
// written, when the record is still of the last one.
func (r Running) displaced() bool {
	pid, err := lockPID(r.socket)
	return err == nil && pid != r.PID
}

// Find returns the server that uses the state directory, or else one at Path, or
// ErrNotRunning.
func (p Place) Find() (Running, error) {
	r, err := p.findByState()
	// A server that has just started writes in a moment, and what the last one wrote
	// must not count: its process ID can be of any program now.
	for tries := 0; tries < 10 && !errors.Is(err, ErrNotRunning) && (err != nil || r.displaced()); tries++ {
		sleep(10 * time.Millisecond)
		r, err = p.findByState()
	}
	if !errors.Is(err, ErrNotRunning) {
		return r, err
	}
	pid, err := ServerPID(p.Path)
	return Running{PID: pid, socket: p.Path}, err
}

func (p Place) findByState() (Running, error) {
	if p.State == "" {
		return Running{}, ErrNotRunning
	}
	path, err := p.recordPath()
	if err != nil {
		return Running{}, ErrNotRunning
	}
	held, err := locked(path)
	if err != nil {
		// Without locks here, the one beside the socket tells.
		return p.findByRecord(path)
	}
	if !held {
		return Running{}, ErrNotRunning
	}
	r, err := readRecord(path)
	if err != nil {
		return Running{}, err
	}
	return Running{PID: r.PID, record: path, socket: r.Socket}, nil
}

func (p Place) findByRecord(path string) (Running, error) {
	r, err := readRecord(path)
	if err != nil || checkDir(filepath.Dir(r.Socket)) != nil {
		return Running{}, ErrNotRunning
	}
	pid, err := ServerPID(r.Socket)
	if err != nil || pid != r.PID {
		return Running{}, ErrNotRunning
	}
	return Running{PID: pid, socket: r.Socket}, nil
}

// Ended reports whether the server has let go of all that it held.
func (r Running) Ended() bool {
	if r.record != "" {
		if held, err := locked(r.record); err != nil || held {
			// One started elsewhere may have it by now.
			if next, err := readRecord(r.record); err != nil || next.PID == r.PID {
				return false
			}
		}
	}
	pid, err := ServerPID(r.socket)
	return errors.Is(err, ErrNotRunning) || err == nil && pid != r.PID
}

// Acquire takes the locks of a server that listens at Path: the one beside the
// socket and the one in the state directory. It fails with ErrRunning if another
// server holds either.
func (p Place) Acquire() (*Lock, error) {
	// In this order whoever has the one in the state directory is about to serve.
	lock, err := take(p.Path)
	if err != nil {
		return nil, err
	}
	if p.State == "" {
		return lock, lock.write()
	}
	state, err := p.acquireState()
	if errors.Is(err, ErrRunning) {
		lock.Release()
		return nil, err
	}
	lock.state, lock.Unshared = state, err
	return lock, lock.write()
}

// acquireState can return a file along with an error, if it could not be locked.
func (p Place) acquireState() (*os.File, error) {
	path, err := p.recordPath()
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(p.State, 0o700); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return nil, err
	}
	lockErr := tryLock(f)
	if errors.Is(lockErr, syscall.EWOULDBLOCK) {
		_ = f.Close()
		return nil, ErrRunning
	}
	if lockErr != nil {
		if _, err := p.findByRecord(path); err == nil {
			_ = f.Close()
			return nil, ErrRunning
		}
		lockErr = fmt.Errorf("lock %s: %w", path, lockErr)
	}
	return f, errors.Join(lockErr, p.write(f))
}

// tryLock tries for a moment, as whoever looks whether a server runs has the
// lock for an instant.
func tryLock(f *os.File) error {
	for tries := 1; ; tries++ {
		err := flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		if !errors.Is(err, syscall.EWOULDBLOCK) || tries == 10 {
			return err
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func (p Place) write(f *os.File) error {
	socket, err := filepath.Abs(p.Path)
	if err != nil {
		return err
	}
	host, _ := os.Hostname()
	raw, err := json.Marshal(record{PID: os.Getpid(), Socket: socket, Host: host})
	if err != nil {
		return err
	}
	if err := f.Truncate(0); err != nil {
		return err
	}
	if _, err := f.WriteAt(append(raw, '\n'), 0); err != nil {
		return err
	}
	removeOld(f.Name(), host)
	return nil
}

// removeOld removes the files, and what is in Dir, from before this computer was restarted. Those that
// name another host are left, as locks may not work between computers.
func removeOld(current, host string) {
	files, _ := filepath.Glob(filepath.Join(filepath.Dir(current), "server-*.lock"))
	for _, path := range files {
		if path == current {
			continue
		}
		if r, err := readRecord(path); err != nil || r.Host != host {
			continue
		}
		if held, err := locked(path); err == nil && !held {
			_ = os.RemoveAll(strings.TrimSuffix(path, ".lock"))
			_ = os.Remove(path)
		}
	}
}

// locked reports whether a server holds the lock file at path.
func locked(path string) (bool, error) {
	f, err := os.Open(path)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	defer f.Close()
	err = flock(int(f.Fd()), syscall.LOCK_SH|syscall.LOCK_NB)
	if errors.Is(err, syscall.EWOULDBLOCK) {
		return true, nil
	}
	return false, err
}
