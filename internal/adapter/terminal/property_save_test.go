package terminal

import (
	"bytes"
	"cmp"
	"fmt"
	"math/rand/v2"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/thomassbooth/floe/internal/domain"
)

// savedParts are what programs print that leaves something behind for what they
// print next. A size is a resize of the window.
var savedParts = []string{
	"hello world", "x", " ", "\r\n", "\n", "\n\n\n\n", "\t", "\b", "\r", "\x07", "─│┌", "世界", "e\u0301", "👩\u200d💻", "\xff", "\x18",
	"abcdefghijkl", "abcdefghijk世", "\x1b[A", "\x1b[3B", "\x1b[2C", "\x1b[D", "\x1b[2;3H", "\x1b[99;99H", "\x1b[4;12H", "\x1b[H", "\x1b[5G", "\x1b[Z", "\x1b[2I",
	"\x1b[31m", "\x1b[1;38;2;10;200;30m", "\x1b[0m", "\x1b[41m", "\x1b[4:3;58;5;9m", "\x1b[3;5;6;7;8;9;21m", "\x1b[38:6::9:8:7:100m", "\x1b[48:1m", "\x1b[38;5;200m", "\x1b[95;103m",
	"\x1b[K", "\x1b[1K", "\x1b[J", "\x1b[2J", "\x1b[3J", "\x1b[2X", "\x1b[2S", "\x1b[2T", "\x1b[L", "\x1b[M", "\x1b[2P", "\x1b[2@", "\x1bM", "\x1bD", "\x85",
	"\x1b[?1049h", "\x1b[?1049l", "\x1b[?1047h", "\x1b[?1047l", "\x1b[?1048h", "\x1b[?1048l", "\x1b7", "\x1b8", "\x1b[s", "\x1bc",
	"\x1b[2;4r", "\x1b[r", "\x1b[3;99r", "\x1b[?69h\x1b[2;5s", "\x1b[?69h", "\x1b[?69l", "\x1b[?7l", "\x1b[?7h", "\x1b[?6h", "\x1b[?6l", "\x1b[20h", "\x1b[20l", "\x1b[?25l", "\x1b[?25h",
	"\x1b[?2004h", "\x1b[?2004l", "\x1b[?1000h", "\x1b[?1002h", "\x1b[?1002l", "\x1b[?1006h", "\x1b[?1h", "\x1b=", "\x1b>", "\x1b[?2048h", "\x1b[?2048l", "\x1b[?2026h", "\x1b[?2026l",
	"\x1b(0", "\x1b(B", "\x1b(A", "\x1b*0", "\x1b+A", "\x1b)0", "\x1bn", "\x1bo", "\x0e", "\x0f", "\x8e", "\x8f", "q$q", "\x1b[3b", "─\x1b[2b",
	"\x1bH", "\x1b[g", "\x1b[3g", "\x1b[?5W", "\x1b[3 q", "\x1b[4 q", "\x1b[ q",
	"\x1b]2;a ✳ title\x07", "\x1b]2;another\x1b\\", "\x1b]7;file:///a;b\x07", "\x1b]52;c;aGk=\x07", "\x1b]8;id=1;https://e.com\x1b\\", "\x1b]8;;\x1b\\", "\x1bP+q544e\x1b\\", "\x1b_Gé\x1b\\", "\x1b^x\x9c",
	"\x1b]10;#ff0000\x07", "\x1b]11;rgb:12/34/56\x07", "\x1b]12;rgba:1/2/3/4\x07", "\x1b]110\x07", "\x1b]4;1;#00ff00\x07", "\x1b]10;?\x07", "\x1b]11;?\x07",
	"\x1b[6n", "\x1b[?6n", "\x1b[c", "\x1b[?25$p", "\x1b[?1047$p", "\x1b[?1048$p", "\x1b[?1049$p", "\x1b[?7$p", "\x1b[?2026$p", "\x1b[20$p",
	"\x1b[", "\x1b]", "\x1bP", "\x1b_", "\x1b", "\x9b", "\x90", "\xe4\xb8", "\xf0\x9f", "\x1b[3\n1", "\x1b[?\r", "\x1b\n",
	"12x4", "12x4", "12x1", "5x3", "20x7", "30x2", "1x5", "1x1",
}

