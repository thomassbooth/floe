package e2e

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestAnAgentReportShowsOnItsWindow(t *testing.T) {
	t.Parallel()
	tm := launch(t, 100, 30)
	tm.waitFor(" 1 sh ")
	tm.waitPrompts(1)

	tm.typeLine(binary + " agent report working --kind claude; echo code=$?")
	tm.waitFor("code=0")
	tm.typeLine(binary + " agent report asleep; echo code=$?")
	tm.waitFor("code=2")
	tm.waitFor(`unknown agent state "asleep"`)
}

type ran struct {
	stdout, stderr string
	code           int
}

// floe runs floe against this terminal's server from outside floe, as a
// script in another terminal would.
func (tm *term) floe(stdin string, args ...string) ran {
	tm.t.Helper()
	return tm.floeWith(tm.env, stdin, args...)
}

// floeIn runs floe as a program in the pane does.
func (tm *term) floeIn(pane int, args ...string) ran {
	tm.t.Helper()
	return tm.floeWith(append(slices.Clone(tm.env), fmt.Sprintf("FLOE_PANE=%d", pane)), "", args...)
}

func (tm *term) floeWith(env []string, stdin string, args ...string) ran {
	tm.t.Helper()
	return tm.floeAt("", env, stdin, args...)
}

// floeLimit is how long floe may take to run with args. One with a --timeout of its own
// has a moment beyond that, so that it is floe that says what did not happen.
func floeLimit(args []string) time.Duration {
	limit := patience
	if i := slices.Index(args, "--timeout"); i >= 0 && i+1 < len(args) {
		if own, err := time.ParseDuration(args[i+1]); err == nil {
			limit = max(limit, own+5*time.Second)
		}
	}
	return limit
}

// floeAt runs floe in a directory, or in that of the tests if dir is "".
func (tm *term) floeAt(dir string, env []string, stdin string, args ...string) ran {
	tm.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), floeLimit(args))
	defer cancel()
	cmd := exec.CommandContext(ctx, cmp.Or(tm.binary, binary), args...)
	cmd.Dir, cmd.Env = dir, env
	cmd.Stdin = strings.NewReader(stdin)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	var exit *exec.ExitError
	if err != nil && !errors.As(err, &exit) {
		tm.t.Fatalf("floe %v: %v", args, err)
	}
	if ctx.Err() != nil {
		tm.t.Fatalf("floe %v did not finish: %s", args, stderr.String())
	}
	return ran{stdout: stdout.String(), stderr: stderr.String(), code: cmd.ProcessState.ExitCode()}
}

func (tm *term) mustFloe(args ...string) string {
	tm.t.Helper()
	r := tm.floe("", args...)
	if r.code != 0 {
		tm.t.Fatalf("floe %v exited %d: %s", args, r.code, r.stderr)
	}
	return r.stdout
}

// report has the agent in pane say its state from outside its window, whose
// program goes on. Only after hold does the agent last.
func (tm *term) report(pane int, args ...string) {
	tm.t.Helper()
	cmd := exec.Command(binary, append([]string{"agent", "report"}, args...)...)
	cmd.Env = append(slices.Clone(tm.env), fmt.Sprintf("FLOE_PANE=%d", pane))
	if out, err := cmd.CombinedOutput(); err != nil {
		tm.t.Fatalf("report %v: %v: %s", args, err, out)
	}
}

func (tm *term) expectExit(code int, says string, args ...string) {
	tm.t.Helper()
	r := tm.floe("", args...)
	if r.code != code || !strings.Contains(r.stderr, says) {
		tm.t.Fatalf("floe %v: exit %d, %q; want exit %d saying %q", args, r.code, r.stderr, code, says)
	}
}

// fakeAgent writes a script that plays a coding agent: it answers each line
// with "got: LINE", "block" leaves it blocked with a question, and "quit"
// ends it.
func fakeAgent(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "fake-agent")
	writeProgram(t, path, `report() { "$FLOE_BIN" agent report "$@" --kind fake; }
report idle
echo "fake agent ready"
while IFS= read -r line; do
	report working
	case "$line" in
	quit) exit 0 ;;
	block) report blocked --message "Allow it?"; continue ;;
	esac
	echo "got: $line"
	report idle
done
`)
	return path
}

