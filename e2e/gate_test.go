package e2e

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	wire "github.com/thomassbooth/floe/internal/gate"
)

// inSandbox runs floe with what a sandbox leaves it: its window's gate and nothing else of floe.
const inSandbox = `env -u FLOE -u FLOE_PANE -u FLOE_RUNTIME_DIR -u XDG_STATE_HOME "$FLOE_BIN" `

func TestAnAgentInASandboxReachesFloeByItsGate(t *testing.T) {
	t.Parallel()
	tm := startPlayer(t, "claude", "HOOKING "+plainPlayer, "ready")
	tm.leaveWindow()
	hook := func(input string) string {
		t.Helper()
		return tm.play("1", playerRequest{Hook: inSandbox + "agent report --hook --kind claude", Input: input})
	}
	run := func(command string) string {
		t.Helper()
		return tm.play("1", playerRequest{Hook: inSandbox + command + " 2>&1 || true"})
	}

	if out := hook(`{"session_id":"s1","hook_event_name":"SessionStart","source":"startup"}`); !strings.Contains(out, "You are in a window of floe") {
		t.Errorf("the agent is not told of floe: %q", out)
	}
	hook(`{"session_id":"s1","hook_event_name":"UserPromptSubmit","prompt":"fix the login"}`)
	tm.waitStatusOf("1:1", "claude  working")
	if out := run(`agent describe "Fixing the login"`) + run("rename-window login"); out != "" {
		t.Errorf("they say %q", out)
	}
	tm.waitUntil("the description", func(string) bool {
		return strings.Contains(tm.mustFloe("agent", "list", "--json", "--sandbox-text"), "Fixing the login")
	})
	tm.waitFor(" 1 login ")
	hook(`{"session_id":"s1","hook_event_name":"Stop","background_tasks":[]}`)
	tm.waitStatusOf("1:1", "claude  done")
	if out := run("agent list"); !strings.Contains(out, "1:1") {
		t.Errorf("it does not see itself: %q", out)
	}

	for command, says := range map[string]string{
		"":                       "a sandbox does not allow floe without a command",
		"new -d -s other":        "a sandbox does not allow floe new",
		"kill-server":            "a sandbox does not allow floe kill-server",
		"msg focus-window -t 1":  "a sandbox does not allow floe focus-window",
		"read -t 1:2":            "no such window",
		"read":                   "was started by hand in the user's own shell",
		"split-right -- sleep 9": "floe starts sandboxes with fsb, which is not installed",
	} {
		if out := run(command); !strings.Contains(out, says) {
			t.Errorf("floe %s says %q, not %q", command, out, says)
		}
	}
	tm.waitFor(" 2 sh ")
}

// An agent that floe has no hooks for reports by its own.
func TestAnUnknownAgentInASandboxIsFollowed(t *testing.T) {
	t.Parallel()
	tm := startTeller(t)
	observes := func(lines ...string) {
		t.Helper()
		if out := tm.play("1", playerRequest{Hook: inSandbox + "agent observe --kind teller --pid $PPID --conversation c1", Input: strings.Join(lines, "\n")}); out != "" {
			t.Errorf("the hook printed %q", out)
		}
	}
	observes(`{"event":"started"}`, `{"event":"turn_started","turn":"t1"}`)
	tm.waitStatusOf("1:1", "teller  working")
	observes(`{"event":"asked","turn":"t1","request":"r1","kind":"permission","text":"Run make?"}`)
	tm.waitStatusOf("1:1", "teller  blocked")
	tm.waitAsks("Run make?")
}

// intruder speaks to a gate as any program in a sandbox can, without floe's own client.
type intruder struct {
	net.Conn
	t       *testing.T
	replies *bufio.Scanner
	id      uint64
}

// gatePath has the shell in front say where its window's gate is.
func (tm *term) gatePath() string {
	tm.t.Helper()
	file := filepath.Join(tm.t.TempDir(), "gate")
	tm.typeLine(fmt.Sprintf(`printf %%s "$FLOE_GATE" > %s.new; mv %s.new %s`, file, file, file))
	var path []byte
	tm.waitUntil("the gate's path", func(string) bool {
		var err error
		path, err = os.ReadFile(file)
		return err == nil
	})
	return string(path)
}

