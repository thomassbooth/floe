package sandbox

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// Repository is what fsb says of a folder as a checkout of a repository. floe makes
// worktrees, branches and checkouts for a sandbox by this and by nothing that it finds in
// the folder itself: what is there can be a sandbox's work, and leads git wherever it says.
type Repository struct {
	// Root is the folder, which is the root that fsb works in.
	Root string
	// Common is the repository's folder of git's, and GitDir the one of this checkout, which
	// is another for a worktree.
	Common, GitDir string
}

const whatToDo = "Apply the job at the root of its project, or leave out worktree and review"

// RepositoryOf asks the fsb that program names, or else the one on PATH, whether dir is the
// root of a project that is a repository of its own, and which folder of git's that has.
// fsb's --dry-run has no line that says so. It does name what a run may write, and that is
// the project's .git only where fsb has found it to be a repository that leads nowhere else.
// So this goes by the lines root, project, home and write, and refuses all that does not fit:
// a folder below the root, one that fsb takes for a plain folder, and a repository that lies
// in another or in a folder that a sandbox has worked in.
func RepositoryOf(program, dir string) (Repository, error) {
	fsb, err := locate(program)
	if err != nil {
		return Repository{}, err
	}
	real, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return Repository{}, err
	}
	refuse := func(why string) (Repository, error) {
		return Repository{}, fmt.Errorf("%s gets no worktree and no reviewer's checkout in a sandbox, as %s. %s", dir, why, whatToDo)
	}
	l, err := layoutOf(fsb, real)
	if err != nil {
		return Repository{}, fmt.Errorf("%s did not say which project %s is: %w", Name, dir, err)
	}
	if l.root != real {
		return refuse(fmt.Sprintf("%s works at %s for it, which is the root of its project", Name, l.root))
	}
	r := Repository{Root: l.root, Common: filepath.Join(l.main, ".git")}
	if !slices.Contains(l.writes, r.Common) {
		return refuse(fmt.Sprintf("%s takes it for a plain folder, not for a repository of its own", Name))
	}
	r.GitDir = r.Common
	if l.main != l.root {
		// A worktree: fsb lets it write the one folder that the repository keeps for it.
		var own []string
		for _, w := range l.writes {
			if filepath.Dir(w) == filepath.Join(r.Common, "worktrees") {
				own = append(own, w)
			}
		}
		if len(own) != 1 {
			return refuse(fmt.Sprintf("%s does not name the one folder that the repository in %s keeps for it", Name, l.main))
		}
		r.GitDir = own[0]
	}
	// fsb takes a repository inside another for a project of its own. It is the outer one
	// that floe works in, so a nested repository and a submodule get nothing.
	for above := filepath.Dir(l.main); ; {
		o, err := layoutOf(fsb, above)
		next := filepath.Dir(above)
		if err == nil && inFolder(o.root, l.main) {
			if slices.Contains(o.writes, filepath.Join(o.main, ".git")) {
				return refuse(fmt.Sprintf("it lies in the repository in %s, and floe works only in the one at the root of a project", o.root))
			}
			// As for a job that would run outside: what ran in a sandbox there can have
			// made the repository, with a config and hooks of its choice.
			if info, err := os.Stat(o.home); err == nil && info.IsDir() {
				return refuse(fmt.Sprintf("it lies in %s, where programs have run in a sandbox and can have made it", o.root))
			}
			next = filepath.Dir(o.root)
		}
		if next == above {
			break
		}
		above = next
	}
	return r, nil
}

// layout is what fsb says of a folder beyond its project: the folder that has the home, and
// what a run there may write.
type layout struct {
	project
	main   string
	writes []string
}

func layoutOf(fsb, dir string) (layout, error) {
	out, err := ask(fsb, dir, nil, "--dry-run")
	if err != nil {
		return layout{}, err
	}
	l := layout{project: parseDryRun(out)}
	for line := range strings.SplitSeq(out, "\n") {
		kind, value, ok := strings.Cut(line, " ")
		if !ok {
			continue
		}
		switch value = unescape(strings.TrimLeft(value, " ")); kind {
		case "project":
			l.main = value
		case "write":
			l.writes = append(l.writes, value)
		}
	}
	if l.home == "" || l.root == "" || l.main == "" {
		return layout{}, fmt.Errorf("%s did not say which project %s is", Name, dir)
	}
	return l, nil
}

// ProjectOf returns what the fsb that program names, or else the one on PATH, says of the
// project of a folder: the root that it works at, whether that is a checkout of a
// repository of its own, and whether its home is there, as it is once something has run
// in a sandbox in the project.
func ProjectOf(program, dir string) (root string, repository, ran, ok bool) {
	fsb, err := locate(program)
	if err != nil {
		return "", false, false, false
	}
	real, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return "", false, false, false
	}
	l, err := layoutOf(fsb, real)
	if err != nil {
		return "", false, false, false
	}
	info, err := os.Stat(l.home)
	return l.root, slices.Contains(l.writes, filepath.Join(l.main, ".git")), err == nil && info.IsDir(), true
}

// HeadOf returns the HEAD file of the checkout that dir is in, if RepositoryOf vouches for
// the root that fsb works at for it.
func HeadOf(program, dir string) (string, bool) {
	root, _, _, ok := ProjectOf(program, dir)
	if !ok {
		return "", false
	}
	r, err := RepositoryOf(program, root)
	if err != nil {
		return "", false
	}
	return filepath.Join(r.GitDir, "HEAD"), true
}
