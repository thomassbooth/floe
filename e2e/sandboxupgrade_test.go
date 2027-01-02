package e2e

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

// A sandbox of two runs, one in a repository and one in a worktree of it, outlives an
// upgrade of floe, also once the window that began it is closed: closing the other then
// ends that window and nothing else.
func TestClosingAWorktreesSandboxedWindowAfterAnUpgradeEndsOnlyThat(t *testing.T) {
	t.Parallel()
	fsb := os.Getenv(fsbEnv)
	if info, err := os.Stat(fsb); fsb == "" || err != nil || info.IsDir() {
		t.Skip("no fsb to try with: set " + fsbEnv + " to the path of one that is built")
	}
	// fsb keeps a socket for each run under the home, and a socket's path is short.
	home, err := os.MkdirTemp("/tmp", "fh")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(home) })
	if home, err = filepath.EvalSymlinks(home); err != nil {
		t.Fatal(err)
	}
	work, tree := filepath.Join(home, "work"), filepath.Join(home, "tree")
	if err := os.MkdirAll(work, 0o755); err != nil {
		t.Fatal(err)
	}
	runGit(t, work, "init", "-q")
	runGit(t, work, "-c", "user.name=a", "-c", "user.email=a@b", "commit", "-q", "--allow-empty", "-m", "x")
	runGit(t, work, "worktree", "add", "-q", tree)
	o := options{w: 100, h: 30, config: t.TempDir(), state: t.TempDir(), runtime: runtimeDir(t), animate: true, env: []string{"HOME=" + home}, binary: buildRelease(t, "v1.0.0")}
	writeConfig(t, o.config, "animations off\nsandbox-program "+fsb+"\n")
	tm := launchWith(t, o)
	tm.waitFor("$")
	floe := func(args ...string) string {
		t.Helper()
		cmd := exec.Command(o.binary, args...)
		cmd.Env = tm.env
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("floe %v: %v: %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	ready := func(target string) {
		t.Helper()
		floe("send-keys", "-t", target, "-l", `echo "rea""dy"`)
		floe("send-keys", "-t", target, "enter")
		floe("wait-output", "-t", target, "--match", "ready", "--timeout", "20s")
	}
	first := floe("split-right", "--sandbox", "--no-focus", "-c", work)
	ready(first)
	second := floe("split-right", "--sandbox", "--no-focus", "-c", tree)
	ready(second)
	floe("kill-window", "-t", first)

	pid := serverPID(t, o.runtime)
	tm.prefix("d")
	tm.waitExit()
	o.binary = buildRelease(t, "v1.1.0")
	tm = launchWith(t, o)
	tm.waitFor("$")
	if now := serverPID(t, o.runtime); now != pid {
		t.Fatalf("the server was not handed over: it was %d and is %d", pid, now)
	}
	floe("kill-window", "-t", second)
	// The user's own window still answers, so the server is there.
	floe("send-keys", "-t", "1:1", "-l", `echo "still ""here"`)
	floe("send-keys", "-t", "1:1", "enter")
	floe("wait-output", "-t", "1:1", "--match", "still here", "--timeout", "10s")
	if syscall.Kill(pid, 0) != nil {
		t.Fatal("floe's server is gone")
	}
	if log, _ := os.ReadFile(filepath.Join(o.state, "floe", "server.log")); strings.Contains(string(log), "panic") {
		t.Errorf("floe panicked:\n%s", log)
	}
}
