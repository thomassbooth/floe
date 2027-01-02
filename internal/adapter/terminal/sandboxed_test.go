package terminal

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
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
		h.Spawn(1, domain.Size{W: 40, H: 5}, t.TempDir(), 0, domain.Program{Sandbox: true})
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
			h.Spawn(1, domain.Size{W: 20, H: 5}, filepath.Dir(marker), 0, prog)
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

// A sandbox that floe starts in a folder lets the program write there, so a program must not
// get the window of its sandbox opened again, or another beside it, in a project it picked.
func TestAProgramInASandboxDoesNotPickTheFolderOfItsWindow(t *testing.T) {
	t.Parallel()
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	root, other := filepath.Join(base, "project"), filepath.Join(base, "other")
	for _, dir := range []string{filepath.Join(root, "sub"), other} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(other, filepath.Join(root, "link")); err != nil {
		t.Fatal(err)
	}
	for dir, want := range map[string]bool{root: true, filepath.Join(root, "sub"): true, other: false, filepath.Join(root, "link"): false, filepath.Join(root, "sub", "..", "..", "other"): false, filepath.Join(root, "gone"): false} {
		if inside(root, dir) != want {
			t.Errorf("%s counts as inside the project: %v", dir, !want)
		}
	}

	h := NewHost(Options{Shell: "/bin/sh", Sandbox: func(domain.PaneID, string, domain.Program, []string) (Sandboxed, error) {
		return Sandboxed{Args: []string{"/bin/sh", "-c", `cd "$1" && printf '\033]7;file://%s\007\007' "$1"; sleep 30`, "sh", other}, Dir: root, Root: root}, nil
	}})
	t.Cleanup(h.Close)
	h.Spawn(1, domain.Size{W: 40, H: 5}, root, 0, domain.Program{Sandbox: true})
	noticesUntilBell(t, h)
	if dir, ok := h.WorkingDir(1); dir != root || !ok {
		t.Errorf("the window would be opened again in %q, want %q", dir, root)
	}
	said := filepath.Join(base, "said")
	h.Spawn(2, domain.Size{W: 40, H: 5}, "", 1, domain.Program{Args: []string{"/bin/sh", "-c", `pwd > "$1.new" && mv "$1.new" "$1"`, "sh", said}})
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		if in, err := os.ReadFile(said); err == nil {
			if strings.TrimSpace(string(in)) != root {
				t.Errorf("a window beside it starts in %q, want %q", in, root)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the window beside it did not start")
		}
	}
}

// A sandbox that the user typed in a pane is known only by its process, and what it runs may
// print at any time, also from the background.
func TestWhatRunsBesideASandboxStartedByHandSetsTheClipboardOnlyIfAllowed(t *testing.T) {
	t.Parallel()
	const copy = `printf '\033]52;c;aGVsbG8gbXV4\007\007'; wait`
	// The one in the background is there once it is no longer a copy of the shell.
	const beside = `/bin/sleep 30 & until pgrep -P $$ -x sleep > /dev/null; do :; done; `
	for _, c := range []struct {
		name, script string
		allowed      bool
		want         int
	}{
		{"beside one", beside + copy, false, 0},
		{"beside one, allowed", beside + copy, true, 1},
		{"with none", copy, false, 1},
		{"as the window's own program", ": own; " + copy, false, 0},
	} {
		h := NewHost(Options{Shell: "/bin/sh", MakesSandbox: func(args []string) bool {
			return len(args) > 0 && args[0] == "/bin/sleep" || len(args) > 2 && strings.HasPrefix(args[2], ": own")
		}})
		t.Cleanup(h.Close)
		h.AllowClipboard(c.allowed)
		h.Spawn(1, domain.Size{W: 40, H: 5}, "", 0, domain.Program{Args: []string{"/bin/sh", "-c", c.script}})
		if got := strings.Count(strings.Join(kindNames(noticesUntilBell(t, h)), " "), "clipboard"); got != c.want {
			t.Errorf("%s: the clipboard was set %d times, want %d", c.name, got, c.want)
		}
	}
}

