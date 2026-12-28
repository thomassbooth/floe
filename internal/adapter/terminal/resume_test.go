package terminal

import (
	"slices"
	"testing"
	"time"
)

// The reports are the protocol's own examples.
func TestReadResume(t *testing.T) {
	t.Parallel()
	const token = "dummy-token-replace-me"
	const set = "pid=74877:time=1795543200:argv=bGF6eWdpdA==:cwd=L2hvbWUvdXNlci9zcmMvcHJvamVjdA==:mac=35cb909805c380336efd3689a125acc774a9dec8422a1d21492ebec06ca758e1"
	const several = "pid=90412:time=1795543200:argv=cmVzdW1lLXdyYXA=,c3No,ZGV2Ym94:mac=e76149d0ba54a83570ffab0583867dacdfa23928ba9d18604f0badea88b62b65"
	const clear = "pid=74877:time=1795543200:clear=1:mac=c30603369f98fef581a4098be889175b0c74f0641e49f8b25f4326cb38f97c93"
	now := time.Unix(1795543200, 0)
	for _, tc := range []struct {
		name, report, token string
		now                 time.Time
		ok                  bool
		pid                 int
		argv                []string
	}{
		{"a command", set, token, now, true, 74877, []string{"lazygit"}},
		{"arguments", several, token, now, true, 90412, []string{"resume-wrap", "ssh", "devbox"}},
		{"taken back", clear, token, now.Add(resumeAge), true, 74877, nil},
		{"old", clear, token, now.Add(resumeAge + time.Second), false, 0, nil},
		{"of another pane", set, newResumeToken(), now, false, 0, nil},
		{"changed", "pid=1" + several, token, now, false, 0, nil},
		{"unsigned", "pid=1:time=1795543200:clear=1", token, now, false, 0, nil},
		{"empty", "", token, now, false, 0, nil},
	} {
		got, ok := readResume([]byte(tc.report), tc.token, tc.now)
		if ok != tc.ok || got.pid != tc.pid || !slices.Equal(got.argv, tc.argv) {
			t.Errorf("%s: got %+v, %v", tc.name, got, ok)
		}
	}
}
