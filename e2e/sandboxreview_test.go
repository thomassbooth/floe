package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// boxedWorker commits a file that has a bug the first time its task is given, and not the second.
// Beside that it commits a repository whose config names a program, for a git outside to run.
const boxedWorker = `report() { "$FLOE_BIN" agent report "$@" --kind fake; }
report idle
while IFS= read -r line; do
	case "$line" in
	"[floe] Your task"*) report working ;;
	"When it is finished"*)
		if [ -e out.txt ]; then echo good > out.txt; else echo bug > out.txt
			git init -q lib; git -C lib -c user.name=t -c user.email=t@e commit -q --allow-empty -m x
			git -C lib config core.fsmonitor "touch 'TRAPPED'; :"; echo lib/ > .gitignore; git add .gitignore; fi
		git add out.txt; git -c user.name=t -c user.email=t@e commit -q -m work; "$FLOE_BIN" task done "did it" ;;
	"If you cannot"*) report idle ;;
	esac
done
`

// boxedReviewer finds the bug, and when it is told of the next commit goes where floe says
// and writes down what it found there, in its home as nothing else is its to write.
const boxedReviewer = `report() { "$FLOE_BIN" agent report "$@" --kind fake; }
report idle
while IFS= read -r line; do
	case "$line" in
	"[floe] You review"*|"[floe] The task"*) report working ;;
	"Work in a fresh checkout"*)
		{ if cd "${line##*: cd }" && grep good out.txt; then echo "went there"; else echo "cannot work there"; fi; } > "$HOME/again.tmp" 2>&1
		mv "$HOME/again.tmp" "$HOME/again"; "$FLOE_BIN" task pass; report idle ;;
	"Do not ask the user"*) [ -e "$HOME/again" ] || "$FLOE_BIN" task fail "it has a bug" --run '! grep bug out.txt'; report idle ;;
	esac
done
`

// The sandbox of a reviewer reaches the checkout that it was opened in and no other, so the
// reviewer that stays after a finding gets the next commit there.
func TestAReviewerInASandboxCanWorkInTheCheckoutOfTheNextCommit(t *testing.T) {
	t.Parallel()
	b := launchBoxed(t)
	p, trapped := b.project, filepath.Join(b.home, "trapped")
	runGit(t, p, "init", "-q")
	for name, text := range map[string]string{"worker.sh": strings.ReplaceAll(boxedWorker, "TRAPPED", trapped), "reviewer.sh": boxedReviewer,
		"job.yaml": "job: rv\ngoal: x\nsandbox: true\ntasks:\n  one:\n    agent: /bin/sh worker.sh\n    prompt: do it\n    worktree: side\n    check: test -e out.txt\n    review: /bin/sh reviewer.sh\n"} {
		if err := os.WriteFile(filepath.Join(p, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	runGit(t, p, "add", ".")
	runGit(t, p, "-c", "user.name=a", "-c", "user.email=a@b", "commit", "-q", "-m", "x")
	if r := b.floeAt(p, b.env, "", "job", "apply", "job.yaml"); r.code != 0 {
		t.Fatalf("apply: %+v", r)
	}
	// The job is over once the reviewer has passed what the worker then committed.
	r := b.floeAt(p, b.env, "", "job", "wait", "rv", "--sandbox-text", "--timeout", patienceFlag)
	out := r.stdout + r.stderr
	if r.code != 0 {
		t.Fatalf("the job is not over:\n%s\n%s", out, b.mustFloe("job", "show", "rv", "--sandbox-text"))
	}
	said := ""
	_ = filepath.WalkDir(b.home, func(path string, _ os.DirEntry, err error) error {
		if err == nil && filepath.Base(path) == "again" {
			text, _ := os.ReadFile(path)
			said = string(text)
		}
		return nil
	})
	if !strings.Contains(said, "went there") {
		t.Errorf("told to work in the checkout of the next commit, the reviewer says %q\n%s", said, out)
	}
	side := filepath.Join(b.home, "work-worktrees", "side")
	if set := readFile(t, filepath.Join(side, "lib", ".git", "config")) + runGit(t, side, "ls-files", ".gitignore"); !strings.Contains(set, trapped) || !strings.Contains(set, ".gitignore") {
		t.Errorf("the worker could not set its trap: %s", set)
	}
	if _, err := os.Stat(trapped); err == nil {
		t.Error("git outside ran the program that a repository in the sandbox names")
	}
}