func TestAgentListShowsWhatAgentsReport(t *testing.T) {
	t.Parallel()
	tm := launch(t, 100, 30)
	tm.waitFor(" 1 sh ")
	tm.waitPrompts(1)

	if out := tm.mustFloe("agent", "list"); strings.Count(out, "\n") != 1 {
		t.Fatalf("with no agents the list should be just its header:\n%s", out)
	}
	tm.hold()
	tm.report(1, "blocked", "--kind", "claude", "--message", "Allow rm?")

	out := tm.mustFloe("agent", "list")
	if !strings.Contains(out, "1:1") || !strings.Contains(out, "claude  blocked") || !strings.Contains(out, "Allow rm?") {
		t.Fatalf("list:\n%s", out)
	}
	var list []struct {
		Target, Kind, State, Status, Message string
	}
	if err := json.Unmarshal([]byte(tm.mustFloe("agent", "list", "--json")), &list); err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0].Target != "1:1" || list[0].State != "blocked" || list[0].Message != "Allow rm?" {
		t.Fatalf("list --json: %+v", list)
	}

	// Once it says it has exited, it is no longer listed.
	tm.report(1, "none")
	if out := tm.mustFloe("agent", "list"); strings.Contains(out, "1:1") {
		t.Fatalf("the agent should be gone:\n%s", out)
	}
	if out := tm.mustFloe("agent", "list", "--all"); !strings.Contains(out, "1:1") {
		t.Fatalf("--all should list every window:\n%s", out)
	}
}

func TestAgentStartPromptReadAndWait(t *testing.T) {
	t.Parallel()
	tm := launch(t, 100, 30)
	tm.waitFor(" 1 sh ")
	tm.waitPrompts(1)

	target := strings.TrimSpace(tm.mustFloe("agent", "start", "--name", "fake", "--", fakeAgent(t)))
	if target != "1:2" {
		t.Fatalf("start printed %q, want 1:2", target)
	}
	tm.waitFor(" 2 fake ")
	tm.waitFor("fake agent ready")
	tm.mustFloe("agent", "wait", target, "--until", "idle", "--timeout", patienceFlag)

	// The prompt is typed in, and --wait sees it through.
	tm.mustFloe("agent", "prompt", target, "hello there", "--wait", "--timeout", patienceFlag)
	tm.waitFor("got: hello there")
	if out := tm.mustFloe("agent", "read", target); !strings.Contains(out, "got: hello there") || strings.HasSuffix(out, " \n") {
		t.Fatalf("read:\n%q", out)
	}
	if out := tm.mustFloe("agent", "read", target, "--lines", "1"); out != "got: hello there\n" {
		t.Fatalf("read --lines 1: %q", out)
	}

	// A blocked agent ends a wait for it to finish, and refuses prompts.
	tm.expectExit(4, "Allow it?", "agent", "prompt", target, "block", "--wait", "--timeout", patienceFlag)
	tm.expectExit(4, "blocked", "agent", "prompt", target, "anything")
	tm.expectExit(4, "Allow it?", "agent", "wait", target, "--until", "done")

	// The agent exits and its window closes.
	tm.typeLine("quit") // it has focus, and a blocked agent takes no prompts
	tm.mustFloe("agent", "wait", target, "--until", "exit", "--timeout", patienceFlag)
	tm.waitUntil("window 2 to close", func(s string) bool { return !strings.Contains(s, " 2 fake ") })
	tm.expectExit(1, "no such window", "agent", "read", target)
}

func TestAgentStartWithAPromptWaitsForTheAgentToBeReady(t *testing.T) {
	t.Parallel()
	tm := launch(t, 100, 30)
	tm.waitFor(" 1 sh ")
	tm.waitPrompts(1)

	out := tm.mustFloe("agent", "start", "--prompt", "first task", "--wait", fakeAgent(t))
	if strings.TrimSpace(out) != "1:2" {
		t.Fatalf("start printed %q", out)
	}
	tm.waitFor("got: first task")
}

func TestAgentStartWithoutFocusLeavesTheUserTyping(t *testing.T) {
	t.Parallel()
	tm := launch(t, 100, 30)
	tm.waitFor(" 1 sh ")
	tm.waitPrompts(1)

	out := tm.mustFloe("agent", "start", "--no-focus", "--name", "helper", "--prompt", "background task", "--wait", fakeAgent(t))
	if strings.TrimSpace(out) != "1:2" {
		t.Fatalf("start printed %q", out)
	}
	if got := tm.mustFloe("agent", "read", "1:2"); !strings.Contains(got, "got: background task") {
		t.Fatalf("the agent should have its prompt:\n%s", got)
	}
	// It opened behind window 1, which kept focus.
	tm.waitStatus(" 1  2 ")
	tm.typeLine("echo still-mine")
	tm.waitFor("still-mine")
	if s := tm.screen(); strings.Contains(s, "╭─ 2 helper") || !strings.HasPrefix(s, "╭─ ") {
		t.Fatalf("window 1 should stay in front:\n%s", s)
	}
}

