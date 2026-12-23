// Package harness lists the coding agents floe knows by name. What floe can do
// with one is in the packages that do it, in tables keyed by these names. An
// agent that is not listed goes by whatever it is called.
package harness

import (
	"path"
	"regexp"
	"slices"
	"strings"
)

// The names that floe tells harnesses apart by, as in --kind and FLOE_AGENT.
const (
	Claude      = "claude"
	Codex       = "codex"
	Gemini      = "gemini"
	Qwen        = "qwen"
	OpenCode    = "opencode"
	Amp         = "amp"
	Cursor      = "cursor"
	Copilot     = "copilot"
	Aider       = "aider"
	Pi          = "pi"
	OMP         = "omp"
	Antigravity = "antigravity"
	Cline       = "cline"
	Devin       = "devin"
	Droid       = "droid"
	Grok        = "grok"
	Hermes      = "hermes"
	Kilo        = "kilo"
	Kimi        = "kimi"
	Kiro        = "kiro"
	Letta       = "letta"
	Maki        = "maki"
	MastraCode  = "mastracode"
	Muse        = "muse"
	Qoder       = "qoder"
)

// Harness is a program that coding agents run on.
type Harness struct {
	Name string
	// Product is what its makers call it, for people.
	Product string
	// Pastes is set for one that turns on bracketed paste once it reads keys,
	// which can be after its first hook.
	Pastes bool

	programs []string
	// packages are the npm packages it comes in. Their scripts have names that
	// say nothing, such as cli.js, and npx is given the package's name.
	packages []string
	// installs match the end of the path of a program that is in no package and
	// whose file name says nothing, such as Claude Code's native build, named
	// after its version.
	installs []string
	// shared is set where another well-known program goes by the same name.
	shared *arguments
}

// arguments tell a harness from another program of the same name.
type arguments struct {
	// words are all that the first argument can be, if it is no option.
	words []string
	// never matches an argument that only the other program takes.
	never *regexp.Regexp
}

func (a *arguments) fit(args []string) bool {
	if a == nil || len(args) == 0 {
		return true
	}
	if first := args[0]; first != "" && first[0] != '-' && !slices.Contains(a.words, first) {
		return false
	}
	return a.never == nil || !slices.ContainsFunc(args, a.never.MatchString)
}

