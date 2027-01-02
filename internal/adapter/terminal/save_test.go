package terminal

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/thomassbooth/floe/internal/domain"
)

// savedExample is a pane with something in every field of a savedPane, which is
// what the files in testdata hold.
func savedExample() *pane {
	p := newToldPane(domain.Size{W: 30, H: 5}).pane
	for i := range 8 {
		p.print(fmt.Sprintf("\x1b[3%dmline %d 世界\x1b[m\r\n", i, i))
	}
	p.print("\x1b]10;#ff0000\x07\x1b]11;#00ff00\x07\x1b]12;#0000ff\x07\x1b]2;a title\x07\x1b]7;/tmp\x07")
	p.print("\x1b[?1049h\x1b[2;4r\x1b7\x1b[?1049l\x1b[?2004h\x1b[20h\x1b*0\x1bn")
	p.print("\x1b[2;4r\x1b[5;1H\x1b[1;4;38;5;200;48;2;1;2;3m\x1b]8;id=1;https://example.com\x1b\\")
	p.print(strings.Repeat("e", 30) + "\x8f\x1b[3")
	p.resize(domain.Size{W: 30, H: 6})
	p.print("m\x1b[6n\x1b[2;4r\x1b[6;1H" + strings.Repeat("e", 30))
	p.print("\x1b[?1049h\x1b[2;3r\x1b[1;1H" + strings.Repeat("f", 30) + "\x8f\x1b[3")
	p.repeater.last = 'f'

	at := time.Date(2027, 1, 2, 3, 4, 5, 0, time.UTC)
	p.pid = 4242
	p.boxed, p.inner, p.root = true, 4243, "/work/project"
	// The terminal's answer above is passed on by another goroutine, and a pane that waits
	// drops what comes then, so it has to be there first.
	for end := time.Now().Add(10 * time.Second); p.unsent.Load() == 0; time.Sleep(time.Millisecond) {
		if time.Now().After(end) {
			panic("the terminal's answer was not passed on")
		}
	}
	p.waiting.Store(true)
	p.args, p.startDir, p.titledBy, p.ending = []string{"vim", "a file"}, "/home", 17, true
	p.resume = resumeReport{pid: 18, argv: []string{"claude", "--resume"}}
	p.agentDir, p.kind, p.typedInto = "/work", "claude", true
	p.motion.GoOn(21, time.Now())
	p.lines = lineEditing{enteredAt: at, raw: true, pastes: true, taken: true, workers: []int{19}, idle: 20, idleSince: at}
	return p
}

// notInTheExample are fields that cannot be set together with the others.
var notInTheExample = map[string]string{
	"FullW": "it is only for a pane whose main screen shows",
	"FullH": "it is only for a pane whose main screen shows",
}

// A field that is added has to be in the example, and to come back.
func TestEveryFieldOfASavedPaneComesBack(t *testing.T) {
	t.Parallel()
	state, err := savedExample().save()
	if err != nil {
		t.Fatal(err)
	}
	want, err := decodePane(state)
	if err != nil {
		t.Fatal(err)
	}
	for v, i := reflect.ValueOf(*want), 0; i < v.NumField(); i++ {
		if name := v.Type().Field(i).Name; v.Field(i).IsZero() && notInTheExample[name] == "" {
			t.Errorf("the example has nothing in %s", name)
		}
	}
	p, pid, err := restorePane(state, func(domain.NoticeKind, string) {}, func() {})
	if err != nil {
		t.Fatal(err)
	}
	p.pid = pid
	if state, err = p.save(); err != nil {
		t.Fatal(err)
	}
	if got, _ := decodePane(state); !reflect.DeepEqual(got, want) {
		t.Errorf("the pane came back as\n%+v\nwant\n%+v", *got, *want)
	}
}

// What an older floe has written comes back as the pane it was. After a change of
// savedVersion, FLOE_WRITE_SAVED=1 writes the file for the new one. The others
// stay as they are, and are never to be written again.
func TestPanesSavedByOlderVersionsComeBack(t *testing.T) {
	t.Parallel()
	file := func(version int) string { return filepath.Join("testdata", fmt.Sprintf("pane-v%d", version)) }
	if os.Getenv("FLOE_WRITE_SAVED") != "" {
		state, err := savedExample().save()
		if err != nil {
			t.Fatal(err)
		}
		f, err := os.OpenFile(file(savedVersion), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.Write(state); err != nil {
			t.Fatal(err)
		}
		if err := f.Close(); err != nil {
			t.Fatal(err)
		}
	}
	for version := 1; version <= savedVersion; version++ {
		state, err := os.ReadFile(file(version))
		if err != nil {
			t.Fatal(err)
		}
		p, pid, err := restorePane(state, func(domain.NoticeKind, string) {}, func() {})
		if err != nil {
			t.Fatalf("version %d: %v", version, err)
		}
		was := savedExample()
		const more = "1mx\x1b[?1049l\x1b8y\r\nz\x1b[6n"
		p.forwarding.Go(p.forwardInput)
		p.print(more)
		was.print(more)
		if got, want := allThatShows(p), allThatShows(was); got != want || pid != 4242 {
			t.Errorf("version %d comes back for process %d as\n%s\nwant\n%s", version, pid, got, want)
		}
		p.closeInput()
		was.closeInput()
	}
}

func TestADamagedSavedPaneIsRefused(t *testing.T) {
	t.Parallel()
	state, err := savedExample().save()
	if err != nil {
		t.Fatal(err)
	}
	newer := append([]byte{savedVersion + 1}, state[1:]...)
	for _, bad := range [][]byte{nil, state[:1], state[:len(state)/2], state[:len(state)-1], newer} {
		if p, _, err := restorePane(bad, func(domain.NoticeKind, string) {}, func() {}); err == nil || p != nil {
			t.Errorf("%d bytes of %d made a pane", len(bad), len(state))
		}
	}
}

// Every pane is saved and restored while all of them stand still.
func BenchmarkSaveAndRestore(b *testing.B) {
	p := quietPane(domain.Size{W: 200, H: 50})
	line := strings.Repeat("\x1b[32m✓\x1b[m some words of output ", 6) + "\r\n"
	p.print(strings.Repeat(line, scrollbackLines+50))
	state, err := p.save()
	if err != nil {
		b.Fatal(err)
	}
	for b.Loop() {
		p, _, err := restorePane(state, func(domain.NoticeKind, string) {}, func() {})
		if err != nil {
			b.Fatal(err)
		}
		if state, err = p.save(); err != nil {
			b.Fatal(err)
		}
	}
	b.ReportMetric(float64(len(state)), "bytes")
}