func TestAgentWaitFollowsAnotherWindow(t *testing.T) {
	t.Parallel()
	tm := launch(t, 100, 30)
	tm.waitFor(" 1 sh ")
	tm.waitPrompts(1)
	tm.hold()
	tm.report(1, "idle", "--kind", "claude")

	tm.expectExit(124, "timed out waiting for 1:1 to be working", "agent", "wait", "1:1", "--until", "working", "--timeout", "200ms")

	done := make(chan ran, 1)
	go func() { done <- tm.floe("", "agent", "wait", "1", "--until", "working", "--timeout", patienceFlag) }()
	tm.report(1, "working", "--kind", "claude")
	select {
	case r := <-done:
		if r.code != 0 {
			t.Fatalf("wait exited %d: %s", r.code, r.stderr)
		}
	case <-time.After(patience):
		t.Fatal("wait did not return")
	}
}

// agentEvents follows floe agent events --json, with more flags if given. Each call of the function it
// returns gives the next event.
func (tm *term) agentEvents(flags ...string) func() map[string]any {
	t := tm.t
	t.Helper()
	cmd := exec.Command(binary, append([]string{"agent", "events", "--json"}, flags...)...)
	cmd.Env = tm.env
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cmd.Process.Kill(); cmd.Wait() })
	lines := make(chan map[string]any)
	go func() {
		sc := bufio.NewScanner(stdout)
		for sc.Scan() {
			var ev map[string]any
			if json.Unmarshal(sc.Bytes(), &ev) == nil {
				lines <- ev
			}
		}
		close(lines)
	}()
	return func() map[string]any {
		t.Helper()
		select {
		case ev, ok := <-lines:
			if !ok {
				t.Fatal("events ended")
			}
			return ev
		case <-time.After(patience):
			t.Fatal("no event")
		}
		return nil
	}
}

func TestAgentEventsStreamsChanges(t *testing.T) {
	t.Parallel()
	tm := launch(t, 100, 30)
	tm.waitFor(" 1 sh ")
	tm.waitPrompts(1)
	tm.hold()
	tm.report(1, "idle", "--kind", "claude")

	next := tm.agentEvents()

	// First the agent as it is now, then each change.
	if ev := next(); ev["target"] != "1:1" || ev["state"] != "idle" {
		t.Fatalf("first event: %v", ev)
	}
	tm.report(1, "blocked", "--kind", "claude", "--message", "May I?")
	if ev := next(); ev["state"] != "blocked" || ev["message"] != "May I?" {
		t.Fatalf("second event: %v", ev)
	}
	tm.report(1, "none")
	if ev := next(); ev["state"] != "none" {
		t.Fatalf("third event: %v", ev)
	}
}

func TestAgentJSONSaysWhereAnAgentWorksAndWhatItStarted(t *testing.T) {
	t.Parallel()
	repo, err := os.MkdirTemp("/tmp", "mx")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(repo) })
	// The system resolves symlinks, such as macOS's /tmp.
	if repo, err = filepath.EvalSymlinks(repo); err != nil {
		t.Fatal(err)
	}

	tm := launchWith(t, options{w: 120, h: 30, sidebar: true})
	tm.waitFor(" 1 sh ")
	tm.waitPrompts(1)
	tm.typeLine("cd " + repo + " && " + fakeClaude(t))
	tm.waitUntil("the directory to be known", func(string) bool { return strings.Contains(tm.mustFloe("agent", "list", "--json"), repo) })

	next := tm.agentEvents()
	ev := next()
	if _, ok := ev["branch"]; ok || ev["dir"] != repo {
		t.Fatalf("in no repository, want dir %s and no branch: %v", repo, ev)
	}
	if _, ok := ev["subagents"]; ok {
		t.Fatalf("want no subagents: %v", ev)
	}

	// None of these change the agent's status, yet each prints an event.
	head := filepath.Join(repo, ".git", "HEAD")
	if err := os.Mkdir(filepath.Dir(head), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(head, []byte("ref: refs/heads/fix-login\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if ev := next(); ev["branch"] != "fix-login" || ev["dir"] != repo || ev["status"] != "idle" {
		t.Fatalf("after a checkout: %v", ev)
	}
	tm.hook(1, `{"hook_event_name":"UserPromptSubmit","prompt":"fix the login bug"}`)
	if ev := next(); ev["status"] != "working" {
		t.Fatalf("after a prompt: %v", ev)
	}
	tm.hook(1, `{"hook_event_name":"PreToolUse","tool_name":"Agent","tool_use_id":"t1","tool_input":{"description":"Map the auth flow","subagent_type":"Explore","prompt":"...","run_in_background":true}}`)
	tm.hook(1, `{"hook_event_name":"SubagentStart","agent_id":"a1","agent_type":"Explore"}`)
	subagent := func(ev map[string]any) map[string]any {
		t.Helper()
		list, _ := ev["subagents"].([]any)
		if len(list) != 1 || ev["status"] != "working" {
			t.Fatalf("want a working agent with one subagent: %v", ev)
		}
		return list[0].(map[string]any)
	}
	s := subagent(next())
	if s["id"] != "a1" || s["kind"] != "Explore" || s["description"] != "Map the auth flow" || s["state"] != "working" {
		t.Fatalf("a subagent that started: %v", s)
	}
	if _, err := time.Parse(time.RFC3339, fmt.Sprint(s["since"])); err != nil {
		t.Fatal(err)
	}
	tm.hook(1, `{"hook_event_name":"PostToolUse","tool_name":"Agent","tool_use_id":"t1","tool_input":{"description":"Map the auth flow","subagent_type":"Explore"},"tool_response":{"isAsync":true,"status":"async_launched","agentId":"a1","description":"Map the auth flow"}}`)
	tm.hook(1, `{"hook_event_name":"SubagentStop","agent_id":"a1","agent_type":"Explore"}`)
	if s := subagent(next()); s["id"] != "a1" || s["state"] != "idle" {
		t.Fatalf("a finished subagent: %v", s)
	}

	out := tm.mustFloe("agent", "list", "--json")
	t.Logf("list --json:\n%s", out)
	var list []map[string]any
	if err := json.Unmarshal([]byte(out), &list); err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0]["dir"] != repo || list[0]["branch"] != "fix-login" {
		t.Fatalf("list --json:\n%s", out)
	}
	if s := subagent(list[0]); s["state"] != "idle" {
		t.Fatalf("list --json:\n%s", out)
	}
}

