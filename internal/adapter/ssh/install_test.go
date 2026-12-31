package ssh

import (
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

// parcel is a floe that is a script. As a bridge it says which it is, and with
// what words it was started, and then repeats what it reads.
func parcel(release string) Parcel {
	text := `#!/bin/sh
case "$1" in
version) echo "floe ` + release + `" ;;
bridge) echo; echo "floe-bridge: ready ` + release + `"; echo "as $*"; exec cat ;;
esac
`
	return Parcel{Release: release, Binary: []byte(text + strings.Repeat("# padding\n", 50_000))}
}

// far has a fake ssh run what it is given in shell, as sshd does, with a home of
// its own. before runs ahead of that.
func far(t *testing.T, shell, before string) (home string) {
	t.Helper()
	home = filepath.Join(t.TempDir(), "me and you")
	if err := os.Mkdir(home, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("FAR_HOME", home)
	t.Setenv("FAR_SHELL", shell)
	fakeSSH(t, `for c in "$@"; do :; done; cd "$FAR_HOME"; `+before+`
exec env -i HOME="$FAR_HOME" ZDOTDIR="$FAR_HOME" PATH=/usr/bin:/bin "$FAR_SHELL" -c "exec $c"`) // without exec, dash stays in between, and only it is killed
	return home
}

func install(t *testing.T, p Parcel) (*Link, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	return Install(ctx, "workbox", p, false, io.Discard, func(int) {})
}

// has checks what floe there is, "" for none, and that nothing else is.
func has(t *testing.T, home, release string) {
	t.Helper()
	dir := filepath.Join(home, ".local", "bin")
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if e.Name() != "floe" {
			t.Errorf("%s is left there", e.Name())
		}
	}
	raw, err := os.ReadFile(filepath.Join(dir, "floe"))
	if release == "" {
		if err == nil {
			t.Error("floe is there")
		}
		return
	}
	if err != nil || !strings.Contains(string(raw), `echo "floe `+release+`"`) {
		t.Errorf("floe %s is not there: %v", release, err)
		return
	}
	if info, _ := os.Stat(filepath.Join(dir, "floe")); info.Mode().Perm() != 0o755 {
		t.Errorf("its mode is %v", info.Mode())
	}
}

func TestFloeIsPutThereAndStartedFromAnyLoginShell(t *testing.T) {
	for _, name := range []string{"sh", "bash", "zsh", "dash", "ksh", "csh", "tcsh", "fish", "busybox"} {
		shell, err := exec.LookPath(name)
		if err != nil {
			t.Logf("no %s here", name)
			continue
		}
		t.Run(name, func(t *testing.T) {
			if name == "busybox" {
				dir := t.TempDir() // it goes by the name it is called
				if err := os.Symlink(shell, filepath.Join(dir, "sh")); err != nil {
					t.Fatal(err)
				}
				shell = filepath.Join(dir, "sh")
			}
			home := far(t, shell, `echo "Welcome!"; echo "floe-bridge is no mark"; printf "no newline";`)
			releases := []string{"v1.0.0"}
			if name == "sh" { // an update asks nothing more of the shell
				releases = append(releases, "v1.1.0")
			}
			for _, release := range releases {
				p := parcel(release)
				if release == "v1.1.0" {
					p.Over, p.Replace, p.Programs = "v1.0.0", true, 3
				}
				l, err := install(t, p)
				if err != nil {
					t.Fatal(err)
				}
				if l.Release() != release {
					t.Errorf("it says it is %q", l.Release())
				}
				want := "as " + serveWords(p.Replace, p.Programs) + "\nhello\n"
				_, _ = l.Write([]byte("hello\n"))
				got := make([]byte, len(want))
				if _, err := io.ReadFull(l, got); err != nil || string(got) != want {
					t.Errorf("read %q, %v; want %q", got, err, want)
				}
				_ = l.Close()
				ended(t, l)
				has(t, home, release)
			}
		})
	}
}

func TestAFailedInstallLeavesWhatWasThere(t *testing.T) {
	bin := func(home string) string { return filepath.Join(home, ".local", "bin") }
	for name, tt := range map[string]struct {
		parcel  Parcel
		prepare func(t *testing.T, home string)
		says    string
	}{
		"read-only": {parcel("v1.1.0"), func(t *testing.T, home string) {
			if err := os.Chmod(bin(home), 0o555); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = os.Chmod(bin(home), 0o755) })
		}, "nothing can be written to ~/.local/bin there"},
		"does not run": {Parcel{Release: "v1.1.0", Binary: []byte("\x7fELF is not for this machine")}, nil, "does not run there as floe v1.1.0"},
		"another one":  {Parcel{Release: "v1.1.0", Binary: parcel("v1.2.0").Binary}, nil, "does not run there as floe v1.1.0: floe v1.2.0"},
		"says escapes": {Parcel{Release: "v1.1.0", Binary: []byte("#!/bin/sh\nprintf '\\033[2Jgotcha'\n")}, nil, "floe v1.1.0:  [2Jgotcha"},
	} {
		t.Run(name, func(t *testing.T) {
			home := far(t, "/bin/sh", "")
			l, err := install(t, parcel("v1.0.0"))
			if err != nil {
				t.Fatal(err)
			}
			_ = l.Close()
			if tt.prepare != nil {
				tt.prepare(t, home)
			}
			tt.parcel.Over = "v1.0.0"
			_, err = install(t, tt.parcel)
			var e *InstallError
			if !errors.As(err, &e) || e.Placed || e.Unsure || !strings.Contains(err.Error(), tt.says) || strings.Contains(err.Error(), "\x1b") {
				t.Errorf("%+v, want it to say %q", err, tt.says)
			}
			has(t, home, "v1.0.0")
		})
	}
	t.Run("a link", func(t *testing.T) {
		home := far(t, "/bin/sh", "")
		elsewhere := filepath.Join(t.TempDir(), "floe")
		if err := errors.Join(os.WriteFile(elsewhere, []byte("mine"), 0o755), os.MkdirAll(bin(home), 0o755), os.Symlink(elsewhere, filepath.Join(bin(home), "floe"))); err != nil {
			t.Fatal(err)
		}
		if _, err := install(t, parcel("v1.0.0")); err == nil || !strings.Contains(err.Error(), "is a link there") {
			t.Errorf("err = %v", err)
		}
		if raw, _ := os.ReadFile(elsewhere); string(raw) != "mine" {
			t.Error("it wrote through the link")
		}
	})
	t.Run("no home to write to", func(t *testing.T) {
		home := far(t, "/bin/sh", "")
		if err := os.WriteFile(filepath.Join(home, ".local"), nil, 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := install(t, parcel("v1.0.0")); err == nil || !strings.Contains(err.Error(), "cannot be made there") {
			t.Errorf("err = %v", err)
		}
	})
}

