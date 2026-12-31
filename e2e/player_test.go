package e2e

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/thomassbooth/floe/internal/adapter/hooks"
)

// player is the tests' own binary standing for a coding agent. floe tells
// agents by their process, so all that one says has to come from the same one.
// It runs in a window under the agent's name, or outside every terminal for a
// window whose program is no player.
//
// It does as the lines it reads say, and as the requests on its socket:
//
//	work       take a prompt and work on it
//	ask        ask to run a command
//	fail WHY   take a prompt, whose turn fails
//	draw LOOK  only change what its screen shows
//	title TEXT set its terminal's title
//	permit CMD ask to run a command as Codex, Gemini CLI, Grok, Kimi Code or Qwen Code
//	           does, and show which key answers
//	shows ID   say that it can be resumed with the conversation ID, as Codex does
//	unsaid     take that back
//	start      show what Codex does as it starts: its title works for an instant
//	esc        show that it was interrupted, which runs no hook
//	exit       exit without a word
type player struct {
	kind, session string
	mu            sync.Mutex
	// told is the input of the floe agent observe that it keeps running, if any.
	told io.Writer
	// permits is set while a single key answers.
	permits atomic.Bool
	// answers are the lines that it writes back.
	answers *bufio.Reader
}

const (
	outsidePlayer = "floe-player"
	// playerEnv names one that another player runs.
	playerEnv = "FAKE_PLAYER"
	// plainPlayer as an argument has it start without a hook or a screen of
	// its own. It looks like an option, as a word can be a command that no agent runs.
	plainPlayer = "--plain"
	// serverPlayer as an argument makes it Codex's background server.
	serverPlayer = "app-server"
)

// playerNames are the names it runs under. floe does not know the teller, and
// of aider only its screen.
var playerNames = []string{"claude", "codex", "gemini", "aider", "opencode", "kilo", "teller", "agy", "grok", "letta", "pi", "omp", "kimi", "mastracode", "copilot", "cursor-agent", "droid", "qwen", "qodercli", outsidePlayer}

// playerRequest has a player run a hook of Kind, or the shell command Hook as
// one, or floe with Args, or do as the line Do says, or run another player named
// Run, or Tell floe a line as a plugin would, by a floe that it keeps running.
type playerRequest struct {
	Kind, Input string
	Args        []string
	// Thread is the conversation that floe with Args is run in, as Codex says it.
	Thread string
	// Shell has a shell that is gone at once run floe.
	Shell bool
	// Apart runs it with process IDs of its own, as Codex's sandbox does on Linux.
	Apart   bool
	Dir     string
	Do, Run string

	Hook, Tell string
	// Hear waits for the next answer that floe has the agent take.
	Hear bool
}

type playerReply struct {
	Out, Err string
	Failed   bool
}

// pasteMarks are around a prompt that floe types.
var pasteMarks = strings.NewReplacer("\x1b[200~", "", "\x1b[201~", "")

func playerSocket(runtime, name string) string { return filepath.Join(runtime, "player-"+name) }

// runPlayer reports whether this process is a player, once it is done.
func runPlayer() bool {
	kind := filepath.Base(os.Args[0])
	if !slices.Contains(playerNames, kind) {
		return false
	}
	p := &player{kind: kind, session: fmt.Sprintf("session-%d", os.Getpid())}
	name := os.Getenv(playerEnv)
	if name == "" {
		name = os.Getenv("FLOE_PANE")
	}
	path := playerSocket(os.Getenv("FLOE_RUNTIME_DIR"), name)
	_ = os.Remove(path) // of one that was killed
	l, err := net.Listen("unix", path)
	if err != nil {
		panic(err)
	}
	defer l.Close()
	go p.serve(l)
	switch {
	case kind == outsidePlayer, len(os.Args) > 1 && os.Args[1] == serverPlayer:
	case len(os.Args) > 1 && os.Args[1] == plainPlayer:
		fmt.Printf("agent %d ready\n", os.Getpid())
	default:
		p.hook(playerRequest{Kind: kind, Input: `{"hook_event_name":"SessionStart","source":"startup"}`})
		p.draw("rest")
	}
	if len(os.Args) > 1 && os.Args[1] == mastraPlayer {
		p.asksAsMastra()
		return true
	}
	lines := bufio.NewScanner(os.Stdin)
	lines.Split(func(data []byte, atEOF bool) (int, []byte, error) {
		if p.permits.Load() && len(data) > 0 {
			return 1, data[:1], nil
		}
		return bufio.ScanLines(data, atEOF)
	})
	for lines.Scan() {
		if p.permits.CompareAndSwap(true, false) {
			stty("sane")
			p.draw("work")
			fmt.Printf("picked %q\r\n", lines.Text())
			continue
		}
		p.do(pasteMarks.Replace(lines.Text()))
	}
	return true
}

