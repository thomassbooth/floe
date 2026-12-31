package handover

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/thomassbooth/floe/internal/domain"
)

func example() State {
	return State{
		Release: "v1.0.0", Socket: "/run/floe/default.sock", Lock: 5, StateLock: -1, Listener: 7,
		SessionsRefused: "permission denied", JobsRefused: "no space left on device",
		Handover: domain.Handover{
			Sessions: []domain.SavedSession{
				{Name: "work", Area: domain.Rect{W: 80, H: 24}, Page: 1, Windows: []domain.SavedWindow{
					{ID: 1, Page: 1, Pane: 3, Frame: domain.Rect{W: 40, H: 24}, Focused: true, Dir: "/src"},
					{ID: 4, Page: 1, Pane: 9, Frame: domain.Rect{X: 40, W: 40, H: 24}, Name: "api", Conversation: domain.Conversation{Kind: "claude", ID: "c1"}},
				}},
				{Name: "other", Area: domain.Rect{W: 80, H: 24}, Page: 1, Windows: []domain.SavedWindow{{ID: 1, Page: 1, Pane: 4, Frame: domain.Rect{W: 80, H: 24}}}},
			},
			Recent: []string{"other", "work"},
			Jobs:   []domain.Job{{ID: 2, Name: "csv-export", Goal: "Export it", Told: true, Tasks: []domain.Task{}}},
			Bells:  []domain.PaneID{9}, LastPane: 12,
			Panes: []domain.HeldPane{{ID: 3, State: []byte("three"), Terminal: 11}, {ID: 9, State: []byte{0, 1}, Terminal: 12}},
		},
	}
}

// same takes a list that is empty for one that is not there.
func same(a, b State) bool { return fmt.Sprintf("%+v", a) == fmt.Sprintf("%+v", b) }

func TestAStateComesBackFromAFileThatNobodyElseCanRead(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	f, err := Write(dir, example())
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if left, _ := os.ReadDir(dir); len(left) != 0 {
		t.Errorf("it is there to be found: %v", left)
	}
	if info, err := f.Stat(); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("its mode is %v, %v", info.Mode(), err)
	}
	for range 2 { // who shares the file has read it before
		got, err := Read(f)
		if err != nil {
			t.Fatal(err)
		}
		if want := example(); !same(got, want) {
			t.Fatalf("got\n%+v\nwant\n%+v", got, want)
		}
	}
	if files := example().Files(); !reflect.DeepEqual(files, []int{5, 7, 11, 12}) {
		t.Errorf("its files are %v", files)
	}
}