func TestAgentHookReportsQuietly(t *testing.T) {
	t.Parallel()
	tm := launch(t, 100, 30)
	tm.waitFor(" 1 sh ")
	tm.waitPrompts(1)
	tm.hold()

	tm.hook(1, `{"session_id":"c1","hook_event_name":"UserPromptSubmit"}`)
	notification := `{"session_id":"c1","hook_event_name":"Notification","notification_type":"permission_prompt","message":"Claude needs your permission to use Bash"}`
	input := filepath.Join(t.TempDir(), "notification.json")
	if err := os.WriteFile(input, []byte(notification), 0o644); err != nil {
		t.Fatal(err)
	}
	if said := tm.hook(1, notification); said != "" {
		t.Errorf("the hook printed %q, which the agent would read", said)
	}
	out := tm.mustFloe("agent", "list")
	if !strings.Contains(out, "claude  blocked") || !strings.Contains(out, "Claude needs your permission to use Bash") {
		t.Fatalf("list:\n%s", out)
	}

	// Outside floe, or with no server, a hook does nothing and says nothing.
	if r := tm.floe(notification, "agent", "report", "--hook", "--kind", "claude"); r.code != 0 || r.stdout+r.stderr != "" {
		t.Fatalf("outside floe: %+v", r)
	}
	tm.interrupt()
	tm.waitPrompts(1)
	tm.typeLine("FLOE=/nonexistent " + binary + " agent report --hook < " + input + "; echo gone=$?")
	tm.waitFor("gone=0")
	tm.typeLine(binary + " agent report --hook --bogus < " + input + "; echo bad=$?")
	tm.waitFor("bad=0")
}

func TestAgentErrorsForUnknownTargets(t *testing.T) {
	t.Parallel()
	tm := launch(t, 100, 30)
	tm.waitFor(" 1 sh ")
	tm.waitPrompts(1)

	tm.expectExit(1, `"nope:9": no such window`, "agent", "read", "nope:9")
	tm.expectExit(1, "no such window", "agent", "wait", "7")
	tm.expectExit(1, "no such window", "agent", "prompt", "1:7", "hi")
	tm.expectExit(1, "not inside floe", "agent", "read")
	tm.expectExit(2, "--until takes", "agent", "wait", "1:1", "--until", "soon")
	tm.expectExit(2, "unknown agent command", "agent", "frobnicate")
}

func TestAgentStartInAWorktree(t *testing.T) {
	t.Parallel()
	tm := launch(t, 100, 30)
	tm.waitFor(" 1 sh ")
	tm.waitPrompts(1)

	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	repo := filepath.Join(base, "app")
	git := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", base, "-c", "user.name=t", "-c", "user.email=t@example.com"}, args...)...)
		cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_CONFIG_NOSYSTEM=1")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
	}
	git("init", "-q", "-b", "main", repo)
	git("-C", repo, "commit", "-q", "--allow-empty", "-m", "first")

	where := filepath.Join(base, "where")
	r := tm.floe("", "agent", "start", "--dir", repo, "--worktree", "fix/login", "--", "/bin/sh", "-c", "pwd > "+where+"; exec sleep 60")
	if r.code != 0 || strings.TrimSpace(r.stdout) != "1:2" || !strings.Contains(r.stderr, "new branch fix/login") {
		t.Fatalf("start: %+v", r)
	}
	tm.waitFor(" 2 fix/login ")
	want := filepath.Join(base, "app-worktrees", "fix-login")
	waitForFile(t, where, want+"\n")

	// Deleted by hand, a worktree stays on git's list.
	if err := os.RemoveAll(want); err != nil {
		t.Fatal(err)
	}
	again := filepath.Join(base, "again")
	r = tm.floe("", "agent", "start", "--dir", repo, "--worktree", "fix/login", "--", "/bin/sh", "-c", "pwd > "+again+"; exec sleep 60")
	if r.code != 0 || !strings.Contains(r.stderr, "made a worktree for branch fix/login") {
		t.Fatalf("start once the worktree was deleted: %+v", r)
	}
	waitForFile(t, again, want+"\n")
}

