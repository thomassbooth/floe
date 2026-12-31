package terminal

import (
	"fmt"
	"os/exec"
	"strings"
	"testing"

	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"

	"github.com/thomassbooth/floe/internal/domain"
)

// typingPane is a pane whose input can be read with sentBy.
func typingPane(t *testing.T) *pane {
	p := quietPane(domain.Size{W: 10, H: 3})
	go p.forwardInput()
	t.Cleanup(p.shutdown)
	return p
}

// sentBy is what the program in p would read after do.
func sentBy(p *pane, do func()) string {
	const end = "\x00end of it"
	do()
	p.mu.Lock()
	p.emu.SendText(end)
	p.mu.Unlock()
	var b strings.Builder
	for !strings.HasSuffix(b.String(), end) {
		<-p.input.Ready()
		for _, part := range p.input.Drain() {
			b.Write(part)
		}
	}
	return strings.TrimSuffix(b.String(), end)
}

// readKeys names the keys that a program takes input for.
func readKeys(input string) []string {
	var decoder uv.EventDecoder
	var keys []string
	for rest := []byte(input); len(rest) > 0; {
		n, event := decoder.Decode(rest)
		if n == 0 {
			return append(keys, "nothing known")
		}
		// CSI 1;2R is shift+f3 and also a report of the cursor.
		if several, ok := event.(uv.MultiEvent); ok {
			event = several[0]
		}
		keys, rest = append(keys, fmt.Sprint(event)), rest[n:]
	}
	return keys
}

// A key arrives as itself, if a terminal has a code for it with its modifiers.
func TestPropertyAKeyArrivesAsItself(t *testing.T) {
	t.Parallel()
	p := typingPane(t)
	special := strings.Fields("up down left right home end pgup pgdown insert delete f1 f2 f3 f4 f5 f6 f7 f8 f9 f10 f11 f12")
	var names []string
	for _, mod := range []string{"", "shift+", "alt+", "ctrl+", "ctrl+shift+", "alt+shift+", "ctrl+alt+", "ctrl+alt+shift+"} {
		for _, name := range special {
			names = append(names, mod+name)
		}
	}
	for _, name := range strings.Fields("enter esc tab space backspace") {
		names = append(names, name, "alt+"+name)
	}
	names = append(names, "shift+tab", "ctrl+space", "ctrl+alt+space")
	for c := '!'; c <= '~'; c++ {
		names = append(names, string(c))
		if c < 'A' || c > 'Z' { // alt+A is read as alt+shift+a
			names = append(names, "alt+"+string(c))
		}
	}
	for c := 'a'; c <= 'z'; c++ {
		if c != 'i' && c != 'm' { // those are tab and enter
			names = append(names, "ctrl+"+string(c), "ctrl+alt+"+string(c))
		}
	}
	for _, mode := range []string{"\x1b[?1l\x1b>", "\x1b[?1h\x1b="} {
		p.print(mode)
		for _, name := range names {
			key, err := domain.ParseKey(name)
			if err != nil {
				t.Fatal(err)
			}
			sent := sentBy(p, func() { p.sendKey(key) })
			if got := readKeys(sent); len(got) != 1 || got[0] != name {
				t.Errorf("after %q, %s is sent as %q, which is %q", mode, name, sent, got)
			}
		}
	}
}

// Escape interrupts an agent and closes a dialog, so no other key may pass for it.
// Terminals send escape itself for ctrl+[.
func TestPropertyNoOtherKeyArrivesAsEscape(t *testing.T) {
	t.Parallel()
	p := typingPane(t)
	var codes []rune
	for code := domain.KeyUp; code <= domain.KeyF12; code++ {
		codes = append(codes, code)
	}
	for code := ' '; code <= 'ÿ'; code++ {
		codes = append(codes, code)
	}
	codes = append(codes, domain.KeyTab, domain.KeyEnter)
	for _, code := range codes {
		for mod := range domain.ModSuper << 1 {
			if code == '[' && mod&domain.ModCtrl != 0 {
				continue
			}
			key := domain.Key{Code: code, Mod: mod}
			if sent := sentBy(p, func() { p.sendKey(key) }); sent == "\x1b" {
				t.Errorf("%s is sent as escape", key)
			}
		}
	}
}

