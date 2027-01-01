package agentscreen

import (
	"path"
	"slices"
	"strings"
)

// launcher is a program that runs another, which its arguments name, as in
// "node /usr/local/bin/claude" or "sudo -u me claude".
type launcher struct {
	names []string
	// verbs come before the program, as in "npm exec claude". With needsVerb it
	// runs none without one.
	verbs     []string
	needsVerb bool
	// valued are the options whose value is an argument of its own, which is
	// not the program.
	valued []string
	// numbered are the options whose value is the next argument only if that is
	// a number, as in "fsb --local 11434 claude" and "fsb --local claude".
	numbered []string
	// code are the options that give what to run as code, or say to run nothing.
	// Those of one letter can be among others, as in "-lc".
	code []string
	// assigns is set where NAME=value can come before the program.
	assigns bool
	// fetches is set for one that takes packages, maybe with a version.
	fetches bool
}

var launchers = []launcher{
	{
		names: []string{"node", "nodejs"},
		valued: []string{"-r", "--require", "--import", "--loader", "--experimental-loader", "-C", "--conditions",
			"--env-file", "--env-file-if-exists", "--title", "--stack-trace-limit", "--max-old-space-size"},
		code: []string{"-e", "--eval", "-p", "--print"},
	},
	{names: []string{"python"}, valued: []string{"-W", "-X", "--check-hash-based-pycs"}, code: []string{"-c"}},
	{names: []string{"ruby"}, valued: []string{"-r", "-I", "-C", "-E"}, code: []string{"-e"}},
	{names: []string{"perl"}, valued: []string{"-I"}, code: []string{"-e", "-E"}},
	{names: []string{"sh", "bash", "zsh", "dash", "ksh"}, valued: []string{"-o", "+o", "-O", "+O", "--rcfile", "--init-file"}, code: []string{"-c"}},

	{names: []string{"npx", "npx-cli.js", "pnpx"}, valued: []string{"-p", "--package", "-w", "--workspace"}, code: []string{"-c", "--call"}, fetches: true},
	{names: []string{"npm", "npm-cli.js"}, verbs: []string{"exec", "x"}, needsVerb: true, valued: []string{"-p", "--package", "-w", "--workspace"}, code: []string{"-c", "--call"}, fetches: true},
	{names: []string{"pnpm", "yarn"}, verbs: []string{"exec", "dlx"}, needsVerb: true, valued: []string{"-p", "--package", "-C", "--dir", "--cwd"}, code: []string{"-c", "--shell-mode"}, fetches: true},
	{names: []string{"bun"}, verbs: []string{"run", "x"}, valued: []string{"-r", "--preload", "--cwd", "--env-file", "-c", "--config"}, code: []string{"-e", "--eval", "-p", "--print"}, fetches: true},
	{names: []string{"bunx"}, valued: []string{"-p", "--package"}, fetches: true},
	{names: []string{"uvx"}, valued: []string{"--from", "--with", "-p", "--python"}, fetches: true},
	{names: []string{"uv"}, verbs: []string{"tool", "run"}, needsVerb: true, valued: []string{"--from", "--with", "-p", "--python", "--project", "--directory"}, fetches: true},
	{names: []string{"pipx"}, verbs: []string{"run"}, needsVerb: true, valued: []string{"--spec", "--python"}, fetches: true},

	{
		names: []string{"sudo"}, assigns: true,
		valued: []string{"-u", "--user", "-g", "--group", "-h", "--host", "-p", "--prompt", "-C", "--close-from",
			"-D", "--chdir", "-R", "--chroot", "-T", "--command-timeout", "-r", "--role", "-t", "--type", "-U", "--other-user"},
		code: []string{"-e", "--edit", "-l", "--list"},
	},
	{names: []string{"doas"}, valued: []string{"-u", "-C"}},
	{names: []string{"env"}, assigns: true, valued: []string{"-u", "--unset", "-C", "--chdir", "-P"}, code: []string{"-S", "--split-string"}},
	{names: []string{"nice"}, valued: []string{"-n", "--adjustment"}},
	{names: []string{"nohup"}},
	{names: []string{"caffeinate"}, valued: []string{"-t", "-w"}},
	{names: []string{"fsb"}, valued: []string{"--allow", "--read", "--env", "--socket", "--name", "--join"}, numbered: []string{"--local"}, code: []string{"--dry-run", "--help"}},
}

func launcherOf(prog string) (launcher, bool) {
	name := strings.TrimPrefix(path.Base(prog), "-")
	if strings.HasPrefix(strings.ToLower(name), "python") {
		name = "python" // python3.12, or Python as it is within a framework on macOS
	}
	i := slices.IndexFunc(launchers, func(l launcher) bool { return slices.Contains(l.names, name) })
	if i < 0 {
		return launcher{}, false
	}
	return launchers[i], true
}

// launched returns the program that a launcher given args runs, with the
// arguments of that, or nil if it runs none that has a name.
func (l launcher) launched(args []string) []string {
	verb := !l.needsVerb
	for i := 0; i < len(args); i++ {
		switch arg := args[i]; {
		case l.runsCode(arg):
			return nil
		case slices.Contains(l.valued, arg):
			i++
		case slices.Contains(l.numbered, arg):
			if i+1 < len(args) && isNumber(args[i+1]) {
				i++
			}
		case arg == "" || arg[0] == '-', l.assigns && strings.Contains(arg, "="):
		case slices.Contains(l.verbs, arg):
			verb = true
		case !verb:
			return nil
		default:
			if at := strings.LastIndex(arg, "@"); l.fetches && at > 0 && !strings.Contains(arg[at:], "/") {
				arg = arg[:at]
			}
			return append([]string{arg}, args[i+1:]...)
		}
	}
	return nil
}

func isNumber(arg string) bool {
	return arg != "" && strings.Trim(arg, "0123456789") == ""
}

func (l launcher) runsCode(arg string) bool {
	if slices.Contains(l.valued, arg) {
		return false
	}
	cluster := len(arg) > 1 && arg[0] == '-' && arg[1] != '-'
	return slices.ContainsFunc(l.code, func(option string) bool {
		return arg == option || cluster && len(option) == 2 && strings.Contains(arg[1:], option[1:])
	})
}

// maxLaunchers bounds how far commands looks, as in "sudo env npx claude".
const maxLaunchers = 6

// commands are the program that a process is and, for a launcher, what that
// runs, each with its arguments. Nothing else in the arguments counts, so an
// editor on a file called claude is an editor.
func (p Program) commands() [][]string {
	args := p.Args
	// npm writes over its arguments with a title: "npm exec claude --resume".
	if len(args) > 0 && strings.Contains(args[0], " ") && strings.Join(args[1:], "") == "" {
		args = strings.Fields(args[0])
	}
	var out [][]string
	if p.Exe != "" {
		out = append(out, append([]string{p.Exe}, args[min(1, len(args)):]...))
	}
	if len(args) == 0 {
		return out
	}
	out = append(out, args)
	l, ok := launcherOf(args[0])
	if !ok {
		// It can have been given another name than its own.
		l, ok = launcherOf(p.Exe)
	}
	for range maxLaunchers {
		if !ok {
			break
		}
		if args = l.launched(args[1:]); args == nil {
			break
		}
		out = append(out, args)
		l, ok = launcherOf(args[0])
	}
	return out
}