func intrude(t *testing.T, path string) *intruder {
	t.Helper()
	conn, err := net.Dial("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	if err := conn.SetDeadline(time.Now().Add(patience)); err != nil {
		t.Fatal(err)
	}
	return &intruder{Conn: conn, t: t, replies: wire.Lines(conn, wire.MaxReply)}
}

func (i *intruder) ask(r wire.Request) wire.Reply {
	i.t.Helper()
	i.id++
	line, err := wire.EncodeRequest(i.id, r)
	if err != nil {
		i.t.Fatal(err)
	}
	if _, err := i.Write(line); err != nil {
		i.t.Fatal(err)
	}
	return i.hears()
}

func (i *intruder) hears() wire.Reply {
	i.t.Helper()
	if !i.replies.Scan() {
		i.t.Fatalf("the gate hung up: %v", i.replies.Err())
	}
	_, reply, err := wire.DecodeReply(i.replies.Bytes())
	if err != nil {
		i.t.Fatal(err)
	}
	return reply
}

// confinedTo fails unless the intruder sees one window only, and gets nowhere with the others.
func (i *intruder) confinedTo(own int, others ...int) {
	i.t.Helper()
	sees := func() {
		i.t.Helper()
		list, ok := i.ask(wire.ListWindows{}).(wire.WindowList)
		if !ok || len(list.Windows) != 1 || list.Windows[0].ID != own || !list.Windows[0].Yours {
			i.t.Errorf("it sees %+v, not window %d alone", list, own)
		}
	}
	sees()
	for _, other := range others {
		// It is who the server knows it to be, whatever it says.
		i.ask(wire.FromWindow{Window: other})
		sees()
		for _, r := range []wire.Request{
			wire.ReadWindow{Window: other},
			wire.RunCommand{Window: other, Command: "echo intruded"},
			wire.SendKeys{Window: other, Keys: []wire.Key{{Text: "intruded"}}},
			wire.CloseWindow{Window: other},
			wire.RenameWindow{Window: other, Name: "intruded"},
			wire.PromptAgent{Window: other, Text: "intruded"},
			wire.AskAgent{Window: other, Question: "intruded"},
			wire.GiveTask{Window: other, Name: "intruded", Prompt: "intruded"},
		} {
			if reply, refused := i.ask(r).(wire.Refused); !refused {
				i.t.Errorf("%T to window %d: %+v", r, other, reply)
			}
		}
	}
}

func TestAnIntruderGetsNowhereThroughAGate(t *testing.T) {
	t.Parallel()
	tm := launch(t, 120, 30)
	tm.waitPrompts(1)
	path := tm.gatePath()
	tm.prefix("|")
	tm.waitPrompts(2)
	tm.typeLine("echo secret-$((40+2))")
	tm.waitFor("secret-42")

	i := intrude(t, path)
	i.confinedTo(1, 2, 3, 99)
	if reply, refused := i.ask(wire.OpenWindow{Dir: "/", Command: []string{"/bin/sh"}}).(wire.Refused); !refused {
		t.Errorf("it opened a window: %+v", reply)
	}
	if _, err := fmt.Fprintln(i, `{"v":1,"id":7,"do":"focus_window","with":{"window":1}}`); err != nil {
		t.Fatal(err)
	}
	if reply, refused := i.hears().(wire.Refused); !refused || reply.Code != wire.Unknown {
		t.Errorf("asked to move the focus it hears: %+v", reply)
	}
	// A name cannot pass for the mark of a sandbox, which comes before the number.
	i.ask(wire.RenameWindow{Name: "▣ 1 safe"})
	tm.waitFor("─ 1 ▣ 1 safe")
	// What is typed still goes to the window that the user is in.
	tm.typeLine(`echo "in-$FLOE_PANE"`)
	tm.waitFor("in-2")
	if s := tm.screen(); strings.Contains(s, "intruded") {
		t.Errorf("it got through:\n%s", s)
	}

	// It opens all the connections that it can, and more.
	for range 100 {
		conn := intrude(t, path)
		go func() { _, _ = io.WriteString(conn, strings.Repeat("{}\n", 1000)) }()
	}
	tm.typeLine("echo still-$((40+2))")
	tm.waitFor("still-42")
	if r, ok := intrude(t, path).hears().(wire.Refused); !ok || r.Code != wire.TooMany {
		t.Errorf("one connection too many hears %+v", r)
	}
}