func (p *player) serve(l net.Listener) {
	for {
		conn, err := l.Accept()
		if err != nil {
			return
		}
		var r playerRequest
		if json.NewDecoder(conn).Decode(&r) == nil {
			_ = json.NewEncoder(conn).Encode(p.answer(r))
		}
		conn.Close()
	}
}

func (p *player) answer(r playerRequest) playerReply {
	switch {
	case r.Do != "":
		p.do(r.Do)
		return playerReply{}
	case r.Run != "":
		return p.run(r.Run)
	case r.Kind != "":
		return p.hook(r)
	case r.Tell != "":
		return p.tell(r.Tell)
	case r.Hear:
		return p.hear()
	case r.Hook != "":
		cmd := exec.Command("sh", "-c", r.Hook)
		cmd.Stdin = strings.NewReader(r.Input)
		return outcome(cmd)
	}
	cmd := exec.Command(os.Getenv("FLOE_BIN"), r.Args...)
	if r.Shell {
		cmd = exec.Command("sh", append([]string{"-c", `"$FLOE_BIN" "$@"; exit $?`, "sh"}, r.Args...)...)
	}
	if r.Apart {
		cmd = exec.Command("unshare", append([]string{"--map-current-user", "--pid", "--fork", "--mount-proc", os.Getenv("FLOE_BIN")}, r.Args...)...)
	}
	cmd.Dir = r.Dir
	if r.Thread != "" {
		cmd.Env = append(os.Environ(), "CODEX_THREAD_ID="+r.Thread)
	}
	return outcome(cmd)
}

func (p *player) tell(line string) playerReply {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.told == nil {
		cmd := exec.Command(os.Getenv("FLOE_BIN"), "agent", "observe", "--kind", p.kind, "--pid", strconv.Itoa(os.Getpid()))
		in, err := cmd.StdinPipe()
		out, outErr := cmd.StdoutPipe()
		if err = errors.Join(err, outErr); err == nil {
			err = cmd.Start()
		}
		if err != nil {
			return playerReply{Err: err.Error(), Failed: true}
		}
		p.told, p.answers = in, bufio.NewReader(out)
	}
	if _, err := fmt.Fprintln(p.told, line); err != nil {
		return playerReply{Err: err.Error(), Failed: true}
	}
	return playerReply{}
}

func (p *player) hear() playerReply {
	if p.answers == nil {
		return playerReply{Err: "it has told floe nothing", Failed: true}
	}
	line, err := p.answers.ReadString('\n')
	if err != nil {
		return playerReply{Err: err.Error(), Failed: true}
	}
	return playerReply{Out: line}
}

func outcome(cmd *exec.Cmd) playerReply {
	var out, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &stderr
	err := cmd.Run()
	return playerReply{Out: out.String(), Err: stderr.String(), Failed: err != nil}
}

// hook runs floe's hook in a shell, as agents do.
func (p *player) hook(r playerRequest) playerReply {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !strings.Contains(r.Input, `"session_id"`) {
		r.Input = fmt.Sprintf(`{"session_id":%q,%s`, p.session, strings.TrimPrefix(r.Input, "{"))
	}
	command := hooks.ClaudeCommand
	switch r.Kind {
	case "codex":
		command = hooks.CodexCommand
	case "kimi":
		command = hooks.KimiCommand
	case "mastracode":
		command = hooks.MastraCommand
	}
	cmd := exec.Command("sh", "-c", strings.Replace(command, "--kind claude", "--kind "+r.Kind, 1))
	cmd.Stdin = strings.NewReader(r.Input)
	cmd.Dir = r.Dir
	return outcome(cmd)
}

// run starts another player in a process of its own, as claude -p does.
func (p *player) run(name string) playerReply {
	exe, err := os.Executable()
	if err != nil {
		return playerReply{Err: err.Error(), Failed: true}
	}
	cmd := exec.Command(exe, plainPlayer)
	cmd.Args[0] = "claude"
	cmd.Env = append(os.Environ(), playerEnv+"="+name)
	_, err = cmd.StdinPipe() // closed as this process ends, which ends it too
	if err == nil {
		err = cmd.Start()
	}
	if err != nil {
		return playerReply{Err: err.Error(), Failed: true}
	}
	go func() { _ = cmd.Wait() }()
	return playerReply{}
}

