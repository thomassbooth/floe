package e2e

import (
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"
)

// stamp is the shell for adding the time, in milliseconds, to a file.
const stamp = `perl -MTime::HiRes=time -e 'printf "%d\n", time*1000' >> `

func stamps(t *testing.T, path string) []int64 {
	t.Helper()
	var out []int64
	for _, line := range strings.Fields(readFile(t, path)) {
		n, err := strconv.ParseInt(line, 10, 64)
		if err != nil {
			t.Fatalf("%s: %v", path, err)
		}
		out = append(out, n)
	}
	return out
}

// applySlowCheck applies a job whose one task, api, is for a failingAgent, with a check that
// fails the first time, and not before the file "fail" is in the folder that is returned.
func (tm *term) applySlowCheck(cases string) (dir string) {
	tm.t.Helper()
	check := filepath.Join(tm.t.TempDir(), "check")
	writeProgram(tm.t, check, `if test -e go; then exit 0; fi
while ! test -e fail; do sleep 0.05; done
`+stamp+`ended
touch go; echo not yet; exit 1
`)
	dir = tm.applyFailing("    check: "+check+"\n", cases)
	tm.waitUntil("the task to be checked", func(string) bool {
		return regexp.MustCompile(`(?m)^api .* checking `).MatchString(tm.mustFloe("task", "list"))
	})
	return dir
}

func (tm *term) endSlowCheck(dir string) {
	tm.t.Helper()
	if err := os.WriteFile(filepath.Join(dir, "fail"), nil, 0o600); err != nil {
		tm.t.Fatal(err)
	}
}

// sidebarRows are the lines of the sidebar that say anything.
func (tm *term) sidebarRows() []string {
	var rows []string
	for _, line := range tm.lines() {
		if r := []rune(line); len(r) > 30 {
			line = string(r[:30])
		}
		if line = strings.TrimSpace(line); line != "" {
			rows = append(rows, line)
		}
	}
	return rows[:len(rows)-1] // the last is the status bar's
}

var checkedRow = regexp.MustCompile(`^• api +(now|\d+s)$`)

func TestAnAgentShowsAsAtWorkWhileItsTaskIsChecked(t *testing.T) {
	t.Parallel()
	tm := launchWith(t, options{w: 140, h: 40, sidebar: true})
	tm.waitPrompts(1)
	// Its agent has long come to rest when the check fails, and nobody types.
	dir := tm.applySlowCheck(`
		1) says "tried once" ;;
		2) ` + stamp + `told; says "tried twice" ;;`)
	tm.waitUntil("its agent to be checking", func(string) bool {
		return regexp.MustCompile(`^1:2 +api +teller +working +\S+ +checking\n$`).MatchString(tm.agentStatus("1:2"))
	})
	tm.waitUntil("the sidebar to show it at work", func(string) bool {
		rows := tm.sidebarRows()
		return len(rows) == 2 && rows[0] == "1" && checkedRow.MatchString(rows[1])
	})
	t.Logf("while it is checked:\n%s", tm.screen())
	tm.staysFor(time.Second, "that it is at work", func() bool {
		rows := tm.sidebarRows()
		return len(rows) == 2 && checkedRow.MatchString(rows[1]) && strings.Contains(tm.agentStatus("1:2"), "checking")
	})
	if out := tm.mustFloe("agent", "list", "--json"); !strings.Contains(out, `"status": "working"`) || !strings.Contains(out, `"message": "checking"`) {
		t.Errorf("list:\n%s", out)
	}
	for _, key := range []string{"w", "o"} {
		tm.prefix(key)
		tm.waitFor("checking")
		t.Logf("ctrl+b %s:\n%s", key, tm.screen())
		tm.send("\x1b")
		tm.waitUntil("that to close", func(s string) bool { return !strings.Contains(s, "checking") })
	}

	tm.endSlowCheck(dir)
	if out := tm.mustFloe("job", "wait", "export", "--timeout", patienceFlag); !strings.Contains(out, "api: done\ntried twice\n") {
		t.Errorf("the report:\n%s", out)
	}
	ended, told := stamps(t, filepath.Join(dir, "ended")), stamps(t, filepath.Join(dir, "told"))
	if len(ended) != 1 || len(told) != 1 || told[0]-ended[0] > 2000 {
		t.Fatalf("the check ended at %v, and its agent was told at %v", ended, told)
	}
	t.Logf("told %dms after the check failed", told[0]-ended[0])
	// The user is called once, when it is done.
	tm.waitNotification("in 1:2 is done")
	tm.waitStatusOf("1:2", "done")
	if got := tm.shownNotifications(); len(got) != 1 {
		t.Errorf("the user was called for %q", got)
	}
}

func TestACheckThatFailsWhileSomeoneTypesIsToldOnceThatIsSent(t *testing.T) {
	t.Parallel()
	tm := launchWith(t, options{w: 140, h: 40, sidebar: true})
	tm.waitPrompts(1)
	dir := tm.applySlowCheck(`
		1) says "tried once" ;;
		2) observe '{"event":"turn_ended","how":"completed"}' ;;
		3) says "tried three times" ;;`)
	tm.waitStatusOf("1:2", "checking")
	tm.mustFloe("focus-window", "-t", "1:2")
	tm.send("now what")
	tm.waitUntil("the draft", func(string) bool { return strings.Contains(tm.read("1:2"), "now what") })
	tm.endSlowCheck(dir)
	tm.waitUntil("the check to fail", func(string) bool {
		return strings.Contains(tm.mustFloe("task", "show", "api"), "its check last failed, with exit code 1")
	})
	// floe types nothing into the draft, and its agent calls nobody.
	tm.staysFor(time.Second, "that floe keeps out of the draft", func() bool {
		return !strings.Contains(tm.read("1:2"), "is not done yet") && strings.Contains(tm.agentStatus("1:2"), "working") &&
			!strings.Contains(tm.agentStatus("1:2"), "checking")
	})
	t.Logf("with a draft:\n%s", tm.screen())
	tm.send("\r")
	if out := tm.mustFloe("job", "wait", "export", "--timeout", patienceFlag); !strings.Contains(out, "api: done\ntried three times\n") {
		t.Errorf("the report:\n%s", out)
	}
	seen := strings.ReplaceAll(tm.read("1:2"), "\n", "")
	if a, b := strings.Index(seen, "told: now what"), strings.Index(seen, `told: [floe] Your task "api" is not done yet: its check failed`); a < 0 || b < a {
		t.Errorf("its window:\n%s", seen)
	}
	if got := tm.shownNotifications(); len(got) != 0 {
		t.Errorf("the user, who watches it, was called for %q", got)
	}
}
