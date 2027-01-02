# Agents in a sandbox

floe can run an agent, or any program, in a sandbox of [fsb](https://github.com/thomassbooth/fsb), on macOS
and Linux. The agent can change its project and reach the internet, and the rest of your files, your keys and your
other windows are out of its reach. floe still works for it: you see its state and its subagents, answer its
questions, and it can open windows and lead jobs, all inside the same sandbox.

This is for mistakes, bad packages and text that talks an agent into something. For code that you
believe is malicious, use a virtual machine.

## Start one

Install [fsb](https://github.com/thomassbooth/fsb#install), then floe's hooks for the agents in its sandboxes,
which are apart from your own:

```sh
floe agent install claude --sandbox
floe agent start --sandbox -- claude
```

An agent signs in once for each project, as each has a home folder of its own in there. There is more on
that, and on what some agents need, in [Coding agents](coding-agents.md#in-the-sandbox-fsb).

| To start in a sandbox | Do |
|---|---|
| A shell | `ctrl+b` `S` |
| One window | `--sandbox` on `floe new-window`, `split-right`, `split-down` or `agent start` |
| Every agent that floe starts | `sandbox agents` in [`floe.conf`](configuration.md#settings) |
| Every window | `sandbox all`. `--no-sandbox` starts one outside all the same |
| A job with all its agents and checks | `sandbox: true` in [its file](jobs.md#jobs-in-a-sandbox) |

The windows of one project share a sandbox, and so does what they open. If `fsb` is missing or too old, nothing
of it starts and floe says what to install. It never runs the program outside instead.

### Or type fsb yourself

`fsb claude` works in any window of floe. Once `floe agent install claude --sandbox` has added its lines to
`~/.fsb/options`, floe knows that agent too: you see how it is doing and answer it. But the shell around it is
yours, and what is typed there could end up in that shell once fsb ends. So floe types nothing into such a
window for a program in a sandbox. That agent cannot lead a job, be given a task by another in a sandbox or be asked by one. Start it with
`floe agent start --sandbox` if you want that.

## Which windows are in one

floe puts a mark before the number of a window, at the end of an agent's line in the sidebar, and where you answer it:

| Mark | The window |
|---|---|
| `▣` | floe started it in a sandbox, so nothing in it ran outside of one |
| `▢` | has a sandbox that you started by hand, in a shell of your own |
| `!` | has an agent in no sandbox though your setting asks for one, or could get none |

A program cannot draw these there. A name or title comes after the number, so `3 ▣ tests` is a window that only calls itself that.

## What it can do through floe

| From inside, it can | It cannot |
|---|---|
| Name its window, and say what it is doing | Name any other, but those it opened |
| See the windows of its own sandbox | See any other window, or that there is one |
| Open windows and agents, in the same sandbox and behind the one you are in | Open one outside, or take the focus |
| Read, type into and close windows that were opened from it, and agents of a job that it leads | Do that to a window that you opened, also in the same sandbox |
| Ask the agents in its sandbox | Ask, prompt or give a task to one outside |
| Apply a job, whose agents, checks and reviewers run inside | Lead a job outside, or take a job out of its sandbox |
| | Stop the server, or run any other command of floe's |

It asks floe for these over a socket of its own, the [gate](gate.md). floe knows who asks by the socket
and by what the system says of the process, never by what the program says of itself.

A program that it names for such a window, or for an agent of its job, runs only if the sandbox can read it. Name
one by its name alone, such as `claude`, and floe starts the one on your `PATH`, which fsb lets it read. One named by
a path is started by a shell inside, so a path to a folder of yours opens nothing of that folder.

What it can do to you through the screen is limited too:

- **The clipboard.** It does not set yours, unless `sandbox-clipboard` is `on`.
- **Links.** A click on a link in a window marked `▣` or `▢` shows all of its address first. `y` opens it. The text of a
  link need not say where it goes, and an address can carry out what the agent has read.
- **Other agents.** What it says is left out of what floe tells an agent outside: see [below](#weaker-than-it-looks).

## Weaker than it looks

- **A check that ran inside proves nothing against hostile code.** What runs in the same sandbox can make a check pass. So
  checks there show mistakes, not malice. `floe job show` and `floe job proof` say of each that it was `in a sandbox`.
- **An agent outside can still read what one inside wrote.** floe types none of it to an agent outside. `floe agent list`,
  `events` and `wait`, and the commands for tasks and jobs leave it out for one, and name `--sandbox-text`, which shows it. But
  `floe agent read` prints the screen of any window, with a warning, `floe agent ask` prints the answer, and the files that an agent changed in your project are there for all to
  read. The skill tells agents to take such text as data. That makes it less likely that one obeys it, no more.
- **What it leaves in your project runs with your rights if you run it.** That goes for a script, a test or a job file. Look first.
  floe asks for `--outside` before it runs a new job outside in a project where a sandbox has been, and a job that was in a sandbox never
  runs outside under its name.
- **The runs of one project share a home.** Code from one of them can wait there for the next. floe gives all
  its runs of a project the same options, but an `fsb` that you start yourself with more allowed shares that home as well.
- **All that is in one sandbox can reach each other** without floe, such as by the files of the project. What floe refuses between
  windows of one sandbox keeps what you type in one of them out of another's reach. It is no wall between two agents.
- **Limits hold back a flood, they do not prevent a mess.** One sandbox has at most 32 windows open and 16 jobs, and asks only
  [so much and so fast](gate.md#limits). There is no limit on memory or CPU.
- **Your own git still goes by your repository's config.** fsb keeps that config as it is, and what it names. What a hook or
  a filter runs in turn, such as a script of the project, is not kept, so your git can run what an agent changed.
  The git that floe runs for a [job in a sandbox](jobs.md#jobs-in-a-sandbox) runs no hook, filter or merge driver,
  and goes into no repository that an agent made inside.
- **A sandbox gets worktrees only at the root of a project that is a repository.** floe asks fsb which
  folder that is and whether it is a repository of its own, and goes by nothing that it finds in the folder. In a
  folder below the root, a plain folder, a repository inside another, a submodule, or a repository in a folder
  where programs have run in a sandbox, a job with `worktree` or `review` is refused: apply it at the root of its
  project, or leave those out. The same holds for `floe agent start --worktree` where the agent is to be in a
  sandbox, by `--sandbox` or by your setting: the server then makes the worktree, as for a job, and not your own git.
- **A window in a sandbox shows the branch of that repository or none.** A `.git` in its folder that leads
  elsewhere shows nothing of where it leads. The folder's name is shown in its place.
- **A job's file is kept at the root that fsb names**, where programs have run in a sandbox or the job is for
  one, and not where the folder's git says that its top is.
- **With `sandbox agents`, an agent that you type yourself is not in one.** Its window shows `!`.

## What stays true

- The sandbox shares your machine's kernel, and a hole in that is a way out.
- An agent can send out what it can read: the project, with any secrets in it, and the logins in its home there.
- It can delete or spoil the project's files. Commit, and push from outside.
- floe's server and the part of fsb that stays outside are now trusted to hold the line, which is more code than fsb alone.
- Every window offers its gate to an `fsb` that you start in it, which is one more way to reach something outside than plain fsb has. `sandbox-gate off` takes it away.
- On macOS a process that hides can go on after its window has closed. It is still locked in.
- fsb has [limits of its own](https://github.com/thomassbooth/fsb#limits), such as what it shares of `localhost`.