// A full disk takes part of a file and then nothing.
func TestATruncatedFloeIsNotPutThere(t *testing.T) {
	for name, before := range map[string]string{
		// ulimit counts blocks of 512 bytes, and its signal is ignored as for a full disk.
		"full disk": `trap "" XFSZ; ulimit -f 100;`,
		// What ssh sends ends early, while the shell there lives on.
		"cut off": `exec 3<&0; head -c 100000 <&3 |`,
	} {
		t.Run(name, func(t *testing.T) {
			home := far(t, "/bin/sh", "")
			l, err := install(t, parcel("v1.0.0"))
			if err != nil {
				t.Fatal(err)
			}
			_ = l.Close()
			t.Setenv("SCRIPT", strings.Replace(os.Getenv("SCRIPT"), "exec env", before+" env", 1))
			p := parcel("v1.1.0")
			p.Over = "v1.0.0"
			_, err = install(t, p)
			var e *InstallError
			if !errors.As(err, &e) || e.Placed || !strings.Contains(err.Error(), "bytes could be written") {
				t.Errorf("err = %v", err)
			}
			has(t, home, "v1.0.0")
		})
	}
}

func TestAnInstallReplacesOnlyWhatItWasFor(t *testing.T) {
	for name, tt := range map[string]struct {
		over, there string
		// meanwhile has it come there only while this one is sent.
		meanwhile, put bool
	}{
		"as it was":                {over: "v1.0.0", there: "v1.0.0", put: true},
		"a newer one":              {over: "v1.0.0", there: "v1.2.0"},
		"a newer one meanwhile":    {over: "v1.0.0", there: "v1.2.0", meanwhile: true},
		"one where there was none": {there: "v1.2.0", meanwhile: true},
		"this very one meanwhile":  {over: "v1.0.0", there: "v1.1.0", meanwhile: true, put: true},
	} {
		t.Run(name, func(t *testing.T) {
			home := far(t, "/bin/sh", "")
			path := filepath.Join(home, ".local", "bin", "floe")
			has := func(release string) {
				t.Helper()
				// By another name first, as one that is written cannot be run.
				if err := errors.Join(os.MkdirAll(filepath.Dir(path), 0o755), os.WriteFile(path+"-next", parcel(release).Binary, 0o755), os.Rename(path+"-next", path)); err != nil {
					t.Error(err)
				}
			}
			if tt.over != "" {
				has(tt.over)
			}
			if !tt.meanwhile {
				has(tt.there)
			}
			p := parcel("v1.1.0")
			p.Over = tt.over
			sent := false
			ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
			defer cancel()
			l, err := Install(ctx, "workbox", p, false, io.Discard, func(int) {
				if !sent && tt.meanwhile {
					has(tt.there)
				}
				sent = true
			})
			if tt.put {
				if err != nil {
					t.Fatal(err)
				}
				_ = l.Close()
				return
			}
			var failed *InstallError
			var said *Error
			if !errors.As(err, &failed) || failed.Placed || failed.Unsure || !errors.As(err, &said) || said.Cause != FloeChanged {
				t.Fatalf("err = %+v", err)
			}
			if sent != tt.meanwhile {
				t.Errorf("sent = %v", sent)
			}
			// There can be others, on the machine that the tests run on.
			if f := said.Far.Floes; len(f) == 0 || !f[0].Own || f[0].Release != tt.there || said.Far.System == "" {
				t.Errorf("it says that there is %+v", said.Far)
			}
			if raw, _ := os.ReadFile(path); string(raw) != string(parcel(tt.there).Binary) {
				t.Error("it was replaced")
			}
			if entries, _ := os.ReadDir(filepath.Dir(path)); len(entries) != 1 {
				t.Errorf("%v are left there", entries)
			}
		})
	}
}

