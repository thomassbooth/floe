# floe

A terminal multiplexer with free-floating windows, and a home for your coding
agents. Programs run in a background server, so closing the terminal never
stops them.

![floe with an agent, a dev server and pinned tests in floating windows, and a sidebar of every agent and who works for whom](docs/images/windows.png)

## Install

```sh
brew install thomassbooth/tap/floe
```

Or, on Linux and macOS, without Homebrew:

```sh
curl -fsSL https://raw.githubusercontent.com/thomassbooth/floe/main/install.sh | sh
```

Then run `floe`. There are also [Linux packages, `go install` and builds from
source](docs/install.md).

## Windows that go where you want

Drag, resize and overlap them, snap them to an edge, pin one on top, or tidy
them all into a grid with one key. Put those that belong together on a page of
their own, and see one page at a time. Detach whenever you like: run `floe` again
and everything is where you left it, and layouts even survive a reboot.

## Answer your agents without leaving your work

floe knows when Claude Code, Codex, Gemini CLI and [over twenty
others](#supported-agents) are working, done or waiting for you. Press
`ctrl+b a` and their questions come to you, one after the other.

![A question from an agent in another session, answered with a number key](docs/images/answer.png)

### Set up your agents

floe can tell a lot from an agent's screen. Install its hooks and the agent
tells floe itself what it is doing, which also lets you answer it from anywhere
and see its subagents. Run this once for each agent you use:

```sh
floe agent install claude     # hooks, and a skill for windows and tasks
floe agent install codex      # then choose "Trust all" when Codex next starts
floe agent install opencode
floe agent status             # what is installed, and what is out of date
floe agent uninstall claude   # takes out only what floe added
```

Run the install again after upgrading floe.

### Supported agents

| floe can | Agents |
|---|---|
| Follow them by their hooks and answer them | Claude Code, Codex, Gemini CLI, Qwen Code, OpenCode, OMP, Grok CLI, Kilo Code CLI, Kimi Code CLI, Maki, MastraCode |
| Follow them by their hooks | Cursor CLI, GitHub Copilot CLI, Pi, Antigravity CLI, Droid, Letta Code, Qoder CLI |
| Tell from the screen how they are doing | Amp, Aider, Cline, Devin CLI, Hermes Agent, Kiro CLI, Muse Code |

How much the hooks tell differs from one agent to the next. Cursor CLI's tell
only of turns and subagents, so floe reads the rest from its screen.
[Coding agents](docs/coding-agents.md) has the name to install each by and the
limits of each, and how to add one that is not here.

## Agents that work together

When parts of the work can go on side by side, your agent opens another agent for each and
gives it a task. Together the tasks are a job. A task can wait for others: here `button` started
once `api` was done, and was told what `api` reported. The agent that began the job leads
it, and hears when each is done or stuck.

![An agent leading three others: one task is done, one is at work and one waits for its turn](docs/images/jobs.png)

Every agent has a window you can watch and type in, and the sidebar shows who works for
whom. The Jobs tab of `ctrl+b w` has each task and what came of it.

Agents learn this from the skill that comes with [floe's hooks](#set-up-your-agents).
Then just ask for what you want. Your agent decides whether that suits a job, or you
say so:

> Add CSV export to reports. Split it between agents, and have codex do the API.

Each job is a file in `.floe/jobs` in your project, which git ignores. You can also write
one yourself, and have floe open the agents:

```yaml
job: csv-export
goal: People can download any report as CSV
tasks:
  api:
    agent: codex
    prompt: Add GET /export to the API, with tests
    check: go test ./api/...
  button:
    agent: claude --model opus
    after: [api]
    prompt: Add an export button to the report page that calls it
```

```sh
floe job apply export.yaml
```

A `check` has to pass before a task is done: if it fails, its agent gets the output and goes on.
An agent whose API is overloaded, or that hits a usage limit, is asked to go on once that has passed.
With `leader: claude` in place of the tasks, floe opens that agent and it plans them.
[Job files](docs/jobs.md) has the rest, and tasks can be given
[one by one](docs/scripting.md#jobs-and-tasks) too.

## Agents in a sandbox

floe can run an agent so that it can change its project and little else. With
[fsb](https://github.com/thomassbooth/fsb) installed:

```sh
floe agent install claude --sandbox
floe agent start --sandbox -- claude
```

You still see how it is doing and answer it, and it still opens windows and leads jobs, all in
the same sandbox. [Agents in a sandbox](docs/sandbox.md) says what it can do, and what it does not protect you from.

## Every agent, on every machine

`ctrl+b o` shows them all: what each was asked, its branch and its subagents.
Add [other machines](docs/machines.md) over ssh with `ctrl+b r`, and their
agents show up next to the ones here.

![Every agent on two machines, with its state, task and branch](docs/images/agents.png)

## Make it yours

Eight themes with a live preview, or [your own](docs/configuration.md#custom-themes).
Every key can be [changed](docs/configuration.md#custom-keys).

![The theme picker](docs/images/themes.png)

## Commands

```sh
floe                 # open floe, or come back to it
floe new -s work     # make a session called work
floe attach work     # go back to it
floe ls              # list the sessions
floe --remote box    # show the floe on another machine
floe kill-server     # stop everything; layouts are kept, and jobs carry on next time
floe help            # every command; floe COMMAND --help for one
```

Start agents and work with them from a script, or from another agent:

```sh
floe agent list
floe agent start --worktree fix-login --prompt "fix the login bug" -- claude
floe agent prompt main:3 "now add a test" --wait
floe agent ask main:3 "which port does it use?"
floe task give main:4 "add a button for it" --name button --after api
```

Or open windows, run commands and read the output, without taking your focus:

```sh
t=$(floe split-right --no-focus --name tests)
floe run -t "$t" 'make test; echo "tests done: $?"'
floe wait-output -t "$t" --regex 'tests done: [0-9]+' --timeout 10m
```

There is more in [Scripting](docs/scripting.md).

## Keys

Press `ctrl+b`, let go, then one of these. All the keys show until you do.

| Key | Does |
|---|---|
| `c` | New window |
| `\|` `-` | Split right, split down |
| `h` `j` `k` `l` | Focus the window that way |
| `=` `z` `p` | Tidy all, maximize, pin on top |
| `A` | Move and resize from the keyboard |
| `<` `>` `!` | Previous page, next page, move the window to a new page |
| `s` | Switch session |
| `a` | Answer agents |
| `o` | See every agent |
| `w` | List agents and jobs |
| `[` | Move over a window's text and history, to select and copy |
| `/` | Search a window's history |
| `d` | Detach |

With the mouse, hold ctrl to drag a window by its title or resize it by an edge.

## Documentation

- [Keys and mouse](docs/keys.md)
- [Configuration](docs/configuration.md): keys, settings and themes
- [Coding agents](docs/coding-agents.md): which are supported, hooks and answers
- [Agents in a sandbox](docs/sandbox.md): what one can do there, and the limits
- [Other machines](docs/machines.md)
- [Scripting](docs/scripting.md): commands, driving agents, jobs and tasks
- [Job files](docs/jobs.md): work for several agents, written down
- [Installing and upgrading](docs/install.md)
- [Architecture](ARCHITECTURE.md), for working on floe itself

Found a bug, or want to help? See [Contributing](CONTRIBUTING.md).

## License

[MIT](LICENSE). The libraries in floe have licenses of their own, which are in
[THIRD_PARTY_LICENSES](THIRD_PARTY_LICENSES).
