package cli

import (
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
		err := needsOutside(c.cmd, c.plan, "/src", c.home)
		if (err != nil) != c.refused {
			t.Errorf("%s: %v", name, err)
		}
		if err != nil && !(strings.Contains(err.Error(), "--outside") && strings.Contains(err.Error(), "sandbox: true") && strings.Contains(err.Error(), "/home/.fsb/projects/work")) {
			t.Errorf("%s: it does not say what to do: %v", name, err)
		}
	}
}
