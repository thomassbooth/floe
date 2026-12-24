// Package ssh reaches the floe server of another machine through the user's own
// ssh, so their configuration, keys and jump hosts apply. Dial runs ssh here,
// and Serve is what it starts at the other end.
package ssh

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"time"
	"unicode"
)

// places are where floe may be when it is not on the PATH, which is often short
// for a command that ssh runs: those of install.sh, Homebrew and go install.
var places = []string{
	"/usr/local/bin/floe",
	`"$HOME/.local/bin/floe"`,
	"/opt/homebrew/bin/floe",
	"/home/linuxbrew/.linuxbrew/bin/floe",
	`"$HOME/go/bin/floe"`,
}

// findAndServe is for whatever login shell the user has there, which may not be
// like sh. All that such a shell has to know is how to quote, and there is no
// single quote or backslash within these, about which some differ.
func findAndServe(places []string) string {
	return `sh -c 'for f in "$(command -v floe)" ` + strings.Join(places, " ") +
		`; do [ -x "$f" ] && [ ! -d "$f" ] && exec "$f" bridge; done; echo; echo "` + mark + missing + `"; exit 127'`
}

func arguments(host string, quiet bool) []string {
	args := []string{
		"-T", // a terminal there would garble what is not text
		"-C",
	}
	if quiet {
		// Whatever the user's level is, this one says why it failed.
		args = append(args, "-o", "BatchMode=yes", "-o", "LogLevel=INFO")
	}
	return append(args,
		// One in the user's configuration would keep ours from running.
		"-o", "RemoteCommand=none",
		"-o", "ServerAliveInterval=15",
		"-o", "ServerAliveCountMax=3",
		"--", host, findAndServe(places),
	)
}

// CheckHost refuses what cannot be a machine for ssh.
func CheckHost(host string) error {
	switch {
	case host == "":
		return errors.New("name a machine to connect to, as you would for ssh")
	case strings.HasPrefix(host, "-"):
		return fmt.Errorf("%q is not a machine: it starts with a dash, like an option", host)
	case strings.ContainsFunc(host, func(r rune) bool { return unicode.IsSpace(r) || !unicode.IsPrint(r) }):
		return fmt.Errorf("%q is not a machine: it has spaces or control characters in it", host)
	}
	return nil
}

// Dial connects to the floe server on host, which is anything ssh takes, and
// starts one if there is none. Meanwhile ssh may ask for a password on the
// terminal, and what it has to say goes to stderr. After that nothing does, as
// the screen is then someone else's. A failure of ssh or of the other end is an
// *Error.
func Dial(ctx context.Context, host string, stderr io.Writer) (*Link, error) {
	return dial(ctx, host, false, stderr, func(cmd *exec.Cmd) (func(), error) { return func() {}, cmd.Start() })
}

// DialQuietly is Dial with nothing on the terminal, for while the UI has it.
// Where ssh would have to ask something, it fails with NeedsLogin.
func DialQuietly(ctx context.Context, host string) (*Link, error) {
	return dial(ctx, host, true, nil, func(cmd *exec.Cmd) (func(), error) {
		// Apart from the terminal, no program that ssh runs, such as one to
		// reach a jump host, can ask there either, and a ctrl+c pressed while
		// another ssh asks something does not end this one.
		cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
		cmd.Env = append(os.Environ(), "SSH_ASKPASS_REQUIRE=never")
		return func() {}, cmd.Start()
	})
}

// DialAlone is Dial for a floe that goes on if the user gives up: until it
// returns, ssh alone gets what ctrl+c and the like send.
func DialAlone(ctx context.Context, host string, stderr io.Writer) (*Link, error) {
	return dial(ctx, host, false, stderr, startInFront)
}