// The folder says what a sandbox lets its program write. Without one that is there, such as
// after the project was moved, none is made in another, least of all where floe itself runs.
func TestAProgramForASandboxDoesNotStartWithoutItsFolder(t *testing.T) {
	t.Parallel()
	base := t.TempDir()
	file := filepath.Join(base, "file")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	var asked atomic.Int32
	h := NewHost(Options{Shell: "/bin/sh", Sandbox: func(domain.PaneID, string, domain.Program, []string) (Sandboxed, error) {
		asked.Add(1)
		return Sandboxed{Args: []string{"/bin/sleep", "30"}}, nil
	}})
	t.Cleanup(h.Close)
	for name, dir := range map[string]string{"no folder": "", "a folder that is gone": filepath.Join(base, "gone"), "a file": file} {
		h.Spawn(1, domain.Size{W: 20, H: 5}, dir, 0, domain.Program{Sandbox: true})
		select {
		case exit := <-h.Exited():
			if !errors.Is(exit.Err, ErrNoFolder) {
				t.Errorf("with %s it ended with %v", name, exit.Err)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("with %s a sandbox was started", name)
		}
	}
	if asked.Load() != 0 {
		t.Errorf("a sandbox was asked for %d times", asked.Load())
	}
}

// floe is never without a window: one that can get no sandbox runs what says so in place of
// its program, which never runs, and is then a pane outside of any sandbox.
func TestAPaneThatGetsNoSandboxRunsWhatSaysSoInPlaceOfItsProgram(t *testing.T) {
	t.Parallel()
	base := t.TempDir()
	ran := filepath.Join(base, "ran")
	refuses := func(domain.PaneID, string, domain.Program, []string) (Sandboxed, error) {
		return Sandboxed{}, errors.New("install fsb")
	}
	said := func(why string) []string {
		return []string{"/bin/sh", "-c", `printf '%s\007' "$1"; sleep 30`, "sh", "no sandbox: " + why}
	}
	for name, c := range map[string]struct {
		dir  string
		prog domain.Program
		want string
	}{
		"a shell":                 {base, domain.Program{Sandbox: true}, "no sandbox: install fsb"},
		"a program":               {base, domain.Program{Sandbox: true, Args: []string{"/usr/bin/touch", ran}}, "no sandbox: install fsb"},
		"a folder that is gone":   {filepath.Join(base, "gone"), domain.Program{Sandbox: true}, "no sandbox: " + ErrNoFolder.Error()},
		"one opened from inside":  {base, domain.Program{Sandbox: true, Join: 7}, ""},
		"a program, from inside":  {base, domain.Program{Sandbox: true, Join: 7, Args: []string{"/usr/bin/touch", ran}}, ""},
		"no folder, from inside":  {"", domain.Program{Sandbox: true, Join: 7}, ""},
		"no folder, by the user ": {"", domain.Program{Sandbox: true}, "no sandbox: " + ErrNoFolder.Error()},
	} {
		h := NewHost(Options{Shell: "/bin/sh", Sandbox: refuses, Unboxed: said})
		t.Cleanup(h.Close)
		h.Spawn(1, domain.Size{W: 100, H: 5}, c.dir, 0, c.prog)
		if c.want == "" {
			select {
			case exit := <-h.Exited():
				if exit.Err == nil {
					t.Errorf("%s ended without a word of why", name)
				}
			case <-time.After(5 * time.Second):
				t.Fatalf("%s did not end", name)
			}
			continue
		}
		kinds := noticesUntilBell(t, h)
		if !slices.Contains(kinds, domain.NoticeNoSandbox) {
			t.Errorf("%s: it was not told that there is no sandbox", name)
		}
		if view, _ := h.Text(1, domain.Place{}, domain.Place{Line: 9}, true); !strings.Contains(view, c.want) {
			t.Errorf("%s: the pane shows %q, want %q", name, view, c.want)
		}
		if p, _ := h.pane(1); p.snapshot().boxed {
			t.Errorf("%s: the pane still counts as in a sandbox", name)
		}
	}
	if _, err := os.Stat(ran); err == nil {
		t.Error("the program ran")
	}
}

// The conversation was to go on in the sandbox. In a window that got none it is not typed,
// also not into the shell that the user asks for there.
func TestAConversationIsNotResumedInAPaneThatGotNoSandbox(t *testing.T) {
	t.Parallel()
	h := NewHost(Options{
		Shell: "/bin/sh",
		Sandbox: func(domain.PaneID, string, domain.Program, []string) (Sandboxed, error) {
			return Sandboxed{}, errors.New("install fsb")
		},
		Unboxed: func(string) []string { return []string{"/bin/cat"} },
	})
	t.Cleanup(h.Close)
	c := domain.Conversation{Kind: "claude", ID: "3f2a-11"}
	h.Spawn(1, domain.Size{W: 80, H: 5}, t.TempDir(), 0, domain.Program{Sandbox: true})
	h.Resume(1, c)
	// One outside, to know when the other would have been typed into.
	h.Spawn(2, domain.Size{W: 80, H: 5}, "", 0, domain.Program{Args: []string{"/bin/cat"}})
	h.Resume(2, c)
	waitForText(t, h, 2, "claude --resume 3f2a-11")
	time.Sleep(200 * time.Millisecond)
	if g, _, _ := h.View(1, domain.Live); strings.Contains(gridText(g), "claude") {
		t.Errorf("the pane was typed into:\n%s", gridText(g))
	}
}

// Nothing that is typed or pasted into a pane that got no sandbox reaches its terminal, so
// none of it is a word for a shell, and none of it is left for the shell that the user asks for.
func TestNothingTypedReachesAPaneThatGotNoSandboxUntilItsShellIsAskedFor(t *testing.T) {
	t.Parallel()
	h := NewHost(Options{
		Shell: "/bin/sh",
		Sandbox: func(domain.PaneID, string, domain.Program, []string) (Sandboxed, error) {
			return Sandboxed{}, errors.New("install fsb")
		},
		Unboxed: func(string) []string {
			return []string{"/bin/sh", "-c", `trap 'echo told; exec cat' USR1; printf 'ready\007'; while :; do sleep 0.05; done`}
		},
	})
	t.Cleanup(h.Close)
	if h.StartShell(1) {
		t.Error("a pane that is not there waited")
	}
	h.Spawn(1, domain.Size{W: 80, H: 8}, t.TempDir(), 0, domain.Program{Sandbox: true})
	noticesUntilBell(t, h)
	h.Paste(1, "pasted\n\nmore\n")
	h.SendKey(1, domain.Key{Code: domain.KeyEnter})
	h.SendKey(1, domain.Key{Code: 'k', Text: "k"})
	h.TypeLine(1, "typed")
	if !h.StartShell(1) {
		t.Fatal("the pane did not wait for its shell")
	}
	waitForText(t, h, 1, "told")
	if h.StartShell(1) {
		t.Error("it waited a second time")
	}
	h.Paste(1, "after")
	h.SendKey(1, domain.Key{Code: domain.KeyEnter})
	waitForText(t, h, 1, "after")
	g, _, _ := h.View(1, domain.Live)
	for _, before := range []string{"pasted", "more", "typed", "k"} {
		if strings.Contains(strings.ReplaceAll(gridText(g), "ready", ""), before) {
			t.Errorf("%q reached the terminal:\n%s", before, gridText(g))
		}
	}
	// A pane outside is not one that waits.
	h.Spawn(2, domain.Size{W: 80, H: 8}, "", 0, domain.Program{Args: []string{"/bin/cat"}})
	if h.StartShell(2) {
		t.Error("a pane outside waited")
	}
}
