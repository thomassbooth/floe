package e2e

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/thomassbooth/floe/internal/adapter/hooks"
)

// The tests' own binary plays Claude Code when fakeClaudeEnv names a
// directory: it runs the hooks, draws the dialogs and takes the keys of
// Claude Code 2.1.355, as seen in a floe window. The directory holds
// calls.json, the tool calls to make, and these files:
//
//	args    what it was started with, one line for each time
//	pid     its process
//	keys    what it was typed, one quoted read per line
//	result  the outcome of each call, one per line
//	swap    once there, the next call's dialog shows at once, without a hook
//	die     once there, it exits, leaving the dialog on the screen
//	slow    if there, it is slow to read keys after its first hook
const fakeClaudeEnv = "FAKE_CLAUDE_DIR"

type fakeCall struct {
	ID    string `json:"id"`
	Tool  string `json:"tool"`
	Agent string `json:"agent,omitempty"` // the subagent's ID
	// Plain leaves out that a subagent asks.
	Plain bool `json:"plain,omitempty"`
	// SwapAfter swaps to the next call after that many keys.
	SwapAfter int             `json:"swap_after,omitempty"`
	Input     json.RawMessage `json:"input"`
}

type fakeItem struct {
	Question    string `json:"question"`
	Header      string `json:"header"`
	MultiSelect bool   `json:"multiSelect"`
	Options     []struct {
		Label       string `json:"label"`
		Description string `json:"description"`
	} `json:"options"`

	picked int
	ticked map[int]bool
	text   string
}

func (it *fakeItem) answer() string {
	var out []string
	for i, o := range it.Options {
		if it.ticked[i+1] || it.picked == i+1 {
			out = append(out, o.Label)
		}
	}
	if it.text != "" && it.picked == 0 {
		out = append(out, it.text)
	}
	return strings.Join(out, ", ")
}

type fakeScreen struct {
	dir   string
	call  fakeCall
	items []*fakeItem
	tab   int
	// cursor counts from 1; the row to type in follows the options, and the
	// one that moves on follows that.
	cursor int
	cmd    string
	typed  int
}

func runFakeClaude(dir string) {
	stty("raw", "-echo")
	defer func() {
		sane := exec.Command("stty", "sane")
		sane.Stdin = os.Stdin
		_ = sane.Run()
	}()
	data, err := os.ReadFile(filepath.Join(dir, "calls.json"))
	if err != nil {
		panic(err)
	}
	var calls []fakeCall
	if err := json.Unmarshal(data, &calls); err != nil {
		panic(err)
	}
	(&fakeScreen{dir: dir}).log("args", strings.Join(os.Args[1:], " "))
	(&fakeScreen{dir: dir}).log("pid", strconv.Itoa(os.Getpid()))
	fakeHook(map[string]any{"hook_event_name": "SessionStart", "source": "startup"})
	if len(calls) > 0 {
		fakeHook(map[string]any{"hook_event_name": "UserPromptSubmit", "prompt": "go"})
	}
	there := func(name string) bool {
		_, err := os.Stat(filepath.Join(dir, name))
		return err == nil
	}
	if there("slow") {
		time.Sleep(500 * time.Millisecond)
	}
	fmt.Print("\x1b[?2004h")
	keys := make(chan string)
	go func() {
		buf := make([]byte, 4096)
		for {
			n, err := os.Stdin.Read(buf)
			if err != nil {
				os.Exit(0)
			}
			keys <- string(buf[:n])
		}
	}()
	announced := true
	for len(calls) > 0 {
		s := &fakeScreen{dir: dir, call: calls[0], cursor: 1}
		calls = calls[1:]
		s.load()
		if announced {
			s.hook("PreToolUse")
		}
		announced = true
		s.draw()
		if s.call.Agent != "" {
			// Without the subagent's ID, though it is the one asking.
			fakeHook(map[string]any{"hook_event_name": "Notification", "notification_type": "permission_prompt", "message": "Claude needs your permission"})
		}
		for done := false; !done; {
			select {
			case k := <-keys:
				s.log("keys", fmt.Sprintf("%q", k))
				s.typed++
				if s.typed == s.call.SwapAfter {
					done, announced = true, false
					continue
				}
				outcome := s.key(k)
				if outcome == "" {
					s.draw()
					continue
				}
				s.log("result", s.call.ID+": "+outcome)
				s.hook("PostToolUse")
				done = true
			case <-time.After(10 * time.Millisecond):
				if there("die") {
					return
				}
				for hung := false; there("hang"); time.Sleep(10 * time.Millisecond) {
					if !hung {
						s.log("hung", "")
						hung = true
					}
				}
				if len(calls) > 0 && there("swap") {
					os.Remove(filepath.Join(dir, "swap"))
					done, announced = true, false
				}
			}
		}
	}
	fmt.Print("\x1b[2J\x1b[H\x1b]0;✳ Claude Code\x07all done\r\n❯ ")
	fakeHook(map[string]any{"hook_event_name": "Stop"})
	for k := range keys {
		(&fakeScreen{dir: dir}).log("keys", fmt.Sprintf("late %q", k))
	}
}