func TestAServerIsReplacedOnlyByTheFloeItWasAgreedFor(t *testing.T) {
	for there, runs := range map[string]bool{"v1.1.0": true, "v1.2.0": false, "": false} {
		t.Run(there, func(t *testing.T) {
			home := far(t, "/bin/sh", "")
			path := filepath.Join(home, ".local", "bin", "floe")
			if there != "" {
				if err := errors.Join(os.MkdirAll(filepath.Dir(path), 0o755), os.WriteFile(path, parcel(there).Binary, 0o755)); err != nil {
					t.Fatal(err)
				}
			}
			l, err := Replace(context.Background(), "workbox", "v1.1.0", 2, false, io.Discard)
			if runs {
				if err != nil {
					t.Fatal(err)
				}
				_ = l.Close()
				return
			}
			var said *Error
			if !errors.As(err, &said) || said.Cause != FloeChanged {
				t.Errorf("err = %+v", err)
			} else if f := said.Far.Floes; there != "" && (len(f) == 0 || f[0].Release != there) {
				t.Errorf("it says that there is %+v", f)
			}
		})
	}
}

func TestBridgeHearsHowManyProgramsMayStop(t *testing.T) {
	for words, want := range map[string]struct {
		replace  bool
		programs int
	}{
		"bridge": {}, "bridge replace": {true, AnyNumber}, "bridge replace 0": {true, 0}, "bridge replace 12": {true, 12},
	} {
		if got := serveWords(want.replace, want.programs); got != words {
			t.Errorf("%v is sent as %q, want %q", want, got, words)
		}
		replace, programs, err := Replaces(strings.Fields(words)[1:])
		if replace != want.replace || programs != want.programs || err != nil {
			t.Errorf("%q is read as %v, %d, %v", words, replace, programs, err)
		}
	}
	for _, bad := range []string{"-1", "many", ""} {
		if _, _, err := Replaces([]string{replaceWord, bad}); err == nil {
			t.Errorf("%q programs may stop", bad)
		}
	}
}

