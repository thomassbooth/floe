package e2e

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// ownFloe is where floe puts itself there.
func (m *farMachine) ownFloe() string { return filepath.Join(m.root, "home/me/.local/bin/floe") }

// hasOwn has floe be in ~/.local/bin there, as if floe had put it there.
func (m *farMachine) hasOwn(floe string) {
	m.t.Helper()
	if err := os.MkdirAll(filepath.Dir(m.ownFloe()), 0o755); err != nil {
		m.t.Fatal(err)
	}
	if err := os.Link(floe, m.ownFloe()); err != nil {
		m.t.Fatal(err)
	}
}

// owns checks that ~/.local/bin there has the very floe, or nothing if it is "",
// and no other file.
func (m *farMachine) owns(floe string) {
	m.t.Helper()
	entries, _ := os.ReadDir(filepath.Dir(m.ownFloe()))
	for _, e := range entries {
		if e.Name() != "floe" {
			m.t.Errorf("%s is left there", e.Name())
		}
	}
	got, err := os.ReadFile(m.ownFloe())
	if floe == "" {
		if !errors.Is(err, os.ErrNotExist) {
			m.t.Errorf("a floe is there, %v", err)
		}
		return
	}
	want, _ := os.ReadFile(floe)
	if err != nil || !bytes.Equal(got, want) {
		m.t.Errorf("the floe there is not %s: %v", filepath.Base(floe), err)
	}
}

// gets waits for floe to have put itself there. macOS scans the new file when it
// first runs, which on a busy machine takes longer than anything on screen may.
func (m *farMachine) gets(floe string) {
	m.t.Helper()
	want, err := os.ReadFile(floe)
	if err != nil {
		m.t.Fatal(err)
	}
	for deadline := time.Now().Add(time.Minute); ; time.Sleep(50 * time.Millisecond) {
		if got, _ := os.ReadFile(m.ownFloe()); bytes.Equal(got, want) {
			break
		}
		if time.Now().After(deadline) {
			m.t.Fatalf("%s was not put there", filepath.Base(floe))
		}
	}
	if out, err := exec.Command(m.ownFloe(), "version").CombinedOutput(); err != nil {
		m.t.Fatalf("run it: %v: %s", err, out)
	}
}

// asks selects a machine in the list, which is open, and waits for a question.
func (tm *term) asks(name, question string) {
	tm.t.Helper()
	x, y := tm.find(" " + name + " ")
	tm.click(x+1, y)
	tm.waitFor(question)
	tm.waitFor("y yes   any other key no")
}

func TestFloeIsInstalledFromTheListAndOpened(t *testing.T) {
	t.Parallel()
	m := newFarMachine(t, "")
	m.write("before", "Welcome to workbox!\nno newline")
	floe := buildRelease(t, "v1.1.0")
	tm := m.openHere(options{w: 120, binary: floe})
	tm.says("here")
	tm.openList()
	tm.send("a")
	tm.waitFor("add machine")
	tm.send("workbox\r")
	tm.waitFor(" log in as  ")
	tm.send("\r")
	tm.waitFor(" machine name  workbox")
	tm.send("\r")
	// Adding it leads to the question.
	tm.waitFor("Install floe v1.1.0 on workbox?")
	tm.waitFor("It goes in ~/.local/bin. No admin rights needed.")
	t.Logf("asking:\n%s", tm.screen())
	tm.send("\r")
	tm.row("workbox", "no floe")
	tm.waitFor("enter installs it, after asking")
	t.Logf("after no:\n%s", tm.screen())
	m.owns("")

	tm.asks("workbox", "Install floe v1.1.0 on workbox?")
	tm.send("y")
	m.gets(floe)
	tm.waitBar("  workbox  1 ")
	tm.waitPrompts(1)
	tm.says("there")
	m.owns(floe)
	tm.choose(hereName())
	tm.waitFor("here-2")
}