func (p *player) do(line string) {
	what, rest, _ := strings.Cut(line, " ")
	says := func(input string) { p.hook(playerRequest{Kind: p.kind, Input: input}) }
	// As Claude Code does it, by which floe tells whose turn it is.
	takes := func() { says(fmt.Sprintf(`{"hook_event_name":"UserPromptSubmit","prompt":%q}`, line)) }
	switch what {
	case "work":
		takes()
		p.draw("work")
	case "ask":
		takes()
		says(`{"hook_event_name":"PreToolUse","tool_name":"Bash","tool_use_id":"rm1","tool_input":{"command":"rm -rf build"}}`)
		p.draw("ask")
		says(`{"hook_event_name":"Notification","notification_type":"permission_prompt","message":"Claude needs your permission to use Bash"}`)
	case "fail":
		takes()
		p.draw("work")
		p.draw("rest")
		says(fmt.Sprintf(`{"hook_event_name":"StopFailure","error":"overloaded","last_assistant_message":%q}`, rest))
	case "draw":
		p.draw(rest)
	case "print":
		fmt.Print(rest)
	case "permit":
		stty("-icanon", "-echo")
		p.permits.Store(true)
		p.askFor(rest)
	case "title":
		fmt.Print("\x1b]0;" + rest + "\a")
	case "shows":
		resumable("argv=" + base64.StdEncoding.EncodeToString([]byte("/opt/codex")) + "," +
			base64.StdEncoding.EncodeToString([]byte("resume")) + "," + base64.StdEncoding.EncodeToString([]byte(rest)))
	case "unsaid":
		resumable("clear=1")
	case "start":
		fmt.Print("\x1b]0;⠋ project\a")
		time.Sleep(4 * time.Millisecond)
		fmt.Print("\x1b]0;project\a")
	case "esc":
		p.draw("interrupted")
	case "exit":
		os.Exit(0)
	}
}

func (p *player) askFor(command string) {
	card := codexPermission
	switch p.kind {
	case "gemini":
		card = geminiPermission
	case "grok":
		card = grokPermission
	case "kimi":
		card = kimiPermission
	case "qwen":
		card = qwenPermission
	}
	fmt.Print("\x1b[2J\x1b[H" + strings.ReplaceAll(card, "%s", command))
}

// geminiPermission is the dialog of Gemini CLI 0.74.1 and qwenPermission that of
// Qwen Code 0.31.1, both captured, for commands of 13 characters.
const (
	geminiPermission = "\x1b]0;✋  Action Required (project)\a" +
		"╭────────────────────────────────────────────────╮\r\n" +
		"│ ? Shell  %s                1 of 2 │\r\n" +
		"│ ╭────────────────────────────────────────────╮ │\r\n" +
		"│ │ %s                              │ │\r\n" +
		"│ ╰────────────────────────────────────────────╯ │\r\n" +
		"│ Allow execution of [Shell]?                    │\r\n" +
		"│                                                │\r\n" +
		"│ ● 1. Allow once                                │\r\n" +
		"│   2. Allow for this session                    │\r\n" +
		"│   3. No, suggest changes (esc)                 │\r\n" +
		"╰────────────────────────────────────────────────╯\r\n"
	qwenPermission = "\x1b]0;✳ Qwen - project\a" +
		"  ? Shell %s ←                           █\r\n" +
		"                                                    █\r\n" +
		"     %s                                  █\r\n" +
		"                                                    █\r\n" +
		"   Allow execution of: 'touch'?                     █\r\n" +
		"                                                    █\r\n" +
		"   › 1. Yes, allow once                             █\r\n" +
		"     2. Always allow run 'touch *' commands         █\r\n" +
		"     3. No, suggest changes (esc)                   █\r\n" +
		"                                                    █\r\n" +
		"  ? Shell touch two.txt                             █\r\n\r\n" +
		"  ⠏ Waiting for user confirmation...\r\n"
)

