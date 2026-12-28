package hooks

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/thomassbooth/floe/internal/domain"
)

// What Maki 0.8.2 said of a stand-in for its model, but for the text.
func TestWhatMakiSaysShowsWhatItDoes(t *testing.T) {
	t.Parallel()
	follow(t, readMaki, []happened{
		{`{"event":"SessionFocusChanged","session_id":"s","cwd":"/srv"}`, "idle turn 0"},
		{`{"event":"TurnStart","session_id":"s"}`, "working turn 1"},
		{`{"event":"ToolStart","session_id":"s","cwd":"/srv","tool_id":"c0","tool":"bash"}`, ""},
		{`{"event":"PermissionPrompt","session_id":"s","cwd":"/srv","tool_id":"c0","tool":"bash","input":{"command":"ls"},"scopes":["ls"]}`, "permission turn 1"},
		{`{"event":"Answered","session_id":"s","tool_id":"c0"}`, "working turn 1"},
		// Maybe another one's prompt was answered.
		{`{"event":"PermissionPrompt","session_id":"s","cwd":"/srv","tool_id":"c0","tool":"bash","input":{"command":"ls"},"scopes":["ls"]}`, "permission turn 1"},
		{`{"event":"ToolDone","session_id":"s","tool_id":"c0","tool":"bash"}`, "working turn 1"},
		// The prompt can come before the call.
		{`{"event":"PermissionPrompt","session_id":"s","cwd":"/srv","tool_id":"c1","tool":"webfetch","input":{"url":"https://example.com/"},"scopes":["https://example.com/"]}`, "permission turn 1"},
		{`{"event":"ToolStart","session_id":"s","cwd":"/srv","tool_id":"c1","tool":"webfetch"}`, ""},
		{`{"event":"ToolDone","session_id":"s","tool_id":"c1","tool":"webfetch"}`, "working turn 1"},
		{`{"event":"TurnEnd","session_id":"s","reason":"finished"}`, "idle turn 1"},
		{`{"event":"TurnStart","session_id":"s"}`, "working turn 2"},
		{`{"event":"ToolStart","session_id":"s","cwd":"/srv","tool_id":"c2","tool":"question","input":{"questions":[{"question":"Which?","header":"One","options":[{"label":"A"},{"label":"B"}]}]}}`, "input turn 2"},
		{`{"event":"ToolDone","session_id":"s","tool_id":"c2","tool":"question"}`, "working turn 2"},
		{`{"event":"TurnEnd","session_id":"s","reason":"cancelled"}`, "idle turn 2"},
		{`{"event":"TurnStart","session_id":"s"}`, "working turn 3"},
		{`{"event":"TurnError","session_id":"s","text":"no such model"}`, "failed turn 3"},
	})
}

func TestMakiSubagentsAreShown(t *testing.T) {
	t.Parallel()
	follow(t, readMaki, []happened{
		{`{"event":"SessionFocusChanged","session_id":"s","cwd":"/srv"}`, "idle turn 0"},
		{`{"event":"TurnStart","session_id":"s"}`, "working turn 1"},
		{`{"event":"ToolStart","session_id":"s","cwd":"/srv","tool_id":"t1","tool":"task"}`, ""},
		{`{"event":"TaskStatusChanged","session_id":"s","task_id":"t1","name":"Look around","status":"working"}`, "working turn 1, Look around working turn 1"},
		{`{"event":"PermissionPrompt","session_id":"s","task_id":"t1","cwd":"/srv","tool_id":"k1","tool":"bash","input":{"command":"ls"},"scopes":["ls"]}`, "working turn 1, Look around permission turn 1"},
		{`{"event":"Answered","session_id":"s","task_id":"t1","tool_id":"k1"}`, "working turn 1, Look around working turn 1"},
		{`{"event":"TaskStatusChanged","session_id":"s","task_id":"t1","name":"Look around","status":"done"}`, "working turn 1, Look around exited turn 1"},
		{`{"event":"ToolDone","session_id":"s","tool_id":"t1","tool":"task"}`, ""},
		{`{"event":"TurnEnd","session_id":"s","reason":"finished"}`, "idle turn 1, Look around exited turn 1"},
	})
}

