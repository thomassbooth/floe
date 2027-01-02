// Package archtest enforces the layering rules: the domain is pure, the
// service depends only inward, and only the UI, terminal, process and jobfile
// adapters may import third-party libraries such as Bubble Tea. The drive package,
// which only tries floe out, may too.
package archtest

import (
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/thomassbooth/floe/internal/harness"
)

const module = "github.com/thomassbooth/floe"

// rules lists, for each package, the project packages it may import and
// whether it may import anything outside the standard library.
var rules = map[string]struct {
	project    []string
	thirdParty bool
}{
	"internal/domain":           {project: []string{"internal/heard", "internal/observed"}},
	"internal/agent":            {},
	"internal/harness":          {},
	"internal/lifecycle":        {project: []string{"internal/agent", "internal/observed"}},
	"internal/observed":         {project: []string{"internal/agent"}},
	"internal/heard":            {},
	"internal/observe":          {project: []string{"internal/agent", "internal/domain", "internal/observed"}},
	"internal/gate":             {},
	"internal/queue":            {},
	"internal/theme":            {},
	"internal/stage":            {},
	"internal/atomicfile":       {},
	"internal/input":            {project: []string{"internal/domain"}},
	"internal/protocol":         {project: []string{"internal/domain", "internal/observed", "internal/stage"}},
	"internal/script":           {project: []string{"internal/domain", "internal/input"}},
	"internal/agentscreen":      {project: []string{"internal/domain", "internal/harness"}},
	"internal/service":          {project: []string{"internal/agent", "internal/agentscreen", "internal/domain", "internal/gate", "internal/heard", "internal/lifecycle", "internal/observed", "internal/queue", "internal/script", "internal/stage"}},
	"internal/adapter/ui":       {project: []string{"internal/domain", "internal/heard", "internal/input", "internal/stage", "internal/theme"}, thirdParty: true},
	"internal/adapter/remote":   {project: []string{"internal/adapter/socket", "internal/agent", "internal/domain", "internal/gate", "internal/heard", "internal/observed", "internal/protocol", "internal/queue", "internal/stage"}},
	"internal/adapter/terminal": {project: []string{"internal/adapter/process", "internal/agentscreen", "internal/domain", "internal/harness", "internal/observed", "internal/queue", "internal/stage"}, thirdParty: true},
	"internal/adapter/store":    {project: []string{"internal/atomicfile", "internal/domain", "internal/heard"}},
	"internal/adapter/settings": {project: []string{"internal/atomicfile", "internal/input", "internal/theme"}},
	"internal/adapter/socket":   {},
	"internal/adapter/opener":   {},
	"internal/adapter/ssh":      {},
	"internal/adapter/release":  {},
	"internal/adapter/machines": {project: []string{"internal/adapter/release", "internal/adapter/remote", "internal/adapter/settings", "internal/adapter/ssh", "internal/atomicfile", "internal/domain"}},
	"internal/adapter/cli":      {project: []string{"internal/adapter/hooks", "internal/adapter/jobfile", "internal/adapter/process", "internal/adapter/worktree", "internal/agent", "internal/domain", "internal/harness", "internal/heard", "internal/input", "internal/observed", "internal/observe", "internal/script", "internal/stage"}},
	"internal/adapter/hooks":    {project: []string{"internal/agent", "internal/atomicfile", "internal/domain", "internal/harness", "internal/observed"}},
	"internal/adapter/check":    {project: []string{"internal/adapter/process", "internal/domain", "internal/heard", "internal/observed", "internal/queue"}},
	"internal/adapter/process":  {project: []string{"internal/observed", "internal/queue"}, thirdParty: true},
	"internal/adapter/worktree": {project: []string{"internal/domain", "internal/queue"}},
	"internal/adapter/sandbox":  {project: []string{"internal/domain"}},
	"internal/adapter/handover": {project: []string{"internal/adapter/store", "internal/domain", "internal/heard"}},
	"internal/adapter/jobfile":  {project: []string{"internal/domain"}, thirdParty: true},
	"internal/adapter/profile":  {project: []string{"internal/stage"}},
	"cmd/floe":                  {project: []string{"internal/adapter/check", "internal/adapter/cli", "internal/adapter/handover", "internal/adapter/machines", "internal/adapter/opener", "internal/adapter/process", "internal/adapter/profile", "internal/adapter/release", "internal/adapter/remote", "internal/adapter/sandbox", "internal/adapter/settings", "internal/adapter/socket", "internal/adapter/ssh", "internal/adapter/store", "internal/adapter/terminal", "internal/adapter/ui", "internal/adapter/worktree", "internal/domain", "internal/queue", "internal/service", "internal/stage"}, thirdParty: true},
	"internal/drive":            {project: []string{"internal/adapter/socket", "internal/domain"}, thirdParty: true},
	"internal/drive/cmd":        {project: []string{"internal/domain", "internal/drive", "internal/script"}},
	"internal/archtest":         {},
	"internal/licenses":         {},
}