func TestAServerThatIsKeptSaysWhatItRuns(t *testing.T) {
	for _, want := range []KeptError{{"v1.0.0", 3, true}, {"v1.0.0", 0, false}} {
		var out strings.Builder
		_ = Serve(strings.NewReader(""), &out, "v1.1.0", func() (net.Conn, error) { return nil, &want })
		fakeSSH(t, "echo '"+strings.TrimSpace(out.String())+"'; exit 1")
		_, err := Replace(context.Background(), "workbox", "v1.1.0", 2, false, io.Discard)
		var said *Error
		if !errors.As(err, &said) || said.Cause != ServerKept || *said.Kept != want {
			t.Errorf("%+v, want %+v", err, want)
		}
	}
}

func TestGivingUpAnInstallLeavesWhatWasThere(t *testing.T) {
	home := far(t, "/bin/sh", "")
	l, err := install(t, parcel("v1.0.0"))
	if err != nil {
		t.Fatal(err)
	}
	_ = l.Close()
	// The shell there is not ssh, which is all that floe can end: it lives on and sees the
	// end of its input, however little of the file it has read by then.
	t.Setenv("SCRIPT", strings.Replace(os.Getenv("SCRIPT"), "exec env", "mkfifo in; env", 1)+" <in &\nexec cat >in")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	p := parcel("v1.1.0")
	p.Over = "v1.0.0"
	p.Binary = append(p.Binary, make([]byte, 64<<20)...)
	_, err = Install(ctx, "workbox", p, false, io.Discard, func(sent int) {
		if sent > 1<<20 {
			cancel()
		}
	})
	var e *InstallError
	if !errors.As(err, &e) || !errors.Is(err, context.Canceled) || e.Placed {
		t.Fatalf("err = %v", err)
	}
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		if entries, _ := os.ReadDir(filepath.Join(home, ".local", "bin")); len(entries) == 1 {
			break
		}
	}
	has(t, home, "v1.0.0")
}

func TestAnInstallThatEndsLateSaysHowFarItCame(t *testing.T) {
	for name, tt := range map[string]struct {
		does           string
		placed, unsure bool
	}{
		"before":     {`exit 255`, false, false},
		"sending":    {`echo "floe-bridge: send"; head -c 10 >/dev/null; exit 255`, false, false},
		"all sent":   {`echo "floe-bridge: send"; exec 3<&0; cat <&3 >/dev/null & sleep 0.5; exit 255`, false, true},
		"placed":     {`echo "floe-bridge: send"; cat >/dev/null & sleep 0.2; echo "floe-bridge: placed"; exit 255`, true, false},
		"no server":  {`echo "floe-bridge: send"; cat >/dev/null & sleep 0.2; echo "floe-bridge: placed"; echo "floe-bridge: failed it broke"; exit 1`, true, false},
		"it refused": {`echo "floe-bridge: send"; echo "floe-bridge: failed no room"; exit 1`, false, false},
	} {
		t.Run(name, func(t *testing.T) {
			fakeSSH(t, tt.does)
			_, err := install(t, parcel("v1.0.0"))
			var e *InstallError
			if !errors.As(err, &e) || e.Placed != tt.placed || e.Unsure != tt.unsure {
				t.Errorf("%+v", err)
			}
		})
	}
}

func TestAStrangeVersionNeverReachesAShell(t *testing.T) {
	ran := filepath.Join(t.TempDir(), "ran")
	fakeSSH(t, "touch "+ran)
	for _, release := range []string{"", "v1'; true '", "v1$(true)", "v1 2"} {
		if _, err := install(t, Parcel{Release: release}); err == nil {
			t.Errorf("%q went through", release)
		}
	}
	if _, err := os.Stat(ran); err == nil {
		t.Error("ssh ran")
	}
}

func TestWhatOtherMachinesSayCannotControlTheTerminal(t *testing.T) {
	if got := string(tame([]byte("a\x1b]0;x\x07\r\n\u009b2J é\xff"))); got != "a]0;x\r\n2J é?" {
		t.Errorf("got %q", got)
	}
}