// hardToSave are the shortest steps after which some part of a pane was once left
// out or came back wrong. Few of them come up in a short run.
var hardToSave = [][]string{
	{"\x1b[?1049h", "1x1", "w24", savedHere, "12x4"},
	{"\x1b[3\n1", "\x90", "\x1b>", savedHere},
	{"\x1b[?1048h", savedHere, "\x1b[?1048$p"},
	{"\x1b[?1047h", "\x1b[?1049l", savedHere, "\x1b[?1047$p", "\x1b[?1049$p"},
	{"abcdefghij世", savedHere, "\r\t\tx"},
	{"\x1b[?1049h", "\x1b[?25l", "\x1b7", "\x1b[?25h", "\x1b8", savedHere, "\x1b[?25$p"},
	{"abcdefghijkl", "\x1b[L", savedHere, "x"},
	{"\x1b[3g", "abcdefghijkl", "\x1b[Z", savedHere, "x"},
	{"世界", "1x5", "12x4", savedHere, "x"},
	{"\x1b]2;a title\x1b", savedHere, "\\x"},
	{"\x1b]2;a ti", savedHere, "tle\x07x"},
	{"\x1b[?2048h", "\x1bc", savedHere, "12x4", "\x1b[?2048$p"},
	{"\x1b[?1049h", "\x1b[2;4r", "20x7", "\x1b[3;5r", "\x1b[?1049l", savedHere, "\x1b[?1049h", "\x1b[2S"},
	{"\x1b[?1049h", "\x1b[2;4r", "\x1b[?1049l", "20x7", savedHere, "12x4", "\x1b[?1049h", "a\r\nb\r\nc\r\nd\r\ne"},
	{"20x7", "\x1b[7;20H", "\x1b[31m", "\x1b7", "\x1b[m", "5x3", "\x1b8", savedHere, "x"},
	{"\x1b[4;12H", "\x1b[?1047h", "5x3", savedHere, "\x1b[?1047l", "x"},
	{"\x1b[?25l", "\x1b7", "\x1b[?25h", "\x1b8", savedHere, "\x1b[?25$p"},
	{"\x1b[?1049h", "\x1b[?25l", "\x1b[?1049l", savedHere, "\x1b[?25$p"},
	{"one\r\ntwo\r\nthree\r\nfour", "\x1b[?1049h", "12x1", savedHere, "\x1b[?1049l", "x"},
}

// savedHere is the step at which one of the panes is saved and another goes on.
const savedHere = "SAVE"

type toldPane struct {
	*pane
	told []string
}

func newToldPane(size domain.Size) *toldPane {
	t := &toldPane{}
	t.pane = newPane(size, "sh", "", domain.Program{}, t.tell, func() { t.told = append(t.told, "retitled") })
	t.token = "token"
	t.forwarding.Go(t.forwardInput)
	return t
}

func (t *toldPane) tell(kind domain.NoticeKind, text string) {
	t.told = append(t.told, fmt.Sprint(kind, text))
}

// movedOn saves a pane and returns the one made from that, which saves the same.
func (t *toldPane) movedOn() (*toldPane, error) {
	restored := func(state []byte) (*toldPane, error) {
		next := &toldPane{}
		p, _, err := restorePane(state, next.tell, func() { next.told = append(next.told, "retitled") })
		next.pane = p
		return next, err
	}
	state, err := t.save()
	if err != nil {
		return nil, err
	}
	once, err := restored(state)
	if err != nil {
		return nil, err
	}
	again, err := once.save()
	if err != nil {
		return nil, err
	}
	if !bytes.Equal(state, again) {
		return nil, fmt.Errorf("it saves again as\n%s\nwant\n%s", describeSaved(again), describeSaved(state))
	}
	next, err := restored(state)
	if err != nil {
		return nil, err
	}
	if len(next.told) > 0 {
		return nil, fmt.Errorf("restoring it told %q", next.told)
	}
	next.forwarding.Go(next.forwardInput)
	next.told = t.told
	return next, nil
}