type pkg struct {
	ImportPath string
	Imports    []string
}

func TestLayering(t *testing.T) {
	out, err := exec.Command("go", "list", "-json", module+"/...").Output()
	if err != nil {
		t.Fatalf("go list: %v", err)
	}

	stdlib := map[string]bool{}
	stdOut, err := exec.Command("go", "list", "std").Output()
	if err != nil {
		t.Fatalf("go list std: %v", err)
	}
	for _, p := range strings.Fields(string(stdOut)) {
		stdlib[p] = true
	}

	dec := json.NewDecoder(strings.NewReader(string(out)))
	seen := 0
	for {
		var p pkg
		if err := dec.Decode(&p); err == io.EOF {
			break
		} else if err != nil {
			t.Fatal(err)
		}
		rel := strings.TrimPrefix(strings.TrimPrefix(p.ImportPath, module), "/")
		if rel == "e2e" {
			continue // black-box tests may use anything
		}
		rule, ok := rules[rel]
		if !ok {
			t.Errorf("package %s has no layering rule; add one to archtest", rel)
			continue
		}
		seen++
		for _, imp := range p.Imports {
			switch {
			case stdlib[imp]:
			case strings.HasPrefix(imp, module+"/"):
				dep := strings.TrimPrefix(imp, module+"/")
				if !slices.Contains(rule.project, dep) {
					t.Errorf("%s must not import %s", rel, dep)
				}
			case !rule.thirdParty:
				t.Errorf("%s must not import third-party package %s", rel, imp)
			}
		}
	}
	if seen == 0 {
		t.Fatal("no packages checked")
	}
}

// Floe's model of agents has to fit any of them, so it may not know one.
func TestTheAgentModelNamesNoHarness(t *testing.T) {
	var files []string
	for _, dir := range []string{"agent", "lifecycle", "observe", "observed"} {
		found, err := filepath.Glob("../" + dir + "/*.go")
		if err != nil || len(found) == 0 {
			t.Fatalf("found %d files in %s: %v", len(found), dir, err)
		}
		files = append(files, found...)
	}
	for _, f := range files {
		src, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		lower := strings.ToLower(string(src))
		for _, h := range harness.All() {
			if !strings.Contains(lower, h.Name) {
				continue // the expression below is slow over a whole file
			}
			// A word, or one of those in an identifier: "example" holds "amp", and
			// "picks" begins with "pi".
			capital := strings.ToUpper(h.Name[:1]) + h.Name[1:]
			if m := regexp.MustCompile(`(?i:\b` + h.Name + `\b)|\b` + h.Name + `[A-Z_]|` + capital + `(?:[A-Z_]|\b)`).Find(src); m != nil {
				t.Errorf("%s names %s: %s", f, h.Name, m)
			}
		}
	}
}
