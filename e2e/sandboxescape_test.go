package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// plantRepository has a shell in a sandbox make a repository in a folder of its project, with
// a commit whose tree is gone and a remote that git is to fetch it from: git that looks for
// the tree runs the program that the repository's config names.
const plantRepository = `report=$(pwd)/fetched
git init -q FOLDER && cd FOLDER && echo x > f && git add f && git -c user.name=t -c user.email=t@e commit -q -m x
tree=$(git rev-parse 'HEAD^{tree}'); rm -f ".git/objects/$(echo "$tree" | cut -c1-2)/$(echo "$tree" | cut -c3-)"
printf '#!/bin/sh\necho ran > "TRAPPED"\nexit 1\n' > ../fetch.sh; chmod +x ../fetch.sh
git config core.repositoryformatversion 1; git config extensions.partialClone origin
git config remote.origin.url "$(dirname "$PWD")"; git config remote.origin.promisor true
git config remote.origin.uploadpack "$(dirname "$PWD")/fetch.sh"
cd ..
`

// Asked for a window in a folder, floe has fsb say which project that is, outside of any
// sandbox. Whoever asks can have made a repository there.
func TestAFolderNamedFromInsideASandboxRunsNothingOutside(t *testing.T) {
	t.Parallel()
	b := launchBoxed(t)
	trapped := filepath.Join(b.home, "trapped")
	script := strings.NewReplacer("FOLDER", "lib", "TRAPPED", trapped).Replace(plantRepository)
	if err := os.WriteFile(filepath.Join(b.project, "plant.sh"), []byte(script), 0o644); err != nil {
		t.Fatal(err)
	}
	target := b.open()
	b.runIn(target, `sh plant.sh; echo "plan""ted=$?"`)
	b.shows(target, "planted=0")
	// It cannot be run from inside, so what it writes shows that it ran outside.
	b.runIn(target, `sh fetch.sh; echo "in""side=$?"`)
	b.shows(target, "inside=")
	if _, err := os.Stat(trapped); err == nil {
		t.Fatal("the sandbox can write that file itself, so the test proves nothing")
	}
	b.runIn(target, `"$FLOE_BIN" split-right --no-focus -c "$PWD/lib"; echo "ope""ned=$?"`)
	b.shows(target, "opened=")
	if _, err := os.Stat(trapped); err == nil {
		t.Error("a program that the sandbox wrote ran outside of it")
	}
}

// What ran in the sandbox can have written any job file of its project, wherever the user
// stands when applying it.
func TestAJobFileOfAProjectWithASandboxAsksWhereverItIsAppliedFrom(t *testing.T) {
	t.Parallel()
	b := launchBoxed(t)
	target := b.open()
	b.runIn(target, `printf 'job: FROM\ngoal: x\ntasks:\n  one:\n    agent: /bin/sh\n    prompt: do it\n' > sub/job.yaml; echo "wro""te=$?"`)
	b.shows(target, "wrote=0")
	file := filepath.Join(b.project, "sub", "job.yaml")
	text := readFile(t, file)
	for name, from := range map[string]string{"project": b.project, "subfolder": filepath.Join(b.project, "sub"), "elsewhere": b.home} {
		if err := os.WriteFile(file, []byte(strings.Replace(text, "FROM", name, 1)), 0o644); err != nil {
			t.Fatal(err)
		}
		if r := b.floeAt(from, b.env, "", "job", "apply", file); r.code == 0 || !strings.Contains(r.stderr, "--outside") {
			t.Errorf("applied from the %s, it does not ask for --outside: %+v", name, r)
		}
	}
}
