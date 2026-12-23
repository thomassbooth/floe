// Package harness lists the coding agents floe knows by name. What floe can do
// with one is in the packages that do it, in tables keyed by these names. An
// agent that is not listed goes by whatever it is called.
package harness

import (
	"path"
	"slices"
	"strings"
)

// The names that floe tells harnesses apart by, as in --kind and FLOE_AGENT.
const (
	Claude   = "claude"
	Codex    = "codex"
	Gemini   = "gemini"
	Qwen     = "qwen"
	OpenCode = "opencode"
	Amp      = "amp"
	Cursor   = "cursor"
	Copilot  = "copilot"
	Aider    = "aider"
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
	// paths are path parts only its install has, for programs whose file name
	// says nothing, such as Claude Code's native build (named after its
	// version) or a package's cli.js run by node.
	paths []string
}

var all = []Harness{
	{Name: Claude, Product: "Claude Code", Pastes: true, programs: []string{"claude"}, paths: []string{"/claude/versions/", "/@anthropic-ai/claude-code/"}},
	{Name: Codex, Product: "Codex", programs: []string{"codex"}, paths: []string{"/@openai/codex/"}},
	{Name: Gemini, Product: "Gemini CLI", programs: []string{"gemini"}, paths: []string{"/@google/gemini-cli/"}},
	{Name: Qwen, Product: "Qwen Code", programs: []string{"qwen"}, paths: []string{"/@qwen-code/qwen-code/"}},
	{Name: OpenCode, Product: "OpenCode", programs: []string{"opencode"}, paths: []string{"/opencode-ai/"}},
	{Name: Amp, Product: "Amp", programs: []string{"amp"}, paths: []string{"/@sourcegraph/amp/"}},
	{Name: Cursor, Product: "Cursor CLI", programs: []string{"cursor-agent"}, paths: []string{"/cursor-agent/"}},
	{Name: Copilot, Product: "GitHub Copilot CLI", programs: []string{"copilot"}, paths: []string{"/@github/copilot/"}},
	{Name: Aider, Product: "Aider", programs: []string{"aider"}},
}

// All returns the harnesses floe knows, in the order to list them.
func All() []Harness { return slices.Clone(all) }

// Named reports false for a harness that floe does not know.
func Named(name string) (Harness, bool) {
	return first(func(h Harness) bool { return h.Name == name })
}

// OfProgram returns the harness that a program or script is, by its path or name.
func OfProgram(prog string) (Harness, bool) {
	// A login shell's name starts with "-", as in "-zsh".
	name := strings.TrimPrefix(path.Base(prog), "-")
	return first(func(h Harness) bool {
		return slices.Contains(h.programs, name) ||
			slices.ContainsFunc(h.paths, func(p string) bool { return strings.Contains(prog, p) })
	})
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