// These are what kitty's documentation of its keyboard protocol lists for a program
// that has not asked for it, and what other terminals send.
func TestModifiersOfAKeyWithACodeOfItsOwnDoNotLoseIt(t *testing.T) {
	t.Parallel()
	p := typingPane(t)
	mods := []string{"", "ctrl+", "alt+", "shift+", "ctrl+shift+", "alt+shift+", "ctrl+alt+", "ctrl+alt+shift+"}
	for name, codes := range map[string][8]string{
		"esc":       {"\x1b", "\x1b", "\x1b\x1b", "\x1b", "\x1b", "\x1b\x1b", "\x1b\x1b", "\x1b\x1b"},
		"backspace": {"\x7f", "\b", "\x1b\x7f", "\x7f", "\b", "\x1b\x7f", "\x1b\b", "\x1b\b"},
		"tab":       {"\t", "\t", "\x1b\t", "\x1b[Z", "\x1b[Z", "\x1b\x1b[Z", "\x1b\t", "\x1b\x1b[Z"},
		"space":     {" ", "\x00", "\x1b ", " ", "\x00", "\x1b ", "\x1b\x00", "\x1b\x00"},
	} {
		for i, want := range codes {
			key, err := domain.ParseKey(mods[i] + name)
			if err != nil {
				t.Fatal(err)
			}
			if got := sentBy(p, func() { p.sendKey(key) }); got != want {
				t.Errorf("%s is sent as %q, want %q", key, got, want)
			}
		}
	}
}

// Floe tells programs that they run in an xterm-256color, so they look for the
// keys that its entry in the system's database of terminals has. Backspace is left
// out, as entries differ.
func TestPropertyKeysAreThoseOfTheTerminalFloeSaysItIs(t *testing.T) {
	t.Parallel()
	p := typingPane(t)
	p.print("\x1b[?1h\x1b=")
	for name, capability := range map[string]string{
		"up": "kcuu1", "down": "kcud1", "left": "kcub1", "right": "kcuf1", "home": "khome", "end": "kend", "pgup": "kpp", "pgdown": "knp", "insert": "kich1", "delete": "kdch1",
		"f1": "kf1", "f2": "kf2", "f3": "kf3", "f4": "kf4", "f5": "kf5", "f6": "kf6", "f7": "kf7", "f8": "kf8", "f9": "kf9", "f10": "kf10", "f11": "kf11", "f12": "kf12",
		"shift+tab": "kcbt", "shift+left": "kLFT", "shift+right": "kRIT", "shift+home": "kHOM", "shift+end": "kEND", "shift+delete": "kDC",
		"shift+pgup": "kPRV", "shift+pgdown": "kNXT", "shift+f1": "kf13", "ctrl+f1": "kf25",
	} {
		wantKeyOf(t, p, name, capability)
	}
}

func TestHomeAndEndGoByTheModeOfTheProgramInFront(t *testing.T) {
	t.Parallel()
	p := typingPane(t)
	const plain, application = "\x1b[H\x1b[F", "\x1bOH\x1bOF"
	for _, step := range []struct{ prints, want string }{
		{"", plain},
		{"\x1b[?1h", application},
		{"\x1b[?1l", plain},
		{"\x1b[?1h\x1bc", plain}, // as reset does after a program that crashed
	} {
		p.print(step.prints)
		got := sentBy(p, func() {
			p.sendKey(domain.Key{Code: domain.KeyHome})
			p.typeAt(p.seq, domain.Key{Code: domain.KeyEnd}, "")
		})
		if got != step.want {
			t.Errorf("after %q home and end are sent as %q, want %q", step.prints, got, step.want)
		}
	}
}

func wantKeyOf(t *testing.T, p *pane, name, capability string) {
	t.Helper()
	want, err := exec.Command("tput", "-T", "xterm-256color", capability).Output()
	if err != nil {
		t.Skipf("tput does not tell of %s: %v", capability, err)
	}
	key, err := domain.ParseKey(name)
	if err != nil {
		t.Fatal(err)
	}
	if got := sentBy(p, func() { p.sendKey(key) }); got != string(want) {
		t.Errorf("%s is sent as %q, and the terminal's %s is %q", name, got, capability, want)
	}
}

// Whatever is pasted, a program that asked for pastes to be marked gets one
// mark at each end, and between them all of the text but for end marks.
func TestPropertyAPasteEndsWhereItEnds(t *testing.T) {
	t.Parallel()
	p := typingPane(t)
	p.print("\x1b[?2004h")
	parts := []string{"\x1b", "[20", "1~", "\x1b[201~", "a"}
	const length = 5
	total := 1
	for range length {
		total *= len(parts)
	}
	for n := range total {
		var text string
		for i := n; len(text) == 0 || i > 0; i /= len(parts) {
			text += parts[i%len(parts)]
		}
		sent := sentBy(p, func() { p.paste(text) })
		inside, begun := strings.CutPrefix(sent, ansi.BracketedPasteStart)
		inside, ended := strings.CutSuffix(inside, ansi.BracketedPasteEnd)
		if !begun || !ended || strings.Contains(inside+ansi.BracketedPasteEnd[:5], ansi.BracketedPasteEnd) {
			t.Fatalf("pasting %q sends %q", text, sent)
		}
		if !strings.Contains(text, ansi.BracketedPasteEnd) && inside != text {
			t.Fatalf("pasting %q sends %q between the marks", text, inside)
		}
	}
}