// dial has run start ssh. What run returns is called once ssh is done with the
// terminal.
func dial(ctx context.Context, host string, quiet bool, stderr io.Writer, run func(*exec.Cmd) (func(), error)) (*Link, error) {
	if err := CheckHost(host); err != nil {
		return nil, err
	}
	path, err := exec.LookPath("ssh")
	if err != nil {
		return nil, fmt.Errorf("connecting to %s takes ssh, which is not on your PATH; install OpenSSH and try again", host)
	}
	l, done, err := start(exec.Command(path, arguments(host, quiet)...), stderr, run)
	if err != nil {
		return nil, fmt.Errorf("run ssh: %w", err)
	}
	defer done()
	stop := context.AfterFunc(ctx, l.kill)
	word, err := awaitBridge(l.out)
	if !stop() {
		_ = l.Close()
		return nil, fmt.Errorf("connecting to %s: %w", host, ctx.Err())
	}
	if release, ok := strings.CutPrefix(word, ready); ok {
		l.release = clean(release)
		l.said.hush()
		return l, nil
	}
	// It ends by itself now, and how tells why.
	l.waitExit(exitGrace)
	_ = l.Close()
	return nil, l.failure(host, word, err)
}

// The other end says mark on a line of its own, and then how it went. What
// comes before that is from the shell there and its startup files.
const (
	mark    = "floe-bridge: "
	ready   = "ready "
	missing = "missing"
	failed  = "failed "
)

// maxNoise is how much may come before the mark.
const maxNoise = 64 << 10

var errNoise = errors.New("too much came before floe did")

func awaitBridge(r *bufio.Reader) (word string, err error) {
	var line []byte
	for range maxNoise {
		b, err := r.ReadByte()
		if err != nil {
			return "", err
		}
		if b != '\n' {
			line = append(line, b)
			continue
		}
		if word, ok := strings.CutPrefix(string(line), mark); ok {
			return word, nil
		}
		line = line[:0]
	}
	return "", errNoise
}

// exitGrace is how long ssh gets to end by itself, or when told to.
const exitGrace = time.Second

// clean makes what another machine says fit to print on one line.
func clean(s string) string {
	const most = 300
	s = strings.Map(func(r rune) rune {
		if !unicode.IsPrint(r) {
			return ' '
		}
		return r
	}, strings.ToValidUTF8(s, "?"))
	s = strings.TrimSpace(s)
	if r := []rune(s); len(r) > most {
		s = string(r[:most]) + "..."
	}
	return s
}

// start gives ssh pipes of its own rather than have exec copy: exec waits for
// each to be closed, and an ssh that the user has stay in the background for
// later connections holds on to stderr.
func start(cmd *exec.Cmd, stderr io.Writer, run func(*exec.Cmd) (func(), error)) (l *Link, done func(), err error) {
	var pipes [6]*os.File
	closeAll := func(files ...*os.File) {
		for _, f := range files {
			if f != nil {
				_ = f.Close()
			}
		}
	}
	for i := 0; i < len(pipes); i += 2 {
		r, w, err := os.Pipe()
		if err != nil {
			closeAll(pipes[:]...)
			return nil, nil, err
		}
		pipes[i], pipes[i+1] = r, w
	}
	inR, inW, outR, outW, errR, errW := pipes[0], pipes[1], pipes[2], pipes[3], pipes[4], pipes[5]
	cmd.Stdin, cmd.Stdout, cmd.Stderr = inR, outW, errW
	done, err = run(cmd)
	closeAll(inR, outW, errW)
	if err != nil {
		closeAll(inW, outR, errR)
		return nil, nil, err
	}
	l = &Link{
		cmd: cmd, in: inW, outFile: outR, out: bufio.NewReader(outR),
		said: &speech{to: stderr}, exited: make(chan struct{}), heard: make(chan struct{}),
	}
	go func() {
		defer close(l.heard)
		defer errR.Close()
		_, _ = io.Copy(l.said, errR)
	}()
	go func() {
		_ = cmd.Wait()
		// What it left in the pipes can still be read, but no one who
		// inherited them is waited for.
		end := time.Now().Add(exitGrace / 4)
		_ = outR.SetReadDeadline(end)
		_ = errR.SetReadDeadline(end)
		close(l.exited)
	}()
	return l, done, nil
}
