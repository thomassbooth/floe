package cli

import (
	"os"
	"path/filepath"
	"testing"
)

// gitSays stands in for git: it names a folder as the top of every checkout, or the folder
// itself if it has none.
type gitSays struct{ top string }

func (gitSays) Ensure(string, string) (Worktree, error) { return Worktree{}, nil }
func (gitSays) Undo(string, string, Worktree) error     { return nil }
func (g gitSays) Root(dir string) string {
	if g.top != "" {
		return g.top
	}
	return dir
}
func (gitSays) Inside(string) bool { return false }

// What ran in a sandbox can make a repository whose config names another folder as its
// top. The file of a job that is applied there is not to be written to that folder: where
// a sandbox has worked, or the job is for one, the project begins where the sandbox says.
func TestAJobsFileIsNotWrittenWhereARepositoryOfASandboxLeads(t *testing.T) {
	tmp, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	own, elsewhere := filepath.Join(tmp, "own"), filepath.Join(tmp, "elsewhere")
	if err := os.Mkdir(elsewhere, 0o755); err != nil {
		t.Fatal(err)
	}
	said := func(ran bool) func(string) (SandboxProject, bool) {
		return func(dir string) (SandboxProject, bool) { return SandboxProject{Root: dir, Ran: ran}, true }
	}
	for _, c := range []struct {
		name    string
		sandbox bool
		project func(string) (SandboxProject, bool)
		want    place
	}{
		{"where a sandbox has worked", false, said(true), place{top: own}},
		{"a job for a sandbox", true, said(false), place{top: own}},
		// As ever where no sandbox has a part: git says.
		{"no sandbox", false, said(false), place{top: elsewhere}},
		{"no program for sandboxes", true, nil, place{top: elsewhere}},
	} {
		if got := placeOf(own, c.sandbox, Options{SandboxProject: c.project, Worktrees: gitSays{top: elsewhere}}); got != c.want {
			t.Errorf("%s: the project is %+v, want %+v", c.name, got, c.want)
		}
	}
}