func TestFloeIsUpdatedWithTheProgramsStopped(t *testing.T) {
	t.Parallel()
	m := newFarMachine(t, "")
	older, floe := buildRelease(t, "v1.0.0"), buildRelease(t, "v1.1.0")
	m.hasOwn(older)
	old := m.open(options{binary: older})
	old.waitPrompts(1)
	old.prefix("|")
	old.waitPrompts(2)
	old.typeLine("sleep 1000")
	old.waitFor(" 2 sleep ")
	old.prefix("d")
	old.waitExit()
	before := serverPID(t, m.run)

	tm := m.openHere(options{w: 120, binary: floe}, "workbox")
	tm.openList()
	tm.row("workbox", "other floe")
	tm.asks("workbox", "Update floe on workbox from v1.0.0 to v1.1.0?")
	tm.waitFor("This stops the program running in floe there.")
	tm.waitFor("Windows and layouts are kept.")
	t.Logf("asking:\n%s", tm.screen())
	tm.send("n")
	tm.row("workbox", "other floe")
	if serverPID(t, m.run) != before {
		t.Fatal("the server was replaced without a yes")
	}
	m.owns(older)

	tm.asks("workbox", "Update floe on workbox")
	tm.send("y")
	m.gets(floe)
	tm.waitBar("  workbox  1 ")
	tm.waitFor(" 1 sh ")
	tm.waitFor(" 2 sh ")
	m.owns(floe)
	if serverPID(t, m.run) == before {
		t.Error("the old server still runs")
	}
}

// One that was updated while its server ran needs no other file.
func TestAnUpdatedFloeWithAnOldServerIsRestarted(t *testing.T) {
	t.Parallel()
	older, floe := buildRelease(t, "v1.0.0"), buildRelease(t, "v1.1.0")
	m := newFarMachine(t, older)
	old := m.open(options{binary: older})
	old.waitPrompts(1)
	old.prefix("d")
	old.waitExit()
	before := serverPID(t, m.run)
	m.write("path", filepath.Dir(m.install(floe)))

	tm := m.openHere(options{w: 120, binary: floe}, "workbox")
	tm.openList()
	tm.row("workbox", "other floe")
	tm.asks("workbox", "Restart floe on workbox, to go from v1.0.0 to v1.1.0?")
	tm.waitFor("No programs are running in floe there.")
	t.Logf("asking:\n%s", tm.screen())
	tm.send("y")
	tm.waitBar("  workbox  1 ")
	tm.waitPrompts(1)
	m.owns("")
	if serverPID(t, m.run) == before {
		t.Error("the old server still runs")
	}
}

func TestAFloeThatIsNotOursIsLeftAlone(t *testing.T) {
	t.Parallel()
	older, newest := buildRelease(t, "v1.0.0"), buildRelease(t, "v1.2.0")
	m := newFarMachine(t, "")
	m.hasOwn(newest)
	brew := m.another("brewbox", "")
	cask := filepath.Join(brew.root, "opt/homebrew/Caskroom/floe/1.0.0")
	if err := errors.Join(os.MkdirAll(cask, 0o755), os.MkdirAll(filepath.Join(brew.root, "opt/homebrew/bin"), 0o755),
		os.Link(older, filepath.Join(cask, "floe")), os.Symlink(filepath.Join(cask, "floe"), filepath.Join(brew.root, "opt/homebrew/bin/floe"))); err != nil {
		t.Fatal(err)
	}
	tm := m.openHere(options{w: 120, binary: buildRelease(t, "v1.1.0")}, "workbox", "brewbox")
	tm.openList()
	tm.row("workbox", "other floe")
	tm.row("brewbox", "other floe")
	x, y := tm.find(" workbox ")
	tm.click(x+1, y)
	tm.waitFor("newer than this one, v1.1.0.")
	tm.waitFor("any key goes back")
	t.Logf("newer there:\n%s", tm.screen())
	tm.send("y")
	tm.row("workbox", "other floe")
	tm.waitFor("enter says what to do")

	x, y = tm.find(" brewbox ")
	tm.click(x+1, y)
	tm.waitFor("brew update && brew upgrade floe")
	t.Logf("from Homebrew:\n%s", tm.screen())
	tm.send("\x1b")
	tm.row("brewbox", "other floe")
	m.owns(newest)
	brew.owns("")
}

// releasePage builds a floe v1.1.0 that has serve for its releases on GitHub.
func releasePage(t *testing.T, serve http.HandlerFunc) (floe string) {
	t.Helper()
	server := httptest.NewServer(serve)
	t.Cleanup(server.Close)
	port := server.URL[strings.LastIndex(server.URL, ":")+1:]
	return buildFloe(t, "floe-v1.1.0-"+port, "-X main.version=v1.1.0 -X github.com/thomassbooth/floe/internal/adapter/release.downloads="+server.URL)
}

