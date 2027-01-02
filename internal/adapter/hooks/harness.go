package hooks

import (
	"cmp"
	"path/filepath"
	"slices"

	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/harness"
	"github.com/thomassbooth/floe/internal/observed"
)

// Harness is all that floe does with the hooks of one kind of coding agent.
// What is nil or empty is something the agent has no use for.
type Harness struct {
	// Name is one of those in internal/harness.
	Name string
	// SettingsPath is where the agent keeps its hooks.
	SettingsPath func(getenv func(string) string) (string, error)
	install      func(home Home, path string) (Change, error)
	uninstall    func(home Home, path string) (Change, error)
	status       func(home Home, path string) (Status, error)
	// What is a word for what floe adds, or "" for AddsHooks.
	What string
	// Installed is what to tell the user once hooks are newly in place.
	Installed string
	// Read makes sense of what one of the agent's hooks gets on stdin. It is nil
	// for one that puts what happens in floe's own words, for floe agent observe.
	Read func(data []byte) (Report, error)
	// Shared reports whether a process with these arguments runs the hooks of
	// several windows, so that its environment does not tell whose one is.
	Shared func(args []string) bool
	// ConversationEnv is the variable that tells a command which conversation of
	// the agent ran it, for one with Shared.
	ConversationEnv string
	// Unplaced says when floe knows the window of such a conversation, and what
	// the user can do about it.
	Unplaced string
	// Alone returns the arguments that start the agent without what Shared is
	// about, given those to start it with.
	Alone func(command []string) []string
	// Inside returns the arguments that start the agent in a sandbox of floe's, given those
	// to start it with. It only adds options, and runs nothing: whoever asks for the command
	// can be in a sandbox, and this is called outside of it.
	Inside func(command []string) []string
	// Between reports whether a process with these arguments stands between the
	// agent and the shell of a hook that it runs.
	Between func(args []string) bool
	// skillDir is where the agent looks for skills, given where its hooks are.
	// It is nil for one that reads the directory most agents share.
	skillDir func(settings string, getenv func(string) string) (string, error)
	// Answers is whether its plugin passes answers on by the ID of a request, as
	// docs/observe.md describes, so that no dialog has to be read for them.
	Answers bool
	// home is where its settings are.
	home Home
}

// Install puts floe's hooks in the agent's settings at path.
func (h Harness) Install(path string) (Change, error) {
	if err := h.home.checkProgram(); err != nil {
		return Change{Path: path}, err
	}
	return h.install(h.home, path)
}

// Uninstall takes them out again.
func (h Harness) Uninstall(path string) (Change, error) { return h.uninstall(h.home, path) }

// Status says how far they are in place.
func (h Harness) Status(path string) (Status, error) { return h.status(h.home, path) }

// AgentOf returns the agent that runs a hook, followed by the processes above it,
// or nothing if it is gone. Above are those that the hook runs below, nearest
// first: the shell that runs its command, what may stand between, and the agent.
func (h Harness) AgentOf(above []observed.Process, args func(pid int) []string) []observed.Process {
	if len(above) > 0 {
		above = above[1:]
	}
	if h.Between != nil && len(above) > 1 && h.Between(args(above[0].PID)) {
		above = above[1:]
	}
	return above
}

// AddsHooks is what floe adds for most harnesses.
const AddsHooks = "hooks"

// Adds is a word for what floe adds.
func (h Harness) Adds() string { return cmp.Or(h.What, AddsHooks) }

// Report is what one run of a hook says.
type Report struct {
	// Who is the agent, as far as the hook's input tells.
	Who          observed.Origin
	Observations []observed.Observation
	// Message is what a blocked agent asks, if the hook says.
	Message string
	// Dir is where the window's own agent works, not a subagent of it.
	Dir string
	// Call is the tool call that the hook announces, if floe can answer for it.
	Call *domain.ToolCall
	// Context is what the hook prints for the agent to read, or nil.
	Context []byte
}

// DefaultHarness is the one meant where none is named, as by the hooks that
// older versions of floe installed.
const DefaultHarness = harness.Claude

var harnesses = []Harness{
	{
		Name:         harness.Claude,
		SettingsPath: ClaudeSettingsPath,
		install: func(home Home, path string) (Change, error) {
			v := InstalledClaudeVersion()
			ch, err := InstallClaude(home, path, v)
			ch.Note = claudeLeftOut(ch.LeftOut, v)
			return ch, err
		},
		uninstall: Uninstall,
		status: func(home Home, path string) (Status, error) {
			return ReadClaudeStatus(home, path, InstalledClaudeVersion())
		},
		Installed: `Claude Code in a floe window now tells floe whether it is idle, working or
waiting for you, sessions already running included; outside floe the hooks
do nothing.
`,
		Read: readClaude,
		skillDir: func(settings string, _ func(string) string) (string, error) {
			return filepath.Join(filepath.Dir(settings), "skills"), nil
		},
	},
	{
		Name:         harness.Codex,
		SettingsPath: CodexHooksPath,
		install: func(home Home, path string) (Change, error) {
			ch, err := InstallCodex(home, path)
			ch.Note = codexNote
			return ch, err
		},
		uninstall: Uninstall,
		status:    ReadCodexStatus,
		Installed: `
Codex runs them only once you trust them. The next time you start it, it says
"Hooks need review": pick "Trust all and continue", or "Review hooks" to see
them first. If you skip that, type /hooks in Codex to do it later. It asks
again only if the hooks change, which updating floe does not do by itself.
Outside floe the hooks do nothing.
`,
		Read:            readCodex,
		Shared:          CodexShared,
		ConversationEnv: "CODEX_THREAD_ID",
		Unplaced: "Codex says so once its first turn is over, and never if it has full access to the disk or was started with options such as --sandbox. " +
			"To have it known from the start, the user can type /title in Codex and add \"Thread ID\"",
		Alone:  codexAlone,
		Inside: codexInside,
	},
	opencodeHarness,
	kiloHarness,
	antigravityHarness,
	grokHarness,
	lettaHarness,
	piHarness,
	ompHarness,
	kimiHarness,
	makiHarness,
	mastraHarness,
	copilot,
	cursor,
	droid,
	gemini,
	qwen,
	qoder,
}

const codexNote = `
Codex says which conversation a window shows once its first turn is over. Until
then floe goes by the screen, which does not show subagents, and what Codex asks
can only be answered there. To have it from the start, type /title in Codex and
add "Thread ID": floe leaves that out of the window's name, but other terminals
show it.
`

// Harnesses are those whose hooks floe knows, in the order to list them, with the user's
// own settings.
func Harnesses() []Harness { return Home{}.Harnesses() }

// HarnessNamed reports false for a harness whose hooks floe does not know.
func HarnessNamed(name string) (Harness, bool) {
	i := slices.IndexFunc(harnesses, func(h Harness) bool { return h.Name == name })
	if i < 0 {
		return Harness{}, false
	}
	return harnesses[i], true
}