func waitForFile(t *testing.T, path, want string) {
	t.Helper()
	deadline := time.Now().Add(patience)
	for {
		got, _ := os.ReadFile(path)
		if string(got) == want {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("%s holds %q, want %q", path, got, want)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// hookStatus is what floe agent status says, whatever its columns are.
func (tm *term) hookStatus() string {
	tm.t.Helper()
	return strings.Join(strings.Fields(tm.mustFloe("agent", "status")), " ")
}

func TestAgentInstallClaudeHooks(t *testing.T) {
	t.Parallel()
	tm := launch(t, 100, 30)
	tm.waitFor(" 1 sh ")
	dir := t.TempDir()
	tm.env = append(tm.env, "CLAUDE_CONFIG_DIR="+dir)
	settings := filepath.Join(dir, "settings.json")
	const mine = `{"model": "opus", "hooks": {}}`
	if err := os.WriteFile(settings, []byte(mine), 0o644); err != nil {
		t.Fatal(err)
	}

	if out := tm.hookStatus(); !strings.Contains(out, `until "floe agent install NAME": claude`) || !strings.Contains(out, "server: running, 0 agents") {
		t.Fatalf("status:\n%s", out)
	}
	if out := tm.mustFloe("agent", "install", "claude"); !strings.Contains(out, "Added floe's hooks to "+settings) {
		t.Fatalf("install:\n%s", out)
	}
	if out := tm.hookStatus(); !strings.Contains(out, "claude hooks: installed") {
		t.Fatalf("status:\n%s", out)
	}
	if out := tm.mustFloe("agent", "install", "claude"); !strings.Contains(out, "already") {
		t.Fatalf("second install:\n%s", out)
	}
	tm.mustFloe("agent", "uninstall", "claude")
	if got, _ := os.ReadFile(settings); string(got) != mine {
		t.Fatalf("after uninstall: %q", got)
	}
	tm.expectExit(2, "nothing to install for \"amp\"", "agent", "install", "amp")
}

// putClaude puts a claude in dir that only tells its version, or fails if that
// is empty. Another call changes the version.
func putClaude(dir, version string) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	says := ""
	if version != "" {
		says = version + " (Claude Code)\n"
	}
	if err := os.WriteFile(filepath.Join(dir, "version"), []byte(says), 0o644); err != nil {
		return err
	}
	path := filepath.Join(dir, "claude")
	if _, err := os.Stat(path); err == nil {
		return nil
	}
	return putProgram(path, "[ \"$*\" = --version ] && [ -s '"+dir+"/version' ] && cat '"+dir+"/version'\n")
}

func TestAgentInstallGoesByTheVersionOfClaudeCode(t *testing.T) {
	t.Parallel()
	tm := launch(t, 100, 30)
	tm.waitFor(" 1 sh ")
	config, bin := t.TempDir(), t.TempDir()
	tm.env = append(tm.env, "CLAUDE_CONFIG_DIR="+config, "PATH="+bin+":"+os.Getenv("PATH"))
	settings := filepath.Join(config, "settings.json")
	mine := `{"hooks": {"Interrupt": [{"hooks": [{"type": "command", "command": "mine"}]}]}}`
	if err := os.WriteFile(settings, []byte(mine), 0o644); err != nil {
		t.Fatal(err)
	}

	events := []string{"SubagentStart", "PermissionRequest", "Interrupt"}
	for _, step := range []struct {
		version string
		before  string
		install string
		leftOut string
		has     []string
	}{
		{"", `until "floe agent install NAME": claude`, "Added floe's hooks", "(PermissionRequest, Interrupt, SubagentStart, TeammateIdle, Elicitation, ElicitationResult), as floe could not tell the version", nil},
		{"2.1.99", "claude hooks: out of date", "Added floe's hooks", "(Interrupt), which Claude Code 2.1.99 does not know", events[:2]},
		{"2.1.99", "claude hooks: installed in", "already in", "(Interrupt), which Claude Code 2.1.99 does not know", events[:2]},
		{"2.1.355", "claude hooks: out of date", "Added floe's hooks", "", events},
		{"2.1.355", "claude hooks: installed in", "already in", "", events},
		{"", "claude hooks: installed in", "already in", "", events},
		{"2.0.44", "claude hooks: out of date", "Added floe's hooks", "(PermissionRequest, Interrupt, TeammateIdle, Elicitation, ElicitationResult), which Claude Code 2.0.44 does not know", events[:1]},
	} {
		if err := putClaude(bin, step.version); err != nil {
			t.Fatal(err)
		}
		if out := tm.hookStatus(); !strings.Contains(out, step.before) {
			t.Fatalf("status with version %q:\n%s", step.version, out)
		}
		out := tm.mustFloe("agent", "install", "claude")
		if !strings.Contains(out, step.install) || !strings.Contains(out, step.leftOut) || strings.Contains(out, "Left out") != (step.leftOut != "") {
			t.Fatalf("install with version %q:\n%s", step.version, out)
		}
		if out := tm.hookStatus(); !strings.Contains(out, "claude hooks: installed") {
			t.Fatalf("status after an install with version %q:\n%s", step.version, out)
		}
		if got := floesEvents(t, settings, events); !slices.Equal(got, step.has) {
			t.Fatalf("version %q has floe's hooks for %q, want %q", step.version, got, step.has)
		}
	}

	tm.mustFloe("agent", "uninstall", "claude")
	got, _ := os.ReadFile(settings)
	if strings.Contains(string(got), "FLOE") || !strings.Contains(string(got), `"mine"`) {
		t.Fatalf("after uninstall:\n%s", got)
	}
}

// floesEvents returns those of events that floe has a hook for in settings.
func floesEvents(t *testing.T, settings string, events []string) []string {
	t.Helper()
	data, err := os.ReadFile(settings)
	if err != nil {
		t.Fatal(err)
	}
	var file struct{ Hooks map[string]json.RawMessage }
	if err := json.Unmarshal(data, &file); err != nil {
		t.Fatal(err)
	}
	var has []string
	for _, e := range events {
		if strings.Contains(string(file.Hooks[e]), "agent report --hook") {
			has = append(has, e)
		}
	}
	return has
}

func TestAgentInstallClaudeAddsUpdatesAndRemovesTheSkill(t *testing.T) {
	t.Parallel()
	tm := launch(t, 100, 30)
	tm.waitFor(" 1 sh ")
	dir := t.TempDir()
	tm.env = append(tm.env, "CLAUDE_CONFIG_DIR="+dir)
	skill := filepath.Join(dir, "skills", "floe", "SKILL.md")

	if out := tm.mustFloe("agent", "install", "claude"); !strings.Contains(out, "Added floe's skill in "+skill) {
		t.Fatalf("install:\n%s", out)
	}
	got, err := os.ReadFile(skill)
	if err != nil || !strings.HasPrefix(string(got), "---\nname: floe\n") || !strings.Contains(string(got), "floe rename-window") {
		t.Fatalf("the skill: %v\n%s", err, got)
	}
	if out := tm.hookStatus(); !strings.Contains(out, "skill: installed in "+skill+" (claude)") {
		t.Fatalf("status:\n%s", out)
	}
	if out := tm.mustFloe("agent", "install", "claude"); !strings.Contains(out, "floe's skill is already in") {
		t.Fatalf("second install:\n%s", out)
	}

	// One left by an older floe is brought up to date.
	if err := os.WriteFile(skill, []byte("---\nname: floe\n---\n<!-- Installed by floe: old -->\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if out := tm.hookStatus(); !strings.Contains(out, "skill: out of date") {
		t.Fatalf("status:\n%s", out)
	}
	if out := tm.mustFloe("agent", "install", "claude"); !strings.Contains(out, "Updated floe's skill in "+skill) {
		t.Fatalf("update:\n%s", out)
	}
	if now, _ := os.ReadFile(skill); string(now) != string(got) {
		t.Fatal("the skill should be the current one again")
	}

	if out := tm.mustFloe("agent", "uninstall", "claude"); !strings.Contains(out, "Removed floe's skill from "+skill) {
		t.Fatalf("uninstall:\n%s", out)
	}
	if _, err := os.Stat(filepath.Dir(skill)); !os.IsNotExist(err) {
		t.Fatalf("the skill's directory should be gone: %v", err)
	}

	// A skill of someone else's by that name is never touched.
	mine := "---\nname: floe\ndescription: my notes\n---\n"
	if err := os.MkdirAll(filepath.Dir(skill), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(skill, []byte(mine), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, op := range []string{"install", "uninstall"} {
		if r := tm.floe("", "agent", op, "claude"); r.code != 0 || !strings.Contains(r.stderr, "it is not floe's skill") {
			t.Fatalf("%s with a skill not floe's: %+v", op, r)
		}
	}
	if now, _ := os.ReadFile(skill); string(now) != mine {
		t.Fatalf("someone else's skill changed: %q", now)
	}
}

// Most agents look for skills in one directory, which they so share, while
// Claude Code, and others that are moved elsewhere, have their own.
func TestAgentInstallSharesOneSkillBetweenAgents(t *testing.T) {
	t.Parallel()
	tm := launch(t, 100, 30)
	tm.waitFor(" 1 sh ")
	home := t.TempDir()
	tm.env = append(tm.env, "HOME="+home, "CLAUDE_CONFIG_DIR=", "CODEX_HOME=", "QWEN_HOME=", "COPILOT_HOME="+filepath.Join(home, "copilot"),
		"LETTA_CONFIG_DIR=", "LETTA_HOME=", "LETTA_MODS_DIR=", "LETTA_EXTENSIONS_DIR=")
	at := func(dir ...string) string {
		return filepath.Join(append(append([]string{home}, dir...), "skills", "floe", "SKILL.md")...)
	}
	shared, claudes := at(".agents"), at(".claude")
	read := func(path string) string {
		t.Helper()
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	says := func(want string, args ...string) {
		t.Helper()
		if out := tm.mustFloe(args...); !strings.Contains(out, want) {
			t.Fatalf("floe %v should say %q:\n%s", args, want, out)
		}
	}

	says("Added floe's skill in "+shared, "agent", "install", "codex")
	says("floe's skill is already in "+shared, "agent", "install", "qwen")
	says("Added floe's skill in "+claudes, "agent", "install", "claude")
	says("Added floe's skill in "+at("copilot"), "agent", "install", "copilot")
	says("Added floe's skill in "+at(".letta"), "agent", "install", "letta")
	for _, path := range []string{claudes, at("copilot"), at(".letta")} {
		if read(path) != read(shared) {
			t.Errorf("%s should have the text of the others", path)
		}
		if info, err := os.Lstat(filepath.Dir(path)); err != nil || !info.IsDir() {
			t.Errorf("%s should be a directory, not a link: %v", filepath.Dir(path), err)
		}
	}
	if out := tm.hookStatus(); !strings.Contains(out, "skill: installed in "+shared+" (codex, qwen)") {
		t.Fatalf("status:\n%s", out)
	}

	// Installing for one agent brings the skills of the others up to date.
	const old = "---\nname: floe\n---\n<!-- Installed by floe: old -->\n"
	if err := os.WriteFile(shared, []byte(old), 0o644); err != nil {
		t.Fatal(err)
	}
	says("Updated floe's skill in "+shared, "agent", "install", "claude")
	if read(shared) != read(claudes) {
		t.Fatal("both skills should be the current one")
	}

	// It stays for as long as an agent needs it.
	says("Kept floe's skill in "+shared+", for qwen", "agent", "uninstall", "codex")
	read(shared)
	says("Removed floe's skill from "+shared, "agent", "uninstall", "qwen")
	if _, err := os.Stat(filepath.Dir(shared)); !os.IsNotExist(err) {
		t.Fatalf("the shared skill should be gone: %v", err)
	}
	read(claudes)

	// An agent whose hooks an older floe installed has no skill yet.
	tm.mustFloe("agent", "install", "codex")
	if err := os.Remove(shared); err != nil {
		t.Fatal(err)
	}
	if out := tm.hookStatus(); !strings.Contains(out, "skill: not installed; floe agent install codex adds it (codex)") {
		t.Fatalf("status:\n%s", out)
	}

	// Where floe may not write, it says what is missing.
	if err := os.Remove(filepath.Dir(shared)); err != nil {
		t.Fatal(err)
	}
	skills := filepath.Dir(filepath.Dir(shared))
	if err := os.Chmod(skills, 0o555); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(skills, 0o755)
	tm.expectExit(1, "floe's hooks are in place, but its skill is not: ", "agent", "install", "codex")
}

// Some keep the skills of all their agents in one place by a link.
func TestAgentUninstallKeepsASkillThatAnotherAgentReadsByALink(t *testing.T) {
	t.Parallel()
	tm := launch(t, 100, 30)
	tm.waitFor(" 1 sh ")
	home := t.TempDir()
	tm.env = append(tm.env, "HOME="+home, "CLAUDE_CONFIG_DIR=", "CODEX_HOME=")
	shared := filepath.Join(home, ".agents", "skills")
	for _, dir := range []string{shared, filepath.Join(home, ".claude")} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(shared, filepath.Join(home, ".claude", "skills")); err != nil {
		t.Fatal(err)
	}
	skill := filepath.Join(shared, "floe", "SKILL.md")
	tm.mustFloe("agent", "install", "codex")
	tm.mustFloe("agent", "install", "claude")
	if out := tm.hookStatus(); strings.Count(out, "skill:") != 1 || !strings.Contains(out, "(claude, codex)") {
		t.Errorf("status should have the one skill of both:\n%s", out)
	}

	if out := tm.mustFloe("agent", "uninstall", "claude"); !strings.Contains(out, "Kept floe's skill in ") || !strings.Contains(out, ", for codex") {
		t.Errorf("uninstall claude:\n%s", out)
	}
	if _, err := os.Stat(skill); err != nil {
		t.Fatalf("codex lost its skill: %v", err)
	}
	if out := tm.mustFloe("agent", "uninstall", "codex"); !strings.Contains(out, "Removed floe's skill from "+skill) {
		t.Errorf("uninstall codex:\n%s", out)
	}
}

func TestAgentReadIncludesTheHistory(t *testing.T) {
	t.Parallel()
	tm := launch(t, 100, 30)
	tm.waitFor(" 1 sh ")
	tm.waitPrompts(1)
	tm.typeLine("seq 1 100; echo end-of-$((1+1))")
	tm.waitFor("end-of-2")

	screen := tm.mustFloe("agent", "read", "1:1")
	if strings.Contains(screen, "\n1\n") {
		t.Fatalf("without --scrollback only the screen is read:\n%s", screen)
	}
	all := tm.mustFloe("agent", "read", "1:1", "--scrollback")
	var want strings.Builder
	for i := 1; i <= 100; i++ {
		fmt.Fprintf(&want, "%d\n", i)
	}
	if !strings.Contains(all, "seq 1 100; echo end-of-$((1+1))\n"+want.String()+"end-of-2\n") {
		t.Fatalf("--scrollback should hold every line once, in order:\n%s", all)
	}
}

// Claude Code adds what the hook for a session's start prints to its context, so
// floe tells it once where it is and leaves its prompts alone.
func TestClaudeIsToldOfFloeAtTheStartAndNotWithPrompts(t *testing.T) {
	t.Parallel()
	tm := launch(t, 160, 30)
	tm.waitFor(" 1 sh ")
	tm.waitPrompts(1)
	hook := func(input string) string {
		return `printf '%s' '` + input + `' | "$FLOE_BIN" agent report --hook --kind claude | sed -e 's/.*Context":"/said: /'; echo over-$((1+1))`
	}
	tm.typeLine(hook(`{"hook_event_name":"SessionStart","source":"startup"}`))
	tm.waitFor("said: You are in a window of floe")
	tm.waitFor("over-2")
	tm.typeLine("clear; " + hook(`{"hook_event_name":"UserPromptSubmit","prompt":"fix the login"}`))
	tm.waitUntil("the prompt's hook to end", func(s string) bool {
		return strings.Contains(s, "over-2") && !strings.Contains(s, "You are in")
	})
	if s := tm.screen(); strings.Contains(s, "said: ") {
		t.Fatalf("a prompt has something added to it:\n%s", s)
	}
}

func TestAnAgentsDescriptionAndWorktreeShow(t *testing.T) {
	t.Parallel()
	base, err := os.MkdirTemp("/tmp", "mx")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(base) })
	repo := filepath.Join(base, "app")
	for _, args := range [][]string{
		{"init", "-q", "-b", "main", repo},
		{"-C", repo, "-c", "user.name=t", "-c", "user.email=t@example.com", "commit", "-q", "--allow-empty", "-m", "first"},
		{"-C", repo, "worktree", "add", "-q", "-b", "side", filepath.Join(base, "side")},
	} {
		if out, err := exec.Command("git", args...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
	}

	tm := launchWith(t, options{w: 160, h: 30, sidebar: true})
	tm.waitFor(" 1 sh ")
	tm.waitPrompts(1)
	tm.typeLine("cd " + repo + " && " + fakeClaude(t))
	tm.waitBranch("main")
	tm.waitFor("manual mode on") // its first hook, which forgets descriptions, has run

	tm.floePane("agent", "describe", "Rewriting the parser")

	// Claude can move into a worktree without its process moving.
	side := filepath.Join(base, "side")
	// Its screen has to show work too, or floe seeing it at rest is news.
	tm.typeLine("work")
	tm.waitFor("esc to interrupt")
	tm.hook(1, fmt.Sprintf(`{"hook_event_name":"PostToolUse","tool_name":"Bash","cwd":%q}`, side))
	tm.waitUntil("the first to be on side", func(string) bool { return strings.Contains(tm.mustFloe("agent", "list", "--json"), `"branch": "side"`) })
	if strings.Contains(tm.screen(), "Rewriting the parser") {
		t.Fatalf("the description shows without zooming out:\n%s", tm.screen())
	}
	tm.prefix("o")
	tm.waitFor("Rewriting the parser")
	t.Logf("zoomed out:\n%s", tm.screen())
	tm.send("\x1b")
	tm.waitUntil("the way back", func(s string) bool { return !strings.Contains(s, "Rewriting the parser") })
	tm.prefix("w")
	tm.waitFor("Agents  1")
	tm.waitFor("Rewriting the parser")
	t.Logf("the list:\n%s", tm.screen())
}
