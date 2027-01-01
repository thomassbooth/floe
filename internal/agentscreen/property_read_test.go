package agentscreen

import (
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/harness"
)

// Whatever is on the screen, reading it ends, and floe offers a question only with an
// option for each answer. The rows are those of the screens in this package's tests, cut
// and mixed.
func TestPropertyAnyScreenCanBeRead(t *testing.T) {
	t.Parallel()
	files, err := filepath.Glob("*_test.go")
	if err != nil {
		t.Fatal(err)
	}
	var screens [][]string
	for _, file := range files {
		text, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		// Every other part is between two backquotes, or else harmless.
		for _, part := range strings.Split(string(text), "`") {
			if rows := strings.Split(strings.Trim(part, "\n"), "\n"); len(rows) > 4 {
				screens = append(screens, rows)
			}
		}
	}
	r := rand.New(rand.NewPCG(1, 12))
	calls := []domain.ToolCall{
		{ID: "a"}, {ID: "a", Action: domain.CallRun, Dir: "/w", New: "ls", Parts: []string{"ls"}},
		{ID: "a", Action: domain.CallEdit, Dir: "/w", Path: "/w/a", Old: "a", New: "b"}, {ID: "a", Action: domain.CallAsk, Items: colors().Items},
	}
	read := 0
	for range 250 {
		screen := slices.Clone(screens[r.IntN(len(screens))])
		for range r.IntN(3) {
			i := r.IntN(len(screen))
			switch line := []rune(screen[i]); r.IntN(4) {
			case 0:
				screen[i] = string(line[:r.IntN(len(line)+1)])
			case 1:
				screen[i] = string(line[r.IntN(len(line)+1):])
			case 2:
				other := screens[r.IntN(len(screens))]
				screen[i] = other[r.IntN(len(other))]
			default:
				screen = slices.Insert(screen, i, "")
			}
		}
		for _, h := range harness.All() {
			s := Look(h.Name, screen, screen[0])
			if s.Dialog == nil {
				continue
			}
			read++
			driver, _ := DriverFor(h.Name)
			for _, c := range calls {
				q, ok := driver.Question(c, *s.Dialog)
				if ok && (len(q.Items) == 0 || q.ID == "" || slices.ContainsFunc(q.Items, func(it domain.QuestionItem) bool { return len(it.Options) == 0 })) {
					t.Fatalf("%s offers %+v for\n%s", h.Name, q, strings.Join(screen, "\n"))
				}
			}
		}
	}
	if read < 20 {
		t.Errorf("only %d dialogs were read, so this says little", read)
	}
}

// What starts an agent through others does not change which it is.
func TestPropertyAnAgentIsKnownBehindItsLaunchers(t *testing.T) {
	t.Parallel()
	r := rand.New(rand.NewPCG(1, 13))
	before := []string{"sudo -u me", "sudo A=1", "env -u X B=2", "nice -n 5", "nohup", "caffeinate -i", "bash", "node --no-warnings", "npx -y", "npm exec --", "bunx", "uvx --from x", "doas -u me",
		"fsb", "fsb --clone --", "fsb --allow x.dev --local", "fsb --read /x --env K", "fsb --local 11434", "fsb --local 80 --local",
		"fsb --own-terminal --name run --socket /x/gate --", "fsb --join run"}
	agents := []string{"claude", "/usr/local/bin/codex", "gemini"}
	for range 3000 {
		agent := agents[r.IntN(len(agents))]
		want := Kind(Program{Args: []string{agent}}, Naming{})
		var line []string
		for range r.IntN(4) {
			line = append(line, before[r.IntN(len(before))])
		}
		line = append(line, agent, []string{"", "--resume x", "fix node", "-c"}[r.IntN(4)])
		args := strings.Fields(strings.Join(line, " "))
		if got := Kind(Program{Args: args}, Naming{}); want == "" || got != want {
			t.Fatalf("%q is %q, want %q", args, got, want)
		}
	}
}
