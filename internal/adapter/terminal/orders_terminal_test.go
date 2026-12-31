package terminal

import (
	"fmt"
	"os"
	"os/exec"
	"slices"
	"sync"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/unix"

	"github.com/thomassbooth/floe/internal/domain"
)

// A pane can be resized and killed at any moment around the start of its program. The
// program is then to have the last size, or to be gone, and never to start once killed.
func TestResizesAndKillsMayComeAtAnyMomentOfAStart(t *testing.T) {
	t.Parallel()
	longest := 3
	if os.Getenv("FLOE_LONG") != "" {
		longest = 5
	}
	const kill = 0
	news := [][]int{nil} // each a width to resize to, or kill
	for from := 0; len(news[from]) < longest; from++ {
		for _, n := range []int{30, 90, kill} {
			news = append(news, append(slices.Clone(news[from]), n))
		}
	}
	for _, order := range news {
		for before := range len(order) + 1 {
			if wrong := startAmid(order[:before], order[before:]); wrong != "" {
				t.Errorf("%v, the start, %v: %s", order[:before], order[before:], wrong)
			}
		}
	}
}

// startAmid says what is wrong after a program started between two runs of resizes and
// kills, or "".
func startAmid(before, after []int) string {
	p := newPane(domain.Size{W: 60, H: 10}, "cat", "", domain.Program{Args: []string{"/bin/cat"}}, func(domain.NoticeKind, string) {}, func() {})
	go p.forwardInput()
	killed, width := false, 60
	do := func(news []int) {
		for _, n := range news {
			if n == 0 {
				p.kill()
				killed = true
				continue
			}
			p.resize(domain.Size{W: n, H: 10})
			width = n
		}
	}
	started, ended := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(ended)
		_, _ = p.run(func() *exec.Cmd {
			do(before)
			return exec.Command("/bin/cat")
		}, func(pid int) {
			reaper := newReaper(new(sync.RWMutex))
			go reaper.run()
			reaper.watch(pid, p.exited)
			reaper.close()
			close(started)
		}, func() {})
	}()
	select {
	case <-started:
		if killed {
			p.kill()
			<-ended
			return "it started after it was killed"
		}
	case <-ended:
		if !killed {
			return "it never started"
		}
	}
	do(after)
	if killed {
		select {
		case <-ended:
			return ""
		case <-time.After(killGrace / 2):
			return "it goes on after it was killed"
		}
	}
	defer func() {
		p.kill()
		<-ended
	}()
	if told := terminalWidth(p.pty); told != width {
		return fmt.Sprintf("its terminal is %d wide, and the pane %d", told, width)
	}
	return ""
}

// terminalWidth uses SyscallConn as setSize does. It is 0 if the system does not say.
func terminalWidth(pty syscall.Conn) (width int) {
	conn, err := pty.SyscallConn()
	if err != nil {
		return 0
	}
	_ = conn.Control(func(fd uintptr) {
		if size, err := unix.IoctlGetWinsize(int(fd), unix.TIOCGWINSZ); err == nil {
			width = int(size.Col)
		}
	})
	return width
}