// otherPlatform has the machine say that it is one of Linux on amd64.
func (m *farMachine) otherPlatform() {
	m.t.Helper()
	bin := filepath.Join(m.root, "bin")
	writeProgram(m.t, filepath.Join(bin, "uname"), "case $1 in -s) echo Linux ;; -m) echo x86_64 ;; esac\n")
	m.write("path", bin)
}

func archiveOf(t *testing.T, floe string) []byte {
	t.Helper()
	raw, err := os.ReadFile(floe)
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	z, _ := gzip.NewWriterLevel(&out, gzip.BestSpeed)
	w := tar.NewWriter(z)
	err = w.WriteHeader(&tar.Header{Name: "floe", Mode: 0o755, Size: int64(len(raw))})
	_, err2 := w.Write(raw)
	if err := errors.Join(err, err2, w.Close(), z.Close()); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

const linuxArchive = "floe_1.1.0_linux_amd64.tar.gz"

func TestFloeForAnotherPlatformIsDownloaded(t *testing.T) {
	t.Parallel()
	m := newFarMachine(t, "")
	m.otherPlatform()
	var archive atomic.Pointer[[]byte]
	var asked atomic.Int32
	hold := make(chan struct{})
	defer close(hold)
	floe := releasePage(t, func(w http.ResponseWriter, r *http.Request) {
		asked.Add(1)
		raw := archive.Load()
		switch {
		case raw == nil:
			w.WriteHeader(http.StatusNotFound)
		case strings.HasSuffix(r.URL.Path, "/v1.1.0/checksums.txt"):
			fmt.Fprintf(w, "%x  %s\n", sha256.Sum256(*raw), linuxArchive)
		case !strings.HasSuffix(r.URL.Path, "/v1.1.0/"+linuxArchive):
			t.Errorf("asked for %s", r.URL.Path)
		case asked.Load() == 3: // the first download; it stops halfway
			w.Header().Set("Content-Length", fmt.Sprint(len(*raw)))
			_, _ = w.Write((*raw)[:len(*raw)/2])
			w.(http.Flusher).Flush()
			select {
			case <-hold:
			case <-r.Context().Done():
			}
		default:
			_, _ = w.Write(*raw)
		}
	})
	tm := m.openHere(options{w: 120, binary: floe}, "workbox")
	tm.says("here")
	tm.openList()
	tm.row("workbox", "no floe")

	tm.asks("workbox", "Install floe v1.1.0 on workbox?")
	if n := asked.Load(); n != 0 {
		t.Fatalf("%d requests before a yes", n)
	}
	tm.send("y")
	tm.waitFor("workbox: it did not work")
	tm.waitFor("There is no release v1.1.0 of floe to download.")
	tm.waitFor("Nothing on workbox was changed.")
	t.Logf("failed:\n%s", tm.screen())
	tm.send("\x1b")
	m.owns("")

	raw := archiveOf(t, floe)
	archive.Store(&raw)
	tm.asks("workbox", "Install floe v1.1.0 on workbox?")
	tm.send("y")
	tm.waitFor("Downloading floe v1.1.0 for Linux amd64: ")
	t.Logf("downloading:\n%s", tm.screen())
	tm.send("\x03")
	tm.row("workbox", "no floe")
	tm.waitFor("Installing floe was not finished")
	tm.waitFor("here-2")
	m.owns("")

	tm.asks("workbox", "Install floe v1.1.0 on workbox?")
	tm.send("y")
	m.gets(floe)
	tm.waitBar("  workbox  1 ")
	tm.waitPrompts(1)
	m.owns(floe)
}

func TestConnectionsInTheBackgroundInstallNothing(t *testing.T) {
	t.Parallel()
	older := buildRelease(t, "v1.0.0")
	m := newFarMachine(t, "")
	oldbox := m.another("oldbox", "")
	oldbox.hasOwn(older)
	config := t.TempDir()
	tm := m.openHere(options{w: 120, config: config, binary: buildRelease(t, "v1.1.0")}, "workbox", "oldbox")
	tm.openList()
	tm.row("workbox", "no floe")
	tm.row("oldbox", "other floe")
	before := serverPID(t, oldbox.run)
	// Changing the list has every machine looked at again.
	m.machine(config, "add", "nowhere")
	tm.row("nowhere", "cannot reach")
	time.Sleep(3 * time.Second)
	tm.row("workbox", "no floe")
	tm.row("oldbox", "other floe")
	if s := tm.screen(); strings.Contains(s, "?") {
		t.Errorf("it asks by itself:\n%s", s)
	}
	m.owns("")
	oldbox.owns(older)
	if serverPID(t, oldbox.run) != before {
		t.Error("the server there was replaced")
	}
}

func TestInstallingAsksForAPasswordLikeALogin(t *testing.T) {
	t.Parallel()
	m := newFarMachine(t, "")
	m.write("ask", "")
	tm := m.openHere(options{w: 80, h: 24}, "workbox")
	tm.openList()
	tm.row("workbox", "needs login")
	tm.send("j\r")
	tm.waitFor("password: ")
	tm.typeLine("secret")
	tm.waitFor("y yes   any other key no")
	t.Logf("asking:\n%s", tm.screen())
	tm.send("y")
	tm.waitFor("password: ")
	t.Logf("ssh asks:\n%s", tm.screen())
	tm.send("\x03")
	tm.waitFor("Installing floe was not finished")
	m.owns("")
	tm.send("\r")
	tm.waitFor("password: ")
	tm.typeLine("secret")
	tm.waitFor("y yes   any other key no")
	tm.send("y")
	tm.waitFor("password: ")
	tm.typeLine("secret")
	m.gets(binary)
	tm.waitBar("  workbox  1 ")
	tm.waitPrompts(1)
	m.owns(binary)
}

func TestRemoteOffersToInstallAndUpdate(t *testing.T) {
	t.Parallel()
	older, floe := buildRelease(t, "v1.0.0"), buildRelease(t, "v1.1.0")
	m := newFarMachine(t, "")
	tm := m.open(options{binary: older})
	tm.waitFor("Install floe v1.0.0 on workbox?")
	tm.waitFor("Go ahead? [y/N]")
	tm.typeLine("")
	tm.waitExit()
	tm.waitFor("floe on workbox was left as it is")
	m.owns("")

	tm = m.open(options{binary: older})
	tm.waitFor("Go ahead? [y/N]")
	tm.typeLine("y")
	m.gets(older)
	tm.waitPrompts(1)
	m.owns(older)
	tm.typeLine("sleep 1000")
	tm.waitFor(" 1 sleep ")
	tm.prefix("d")
	tm.waitExit()

	tm = m.open(options{binary: floe})
	tm.waitFor("Update floe on workbox from v1.0.0 to v1.1.0?")
	tm.waitFor("This stops the program running in floe there.")
	tm.waitFor("Go ahead? [y/N]")
	t.Logf("asking:\n%s", tm.screen())
	tm.typeLine("y")
	m.gets(floe)
	tm.waitFor(" 1 sh ")
	m.owns(floe)
	noServerHere(t, tm)
}

func TestRemoteWithoutATerminalOnlySaysHowToInstall(t *testing.T) {
	t.Parallel()
	m := newFarMachine(t, "")
	tm := launchWith(t, options{w: 200, h: 30, env: append(m.near, "FLOE_TESTED="+buildRelease(t, "v1.1.0")), binary: "/bin/sh",
		args: []string{"-c", `"$FLOE_TESTED" --remote workbox </dev/null`}})
	tm.waitExit()
	tm.waitFor("floe is not installed on workbox")
	tm.waitFor("FLOE_INSTALL_DIR=~/.local/bin FLOE_VERSION=v1.1.0 sh")
	t.Logf("screen:\n%s", tm.screen())
	if strings.Contains(tm.screen(), "[y/N]") {
		t.Error("it asked")
	}
	m.owns("")
}

// A floe from before other machines could reach it says only its version.
func TestAFloeTooOldToBeReachedIsUpdated(t *testing.T) {
	t.Parallel()
	m := newFarMachine(t, "")
	if err := os.MkdirAll(filepath.Dir(m.ownFloe()), 0o755); err != nil {
		t.Fatal(err)
	}
	writeOwnProgram(t, m.ownFloe(), `
[ "$1" != version ] || { echo "floe v0.15.0"; exit; }
echo "floe: unknown command \"$1\"" >&2
exit 1
`)
	floe := buildRelease(t, "v1.1.0")
	tm := m.openHere(options{w: 80, h: 24, binary: floe}, "workbox")
	tm.openList()
	tm.row("workbox", "other floe")
	tm.asks("workbox", "Update floe on workbox from v0.15.0 to v1.1.0?")
	tm.waitFor("Any programs running in floe there stop.")
	t.Logf("asking:\n%s", tm.screen())
	tm.send("y")
	m.gets(floe)
	tm.waitBar("  workbox  1 ")
	tm.waitPrompts(1)
	m.owns(floe)
}
