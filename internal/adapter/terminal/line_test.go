package terminal

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/thomassbooth/floe/internal/domain"
)

// typeSoon types a line as soon as the shell takes one, or fails.
func typeSoon(t *testing.T, h *Host, id domain.PaneID, line string) {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); !h.TypeLine(id, line); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			screen, _ := h.Text(id, domain.Place{}, domain.Place{Line: 9}, true)
			t.Fatalf("the shell never took %q:\n%s", line, screen)
		}
	}
}

// skipIfStopped leaves out a round in which the system stopped a command that read
// before its shell had put it in front, as happens now and then on a busy Mac,
// whether or not TypeLine is called. The shell is then at its prompt.
func skipIfStopped(t *testing.T, h *Host) {
	t.Helper()
	time.Sleep(lineSettle) // for what the shell says of it to be shown
	if screen, _ := h.Text(1, domain.Place{}, domain.Place{Line: 100}, true); strings.Contains(screen, "topped") {
		t.Skip("the command was stopped")
	}
}

// startShell gives a shell a home of its own, with startup as what bash runs when
// it starts.
func startShell(t *testing.T, shell, startup string) (h *Host, dir string) {
	t.Helper()
	dir = t.TempDir()
	for name, text := range map[string]string{
		// What this machine has zsh do at its start may take seconds.
		".zshenv":       "setopt no_global_rcs no_rcs\n",
		".bash_profile": startup,
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	h = NewHost(Options{Shell: shell, Env: []string{"TERM=xterm-256color", "HOME=" + dir, "ZDOTDIR=" + dir, "XDG_CONFIG_HOME=" + dir, "ENV="}})
	t.Cleanup(func() {
		// Shells write their history into dir as they exit.
		h.Kill(1)
		<-h.Exited()
		h.Close()
	})
	h.Spawn(1, domain.Size{W: 80, H: 10}, "", 0, domain.Program{})
	return h, dir
}

// Each command makes the file DIR/ready, reads a line and puts it in DIR/got. It
// gets the next one that is typed if that comes too soon: while the shell starts,
// runs something in its own place, or is about to put the command in front.
func TestNoLineIsTypedIntoTheCommandOfTheOneBefore(t *testing.T) {
	t.Parallel()
	// It does to the terminal what fzf does: keys one by one, and bracketed paste.
	const picker = `stty -icanon; printf '\033[?2004h' > /dev/tty; : > "$1/ready"; head -n 1; stty icanon; printf '\033[?2004l' > /dev/tty`
	commands := map[string]string{
		"a program":              "sh -c ': > DIR/ready; head -n 1 > DIR/got'",
		"one after a slow value": "x=$(sleep 0.3); sh -c ': > DIR/ready; head -n 1 > DIR/got'",
		"a picker":               "x=$(sh DIR/picker DIR); echo \"$x\" > DIR/got",
		"one in its own group":   "set +m; sh -c ': > DIR/ready; head -n 1 > DIR/got'",
		"a line editor":          "x=$(bash -c ': > DIR/ready; read -e x; echo \"$x\"'); echo \"$x\" > DIR/got",
		"a builtin":              ": > DIR/ready; read x; echo \"$x\" > DIR/got",
	}
	for _, shell := range []string{"sh", "dash", "bash", "/bin/bash", "zsh", "fish"} {
		path, err := exec.LookPath(shell)
		if err != nil {
			continue
		}
		for name, command := range commands {
			if name == "a builtin" && !strings.HasSuffix(shell, "bash") && shell != "zsh" {
				continue // Nothing tells it from the prompt.
			}
			if name == "one in its own group" && !strings.HasSuffix(shell, "bash") {
				continue
			}
			if shell == "fish" {
				command = strings.Replace(command, "x=$", "set x ", 1)
			}
			for _, when := range []string{"starting", "at its prompt"} {
				t.Run(shell+", "+name+", "+when, func(t *testing.T) {
					t.Parallel()
					h, dir := startShell(t, path, "")
					if err := os.WriteFile(filepath.Join(dir, "picker"), []byte(picker), 0o644); err != nil {
						t.Fatal(err)
					}
					if when != "starting" {
						typeSoon(t, h, 1, "true")
					}
					typeSoon(t, h, 1, strings.ReplaceAll(command, "DIR", dir))
					for ready := (time.Time{}); ready.IsZero() || time.Since(ready) < 3*lineSettle; time.Sleep(time.Millisecond) {
						if h.TypeLine(1, "echo second") {
							skipIfStopped(t, h)
							t.Fatal("the second line was typed while the first was not done")
						}
						if _, err := os.Stat(filepath.Join(dir, "ready")); err == nil && ready.IsZero() {
							ready = time.Now()
						}
					}
					for _, r := range "mine" {
						h.SendKey(1, domain.Key{Code: r, Text: string(r)})
					}
					h.SendKey(1, domain.Key{Code: domain.KeyEnter})
					typeSoon(t, h, 1, "echo done > "+dir+"/after")
					for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(5 * time.Millisecond) {
						if text, _ := os.ReadFile(dir + "/after"); string(text) == "done\n" {
							break
						}
						if time.Now().After(deadline) {
							t.Fatal("the last line never ran")
						}
					}
					if text, _ := os.ReadFile(dir + "/got"); string(text) != "mine\n" {
						skipIfStopped(t, h)
						t.Errorf("the first command read %q", text)
					}
				})
			}
		}
	}
}

// bash keeps in its own group what it goes on beside, as it does a $(...).
func TestWhatBashGoesOnBesideHoldsUpNoLine(t *testing.T) {
	t.Parallel()
	for _, shell := range []string{"bash", "/bin/bash"} {
		path, err := exec.LookPath(shell)
		if err != nil {
			continue
		}
		for name, tt := range map[string]struct{ startup, line string }{
			"a job of the startup files": {startup: "sleep 60 &"},
			"a log by tee":               {line: "exec > >(tee DIR/log)"},
			"an open reader":             {line: "exec 3< <(sleep 60)"},
			"a writer that lingers":      {line: "echo a > >(sleep 60)"},
		} {
			for _, when := range []string{"starting", "at its prompt"} {
				t.Run(shell+", "+name+", "+when, func(t *testing.T) {
					t.Parallel()
					h, dir := startShell(t, path, tt.startup+"\nPS1='ready$ '\n")
					if when != "starting" {
						waitForText(t, h, 1, "ready$")
					}
					if tt.line != "" {
						typeSoon(t, h, 1, strings.ReplaceAll(tt.line, "DIR", dir))
					}
					for range 3 {
						typeSoon(t, h, 1, "true")
					}
					typeSoon(t, h, 1, "kill $!")
				})
			}
		}
	}
}
