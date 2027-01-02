package e2e

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A folder's .git can lead to another repository of the user's. What is in a sandbox writes
// that file, so a job applied in the folder must get no worktree of the other project.
func TestAJobInASandboxGetsNoWorktreeOfAnotherProject(t *testing.T) {
	t.Parallel()
	b := launchBoxed(t)
	other := filepath.Join(b.home, "other")
	if err := os.MkdirAll(other, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(other, "diary"), []byte("mine\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit(t, other, "init", "-q")
	runGit(t, other, "add", ".")
	runGit(t, other, "-c", "user.name=a", "-c", "user.email=a@b", "commit", "-q", "-m", "x")
	target := b.open()
	b.runIn(target, fmt.Sprintf(`mkdir lib; echo 'gitdir: %s/.git' > lib/.git; printf 'job: made\nsandbox: true\ngoal: x\ntasks:\n  one:\n    agent: /bin/sh\n    prompt: do it\n    worktree: side\n' > lib/job.yaml; cat %s/diary; echo "ma""de=$?"`, other, other))
	if line := b.shows(target, "made="); strings.Contains(line, "made=0") {
		t.Fatalf("the sandbox reads the other project itself: %q", line)
	}
	r := b.floeAt(filepath.Join(b.project, "lib"), b.env, "", "job", "apply", "job.yaml")
	if r.code == 0 {
		b.mustFloe("send-keys", "-t", "1:3", `echo more >> diary; echo "$(cat diary)" "re""ad=$?"`, "enter")
		t.Errorf("the job began, and its agent says %q", b.shows("1:3", "read="))
	}
	for _, dir := range []string{"other-worktrees", "work/lib-worktrees"} {
		if files, err := filepath.Glob(filepath.Join(b.home, dir, "*", "*")); err != nil || len(files) > 0 {
			t.Errorf("the job has the files %q of another project, %v", files, err)
		}
	}
	if list := runGit(t, other, "branch", "--list", "side"); list != "" {
		t.Errorf("the other project has a new branch: %q", list)
	}
}

// Whatever in a folder leads to the other repository, and whoever asks: floe goes by what
// fsb says of the folder, which is that it is no repository of its own.
func TestNoFolderOfASandboxLeadsAJobIntoAnotherProject(t *testing.T) {
	t.Parallel()
	b := launchBoxed(t)
	other := filepath.Join(b.home, "other")
	if err := os.MkdirAll(other, 0o755); err != nil {
		t.Fatal(err)
	}
	runGit(t, other, "init", "-q")
	runGit(t, other, "-c", "user.name=a", "-c", "user.email=a@b", "commit", "-q", "--allow-empty", "-m", "x")
	job := `printf 'job: %s\nsandbox: true\ngoal: x\ntasks:\n  one:\n    agent: /bin/sh\n    prompt: do it\n    worktree: side\n' > %s/job.yaml`
	target := b.open()
	for name, how := range map[string]string{
		"file":      "echo 'gitdir: " + other + "/.git' > file/.git",
		"commondir": "mkdir commondir/.git; echo 'ref: refs/heads/main' > commondir/.git/HEAD; echo " + other + "/.git > commondir/.git/commondir",
		"link":      "ln -s " + other + "/.git link/.git",
		"inside":    "echo 'gitdir: " + other + "/.git' > inside/.git",
	} {
		b.runIn(target, fmt.Sprintf("mkdir %s; %s; "+job+`; echo "%s la""id=$?"`, name, how, name, name, name))
		if line := b.shows(target, name+" laid="); !strings.Contains(line, "laid=0") {
			t.Fatalf("the sandbox could not lay out %s: %q", name, line)
		}
		said := ""
		if name == "inside" {
			// Asked from inside the sandbox, which the user is not asked about.
			agent := filepath.Join(b.project, name, "agent.sh")
			if err := os.WriteFile(agent, []byte(boxedAgent), 0o644); err != nil {
				t.Fatal(err)
			}
			r := b.floe("", "agent", "start", "--sandbox", "--no-focus", "--session", "1", "--dir", filepath.Join(b.project, name), "--", "/bin/sh", agent)
			if r.code != 0 {
				t.Fatalf("agent start: %s", r.stderr)
			}
			leader := strings.TrimSpace(r.stdout)
			b.mustFloe("agent", "wait", leader, "--until", "idle", "--timeout", patienceFlag)
			b.mustFloe("agent", "prompt", leader, "apply job.yaml")
			said = b.shows(leader, "applied=")
			said = readFile(t, filepath.Join(b.project, name, "applied.txt")) + said
		} else {
			r := b.floeAt(filepath.Join(b.project, name), b.env, "", "job", "apply", "job.yaml")
			said = fmt.Sprint(r.stderr, "applied=", r.code)
		}
		b.mustFloe("send-keys", "-t", target, "ctrl+l")
		if strings.Contains(said, "applied=0") || !strings.Contains(strings.Join(strings.Fields(said), " "), "Apply the job at the root of its project, or leave out worktree") {
			t.Errorf("%s: the job began, or floe does not say what to do: %q", name, said)
		}
	}
	for _, dir := range []string{"other-worktrees", "work/*-worktrees"} {
		if files, err := filepath.Glob(filepath.Join(b.home, dir, "*")); err != nil || len(files) > 0 {
			t.Errorf("a job has the worktrees %q, %v", files, err)
		}
	}
	if list := runGit(t, other, "branch", "--list", "side") + runGit(t, other, "worktree", "list"); strings.Contains(list, "side") {
		t.Errorf("the other project has a new branch or worktree: %q", list)
	}
}
