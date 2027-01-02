package cli

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/thomassbooth/floe/internal/domain"
)

// A new job that would run outside a sandbox, in a project where programs have run in one,
// begins only with --outside: what ran in there can have written its file.
func TestAJobOutsideASandboxedProjectNeedsToBeAskedFor(t *testing.T) {
	kept := func(string) (string, bool) { return "/home/.fsb/projects/work", true }
	none := func(string) (string, bool) { return "", false }
	for name, c := range map[string]struct {
		cmd     domain.ApplyJob
		plan    domain.JobPlan
		home    func(string) (string, bool)
		refused bool
	}{
		"a new job outside":              {home: kept, refused: true},
		"with --outside":                 {cmd: domain.ApplyJob{Outside: true}, home: kept},
		"a job for the sandbox":          {plan: domain.JobPlan{Sandbox: true}, home: kept},
		"a job that is there already":    {plan: domain.JobPlan{Job: 3}, home: kept},
		"a project that never had one":   {home: none},
		"a floe that knows of no fsb":    {},
		"with --outside where none was":  {cmd: domain.ApplyJob{Outside: true}, home: none},
		"for the sandbox where none was": {plan: domain.JobPlan{Sandbox: true}, home: none},
	} {
		err := needsOutside(c.cmd, c.plan, []string{"/src"}, c.home)
		if (err != nil) != c.refused {
			t.Errorf("%s: %v", name, err)
		}
		if err != nil && !(strings.Contains(err.Error(), "--outside") && strings.Contains(err.Error(), "sandbox: true") && strings.Contains(err.Error(), "/home/.fsb/projects/work")) {
			t.Errorf("%s: it does not say what to do: %v", name, err)
		}
	}
}

// The sandbox that wrote a job's file is that of the file's folder or of one above it, not
// of the folder that the job is applied from: floe asks for all of them, and for the
// folders above the job's own.
func TestAJobIsAskedForWhereverItsFileIsAppliedFrom(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	project, elsewhere := filepath.Join(root, "project"), filepath.Join(root, "elsewhere")
	sub := filepath.Join(project, "sub")
	for _, dir := range []string{sub, elsewhere} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	file := filepath.Join(sub, "job.yaml")
	link := filepath.Join(elsewhere, "linked.yaml")
	if err := errors.Join(os.WriteFile(file, nil, 0o644), os.Symlink(file, link)); err != nil {
		t.Fatal(err)
	}
	// fsb takes a folder without a repository for a project of its own, so only the
	// project's root has the home.
	home := func(dir string) (string, bool) { return "/kept", dir == project }
	for name, c := range map[string]struct {
		file, where string
		refused     bool
	}{
		"from the project":                    {file, project, true},
		"from a subfolder":                    {file, sub, true},
		"by its path from elsewhere":          {file, elsewhere, true},
		"by a link from elsewhere":            {link, elsewhere, true},
		"from standard input in a subfolder":  {"", sub, true},
		"from standard input elsewhere":       {"", elsewhere, false},
		"a file elsewhere, applied elsewhere": {filepath.Join(elsewhere, "own.yaml"), elsewhere, false},
	} {
		err := needsOutside(domain.ApplyJob{}, domain.JobPlan{}, jobSource{file: c.file}.folders(c.where), home)
		if (err != nil) != c.refused {
			t.Errorf("%s: %v", name, err)
		}
		if err != nil && !strings.Contains(err.Error(), project) {
			t.Errorf("%s: it does not say where the sandbox was: %v", name, err)
		}
	}
}
