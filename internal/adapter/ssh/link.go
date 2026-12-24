package ssh

import (
	"bufio"
	"bytes"
	"io"
	"os"
	"os/exec"
	"sync"
	"syscall"
	"time"
	"unicode"
)

// Link is a connection to the floe server on another machine: what is written
// to it, the server there reads, and the other way around.
type Link struct {
	cmd     *exec.Cmd
	in      *os.File
	outFile *os.File
	out     *bufio.Reader
	said    *speech
	release string
	far     Far
	// free ends ssh being the one in front, once it is done with the terminal.
	free func()

	exited chan struct{} // closed once ssh is reaped
	heard  chan struct{} // closed once there is no more of its stderr
	once   sync.Once
}

func (l *Link) Read(b []byte) (int, error)  { return l.out.Read(b) }
func (l *Link) Write(b []byte) (int, error) { return l.in.Write(b) }

// Release is the version of floe that is installed there. The server may still
// be an older one.
func (l *Link) Release() string { return l.release }

// Far is what the other end told of its machine.
func (l *Link) Far() Far { return l.far }

// Why is the last thing ssh said, or "". Call it after Close.
func (l *Link) Why() string { return lastWords(l.said.text()) }

// Drop is Close for a machine that does not answer: nothing written since
// would arrive.
func (l *Link) Drop() {
	l.once.Do(func() {
		_ = l.in.Close()
		l.kill()
		_ = l.outFile.Close()
	})
	<-l.exited
	<-l.heard
}

// Close ends the connection, once what was written has been sent if that takes
// no longer than a moment, and returns when ssh is gone.
func (l *Link) Close() error {
	l.once.Do(func() {
		// The end of its input has ssh, and floe at the other end, stop.
		_ = l.in.Close()
		if !l.waitExit(exitGrace) {
			l.kill()
		}
		_ = l.outFile.Close()
	})
	<-l.exited
	<-l.heard
	return nil
}

// kill lets ssh put the terminal back in order, if it is reading a password.
func (l *Link) kill() {
	_ = l.cmd.Process.Signal(syscall.SIGTERM)
	if !l.waitExit(exitGrace) {
		_ = l.cmd.Process.Kill()
	}
}

func (l *Link) waitExit(limit time.Duration) bool {
	timer := time.NewTimer(limit)
	defer timer.Stop()
	select {
	case <-l.exited:
		return true
	case <-timer.C:
		return false
	}
}

// speech passes on what ssh says until it is hushed, and keeps the last of it.
type speech struct {
	mu   sync.Mutex
	to   io.Writer
	tail []byte
}

const maxSpeech = 4 << 10

func (s *speech) Write(b []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.to != nil {
		_, _ = s.to.Write(tame(b))
	}
	s.tail = append(s.tail, b...)
	if over := len(s.tail) - maxSpeech; over > 0 {
		s.tail = append([]byte(nil), s.tail[over:]...)
	}
	return len(b), nil
}

// hush returns once nothing more goes out.
func (s *speech) hush() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.to, s.tail = nil, nil
}

func (s *speech) text() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return string(s.tail)
}

// tame leaves nothing that would control the terminal, as what comes from the
// other machine's shell is among what ssh says.
func tame(b []byte) []byte {
	return bytes.Map(func(r rune) rune {
		if r == '\n' || r == '\r' || r == '\t' || unicode.IsPrint(r) {
			return r
		}
		return -1
	}, bytes.ToValidUTF8(b, []byte("?")))
}