// codexPermission is the prompt of Codex 0.180.0, captured in a floe
// window of 42 columns.
const codexPermission = "  Would you like to run the following\r\n  command?\r\n\r\n  Environment: local\r\n\r\n  Reason: May I?\r\n\r\n  $ %s\r\n\r\n\r\n" +
	"› 1. Yes, proceed (y)\r\n  2. Yes, and don't ask again for commands\r\n     that start with `%s` (p)\r\n" +
	"  3. No, and tell Codex what to do\r\n     differently (esc)\r\n\r\n  Press enter to confirm or esc to cancel"

// grokPermission is the card of Grok Build 1.0.116, captured in a floe window of
// 70 columns.
const grokPermission = "    ◆ Make an empty file…  0.6s ⇣11 [↓][stop]\r\n\r\n  ┃\r\n  ┃  ›  Make an empty file\r\n  ┃  │ %s\r\n  ┃  ← widen scope · e edit pattern\r\n" +
	"  ┃  1 (○) Always allow: %s\r\n  ┃  3 (●) Yes, proceed\r\n  ┃  4 (○) No, reject (type to add feedback)\r\n  ┃  5 (○) Never allow: %s\r\n" +
	"  ┃    (○) Yes, and don't ask again for anything (always-approve\r\n  ┃        mode)\r\n\r\n  1/5:select  │  Tab:next option  │  ←:scope"

// stty is not stopped where the shell has yet to put this program in front, as
// with unstopped. If the program is stopped later, its shell takes the terminal back
// to its own settings, so they are set again when it goes on.
func stty(args ...string) {
	signal.Ignore(syscall.SIGTTOU)
	set := func() error {
		cmd := exec.Command("stty", args...)
		cmd.Stdin = os.Stdin
		return cmd.Run()
	}
	goesOn.Lock()
	defer goesOn.Unlock()
	if goesOn.again == nil {
		continued := make(chan os.Signal, 1)
		signal.Notify(continued, syscall.SIGCONT)
		go func() {
			for range continued {
				goesOn.Lock()
				_ = goesOn.again() // the terminal can be gone by now
				goesOn.Unlock()
			}
		}()
	}
	goesOn.again = set
	if err := set(); err != nil {
		panic(err)
	}
}

// goesOn has what stty last set, for when the program goes on after a stop.
var goesOn struct {
	sync.Mutex
	again func() error
}

func resumable(how string) {
	body := fmt.Sprintf("pid=%d:time=%d:%s", os.Getpid(), time.Now().Unix(), how)
	fmt.Printf("\x1b]7577;%s:mac=%x\x1b\\", body, sha256.Sum256([]byte(body+":"+os.Getenv("OSC7577_TOKEN"))))
}