func TestMakisCallIsToldInFullOrNotAtAll(t *testing.T) {
	t.Parallel()
	const cwd = "/srv"
	call := func(tool, input string, scopes ...string) *domain.ToolCall {
		return MakiCall(MakiInput{Event: makiPermission, Dir: cwd, ToolID: "c", Tool: tool, Input: []byte(input), Scopes: scopes})
	}
	for input, dir := range map[string]string{
		`{"command":"ls && rm a"}`:                                         cwd,
		`{"command":"ls && rm a","workdir":"sub","timeout":5}`:             "/srv/sub",
		`{"command":"ls && rm a","workdir":"/tmp","description":"Remove"}`: "/tmp",
		`{"command":"ls && rm a","background":false}`:                      cwd,
	} {
		c := call("bash", input, "rm a")
		if c == nil || c.Action != domain.CallRun || c.New != "ls && rm a" || c.Dir != dir || strings.Join(c.Parts, "|") != "rm a" {
			t.Errorf("%s: %+v", input, c)
		}
	}
	if c := call("write", `{"path":"a.txt","content":"one\n"}`, "/srv/a.txt"); c == nil || c.Action != domain.CallCreate || c.Path != "/srv/a.txt" || c.New != "one\n" {
		t.Errorf("a write: %+v", c)
	}
	for name, c := range map[string]*domain.ToolCall{
		"in the background":  call("bash", `{"command":"ls","background":true}`, "ls"),
		"an unknown field":   call("bash", `{"command":"ls","sudo":true}`, "ls"),
		"a hidden character": call("bash", `{"command":"ls \u202e a"}`, "ls"),
		"an escape":          call("bash", `{"command":"ls \u001b[8m a"}`, "ls"),
		"no command":         call("bash", `{}`, "ls"),
		"nothing said of it": call("bash", ``, "ls"),
		"no parts":           call("bash", `{"command":"ls"}`),
		"too long":           call("bash", `{"command":"`+strings.Repeat("a", maxCallText)+`"}`, "ls"),
		"an append":          call("write", `{"path":"/a","content":"b","append":true}`, "/a"),
		"an edit":            call("edit", `{"path":"/a","old_string":"b","new_string":"c"}`, "/a"),
		"no directory":       MakiCall(MakiInput{Event: makiPermission, ToolID: "c", Tool: "bash", Input: []byte(`{"command":"ls"}`), Scopes: []string{"ls"}}),
		"a call that starts": MakiCall(MakiInput{Event: "ToolStart", Dir: cwd, ToolID: "c", Tool: "bash", Input: []byte(`{"command":"ls"}`), Scopes: []string{"ls"}}),
	} {
		if c != nil {
			t.Errorf("%s: %+v", name, c)
		}
	}
}

func TestMakisPluginComesAndGoes(t *testing.T) {
	t.Parallel()
	data := t.TempDir()
	dir, err := MakiPackagesPath(func(string) string { return data })
	if err != nil || dir != filepath.Join(data, "maki", "site", "pack", "floe", "start") {
		t.Fatalf("%q, %v", dir, err)
	}
	if ch, err := makiHarness.Install(dir); err != nil || !ch.Changed {
		t.Fatalf("%+v, %v", ch, err)
	}
	if st, err := makiHarness.Status(dir); err != nil || !st.Current() {
		t.Errorf("%+v, %v", st, err)
	}
	if ch, err := makiHarness.Uninstall(dir); err != nil || ch.Removed != 2 {
		t.Errorf("%+v, %v", ch, err)
	}
}

// playMaki plays a script of testdata/maki to the plugin, as testdata/maki/run.lua
// stands in for Maki, and returns what the plugin had floe told, a line each.
func playMaki(t *testing.T, script string) []string {
	t.Helper()
	var run []string
	for _, name := range []string{os.Getenv("FLOE_TEST_LUA"), "luajit", "lua"} {
		if path, err := exec.LookPath(name); name != "" && err == nil {
			run = []string{path}
			break
		}
	}
	if path, err := exec.LookPath("nvim"); run == nil && err == nil {
		run = []string{path, "-l"}
	}
	if run == nil {
		t.Skip("there is no Lua to run the plugin with")
	}
	dir := t.TempDir()
	if _, err := makiHarness.Install(dir); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(run[0], append(run[1:], "testdata/maki/run.lua", filepath.Join(dir, "floe", "plugin", "floe.lua"), "testdata/maki/"+script)...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	return strings.Split(strings.TrimSpace(string(out)), "\n")
}

// The rows are shaped as maki.task.list() of https://maki.sh/docs/lua-api/ has them.
func TestMakisSubagentsShowInASessionSwitchedTo(t *testing.T) {
	t.Parallel()
	shown := follows(t, makiHarness, playMaki(t, "switch.lua")...)
	// The other session has none, and this one's go on unseen meanwhile.
	const other, back = "idle turn 1, Look around exited turn 1", "working turn 2, Look around working turn 1, Read the docs working turn 1"
	if n := len(shown); n < 3 || shown[n-3] != other || shown[n-1] != back {
		t.Errorf("it shows\n%s\nwant %q and at last %q", strings.Join(shown, "\n"), other, back)
	}
}

func TestWhatAMakiSubagentSaysIsNotTheAnswer(t *testing.T) {
	t.Parallel()
	said := playMaki(t, "answer.lua")
	in, err := ParseMakiInput([]byte(said[len(said)-1]))
	if err != nil || in.Event != "TurnEnd" || in.Text != "It is the cache." {
		t.Errorf("the turn ended with %+v, %v", in, err)
	}
}
