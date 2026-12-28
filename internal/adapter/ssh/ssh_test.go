package ssh

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// script runs what SCRIPT says. The tests share it, as macOS scans every new
// executable when it first runs, which can take seconds.
var script string

func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "floe-ssh")
	if err != nil {
		panic(err)
	}
	script = filepath.Join(dir, "script")
	if err := os.WriteFile(script, []byte("#!/bin/sh\neval \"$SCRIPT\"\n"), 0o755); err != nil {
		panic(err)
	}
	code := m.Run()
	_ = os.RemoveAll(dir)
	os.Exit(code)
}

// putScript has script found at path.
func putScript(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(script, path); err != nil {
		t.Fatal(err)
	}
}

// fakeSSH is found first on the PATH, and never connects anywhere.
func fakeSSH(t *testing.T, does string) {
	t.Helper()
	dir := t.TempDir()
	putScript(t, filepath.Join(dir, "ssh"))
	t.Setenv("SCRIPT", does)
	t.Setenv("PATH", dir+":/usr/bin:/bin")
}

func ended(t *testing.T, l *Link) {
	t.Helper()
	select {
	case <-l.exited:
	default:
		t.Error("ssh is still there")
	}
}

func TestALinkCarriesBytesBothWays(t *testing.T) {
	fakeSSH(t, `echo "Welcome to workbox"; echo asking >&2; printf 'no newline'; printf '\nfloe-bridge: ready v1.2.3\n'
echo later >&2; exec cat`)
	var stderr bytes.Buffer
	l, err := Dial(context.Background(), "workbox", &stderr)
	if err != nil {
		t.Fatal(err)
	}
	if l.Release() != "v1.2.3" {
		t.Errorf("release = %q", l.Release())
	}
	if _, err := l.Write([]byte("hello\n")); err != nil {
		t.Fatal(err)
	}
	got := make([]byte, 6)
	if _, err := io.ReadFull(l, got); err != nil || string(got) != "hello\n" {
		t.Fatalf("read %q, %v", got, err)
	}
	_ = l.Close()
	ended(t, l)
	if s := stderr.String(); strings.Contains(s, "hello") {
		t.Errorf("stderr = %q", s)
	}
}

func TestOnceConnectedNothingReachesTheScreen(t *testing.T) {
	fakeSSH(t, `echo before >&2; sleep 0.1; echo 'floe-bridge: ready v1'
read go; echo "Timeout, server workbox not responding." >&2; exit 255`)
	var stderr bytes.Buffer
	l, err := Dial(context.Background(), "workbox", &stderr)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = l.Write([]byte("go\n"))
	if _, err := io.ReadAll(l); err != nil {
		t.Fatal(err)
	}
	_ = l.Close()
	ended(t, l)
	if s := stderr.String(); s != "before\n" {
		t.Errorf("the terminal got %q", s)
	}
	if why := l.Why(); why != "Timeout, server workbox not responding." {
		t.Errorf("why = %q", why)
	}
}

func TestFailuresSayWhatToDo(t *testing.T) {
	for name, tt := range map[string]struct{ does, says string }{
		"cannot connect": {`echo "Permission denied (publickey)." >&2; exit 255`, "ssh could not connect to workbox"},
		"not installed":  {`echo; echo "floe-bridge: missing"; exit 127`, "floe is not installed on workbox"},
		"too old":        {`echo 'floe: unknown command "bridge"; floe help lists them' >&2; exit 2`, "too old"},
		"no server":      {`echo; echo "floe-bridge: failed no shell found"; exit 1`, "floe on workbox: no shell found"},
		"noise":          {`yes`, "prints too much"},
		"something else": {`exit 3`, "exit status 3"},
	} {
		t.Run(name, func(t *testing.T) {
			fakeSSH(t, tt.does)
			_, err := Dial(context.Background(), "workbox", io.Discard)
			if err == nil || !strings.Contains(err.Error(), tt.says) {
				t.Errorf("%v, want it to say %q", err, tt.says)
			}
		})
	}
	t.Run("no ssh", func(t *testing.T) {
		t.Setenv("PATH", t.TempDir())
		if _, err := Dial(context.Background(), "workbox", io.Discard); err == nil || !strings.Contains(err.Error(), "install OpenSSH") {
			t.Errorf("err = %v", err)
		}
	})
}

func TestAHostIsNeverAnOption(t *testing.T) {
	ran := filepath.Join(t.TempDir(), "ran")
	fakeSSH(t, `touch `+ran)
	for _, host := range []string{"", "-oProxyCommand=touch /tmp/x", "-V", "a b", "a\nb", "a\x1b[2J"} {
		if _, err := Dial(context.Background(), host, io.Discard); err == nil {
			t.Errorf("%q was taken for a machine", host)
		}
	}
	if _, err := os.Stat(ran); err == nil {
		t.Error("ssh ran")
	}
}