// draw shows what Claude Code 2.1.332 or Codex 0.180.0 does, or enough of what
// others do for floe to read.
func (p *player) draw(look string) {
	const line = "────────────────\r\n"
	screen := map[string]string{
		"rest":        "\x1b[?2004h\x1b]0;✳ Claude Code\a" + line + "❯ \r\n" + line + "  ⏸ manual mode on\r\n",
		"work":        "\x1b]0;◐ Claude Code\aone\r\ntwo\r\n✻ Counting… (3s)\r\n\r\n" + line + "❯ \r\n" + line + "  ⏸ manual mode on · esc to interrupt\r\n",
		"ask":         "\x1b]0;✳ Claude Code\a Bash command\r\n   rm -rf build\r\n Do you want to proceed?\r\n ❯ 1. Yes\r\n   2. No\r\n Esc to cancel · Tab to amend\r\n",
		"interrupted": "\x1b]0;✳ Claude Code\a  ⎿  Interrupted · What should Claude do instead?\r\n" + line + "❯ \r\n" + line + "  ⏸ manual mode on\r\n",
	}
	switch p.kind {
	case "aider":
		screen = map[string]string{
			"rest": "Applied edit to main.go\r\n> ",
			"work": "> count\r\n░█        Waiting for sonnet",
			"ask":  "make test\r\nAdd main.go to the chat? (Y)es/(N)o/(D)on't ask again [Yes]: ",
		}
	case "opencode":
		screen = map[string]string{
			"rest": "Counted.\r\n\r\n  ┃  Build  GPT-5\r\n  ╹▀▀▀▀▀▀▀▀▀▀▀▀\r\n  ctrl+p commands\r\n",
			"work": "Counting\r\n\r\n  Build  GPT-5\r\n  esc interrupt\r\n",
			"ask":  "△ Permission required\r\n  $ make test\r\n  Allow once   Allow always   Reject\r\n",
		}
	case "copilot":
		const prompt = line + "❯\r\n" + line + " / commands · ? help\r\n"
		screen = map[string]string{
			"rest": "● Counted.\r\n" + prompt,
			"work": " ◉ Counting esc interrupt\r\n" + prompt,
			"ask":  "Do you want to run this command?\r\n❯ 1. Yes\r\n  2. No\r\n↑/↓ navigate · enter select · esc cancel\r\n",
		}
	case "gemini":
		const prompt = line + " >   Type your message or @path/to/file\r\n" + line
		screen = map[string]string{
			"rest": "\x1b]0;◇  Ready (project)\a" + prompt,
			"work": "\x1b]0;✦  Working… (project)\a⠏ Thinking... (esc to cancel, 5s)\r\n" + prompt,
		}
	case "mastracode":
		screen = map[string]string{"rest": mastraRests, "full": mastraFull}
	case "qwen":
		// Claude Code's title at rest is Qwen Code's when it asks.
		screen = map[string]string{
			"rest": "\x1b]0;Qwen - project\a" + line + ">   Type your message or @path/to/file\r\n" + line + "  ? for shortcuts\r\n",
			"work": "\x1b]0;◐ Qwen - project\a⠏ Counting (5s · esc to cancel)\r\n",
		}
	case "droid":
		const box = " Auto (Low)\r\n╭────────────────╮\r\n│ > %-14s│\r\n╰────────────────╯\r\n"
		screen = map[string]string{
			"rest": "⛬  Counted.\r\n" + fmt.Sprintf(box, ""),
			"work": " ⢰ Executing...  (Press ESC to stop)\r\n" + fmt.Sprintf(box, "Enter to steer"),
			"ask":  " Yes, allow\r\n No, cancel\r\n ↑↓ navigate  Enter select  Esc cancel\r\n",
		}
	case "codex":
		const prompt = "\r\n› Ask Codex to do anything\r\n\r\n  gpt-5 high · ~/project\r\n"
		screen = map[string]string{
			"rest": "• Counted.\r\n" + prompt,
			"work": "• Working (5s • esc to interrupt)\r\n" + prompt,
			"ask":  "  Would you like to run the following command?\r\n\r\n  $ rm -rf build\r\n\r\n› 1. Yes, proceed (y)\r\n  2. No (esc)\r\n\r\n  Press enter to confirm or esc to cancel\r\n",
		}
	}
	fmt.Print("\x1b[2J\x1b[H" + screen[look])
}

// playerProgram returns a command that runs a player of a kind in a window.
func playerProgram(t *testing.T, kind string) string {
	t.Helper()
	// A short path, so the command fits on one line.
	dir, err := os.MkdirTemp("/tmp", "mx")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, kind)
	if err := os.Symlink(exe, path); err != nil {
		t.Fatal(err)
	}
	return path
}

// fakeClaude is a Claude Code at rest, with its hooks and screen.
func fakeClaude(t *testing.T) string { return playerProgram(t, "claude") }

// runtime takes the last of several, as programs do: the tests may themselves
// run where one is set.
func (tm *term) runtime() string {
	dir := ""
	for _, v := range tm.env {
		if d, ok := strings.CutPrefix(v, "FLOE_RUNTIME_DIR="); ok {
			dir = d
		}
	}
	return dir
}

// play has the player called name, a pane's number unless another player runs
// it, do as r says. If there is none in that pane, it starts one outside.
func (tm *term) play(name string, r playerRequest) string {
	tm.t.Helper()
	got := tm.tryPlay(name, r)
	if got.Failed {
		tm.t.Fatalf("player %s: %+v: %s%s", name, r, got.Out, got.Err)
	}
	return got.Out
}

// tryPlay is play for what may fail.
func (tm *term) tryPlay(name string, r playerRequest) playerReply {
	tm.t.Helper()
	path := playerSocket(tm.runtime(), name)
	conn, err := net.Dial("unix", path)
	if err != nil {
		tm.startOutside(name)
		deadline := time.Now().Add(10 * time.Second)
		for conn, err = net.Dial("unix", path); err != nil; conn, err = net.Dial("unix", path) {
			if time.Now().After(deadline) {
				tm.t.Fatalf("no player %s: %v", name, err)
			}
			time.Sleep(5 * time.Millisecond)
		}
	}
	defer conn.Close()
	// Longer than any wait that a player is asked for. One that is suspended
	// never replies.
	if err := conn.SetDeadline(time.Now().Add(30 * time.Second)); err != nil {
		tm.t.Fatal(err)
	}
	var got playerReply
	if err := errors.Join(json.NewEncoder(conn).Encode(r), json.NewDecoder(conn).Decode(&got)); err != nil {
		tm.t.Fatalf("player %s: %+v: %v\nprocesses:\n%s\nscreen:\n%s", name, r, err, tm.processes(), tm.screen())
	}
	return got
}