func fakeHook(in map[string]any) {
	in["session_id"] = "fake"
	data, _ := json.Marshal(in)
	cmd := exec.Command("sh", "-c", hooks.ClaudeCommand) // in a shell, as Claude Code does
	cmd.Stdin = strings.NewReader(string(data))
	_ = cmd.Run()
}

func (s *fakeScreen) hook(event string) {
	in := map[string]any{"hook_event_name": event, "tool_name": s.call.Tool, "tool_input": s.call.Input, "tool_use_id": s.call.ID}
	if s.call.Agent != "" {
		in["agent_id"], in["agent_type"] = s.call.Agent, "Explore"
	}
	fakeHook(in)
}

func (s *fakeScreen) log(name, line string) {
	f, err := os.OpenFile(filepath.Join(s.dir, name), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		panic(err)
	}
	defer f.Close()
	fmt.Fprintln(f, line)
}

func (s *fakeScreen) load() {
	var in struct {
		Questions []*fakeItem `json:"questions"`
		Command   string      `json:"command"`
	}
	if err := json.Unmarshal(s.call.Input, &in); err != nil {
		panic(err)
	}
	s.items, s.cmd = in.Questions, in.Command
	for _, it := range s.items {
		it.ticked = make(map[int]bool)
	}
}

// key returns the outcome once the call is answered.
func (s *fakeScreen) key(k string) string {
	digit := 0
	if len(k) == 1 && k[0] >= '1' && k[0] <= '9' {
		digit = int(k[0] - '0')
	}
	if s.items == nil {
		// Enter picks the row the cursor is on, whatever was pasted before it.
		if strings.HasSuffix(k, "\r") {
			digit = s.cursor
		}
		if digit >= 1 && digit <= 3 {
			return fmt.Sprintf("option %d", digit)
		}
		return ""
	}
	if s.tab == len(s.items) {
		switch {
		case k == "\x1b[D":
			s.turn(s.tab - 1)
		case digit == 1:
			var out []string
			for _, it := range s.items {
				out = append(out, it.answer())
			}
			return strings.Join(out, " | ")
		case digit == 2:
			return "cancelled"
		}
		return ""
	}
	it := s.items[s.tab]
	free := len(it.Options) + 1
	last := free
	if it.MultiSelect {
		last++
	}
	switch k {
	case "\x1b[A":
		s.cursor = max(1, s.cursor-1)
		return ""
	case "\x1b[B":
		s.cursor = min(last, s.cursor+1)
		return ""
	case "\x1b[D":
		if s.cursor != free {
			s.turn(max(0, s.tab-1))
		}
		return ""
	case "\r":
		switch {
		case s.cursor > free:
			return s.next()
		case s.cursor == free && it.MultiSelect:
			s.cursor++
			return ""
		case s.cursor == free:
			it.picked = 0
			return s.next()
		}
		digit = s.cursor
	}
	if s.cursor == free {
		it.text += strings.TrimSuffix(strings.TrimPrefix(k, "\x1b[200~"), "\x1b[201~")
		it.ticked[free] = it.text != ""
		return ""
	}
	switch {
	case digit == 0 || digit > free:
	case it.MultiSelect:
		it.ticked[digit] = !it.ticked[digit]
	case digit == free:
		s.cursor = free
	default:
		it.picked = digit
		return s.next()
	}
	return ""
}

func (s *fakeScreen) turn(tab int) { s.tab, s.cursor = tab, 1 }

func (s *fakeScreen) next() string {
	if len(s.items) == 1 {
		return s.items[0].answer()
	}
	s.turn(s.tab + 1)
	return ""
}