func TestGivingUpTakesSSHAlong(t *testing.T) {
	started := filepath.Join(t.TempDir(), "started")
	fakeSSH(t, `touch `+started+`; exec sleep 60`)
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		for {
			if _, err := os.Stat(started); err == nil {
				cancel()
				return
			}
			time.Sleep(time.Millisecond)
		}
	}()
	began := time.Now()
	if _, err := Dial(ctx, "workbox", io.Discard); !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v", err)
	}
	if took := time.Since(began); took > 20*time.Second {
		t.Errorf("took %v", took)
	}
}

// One that keeps stderr open is what ControlPersist leaves behind.
func TestClosingWaitsForNoOneButSSH(t *testing.T) {
	for name, does := range map[string]string{
		"deaf":                `echo 'floe-bridge: ready v1'; trap '' TERM; while :; do sleep 0.1; done`,
		"leaves one behind":   `echo 'floe-bridge: ready v1'; sleep 5 & exec cat`,
		"ends before we do":   `echo 'floe-bridge: ready v1'; exit 0`,
		"never reads a thing": `echo 'floe-bridge: ready v1'; exec sleep 30`,
	} {
		t.Run(name, func(t *testing.T) {
			fakeSSH(t, does)
			l, err := Dial(context.Background(), "workbox", io.Discard)
			if err != nil {
				t.Fatal(err)
			}
			wrote := make(chan struct{})
			go func() { // more than a pipe holds
				_, _ = l.Write(make([]byte, 1<<20))
				close(wrote)
			}()
			began := time.Now()
			_ = l.Close()
			<-wrote
			ended(t, l)
			if took := time.Since(began); took > 10*time.Second {
				t.Errorf("took %v", took)
			}
		})
	}
}

// elsewhere has the script look below root for what it would take from this
// machine.
func elsewhere(t *testing.T, root string) string {
	t.Helper()
	out := make([]string, len(places))
	for i, p := range places {
		if out[i] = p; strings.HasPrefix(p, "/") {
			out[i] = root + p
		}
	}
	return findAndServe(out, "bridge")
}

// told reads the facts of what a script printed, and returns the rest.
func told(t *testing.T, out string) (Far, string) {
	t.Helper()
	var l Link
	var rest strings.Builder
	for line := range strings.Lines(out) {
		if word, ok := strings.CutPrefix(line, mark); !ok || !l.far.learn(strings.TrimSuffix(word, "\n")) {
			rest.WriteString(line)
		}
	}
	return l.far, strings.TrimPrefix(rest.String(), "\n")
}

// Whatever shell a user has there runs the command, and may not be like sh.
func TestFloeIsFoundFromAnyLoginShell(t *testing.T) {
	for _, name := range []string{"sh", "bash", "zsh", "dash", "ksh", "csh", "tcsh", "fish"} {
		shell, err := exec.LookPath(name)
		if err != nil {
			t.Logf("no %s here", name)
			continue
		}
		run := func(root, home string) string {
			cmd := exec.Command(shell, "-c", elsewhere(t, root))
			// Startup files must not put this machine's floe on the PATH.
			cmd.Env = []string{"HOME=" + home, "ZDOTDIR=" + home, "PATH=" + root + "/path:/usr/bin:/bin", `SCRIPT=echo "found $1"`}
			if name == "zsh" {
				cmd.Args = []string{shell, "-f", "-c", cmd.Args[2]}
			}
			out, _ := cmd.CombinedOutput()
			return string(out)
		}
		for _, at := range []string{"path/floe", "usr/local/bin/floe", "opt/homebrew/bin/floe", "home/linuxbrew/.linuxbrew/bin/floe", "me and you/.local/bin/floe"} {
			root := t.TempDir()
			putScript(t, filepath.Join(root, at))
			got := run(root, filepath.Join(root, "me and you"))
			far, rest := told(t, got)
			if rest != "found bridge\n" {
				t.Errorf("%s, floe in %s: %q", name, at, got)
			}
			if want := (Floe{Path: filepath.Join(root, at), Own: strings.Contains(at, ".local"), Link: script, Release: "found version"}); len(far.Floes) != 1 || far.Floes[0] != want {
				t.Errorf("%s, floe in %s: told of %+v", name, at, far.Floes)
			}
			if far.System == "" || far.Processor == "" {
				t.Errorf("%s: told of %+v", name, far)
			}
		}
		if got := run(t.TempDir(), t.TempDir()); !strings.HasSuffix(got, "\n"+mark+missing+"\n") {
			t.Errorf("%s, no floe: %q", name, got)
		}
	}
}

func TestServeConnectsUntilEitherSideIsDone(t *testing.T) {
	server, conn := net.Pipe()
	in, input := io.Pipe()
	output, out := io.Pipe()
	served := make(chan error, 1)
	go func() { served <- Serve(in, out, "v1", func() (net.Conn, error) { return conn, nil }); _ = out.Close() }()
	said := make([]byte, len("\nfloe-bridge: ready v1\n"))
	if _, err := io.ReadFull(output, said); err != nil || string(said) != "\nfloe-bridge: ready v1\n" {
		t.Fatalf("said %q, %v", said, err)
	}
	go func() { _, _ = input.Write([]byte("ping")); _ = input.Close() }()
	if got, err := io.ReadAll(server); err != nil || string(got) != "ping" {
		t.Fatalf("the server got %q, %v", got, err)
	}
	if err := <-served; err != nil {
		t.Fatal(err)
	}
}

