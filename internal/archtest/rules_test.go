package archtest

// layer is how far out a package is. Imports only go down, to a lower layer.
type layer int

const (
	base layer = iota
	model
	translators
	service
	adapters
	root
	// tools are for working on floe, and no part of it, so nothing in floe may
	// import them.
	tools
)

var layers = map[layer]struct {
	name, says string
	// system is set where packages may use files, processes and the network.
	system bool
}{
	base:        {name: "Base", says: "Building blocks that know nothing of what floe is", system: true},
	model:       {name: "Model", says: "What sessions, windows, jobs and agents are, and the rules for them"},
	translators: {name: "Translators", says: "Turn what comes from outside into the words of the model and back: keys, scripts, messages, hooks and the screens of agents"},
	service:     {name: "Service", says: "Runs the model: one actor goroutine, and the ports through which it reaches the outside"},
	adapters:    {name: "Adapters", says: "Drive the service, or do for it what takes the system: the terminal UI, the commands, PTYs, files, sockets, other machines and git"},
	root:        {name: "Root", says: "Builds everything and connects it: `floe` runs the client, `floe server` the server"},
	tools:       {name: "Tools", system: true},
}

type rule struct {
	layer layer
	// says is what the diagram has below the name.
	says string
	// imports are the packages of lower layers that it may import.
	imports []string
	// sideways are those of its own layer, each with the reason why it has to.
	sideways map[string]string
	// libraries are the packages from outside the project and the standard library.
	libraries []string
}