// processes says how what runs in floe's windows is doing.
func (tm *term) processes() string {
	pid, running := serverRunning(tm.t, tm.runtime())
	if !running {
		return "(no server)"
	}
	out, err := exec.Command("ps", "-axo", "pid,ppid,pgid,stat,command").Output()
	if err != nil {
		return err.Error()
	}
	below := map[string]bool{strconv.Itoa(pid): true}
	lines := strings.Split(string(out), "\n")
	var found []string
	for grew := true; grew; {
		grew = false
		for _, line := range lines {
			if f := strings.Fields(line); len(f) > 1 && below[f[1]] && !below[f[0]] {
				below[f[0]], grew = true, true
				found = append(found, line)
			}
		}
	}
	return strings.Join(found, "\n")
}

func (tm *term) startOutside(name string) {
	tm.t.Helper()
	if _, err := strconv.Atoi(name); err != nil {
		return // another player runs it, and it may not listen yet
	}
	exe, err := os.Executable()
	if err != nil {
		tm.t.Fatal(err)
	}
	cmd := exec.Command(exe)
	cmd.Args[0] = outsidePlayer
	cmd.Env = append(slices.Clone(tm.env), "FLOE_PANE="+name, "FLOE_BIN="+binary)
	tm.startUnseen(cmd)
}

// startCodexServer starts the server that Codex's windows share, as the one in
// pane would, or one outside floe if that is "".
func (tm *term) startCodexServer(pane string) {
	tm.t.Helper()
	exe, err := os.Executable()
	if err != nil {
		tm.t.Fatal(err)
	}
	cmd := exec.Command(exe, serverPlayer)
	cmd.Args[0] = "codex"
	cmd.Env = append(slices.Clone(tm.env), playerEnv+"="+serverPlayer, "FLOE_PANE="+pane, "FLOE_BIN="+binary)
	tm.startUnseen(cmd)
	tm.waitUntil("Codex's server to listen", func(string) bool {
		_, err := os.Stat(playerSocket(tm.runtime(), serverPlayer))
		return err == nil
	})
}

func (tm *term) serverHook(conversation, input string) {
	tm.t.Helper()
	tm.play(serverPlayer, playerRequest{Kind: "codex", Input: fmt.Sprintf(`{"session_id":%q,%s`, conversation, strings.TrimPrefix(input, "{"))})
}

// startUnseen starts a program outside every window, until the test ends.
func (tm *term) startUnseen(cmd *exec.Cmd) {
	tm.t.Helper()
	in, err := cmd.StdinPipe()
	if err != nil {
		tm.t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		tm.t.Fatal(err)
	}
	tm.t.Cleanup(func() {
		_ = in.Close()
		_ = cmd.Wait()
	})
}

// hook runs floe's Claude Code hook from the agent in pane, and returns what it
// adds to the agent's context.
func (tm *term) hook(pane int, input string) string {
	tm.t.Helper()
	return tm.play(strconv.Itoa(pane), playerRequest{Kind: "claude", Input: input})
}

func (tm *term) codexHook(pane int, input string) {
	tm.t.Helper()
	tm.play(strconv.Itoa(pane), playerRequest{Kind: "codex", Input: input})
}

func reportArgs(state, kind, message string) []string {
	args := []string{"agent", "report", state, "--kind", kind}
	if message != "" {
		args = append(args, "--message", message)
	}
	return args
}

// reportFrom reports a state from the agent in pane, so no client sees it as
// input.
func (tm *term) reportFrom(pane int, state, kind, message string) {
	tm.t.Helper()
	tm.play(strconv.Itoa(pane), playerRequest{Args: reportArgs(state, kind, message)})
}

// does has the agent in pane do as a line says, without typing it.
func (tm *term) does(pane int, line string) {
	tm.t.Helper()
	tm.play(strconv.Itoa(pane), playerRequest{Do: line})
}