// The last thing a server says is that it ended, and not that the connection was lost.
func TestServePassesOnWhatAServerSaidBeforeItWasGone(t *testing.T) {
	// A real socket still has what was written to it before it was closed.
	dir, err := os.MkdirTemp("", "floe") // short, as the path of a socket has to be
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	l, err := net.Listen("unix", filepath.Join(dir, "s"))
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	in, input := io.Pipe()
	output, out := io.Pipe()
	served := make(chan error, 1)
	go func() {
		served <- Serve(in, out, "v1", func() (net.Conn, error) { return net.Dial("unix", l.Addr().String()) })
		_ = out.Close()
	}()
	server, err := l.Accept()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := server.Write([]byte("ended")); err != nil {
		t.Fatal(err)
	}
	_ = server.Close()
	if _, err := io.ReadFull(output, make([]byte, len("\nfloe-bridge: ready v1\n"))); err != nil {
		t.Fatal(err)
	}

	if _, err := input.Write([]byte("ping")); err != nil {
		t.Fatal(err)
	}
	select {
	case <-served:
		t.Fatal("it was done before the last words were passed on")
	case <-time.After(100 * time.Millisecond):
	}
	if got, err := io.ReadAll(output); err != nil || string(got) != "ended" {
		t.Fatalf("got %q, %v", got, err)
	}
}

func TestAQuietLinkHasNoTerminalAndSaysSoToSSH(t *testing.T) {
	fakeSSH(t, `case "$*" in *BatchMode=yes*LogLevel=INFO*) ;; *) exit 9 ;; esac
[ "$SSH_ASKPASS_REQUIRE" = never ] || exit 8
if (: </dev/tty) 2>/dev/null; then exit 7; fi
echo 'floe-bridge: ready v1'; exec cat`)
	l, err := DialQuietly(context.Background(), "workbox")
	if err != nil {
		t.Fatal(err)
	}
	_ = l.Close()
	ended(t, l)
}

// The words are those of OpenSSH 10.2.
func TestWhyAQuietLinkFailed(t *testing.T) {
	for name, c := range map[string]struct {
		does  string
		cause Cause
		said  string
	}{
		"password": {`echo "me@box: Permission denied (publickey,password)." >&2; exit 255`, NeedsLogin, "me@box: Permission denied (publickey,password)."},
		"unknown host": {`echo "No ED25519 host key is known for box." >&2; echo "Host key verification failed." >&2; exit 255`,
			NeedsLogin, "Host key verification failed."},
		"unknown jump host": {`echo "Host key verification failed." >&2; echo "Connection closed by UNKNOWN port 65535" >&2; exit 255`,
			NeedsLogin, "Host key verification failed."},
		"changed host": {`echo "@ WARNING: REMOTE HOST IDENTIFICATION HAS CHANGED! @" >&2; echo "Host key verification failed." >&2; exit 255`,
			Unreachable, `its host key is not the one ssh knows; "ssh box" says more`},
		"refused":   {`echo "ssh: connect to host box port 22: Connection refused" >&2; exit 255`, Unreachable, "ssh: connect to host box port 22: Connection refused"},
		"no floe":   {`echo; echo "floe-bridge: missing"; exit 127`, NoFloe, ""},
		"old floe":  {`echo 'floe: unknown command "bridge"' >&2; exit 2`, OldFloe, ""},
		"no server": {`echo "floe-bridge: failed the disk is full"; exit 1`, FloeFailed, "the disk is full"},
		// What the far shell prints is not ssh's.
		"exits": {`echo "Permission denied (by me)" >&2; exit 3`, Unreachable, "ssh ended with exit status 3: Permission denied (by me)"},
	} {
		fakeSSH(t, c.does)
		_, err := DialQuietly(context.Background(), "box")
		var e *Error
		if !errors.As(err, &e) || e.Cause != c.cause || e.Said != c.said {
			t.Errorf("%s: %+v, want cause %d, said %q", name, err, c.cause, c.said)
			if e != nil {
				t.Logf("cause %d, said %q", e.Cause, e.Said)
			}
		}
	}
}

// Closing would wait for an ssh that still has something to send.
func TestADroppedLinkIsGoneAtOnce(t *testing.T) {
	fakeSSH(t, `echo 'floe-bridge: ready v1'; exec sleep 30`)
	l, err := DialQuietly(context.Background(), "workbox")
	if err != nil {
		t.Fatal(err)
	}
	before := time.Now()
	l.Drop()
	if took := time.Since(before); took >= exitGrace {
		t.Errorf("took %v", took)
	}
	_ = l.Close()
	ended(t, l)
}