// rules has every package. One that imports what is not listed fails the tests, and so
// does a list with what is no longer imported. No entry can allow an import that goes up.
var rules = map[string]rule{
	"internal/queue":      {layer: base},
	"internal/stage":      {layer: base, says: "the steps that profiles time"},
	"internal/theme":      {layer: base, says: "colors"},
	"internal/atomicfile": {layer: base, says: "safe file writes"},
	"internal/harness":    {layer: base, says: "which agents floe knows"},

	"internal/agent": {layer: model, says: "what agents are"},
	"internal/heard": {layer: model, says: "what an agent says, and the sandbox it may come from"},
	"internal/observed": {layer: model, says: "the words for what is seen of agents", sideways: map[string]string{
		"internal/agent": "what is seen is said in terms of what agents are",
	}},
	"internal/lifecycle": {layer: model, says: "what comes of what is seen", sideways: map[string]string{
		"internal/agent":    "it turns what is seen into the events of agents",
		"internal/observed": "it takes in what is seen",
	}},
	"internal/domain": {layer: model, says: "sessions, pages, windows, jobs, commands, events", sideways: map[string]string{
		"internal/heard":    "what agents say is kept with the sandbox it may come from",
		"internal/observed": "a command brings what a hook saw",
	}},

	"internal/gate":        {layer: translators, says: "messages between a sandbox and the server"},
	"internal/input":       {layer: translators, says: "keys", imports: []string{"internal/domain"}},
	"internal/protocol":    {layer: translators, says: "messages between client and server", imports: []string{"internal/domain", "internal/observed", "internal/stage"}},
	"internal/observe":     {layer: translators, says: "events told in floe's own words", imports: []string{"internal/agent", "internal/domain", "internal/observed"}},
	"internal/agentscreen": {layer: translators, says: "reading each agent's window, and answering it", imports: []string{"internal/domain", "internal/harness"}},
	"internal/script": {layer: translators, says: "the words of commands for scripts", imports: []string{"internal/domain"}, sideways: map[string]string{
		"internal/input": "scripts name keys as the settings do",
	}},

	"internal/service": {layer: service, says: "the actor and its ports", imports: []string{
		"internal/agent", "internal/agentscreen", "internal/domain", "internal/gate", "internal/heard", "internal/lifecycle", "internal/observed",
		"internal/queue", "internal/script", "internal/stage",
	}},

	"internal/adapter/check": {layer: adapters, says: "the checks of tasks and jobs", imports: []string{"internal/domain", "internal/heard", "internal/observed", "internal/queue"}, sideways: map[string]string{
		"internal/adapter/process": "ending a check ends what it started",
	}},
	"internal/adapter/cli": {layer: adapters, says: "commands for scripts and agents", imports: []string{
		"internal/agent", "internal/domain", "internal/harness", "internal/heard", "internal/input", "internal/observe", "internal/observed", "internal/script", "internal/stage",
	}, sideways: map[string]string{
		"internal/adapter/hooks":    "floe agent installs and reads hooks",
		"internal/adapter/jobfile":  "floe job reads the files of jobs",
		"internal/adapter/process":  "a hook is told apart by the processes above it",
		"internal/adapter/worktree": "floe job makes the worktrees of its tasks",
	}},
	"internal/adapter/handover": {layer: adapters, says: "a newer floe in the server's place", imports: []string{"internal/domain", "internal/heard"}, sideways: map[string]string{
		"internal/adapter/store": "sessions and jobs are handed over in the format they are saved in",
	}},
	"internal/adapter/hooks":   {layer: adapters, says: "what agents report by", imports: []string{"internal/agent", "internal/atomicfile", "internal/domain", "internal/harness", "internal/observed"}},
	"internal/adapter/jobfile": {layer: adapters, says: "jobs written as YAML", imports: []string{"internal/domain"}, libraries: []string{"go.yaml.in/yaml/v4"}},
	"internal/adapter/machines": {layer: adapters, says: "saved machines and connections to them", imports: []string{"internal/atomicfile", "internal/domain"}, sideways: map[string]string{
		"internal/adapter/release":  "it brings floe to a machine that lacks it",
		"internal/adapter/remote":   "a connection to a machine is one to the floe there",
		"internal/adapter/settings": "saved machines are kept and watched as settings are",
		"internal/adapter/ssh":      "machines are reached over ssh",
	}},
	"internal/adapter/opener":  {layer: adapters, says: "links on the desktop"},
	"internal/adapter/process": {layer: adapters, says: "which processes run, and when they end", imports: []string{"internal/observed", "internal/queue"}, libraries: []string{"golang.org/x/sys/unix"}},
	"internal/adapter/profile": {layer: adapters, says: "recording profiles", imports: []string{"internal/stage"}},
	"internal/adapter/release": {layer: adapters, says: "downloads of floe"},
	"internal/adapter/remote": {layer: adapters, says: "client and server over a connection", imports: []string{
		"internal/agent", "internal/domain", "internal/gate", "internal/heard", "internal/observed", "internal/protocol", "internal/queue", "internal/stage",
	}, sideways: map[string]string{
		"internal/adapter/socket": "who connected to a gate is asked of its socket",
	}},
	"internal/adapter/sandbox":  {layer: adapters, says: "fsb, and the runs of sandboxes", imports: []string{"internal/domain"}},
	"internal/adapter/settings": {layer: adapters, says: "the user's files", imports: []string{"internal/atomicfile", "internal/input", "internal/theme"}},
	"internal/adapter/socket":   {layer: adapters, says: "where the server listens"},
	"internal/adapter/ssh":      {layer: adapters, says: "connections to other machines"},
	"internal/adapter/store":    {layer: adapters, says: "saved sessions and jobs", imports: []string{"internal/atomicfile", "internal/domain", "internal/heard"}},
	"internal/adapter/terminal": {layer: adapters, says: "PTYs and screens", imports: []string{
		"internal/agentscreen", "internal/domain", "internal/harness", "internal/observed", "internal/queue", "internal/stage",
	}, sideways: map[string]string{
		"internal/adapter/process": "a pane tells which programs run in it",
	}, libraries: []string{
		"charm.land/cvt", "github.com/charmbracelet/ultraviolet", "github.com/charmbracelet/x/ansi", "github.com/charmbracelet/x/ansi/parser", "github.com/creack/pty", "golang.org/x/sys/unix",
	}},
	"internal/adapter/ui": {layer: adapters, says: "windows, status bar, overlays", imports: []string{"internal/domain", "internal/heard", "internal/input", "internal/stage", "internal/theme"}, libraries: []string{
		"charm.land/bubbletea/v2", "charm.land/lipgloss/v2", "github.com/charmbracelet/ultraviolet", "github.com/charmbracelet/x/ansi",
	}},
	"internal/adapter/worktree": {layer: adapters, says: "git worktrees, and what changed in them", imports: []string{"internal/domain", "internal/queue"}},

	"cmd/floe": {layer: root, says: "builds and connects everything", imports: []string{
		"internal/adapter/check", "internal/adapter/cli", "internal/adapter/handover", "internal/adapter/machines", "internal/adapter/opener",
		"internal/adapter/process", "internal/adapter/profile", "internal/adapter/release", "internal/adapter/remote", "internal/adapter/sandbox", "internal/adapter/settings",
		"internal/adapter/socket", "internal/adapter/ssh", "internal/adapter/store", "internal/adapter/terminal", "internal/adapter/ui",
		"internal/adapter/worktree", "internal/domain", "internal/queue", "internal/service", "internal/stage",
	}, libraries: []string{"charm.land/bubbletea/v2", "github.com/charmbracelet/x/term", "golang.org/x/sys/unix"}},

	"internal/archtest": {layer: tools},
	"internal/licenses": {layer: tools},
	"internal/drive": {layer: tools, imports: []string{"internal/adapter/socket", "internal/domain"}, libraries: []string{
		"charm.land/cvt", "github.com/charmbracelet/ultraviolet", "github.com/charmbracelet/x/ansi", "github.com/creack/pty",
	}},
	"internal/drive/cmd": {layer: tools, imports: []string{"internal/script"}, sideways: map[string]string{
		"internal/drive": "it is the command of that package",
	}},
	"e2e": {layer: tools, libraries: []string{"charm.land/cvt", "github.com/charmbracelet/ultraviolet", "github.com/charmbracelet/x/ansi"}},
}