func describeSaved(state []byte) string {
	s, err := decodePane(state)
	if err != nil {
		return err.Error()
	}
	return fmt.Sprintf("%+v", *s)
}

// do carries out a step, or panics as the library does.
func (t *toldPane) do(step string) {
	if w, h, ok := strings.Cut(step, "x"); ok {
		w, errW := strconv.Atoi(w)
		h, errH := strconv.Atoi(h)
		if errW == nil && errH == nil {
			t.resize(domain.Size{W: w, H: h})
			return
		}
	}
	t.print(step)
}

// A pane that is saved at any byte of its output and made anew goes on as if
// nothing had happened: it shows, tells, answers and keeps the same.
func TestPropertyASavedPaneGoesOnAsItWas(t *testing.T) {
	t.Parallel()
	broken := func(steps []string) (why string) {
		defer func() {
			if v := recover(); v != nil {
				why = fmt.Sprint("panic: ", v)
			}
		}()
		size := domain.Size{W: 12, H: 4}
		was, now := newToldPane(size), newToldPane(size)
		defer func() { was.closeInput(); now.closeInput() }()
		for i, step := range steps {
			if step == savedHere {
				next, err := now.movedOn()
				if err != nil {
					return fmt.Sprintf("at step %d: %v", i, err)
				}
				now = next
			} else {
				was.do(step)
				now.do(step)
			}
			if want, got := allThatShows(was.pane), allThatShows(now.pane); got != want {
				return fmt.Sprintf("after step %d, %q, the restored pane shows\n%s\nwant\n%s", i, step, got, want)
			}
			if !slices.Equal(was.told, now.told) {
				return fmt.Sprintf("after step %d, %q, the restored pane told %q, want %q", i, step, now.told, was.told)
			}
		}
		// It goes up with each piece of the output, and a slow machine cuts more of them.
		now.seq = was.seq
		want, err := was.save()
		if err != nil {
			return err.Error()
		}
		got, err := now.save()
		if err != nil {
			return err.Error()
		}
		if !bytes.Equal(got, want) {
			return fmt.Sprintf("in the end the restored pane is\n%s\nwant\n%s", describeSaved(got), describeSaved(want))
		}
		return ""
	}
	for _, steps := range hardToSave {
		if why := broken(steps); why != "" {
			t.Errorf("%q: %s", steps, why)
		}
	}
	seeds := uint64(500)
	if os.Getenv("FLOE_LONG") != "" {
		seeds *= 50
	}
	const shards = 4
	for shard := range uint64(shards) {
		t.Run(fmt.Sprint(shard), func(t *testing.T) {
			t.Parallel()
			for seed := shard; seed < seeds; seed += shards {
				r := rand.New(rand.NewPCG(seed, 6))
				steps := drawSteps(r, savedParts, 30)
				for range 1 + r.IntN(2) {
					steps = saveWithin(r, steps)
				}
				if why := broken(steps); why != "" {
					fewest := fewestSteps(steps, broken)
					t.Fatalf("seed %d: %q: %s", seed, fewest, cmp.Or(broken(fewest), "only at times: "+why))
				}
			}
		})
	}
}

// saveWithin saves somewhere among the steps, mostly in the middle of one.
func saveWithin(r *rand.Rand, steps []string) []string {
	if len(steps) == 0 {
		return []string{savedHere}
	}
	at := r.IntN(len(steps))
	step := steps[at]
	if step == savedHere || slices.Contains(savedParts[len(savedParts)-8:], step) {
		return slices.Insert(steps, at, savedHere)
	}
	cut := r.IntN(len(step) + 1)
	return slices.Replace(steps, at, at+1, step[:cut], savedHere, step[cut:])
}
