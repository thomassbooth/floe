package terminal

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/unix"

	"github.com/thomassbooth/floe/internal/domain"
)

// eventually waits for what another process has to do first.
func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for deadline := time.Now().Add(20 * time.Second); !ok(); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("waited in vain for %s", what)
		}
	}
}

// passOn has a new host take over from h, as a next server does. The files stay open
// in h too, so the new one gets copies.
func passOn(t *testing.T, h *Host, agents ...string) *Host {
	t.Helper()
	held, err := h.HandOver()
	if err != nil {
		t.Fatal(err)
	}
	letGoForGood(t, h)
	return adopted(t, held, agents...)
}

func adopted(t *testing.T, held []domain.HeldPane, agents ...string) *Host {
	t.Helper()
	next := newTestHost(t)
	next.NameAgents(agents, nil)
	for _, p := range held {
		err := CanAdopt(p.State)
		if err != nil {
			t.Error(err)
		}
		if p.Terminal, err = unix.FcntlInt(uintptr(p.Terminal), unix.F_DUPFD_CLOEXEC, 0); err != nil {
			t.Fatal(err)
		}
		next.Adopt(p)
	}
	return next
}

// letGoForGood lets a host be closed that will not take its panes back.
func letGoForGood(t *testing.T, h *Host) {
	t.Cleanup(func() {
		h.panes = nil
		h.using.Unlock()
	})
}

// Whether the panes are passed on or taken back, over and over while a program prints
// and another one is typed into, all of both arrives once and in order.
func TestNothingIsLostOrDoubledAsPanesChangeHands(t *testing.T) {
	t.Parallel()
	h := newTestHost(t)
	size := domain.Size{W: 40, H: 10}
	typed := filepath.Join(t.TempDir(), "typed")
	h.Spawn(1, size, "", 0, domain.Program{Args: []string{"/bin/sh", "-c", "i=0; while [ $i -lt 6000 ]; do i=$((i+1)); echo n$i; done; echo over; exec cat"}})
	// It reads late, so that input is waiting to be written as the panes change hands.
	h.Spawn(2, size, "", 0, domain.Program{Args: []string{"/bin/sh", "-c", "stty raw -echo; echo ready; while [ ! -e " + typed + ".go ]; do sleep 0.05; done; exec cat > " + typed}})
	waitForText(t, h, 2, "ready")

	var want strings.Builder
	for i := range 12 {
		for k := range 50 {
			word := fmt.Sprintf("%d.%d,", i, k)
			want.WriteString(word)
			h.Paste(2, word)
		}
		if i == 6 {
			if err := os.WriteFile(typed+".go", nil, 0o600); err != nil {
				t.Fatal(err)
			}
		}
		if i%2 == 0 {
			h = passOn(t, h)
			continue
		}
		if _, err := h.HandOver(); err != nil {
			t.Fatal(err)
		}
		h.TakeBack()
	}
	eventually(t, "all that was typed", func() bool {
		got, _ := os.ReadFile(typed)
		return len(got) >= want.Len()
	})
	if got, _ := os.ReadFile(typed); string(got) != want.String() {
		t.Errorf("typed %q, and it read %q", want.String(), got)
	}
	waitForText(t, h, 1, "over")
	text, _ := h.Text(1, domain.Place{}, domain.Place{Line: 6000}, true)
	lines := strings.Fields(text)
	for i, line := range lines {
		if line != fmt.Sprintf("n%d", i+1) && i < 6000 {
			t.Fatalf("line %d is %q", i+1, line)
		}
	}
	if len(lines) < 6000 {
		t.Errorf("%d lines are left of 6000", len(lines))
	}
}

// Its process stays as it is for the next server, whose child it is as well.
func TestAProgramThatEndsAsPanesChangeHandsIsToldOfAfterwards(t *testing.T) {
	t.Parallel()
	for name, goOn := range map[string]func(*testing.T, *Host, []domain.HeldPane) *Host{
		"taken back": func(_ *testing.T, h *Host, _ []domain.HeldPane) *Host {
			h.TakeBack()
			return h
		},
		"passed on": func(t *testing.T, h *Host, held []domain.HeldPane) *Host {
			letGoForGood(t, h)
			return adopted(t, held)
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			h := newTestHost(t)
			h.Spawn(1, domain.Size{W: 40, H: 10}, "", 0, domain.Program{Args: []string{"/bin/cat"}})
			held, err := h.HandOver() // which waits until it runs
			if err != nil {
				t.Fatal(err)
			}
			_, pid, err := restorePane(held[0].State, func(domain.NoticeKind, string) {}, func() {})
			if err != nil {
				t.Fatal(err)
			}
			if err := syscall.Kill(pid, syscall.SIGKILL); err != nil {
				t.Fatal(err)
			}
			select {
			case exit := <-h.Exited():
				t.Fatalf("told of %+v by the host that let go of it", exit)
			case <-time.After(50 * time.Millisecond):
			}
			waitExited(t, goOn(t, h, held), 1)
			if err := syscall.Kill(pid, 0); !errors.Is(err, syscall.ESRCH) {
				t.Errorf("its process was not waited for: %v", err)
			}
		})
	}
}

