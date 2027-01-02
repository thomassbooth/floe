package terminal

import (
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/thomassbooth/floe/internal/domain"
)

// copies stands in for what starts a sandbox: a program that sets the clipboard and then rings.
func copies(domain.PaneID, string, domain.Program, []string) (Sandboxed, error) {
	return Sandboxed{Args: []string{"/bin/sh", "-c", `printf '\033]52;c;aGVsbG8gbXV4\007\007'; sleep 30`}}, nil
}

// noticesUntilBell returns the kinds of what a pane reported up to its bell.
func noticesUntilBell(t *testing.T, h *Host) []domain.NoticeKind {
	t.Helper()
	var kinds []domain.NoticeKind
	for deadline := time.After(5 * time.Second); ; {
		for _, n := range h.TakeNotices() {
			kinds = append(kinds, n.Kind)
			if n.Kind == domain.NoticeBell {
				return kinds
			}
		}
		select {
		case <-h.Notices():
		case <-deadline:
			t.Fatalf("no bell, only %v", kinds)
		}
	}
}

// What is copied is pasted somewhere later, such as into a shell outside the sandbox.
func TestAProgramInASandboxSetsTheClipboardOnlyIfAllowed(t *testing.T) {
	t.Parallel()
	for _, allowed := range []bool{false, true} {
		h := NewHost(Options{Shell: "/bin/sh", Sandbox: copies})
		t.Cleanup(h.Close)
		h.AllowClipboard(allowed)
		h.Spawn(1, domain.Size{W: 40, H: 5}, "", 0, domain.Program{Sandbox: true})
		kinds := noticesUntilBell(t, h)
		if got := strings.Count(strings.Join(kindNames(kinds), " "), "clipboard"); (got == 1) != allowed {
			t.Errorf("allowed %v: it reported %v", allowed, kindNames(kinds))
		}
	}
}

func kindNames(kinds []domain.NoticeKind) []string {
	var out []string
	for _, k := range kinds {
		if k == domain.NoticeClipboard {
			out = append(out, "clipboard")
		} else {
			out = append(out, "other")
		}
	}
	return out
}

// Never the program by itself: it would run outside, in a window that says it is inside.
func TestAProgramForASandboxDoesNotStartWithoutOne(t *testing.T) {
	t.Parallel()
	marker := t.TempDir() + "/ran"
	for name, sandbox := range map[string]func(domain.PaneID, string, domain.Program, []string) (Sandboxed, error){
		"no way to start one": nil,
		"one that fails": func(domain.PaneID, string, domain.Program, []string) (Sandboxed, error) {
			return Sandboxed{Args: []string{"/usr/bin/touch", marker}}, errors.New("install fsb")
		},
		"one that names no program": func(domain.PaneID, string, domain.Program, []string) (Sandboxed, error) {
			return Sandboxed{}, nil
		},
		"one that names a program on the PATH": func(domain.PaneID, string, domain.Program, []string) (Sandboxed, error) {
			return Sandboxed{Args: []string{"touch", marker}}, nil
		},
	} {
		h := NewHost(Options{Shell: "/bin/sh", Sandbox: sandbox})
		t.Cleanup(h.Close)
		for _, prog := range []domain.Program{{Sandbox: true}, {Sandbox: true, Args: []string{"/usr/bin/touch", marker}}} {
			h.Spawn(1, domain.Size{W: 20, H: 5}, "", 0, prog)
			select {
			case exit := <-h.Exited():
				if exit.Err == nil {
					t.Errorf("with %s, %q ended without a word of why", name, prog.Args)
				}
			case <-time.After(5 * time.Second):
				t.Fatalf("with %s, %q did not end", name, prog.Args)
			}
		}
	}
	if _, err := os.Stat(marker); err == nil {
		t.Error("the program ran")
	}
}