var all = []Harness{
	{Name: Claude, Product: "Claude Code", Pastes: true, programs: []string{"claude"}, packages: []string{"@anthropic-ai/claude-code"}, installs: []string{"claude/versions/[0-9]*"}},
	{Name: Codex, Product: "Codex", programs: []string{"codex"}, packages: []string{"@openai/codex"}},
	{Name: Gemini, Product: "Gemini CLI", programs: []string{"gemini"}, packages: []string{"@google/gemini-cli"}},
	{Name: Qwen, Product: "Qwen Code", programs: []string{"qwen"}, packages: []string{"@qwen-code/qwen-code"}},
	{Name: OpenCode, Product: "OpenCode", programs: []string{"opencode"}, packages: []string{"opencode-ai"}},
	// There is an editor called amp too, which takes files.
	{Name: Amp, Product: "Amp", programs: []string{"amp"}, packages: []string{"@sourcegraph/amp", "@ampcode/cli"}, shared: &arguments{words: []string{"threads", "thread", "t"}}},
	{Name: Cursor, Product: "Cursor CLI", programs: []string{"cursor-agent"}, installs: []string{"cursor-agent/versions/*/index.js"}},
	// The AWS Copilot CLI is all commands, such as "copilot svc deploy". Those of
	// this one, but for running a workflow, are settings and the like.
	{Name: Copilot, Product: "GitHub Copilot CLI", programs: []string{"copilot"}, packages: []string{"@github/copilot"}, shared: &arguments{words: []string{"workflow"}}},
	{Name: Aider, Product: "Aider", programs: []string{"aider"}},
	{Name: Pi, Product: "Pi", programs: []string{"pi"}, packages: []string{"@earendil-works/pi-coding-agent", "@mariozechner/pi-coding-agent"}},
	{Name: OMP, Product: "OMP", programs: []string{"omp"}, packages: []string{"@oh-my-pi/pi-coding-agent"}},
	{Name: Antigravity, Product: "Antigravity CLI", programs: []string{"agy", "antigravity", "antigravity-cli"}},
	{Name: Cline, Product: "Cline", programs: []string{"cline"}},
	{Name: Devin, Product: "Devin CLI", programs: []string{"devin"}},
	{Name: Droid, Product: "Droid", programs: []string{"droid"}},
	{Name: Grok, Product: "Grok CLI", programs: []string{"grok"}, packages: []string{"@xai-official/grok", "grok-dev", "@vibe-kit/grok-cli"}},
	// Hermes is also a JavaScript engine, which takes scripts and bytecode.
	{Name: Hermes, Product: "Hermes Agent", programs: []string{"hermes", "hermes-agent"}, shared: &arguments{words: []string{"chat"}, never: regexp.MustCompile(`\.(?:[cm]?js|hbc)$`)}},
	{Name: Kilo, Product: "Kilo Code CLI", programs: []string{"kilo", "kilocode"}, packages: []string{"@kilocode/cli"}},
	{Name: Kimi, Product: "Kimi Code CLI", programs: []string{"kimi", "kimi-code"}, packages: []string{"@moonshot-ai/kimi-code"}},
	{Name: Kiro, Product: "Kiro CLI", programs: []string{"kiro", "kiro-cli"}},
	// Letta's own server is started by "letta server".
	{Name: Letta, Product: "Letta Code", programs: []string{"letta", "letta-code"}, packages: []string{"@letta-ai/letta-code"}, shared: &arguments{}},
	{Name: Maki, Product: "Maki", programs: []string{"maki"}},
	{Name: MastraCode, Product: "MastraCode", programs: []string{"mastracode"}},
	{Name: Muse, Product: "Muse Code", programs: []string{"muse", "muse-code"}},
	{Name: Qoder, Product: "Qoder CLI", programs: []string{"qodercli", "qoder"}, packages: []string{"@qoder-ai/qodercli"}},
}

// All returns the harnesses floe knows, in the order to list them.
func All() []Harness { return slices.Clone(all) }

// Named reports false for a harness that floe does not know.
func Named(name string) (Harness, bool) {
	return first(func(h Harness) bool { return h.Name == name })
}

// OfProgram returns the harness that a program or script is, by its path or
// name, or that of its npm package. Its arguments, where known, tell it from
// others of that name.
func OfProgram(prog string, args ...string) (Harness, bool) {
	// A login shell's name starts with "-", as in "-zsh".
	name := strings.TrimPrefix(path.Base(prog), "-")
	return first(func(h Harness) bool {
		known := slices.Contains(h.programs, name) ||
			slices.ContainsFunc(h.packages, func(p string) bool { return prog == p || inPackage(prog, p) }) ||
			slices.ContainsFunc(h.installs, func(end string) bool { return endsIn(prog, end) })
		return known && h.shared.fit(args)
	})
}

// inPackage leaves out what the package depends on, which can be installed
// inside it, and directories that only have the name of one.
func inPackage(prog, name string) bool {
	const modules = "/node_modules/"
	i := strings.LastIndex(prog, modules)
	return i >= 0 && strings.HasPrefix(prog[i+len(modules):], name+"/")
}

func endsIn(prog, pattern string) bool {
	parts := strings.Split(prog, "/")
	n := strings.Count(pattern, "/") + 1
	if len(parts) < n {
		return false
	}
	ok, _ := path.Match(pattern, strings.Join(parts[len(parts)-n:], "/"))
	return ok
}

// Product is what to call a harness of any name before people.
func Product(name string) string {
	if h, ok := Named(name); ok {
		return h.Product
	}
	return name
}

func first(is func(Harness) bool) (Harness, bool) {
	i := slices.IndexFunc(all, is)
	if i < 0 {
		return Harness{}, false
	}
	return all[i], true
}