func TestAWindowThatIsClosingStillClosesOnceItChangedHands(t *testing.T) {
	t.Parallel()
	h := newTestHost(t)
	h.Spawn(1, domain.Size{W: 40, H: 10}, "", 0, domain.Program{Args: []string{"/bin/sh", "-c", "trap '' HUP; echo deaf; while :; do sleep 1; done"}})
	waitForText(t, h, 1, "deaf")
	h.Kill(1)
	waitExited(t, passOn(t, h), 1)
}

// Only a bug can keep a pane from being saved, and it must not cost a program.
func TestAProgramOutlivesAPaneThatCannotBeSaved(t *testing.T) {
	t.Parallel()
	logged(t)
	h := newTestHost(t)
	for id := domain.PaneID(1); id <= 2; id++ {
		h.Spawn(id, domain.Size{W: 60, H: 10}, "", 0, domain.Program{})
		h.Paste(id, "kept=$((40+2)); echo set-$kept\r")
		waitForText(t, h, id, "set-42")
	}
	p, _ := h.pane(1)
	p.mu.Lock()
	p.hidden.modes[nil] = true // which cannot be written down
	p.mu.Unlock()
	if _, err := h.HandOver(); err == nil {
		t.Fatal("it was saved")
	}
	for id := domain.PaneID(1); id <= 2; id++ {
		h.Paste(id, "echo still-$kept\r")
		waitForText(t, h, id, "still-42")
	}
	if g, _, _ := h.View(2, domain.Live); !strings.Contains(gridText(g), "set-42") {
		t.Errorf("the other window lost its screen:\n%s", gridText(g))
	}
}

func TestAnAdoptedPaneTellsItsTitle(t *testing.T) {
	t.Parallel()
	h := newTestHost(t)
	h.Spawn(1, domain.Size{W: 40, H: 10}, "", 0, domain.Program{Args: []string{"/bin/cat"}})
	next := passOn(t, h)
	eventually(t, "the title", func() bool {
		for _, n := range next.TakeNotices() {
			if n.Kind == domain.NoticeTitle && n.Text == "cat" {
				return true
			}
		}
		return false
	})
}

// Whoever adopts a pane goes by what they were told of it before, so they have to hear that
// the agent is gone as well.
func TestAnAdoptedPaneTellsWhatIsInItEvenIfThatIsNoAgent(t *testing.T) {
	t.Parallel()
	h := newTestHost(t)
	h.Spawn(1, domain.Size{W: 40, H: 10}, "", 0, domain.Program{Args: []string{"/bin/cat"}})
	waitForNotice(t, passOn(t, h), "no agent", func(n domain.PaneNotice) bool {
		return n.Kind == domain.NoticeAgent && n.Agent == domain.AgentNone && !n.AtPrompt
	})
}

func TestTheFirstWordOnAnAdoptedAgentIsWhereItReallyWorks(t *testing.T) {
	t.Parallel()
	h := newTestHost(t)
	h.NameAgents([]string{"mystery"}, nil)
	dir := t.TempDir()
	h.Spawn(1, domain.Size{W: 60, H: 10}, "/", 0, domain.Program{Args: writeScript(t, "mystery", "cd '"+dir+"'; while :; do sleep 0.1; i=$((i+1)); echo $i; done")})
	works := func(n domain.PaneNotice) bool {
		return n.Kind == domain.NoticeAgent && n.Text == "mystery" && n.Agent == domain.AgentWorking && filepath.Base(n.Path) == filepath.Base(dir)
	}
	waitForNotice(t, h, "an agent at work", works)
	waitForNotice(t, passOn(t, h, "mystery"), "the agent", func(n domain.PaneNotice) bool {
		if n.Kind == domain.NoticeAgent && !works(n) {
			t.Errorf("told of %+v", n)
		}
		return works(n)
	})
}