func (s *fakeScreen) draw() {
	var b strings.Builder
	line := func(format string, args ...any) { fmt.Fprintf(&b, format+"\r\n", args...) }
	mark := func(row int) string {
		if s.cursor == row {
			return "❯"
		}
		return " "
	}
	b.WriteString("\x1b[2J\x1b[H\x1b]0;✳ Claude Code\x07")
	line("⏺ Something said before. 1. Yes")
	line("")
	line("%s", strings.Repeat("─", 60))
	switch {
	case s.items == nil:
		from := ""
		if s.call.Agent != "" && !s.call.Plain {
			from = " · from the Explore agent"
		}
		line(" Bash command%s", from)
		line(" What it is for")
		line("%s", strings.Repeat("╌", 60))
		line(" %s", s.cmd)
		line("%s", strings.Repeat("╌", 60))
		line(" Do you want to proceed?")
		line(" %s 1. Yes", mark(1))
		line(" %s 2. Yes, and always allow access to a directory with a long", mark(2))
		line("      name from this project")
		line(" %s 3. No", mark(3))
		line("")
		line(" tab to amend · ctrl+x r to report unwanted prompt · esc to cancel")
	default:
		tabs := "  Ask"
		for _, it := range s.items {
			tabs += "  " + it.Header
			if it.answer() != "" {
				tabs += " ✔"
			}
		}
		if len(s.items) == 1 {
			tabs = "  Ask · " + s.items[0].Header
		} else {
			tabs += "   Submit"
		}
		line("%s", tabs)
		line("")
		if s.tab == len(s.items) {
			for _, it := range s.items {
				line("  %-10s  %s", it.Header+":", it.answer())
			}
			line("")
			line("  ❯ 1. Submit answers")
			line("    2. Cancel")
			line("")
			line("  ↑/↓ to navigate · ←/→ to switch · enter to select · esc to cancel")
			break
		}
		it := s.items[s.tab]
		line("  %s", it.Question)
		box, indent := func(int) string { return "" }, "       "
		if it.MultiSelect {
			indent = "           "
			box = func(row int) string {
				if it.ticked[row] {
					return "[✔] "
				}
				return "[ ] "
			}
		}
		for i, o := range it.Options {
			picked := ""
			if it.picked == i+1 {
				picked = " ✔"
			}
			line("  %s %d. %s%s%s", mark(i+1), i+1, box(i+1), o.Label, picked)
			line("%s%s", indent, o.Description)
		}
		free := len(it.Options) + 1
		text := it.text
		if text == "" {
			text = "Type something else"
		}
		line("  %s %d. %s%s", mark(free), free, box(free), text)
		if it.MultiSelect {
			line("  %s    %s", mark(free+1), map[bool]string{true: "Submit", false: "Next"}[len(s.items) == 1])
		}
		line("")
		if s.cursor == free {
			line("  enter to submit · ctrl+g to edit in VS Code · esc to cancel")
		} else {
			line("  ↑/↓ to navigate · enter to select · esc to cancel")
		}
	}
	fmt.Print(strings.TrimSuffix(b.String(), "\r\n"))
}

// asking is a fake Claude Code in window 1 with calls to make.
type asking struct {
	*term
	dir string
}

// fakeClaudeDir is a directory for a fake Claude Code with calls to make,
// which is the program named claude in it.
func fakeClaudeDir(t *testing.T, calls ...fakeCall) string {
	t.Helper()
	// A short path, so the command fits on one line.
	dir, err := os.MkdirTemp("/tmp", "mx")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	data, err := json.Marshal(calls)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "calls.json"), data, 0o644); err != nil {
		t.Fatal(err)
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(exe, filepath.Join(dir, "claude")); err != nil {
		t.Fatal(err)
	}
	return dir
}

func askWith(t *testing.T, calls ...fakeCall) *asking {
	t.Helper()
	tm := launch(t, 100, 40)
	tm.waitFor(" 1 sh ")
	tm.waitPrompts(1)
	dir := fakeClaudeDir(t, calls...)
	tm.typeLine(fakeClaudeEnv + "=" + dir + " " + dir + "/claude")
	tm.waitFor("to cancel")
	return &asking{term: tm, dir: dir}
}

func (a *asking) read(name string) string {
	a.t.Helper()
	data, err := os.ReadFile(filepath.Join(a.dir, name))
	if err != nil && !os.IsNotExist(err) {
		a.t.Fatal(err)
	}
	return string(data)
}

func (a *asking) touch(name string) {
	a.t.Helper()
	if err := os.WriteFile(filepath.Join(a.dir, name), nil, 0o644); err != nil {
		a.t.Fatal(err)
	}
}
