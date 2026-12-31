package terminal

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"math/rand/v2"
	"os/exec"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/thomassbooth/floe/internal/adapter/process"
	"github.com/thomassbooth/floe/internal/agentscreen"
)

// A report of how to resume is read as it was signed, and with any one byte
// changed, not at all.
func TestPropertyOnlyASignedResumeReportIsRead(t *testing.T) {
	t.Parallel()
	now := time.Unix(1795543200, 0)
	alphabet := []string{"a", "", " ", ":", "=", ",", ";", "é", "\n", "mac=", "clear=1"}
	for seed := range uint64(150) {
		r := rand.New(rand.NewPCG(seed, 6))
		token := newResumeToken()
		argv := make([]string, 1+r.IntN(4))
		var encoded []string
		for i := range argv {
			for range r.IntN(4) {
				argv[i] += alphabet[r.IntN(len(alphabet))]
			}
			encoded = append(encoded, base64.StdEncoding.EncodeToString([]byte(argv[i])))
		}
		pid := 1 + r.IntN(99999)
		at := now.Unix() + int64(r.IntN(121)) - 60
		body := fmt.Sprintf("pid=%d:time=%d:argv=%s", pid, at, strings.Join(encoded, ","))
		sum := sha256.Sum256([]byte(body + ":" + token))
		report := []byte(body + ":mac=" + hex.EncodeToString(sum[:]))

		got, ok := readResume(report, token, now)
		if !ok || got.pid != pid || !slices.Equal(got.argv, argv) {
			t.Fatalf("seed %d: %q is read as %+v, %v, want %d and %q", seed, report, got, ok, pid, argv)
		}
		for i := range report {
			changed := slices.Clone(report)
			changed[i] ^= 1
			if got, ok := readResume(changed, token, now); ok {
				t.Fatalf("seed %d: %q, changed at %d, is read as %+v", seed, changed, i, got)
			}
		}
	}
}

// The arguments and environment that macOS lists for a process are read back
// whole, also empty ones, and a list that was cut short is read as none.
func TestPropertyProcessArgumentsAreReadBack(t *testing.T) {
	t.Parallel()
	words := []string{"", "a", "--flag=x y", "é", "FLOE_AGENT=no", "\n"}
	for seed := range uint64(2000) {
		r := rand.New(rand.NewPCG(seed, 7))
		args := []string{"name"}
		for range r.IntN(5) {
			args = append(args, words[r.IntN(len(words))])
		}
		raw := binary.NativeEndian.AppendUint32(nil, uint32(len(args)))
		raw = append(raw, "/bin/name"+strings.Repeat("\x00", 1+r.IntN(8))...)
		raw = append(raw, strings.Join(args, "\x00")+"\x00"...)
		end := len(raw)
		raw = append(raw, "HOME=/x\x00FLOE_AGENT=mine\x00\x00"...)

		got, ok := parseProcArgs(raw)
		if !ok || got.Exe != "/bin/name" || !slices.Equal(got.Args, args) || got.Agent != "mine" {
			t.Fatalf("seed %d: %q is read as %+v, %v", seed, raw, got, ok)
		}
		if got, ok := parseProcArgs(raw[:r.IntN(end)]); ok {
			t.Fatalf("seed %d: with the arguments cut short it is read as %+v", seed, got)
		}
	}
}

// Floe reads a process's arguments in two places, and both say what it was
// started with.
func TestPropertyBothReadersOfArgumentsAgree(t *testing.T) {
	t.Parallel()
	args := []string{"/bin/sh", "-c", "read line; exit 0", "", "é ✳", "", "a\nb", "--x=y z", ""}
	cmd := exec.Command(args[0], args[1:]...)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = stdin.Close()
		_ = cmd.Wait()
	})
	// macOS refuses now and then in the first moments of a process, also after it answered.
	answered := func(read func() bool) {
		for end := time.Now().Add(10 * time.Second); !read() && time.Now().Before(end); {
			time.Sleep(time.Millisecond)
		}
	}
	var got []string
	answered(func() bool { got = process.Args(cmd.Process.Pid); return got != nil })
	if !slices.Equal(got, args) {
		t.Errorf("process.Args says %q, want %q", got, args)
	}
	var program agentscreen.Program
	var ok bool
	answered(func() bool { program, ok = processArgs(cmd.Process.Pid); return ok })
	if !ok || !slices.Equal(program.Args, args) {
		t.Errorf("processArgs says %q, %v, want %q", program.Args, ok, args)
	}
}