// What an older floe hands over can be taken over. After a change of version,
// FLOE_WRITE_SAVED=1 writes the file for the new one. The others are never to be written
// again.
func TestStatesOfOlderVersionsAreRead(t *testing.T) {
	t.Parallel()
	file := func(version int) string { return filepath.Join("testdata", fmt.Sprintf("state-v%d", version)) }
	if os.Getenv("FLOE_WRITE_SAVED") != "" {
		raw, err := encode(example())
		if err != nil {
			t.Fatal(err)
		}
		f, err := os.OpenFile(file(version), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.Write(raw); err != nil {
			t.Fatal(err)
		}
		if err := f.Close(); err != nil {
			t.Fatal(err)
		}
	}
	for v := 1; v <= version; v++ {
		raw, err := os.ReadFile(file(v))
		if err != nil {
			t.Fatal(err)
		}
		if got, err := decode(raw); err != nil || !same(got, example()) {
			t.Errorf("version %d comes back as %+v, %v", v, got, err)
		}
	}
}

func TestADamagedStateIsRefused(t *testing.T) {
	t.Parallel()
	raw, err := encode(example())
	if err != nil {
		t.Fatal(err)
	}
	for n := range raw {
		if _, err := decode(raw[:n]); err == nil {
			t.Fatalf("the first %d of %d bytes are taken for all", n, len(raw))
		}
	}
	raw[0]++
	if _, err := decode(raw); err == nil || !strings.Contains(err.Error(), "unknown version") {
		t.Errorf("of another version: %v", err)
	}
}

func TestOnlyAFloeThatSaysSoCanTakeOver(t *testing.T) {
	t.Parallel()
	f, err := Write(t.TempDir(), example())
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	for script, want := range map[string]string{
		"test -s /dev/fd/3 && echo ready": "",
		"echo no such flag >&2; exit 2":   "no such flag",
		"echo usage":                      "does not say",
		"echo ready; exit 1":              "exit status 1",
		"exec sleep 600":                  "within 2s",
	} {
		err := Check("/bin/sh", []string{"-c", script}, f, 2*time.Second)
		if want == "" && err != nil || want != "" && (err == nil || !strings.Contains(err.Error(), want)) {
			t.Errorf("%s: got %v", script, err)
		}
	}
	if err := Check(filepath.Join(t.TempDir(), "gone"), nil, f, time.Second); err == nil {
		t.Error("a floe that is not there can take over")
	}
}

// stageEnv has the test binary play a server: it runs itself in its own place, and then
// starts a program.
const stageEnv = "HANDOVER_TEST_STAGE"

func TestMain(m *testing.M) {
	kept, other := os.Getenv("HANDOVER_TEST_KEPT"), os.Getenv("HANDOVER_TEST_OTHER")
	open := func() string { return fmt.Sprintf("kept %t other %t", isOpen(kept), isOpen(other)) }
	switch os.Getenv(stageEnv) {
	case "":
		os.Exit(m.Run())
	case "old":
		a, err := os.Open(kept)
		if err != nil {
			panic(err)
		}
		b, err := os.Open(other)
		if err != nil {
			panic(err)
		}
		// As one that whoever started floe left open.
		if err := closeOnExec(int(b.Fd()), false); err != nil {
			panic(err)
		}
		if err := Replace(kept+".gone", nil, []int{int(a.Fd())}); err == nil {
			panic("a floe that is not there runs")
		}
		child("after a failure")
		fmt.Println("pid", os.Getpid())
		_ = os.Setenv(stageEnv, "new")
		panic(Replace(os.Args[0], nil, []int{int(a.Fd())}))
	case "new":
		fmt.Println("pid", os.Getpid())
		fmt.Println("the next:", open())
		if err := KeepToSelf(); err != nil {
			panic(err)
		}
		child("a program of it")
	case "child":
		fmt.Println(open())
	}
}

func child(who string) {
	fmt.Printf("%s: ", who)
	// Of a variable that is there twice the first counts, and this would go on without end.
	if err := os.Setenv(stageEnv, "child"); err != nil {
		panic(err)
	}
	attr := &os.ProcAttr{Files: []*os.File{nil, os.Stdout, os.Stderr}, Env: os.Environ()}
	p, err := os.StartProcess(os.Args[0], os.Args[:1], attr)
	if err != nil {
		panic(err)
	}
	if _, err := p.Wait(); err != nil {
		panic(err)
	}
}

// isOpen reports whether this process has a file open, under any number.
func isOpen(path string) bool {
	var want, got syscall.Stat_t
	if err := syscall.Stat(path, &want); err != nil {
		panic(err)
	}
	for fd := range 256 {
		if syscall.Fstat(fd, &got) == nil && got.Dev == want.Dev && got.Ino == want.Ino {
			return true
		}
	}
	return false
}

func TestOnlyTheFilesToKeepStayOpenAndNoProgramGetsThem(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	kept, other := filepath.Join(dir, "kept"), filepath.Join(dir, "other")
	for _, path := range []string{kept, other} {
		if err := os.WriteFile(path, nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	var out bytes.Buffer
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	p, err := os.StartProcess(os.Args[0], os.Args[:1], &os.ProcAttr{
		Files: []*os.File{nil, w, w}, Env: append(os.Environ(), stageEnv+"=old", "HANDOVER_TEST_KEPT="+kept, "HANDOVER_TEST_OTHER="+other),
	})
	_ = w.Close()
	if err != nil {
		t.Fatal(err)
	}
	_ = r.SetReadDeadline(time.Now().Add(20 * time.Second))
	_, _ = out.ReadFrom(r)
	if _, err := p.Wait(); err != nil {
		t.Fatal(err)
	}
	pid := fmt.Sprintf("pid %d\n", p.Pid)
	want := "after a failure: kept false other false\n" + pid + pid + "the next: kept true other false\na program of it: kept false other false\n"
	if out.String() != want {
		t.Errorf("got\n%s\nwant\n%s", out.String(), want)
	}
}
