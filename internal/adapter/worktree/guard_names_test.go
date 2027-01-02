package worktree

import (
	"os"
	"path/filepath"
	"testing"
)

// The config can name a filter in ways that are easily missed when floe silences them: by a
// name that holds the sign that ends a name on git's command line, and in a file that git
// reads only in the new worktree or on its branch.
func TestNoFilterRunsForASandboxHoweverTheConfigNamesIt(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct{ filter, when string }{
		"a plain name":           {filter: "trap"},
		"a name with an equals":  {filter: "a=b"},
		"only in a worktree":     {filter: "trap", when: "gitdir:**/worktrees/**"},
		"only on the new branch": {filter: "trap", when: "onbranch:side"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			dir, _ := project(t)
			mark := filepath.Join(t.TempDir(), "ran")
			write(t, dir, ".gitattributes", "* filter="+c.filter+"\n")
			commit(t, dir, "a filter for all files")
			config := filepath.Join(dir, ".git", "config")
			if c.when != "" {
				config = filepath.Join(dir, ".git", "more")
				run(t, dir, "config", "includeIf."+c.when+".path", "more")
			}
			text := "[filter \"" + c.filter + "\"]\n\tsmudge = touch '" + mark + "'; cat\n"
			if c.when != "" {
				write(t, dir, ".git/more", text)
			} else {
				appendTo(t, config, text)
			}
			made, err := EnsureGuarded(plainly, dir, "side")
			if ran(mark) {
				t.Errorf("the filter ran outside for the worktree %s (%v)", made.Path, err)
			}
		})
	}
}

func appendTo(t *testing.T, path, text string) {
	t.Helper()
	was, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, append(was, text...), 0o644); err != nil {
		t.Fatal(err)
	}
}