func TestAGateIsStillAGateAfterAnUpgrade(t *testing.T) {
	t.Parallel()
	var path string
	var before os.FileInfo
	var from *intruder
	u := beforeUpgrade(t, func(tm *term) {
		path = tm.gatePath()
		tm.prefix("|")
		tm.waitPrompts(2)
		var err error
		if before, err = os.Stat(path); err != nil {
			t.Fatal(err)
		}
		from = intrude(t, path)
		from.confinedTo(1, 2)
	})
	pid := u.pid()
	tm := launchWith(t, u.options)
	tm.waitPrompts(2)
	if u.pid() != pid || !strings.Contains(u.log(), "taking over from floe v1.0.0") {
		t.Fatalf("the server was not handed over:\n%s", u.log())
	}
	// A sandbox has the very file, not its path.
	if after, err := os.Stat(path); err != nil || !os.SameFile(before, after) {
		t.Fatalf("the gate's file is another one (%v)", err)
	}
	if from.replies.Scan() || errors.Is(from.replies.Err(), os.ErrDeadlineExceeded) {
		t.Error("a connection to the old server goes on")
	}
	i := intrude(t, path)
	i.confinedTo(1, 2)
	if _, ok := i.ask(wire.RenameWindow{Name: "inside"}).(wire.Done); !ok {
		t.Error("it cannot name its own window")
	}
	tm.waitFor(" 1 inside ")
	// The new server has gates for new windows too, and ends each with its window.
	tm.prefix("|")
	tm.waitPrompts(2)
	next := tm.gatePath()
	intrude(t, next).confinedTo(3, 1, 2)
	tm.typeLine("exit")
	tm.waitUntil("the gate to go with its window", func(string) bool {
		_, err := os.Stat(next)
		return errors.Is(err, os.ErrNotExist)
	})
	// What still has its path gets to no window that opens later.
	tm.prefix("|")
	tm.waitPrompts(2)
	if later := tm.gatePath(); later == next {
		t.Error("a later window has the same gate")
	}
	if conn, err := net.Dial("unix", next); err == nil {
		conn.Close()
		t.Error("the gate of a window that closed still answers")
	}
}

func TestAGateDoesNotReadFoldersOutsideForTheSandbox(t *testing.T) {
	t.Parallel()
	private := t.TempDir()
	if err := os.Mkdir(filepath.Join(private, ".git"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(private, ".git", "HEAD"), []byte("ref: refs/heads/secret-merger\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	tm := launchWith(t, options{w: 120, h: 30, sidebar: true})
	tm.waitPrompts(1)
	path := tm.gatePath()
	tm.typeLine(playerProgram(t, "claude") + " " + plainPlayer)
	tm.waitFor("ready")

	i := intrude(t, path)
	i.ask(wire.Observe{Agent: "claude", Dir: private, Events: []wire.Event{{What: wire.Began, Conversation: "c1"}, {What: wire.PromptTaken, Conversation: "c1"}}})
	list := ""
	tm.waitUntil("floe to have looked where the agent works", func(string) bool {
		list = tm.mustFloe("agent", "list", "--json", "--sandbox-text")
		return strings.Contains(list, `"dir"`)
	})
	tm.staysFor(time.Second, "the branch to stay unread", func() bool {
		told := fmt.Sprintf("%+v", i.ask(wire.ListWindows{}))
		list = tm.mustFloe("agent", "list", "--json", "--sandbox-text")
		return !strings.Contains(told+list+tm.screen(), "secret-merger")
	})
}
