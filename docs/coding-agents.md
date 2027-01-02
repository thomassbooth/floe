# Coding agents

floe recognises these coding agents when one runs in a window, even through
node, python, `npx` and the like, in the sandbox `fsb`, or on Linux `sudo`. macOS
does not let floe see what `sudo` runs:

| Agent | Name | Screen | Title | Hooks | Answers |
|---|---|---|---|---|---|
| Claude Code | `claude` | yes | task | yes | yes |
| Codex | `codex` | yes | task, conversation | yes | yes |
| Gemini CLI | `gemini` | yes | - | yes | yes |
| Qwen Code | `qwen` | yes | - | yes | yes |
| OpenCode | `opencode` | yes | task | yes | yes |
| Amp | `amp` | yes | - | - | - |
| Cursor CLI | `cursor` | yes | - | yes | - |
| GitHub Copilot CLI | `copilot` | yes | - | yes | - |
| Aider | `aider` | yes | - | - | - |
| Pi | `pi` | yes | - | yes | - |
| OMP | `omp` | yes | - | yes | yes |
| Antigravity CLI | `antigravity` | yes | - | yes | - |
| Cline | `cline` | yes | - | - | - |
| Devin CLI | `devin` | yes | - | - | - |
| Droid | `droid` | yes | - | yes | - |
| Grok CLI | `grok` | yes | - | yes | yes |
| Hermes Agent | `hermes` | yes | - | - | - |
| Kilo Code CLI | `kilo` | yes | - | yes | yes |
| Kimi Code CLI | `kimi` | yes | - | yes | yes |
| Kiro CLI | `kiro` | yes | - | - | - |
| Letta Code | `letta` | yes | - | yes | - |
| Maki | `maki` | yes | - | yes | yes |
| MastraCode | `mastracode` | yes | - | yes | yes |
| Muse Code | `muse` | yes | - | - | - |
| Qoder CLI | `qoder` | common signs | - | yes | - |

- **Screen.** floe reads an agent's screen to tell whether it is idle,
  working, or blocked on a question such as a permission prompt. When it can
  read nothing there, it goes by whether the screen keeps changing: an agent
  whose screen stands still for five seconds is `quiet`, or ten for one that
  writes a line now and then.
- **Title.** A window is titled after its agent, and once the agent's own
  title has a name for what it is doing, after that. Codex can also say there
  which conversation it shows.
- **Hooks.** The agent can tell floe itself what it is doing, see below.
- **Answers.** `floe agent answer`, `ctrl+b a` and `ctrl+b w` can answer its
  questions, with its hooks installed. For some that is not all of them:
  - Codex: permission to run a command, once floe knows which conversation its
    window shows, see below.
  - Grok: xAI's Grok Build only, its commands and its questions with one answer to
    pick.
  - Kilo Code and OpenCode 1: with the plugin of this floe, see below.
  - Kimi Code: version 2.11, not the older Python program of that name.
  - Maki: permission to run a command or write a file, and its questions.
  - OMP: approvals and plans to review, from version 19.5 on.

For an agent floe does not know, add its program to `agents` in
[`floe.conf`](configuration.md#settings). For one started by a wrapper, set
`FLOE_AGENT=<name>` in its environment, with a name from the table or any
other. floe has no rules for the screen of an agent it does not know, so it
goes by the signs that most agents share, and else by whether the screen
keeps changing. What you type, a blinking cursor or an animation of up to three
frames, a clock or a timer such as `12:34`, and a resize do not count as changes.

Some agents share their name with another program. floe tells those it knows of
apart by their arguments, so `copilot svc deploy` is not taken for GitHub Copilot
CLI. If it still takes a program for an agent that is none, add its name to
`not-agents` in `floe.conf`.

Reading the screen is a good guess. The agents with "yes" under Hooks can tell
floe themselves what they are doing, through their hooks or a plugin. Run this once
for each you use, by its name from the table:

```sh
floe agent install claude    # outside floe, it does nothing
floe agent install codex     # then trust the hooks in Codex, see below
floe agent install opencode
floe agent uninstall claude  # takes out what floe put there, and only that
```

With these floe also knows what you last asked of each agent, which the lists of agents
show, and the subagents that most of them start, with what each was asked to do. A window stays at work while a
subagent it started still runs, and a subagent that asks for permission makes
its window ask. The teammates of a Claude Code agent team (2.1.290 on) count as
subagents, each at work while it handles a message. If you installed the hooks with an older floe, run the
install again to add those for subagents, permission, interrupts, and what MCP
servers ask.
Before floe can answer OpenCode, Kilo Code or OMP, that has to be run again for
each, as in `floe agent install opencode`. Restart OpenCode 1, Kilo Code and OMP
after it.

The install also adds floe's skill, a guide that teaches an agent to use floe. For
Claude Code it is in `skills/floe/SKILL.md` beside its settings, and for most others
in `~/.agents/skills/floe`, [which they share](agents.md#floes-skill). With it, an agent in a floe
window names its window after its task, in a word or two you see in the
title and the sidebar, and runs dev servers, watchers and long
builds in windows of their own, where you can see and stop them, without
taking your focus. It also knows how to read those windows, and how to
start and coordinate other agents. When parts of the work can go on side by side it
starts a [job](jobs.md) by itself, says so in a line, and opens an agent for each part in
a window of its own. It also does if you ask it to "share this between two agents"
or to "have codex review it", without a word about floe. Say
"subagents" to have it use its own instead. Ask for "an orchestrator on fable, with its
agents on opus", and it starts one that leads: that one opens the others, gives them
tasks and reports to you in its own window. An agent leads one open job at a time, so
for an unrelated goal it starts such a leader too. It passes on
your answer to another agent's question only when you give it one, and never
answers for permission. 
An agent only reads a skill when a task calls for it. So most agents are told
in a few sentences, once when a session starts in a floe window, to name the window, when to
read the skill, and to look which other agents work there before a wide change. They are told
again only after what loses it, such as compaction. floe adds nothing to your
prompts. [Some agents cannot be told](agents.md#the-note-at-the-start), so they may forget to name their windows.

An agent can say in a sentence what it is doing with `floe agent describe`. You and
other agents see that in the list of agents (`ctrl+b w`), zoomed out (`ctrl+b o`), and in the JSON of `floe agent list` and `floe agent events`.

Run the install again after upgrading floe to bring the hooks and the skill
up to date; a skill by that name that floe did not write is left alone.
Run it after upgrading Claude Code too: some hooks only work in newer
versions, so floe asks `claude --version` and installs those yours knows.
`floe agent status` says when the hooks are out of date.

For agents that run in the sandbox fsb, [install them there too](#in-the-sandbox-fsb).

Codex's hooks go in `$CODEX_HOME/hooks.json`, or else `~/.codex/hooks.json`.
Codex runs them only once you trust them: at its next start it says "Hooks
need review", where you pick "Trust all and continue", or look at them first.
Type `/hooks` in Codex to do that later. Updating floe leaves them as they
are, so it does not ask again. When a newer floe has one more hook,
`floe agent status` says so, and after `floe agent install codex` Codex asks
you to trust the new one.

Codex shares one background server between its windows, whose hooks say which
conversation they are about but not which window. From 0.176, Codex tells the
terminal which conversation its window shows, so floe matches the two. It
does so only once a conversation's first turn is over, and not at all if Codex was
started with settings that `codex resume` would not bring back, such as `--yolo`, has
full access to the disk, uses a `CODEX_HOME` of your own, or runs over ssh. Until then floe goes by the screen, which does not show subagents, and
what Codex asks has to be answered in its window: floe does not guess which of
your windows a command is from. To have it know from the start, type `/title` in
Codex and add "Thread ID". floe leaves the ID out of the window's name, but other
terminals show it. `codex --no-daemon` has no such server, so floe knows from the
start there too.

The commands that Codex runs come from that server as well. floe finds their
window by their conversation, so `floe rename-window` or `floe task done` acts on the window
of the Codex that ran it. Until the window is known, such a command is refused rather
than act on another one; those that name a window in full, such as `floe read -t main:2`, or
need none still work. On Linux, a sandbox that allows the network hides how Codex was
started, so there `codex --no-daemon` needs floe's hooks to have its window known from the
start. So that a helper can end its task in its first turn, `floe agent start`
adds `--no-daemon` to a Codex that another agent starts. That one cannot be followed by
Codex's remote control. A Codex you start yourself is left as it is.

What each of the other agents tells floe, where its hooks or plugin go and which
version it takes is in [docs/agents.md](agents.md). Some of them
were tested by running the agents, and the others only written from their
documentation and source, as it says there.

Any other agent can do the same from its own hooks with
`floe agent report idle|working|blocked|none`. What an agent reports wins
over what floe sees on its screen, unless the screen of an agent whose screens
floe was tested with, so far only Claude Code, shows
something else for a couple of seconds, as when you press escape to
interrupt it, which older versions run no hook for. A question that only the
screen shows counts for any agent that does not report its questions itself. An agent need not
report everything: one that only reports `idle` when it is done, say, is still
seen to start work on its screen. When several
agents run in one window, it shows the one that most needs you.

An agent whose hooks or plugin can tell everything that happens, its turns, tool
calls, questions and subagents, can say so with `floe agent observe`, as JSON
on stdin. This is **experimental**, and the format may still change:
[docs/observe.md](observe.md) describes it.

When [a newer floe takes the server's place](install.md#after-upgrading), agents run on. They
show as before, and what they ask can still be answered.

When the server starts again, after a reboot or `floe kill-server`, each window
that had Claude Code open runs `claude --resume` with the conversation it was in,
in the same directory. That takes the hooks, as they say which conversation it is,
and one you have sent a prompt in. What it was in the middle of is not picked up:
it waits for your next prompt, unless it was at work on a [task](jobs.md#when-floe-restarts), which floe has it go on with. Options you started it with, such as `--model`, are not
given again.

What you see:

- A window whose agent is waiting for an answer gets a `?` before its title, and
  how long it has waited on its bottom border. The one that `ctrl+b a` or
  `ctrl+b g` goes to next says so there. A window that shares its bottom border
  with the one below says it in its title alone, as that border has the other's
  title.
- `✓` marks an agent that finished while you were not looking, until you
  look. `•` marks one at work. These marks are in the sidebar. When there is none,
  the status bar has them beside the names of minimized windows. An agent that has said that its task of a
  [job](jobs.md#checks) is done is at work until floe has checked that, and calls
  you only then.
- `~` marks an agent that went quiet after some work while you were not
  looking, until you look. It is done or waiting for an answer: floe cannot
  tell which, so it never says "done" of it and types no prompt into it.
- `✗` marks an agent whose turn failed, as when its API is overloaded, with
  the reason on its window's bottom border, if it has one of its own, and in
  the sidebar, until its next turn. floe cannot
  tell that from the screen: the agent's hooks or plugin have to say it, or its
  own with `floe agent observe`, and not every agent does. While a subagent
  still works or asks, that shows instead.
- The status bar says how many agents in every session need you, such as
  `2 need you`: those that ask, went quiet, or failed until you have looked. The
  session list counts each session's agents.
- `ctrl+b a` opens what agents ask at the bottom of the screen, with the
  windows above it as they were. `1` to `9` answer, and the next question
  follows, until none is left. `tab` goes on without an answer, `enter` goes to
  the window and `esc` leaves the rest for later. Where there is room, the status
  bar shows who is first and what it asks.
- What an agent with a leader asks [goes to that](jobs.md#who-leads), and does not count here until the leader has
  left it unanswered. The Jobs tab of `ctrl+b w` has it meanwhile, if you want to answer it yourself.
- `ctrl+b w` lists every agent. In a terminal wide enough, what the selected one
  asks is beside the list, and `1` to `9` answer it there too. One that asks nothing
  has what it says it is doing there, or else what you last asked of it after a `›`, and its subagents.
- An answer counts only once all of the question has been on the screen, which for
  a long one takes `space` to scroll. For a permission that is the command, or the file and what
  changes in it. What floe cannot show in full, such as several questions at once
  or an edit in OpenCode that moves a file, has to be answered in the window. So
  has an answer marked "only in its window", as floe cannot tell exactly what that allows.
- If the agent does not react to an answer, or to a key that you pressed in its window, floe types
  no other for that question: an agent that hangs could take it for its next one. Answer it in its window then.
- `ctrl+b o` zooms out: the whole screen lists the agents of every machine, each
  under its session, in the order of the sidebar. Beside its name and for how long
  it has been so are what it asks, why it failed or else what it says it is doing or, after a `›`, what you last asked of it, its branch or directory, and
  under it each of its subagents, dim as in the sidebar. A narrow terminal has
  these below each other. With too little room for all, the first and last lines
  count the agents left out, and the machines that are not connected are named at
  the bottom.
- While any session has an agent, a sidebar on the left lists the agents,
  and the windows make room for it. Each session's agents are listed
  under its name, which has a color of its own and is bold for the session
  you are in, so an agent waiting elsewhere is in view too. Each has a line: its state as a colored marker,
  its name and for how long it has been so. One at work has a
  `•`, and one at rest is dim with a `○`. One that asks or went
  quiet is in bold and the color of a warning. A bar on
  the left marks the focused window. Under an agent that failed is the reason, and
  under any agent are the subagents it started, dim and without a branch or a
  time of their own, as they have no window to go to. `?` marks one that asks, in
  the color of a warning, `✗` one that failed and `✓` one that finished. More than three finished ones are
  counted, such as `✓ 5 done`. With too little room for all that, the sidebar
  gives up the least useful lines first: agents at rest share one for each session, such
  as `4 idle`, then subagents are counted, then the blank lines between sessions
  go. Agents are left out, as `+2 more`, only after that, and those that need you last.
  Name a window after its
  task (`ctrl+b ,`) and its entry says what each agent is working on.
  A finished subagent stays listed for about a minute.
  Sessions are listed in the order you made them until you drag one by its
  name to another place: a line shows where it will land. The order is the
  same in every terminal, in the session list, for `ctrl+b (` and `)` and
  in `floe ls`, and it survives a restart. An agent's entry looks the same
  from every session, so the list stays put when you switch between them.
  Windows and sessions without an agent are not listed, and once
  the last agent in every session exits the sidebar goes and the windows
  get the whole width back. Click an entry to go to that
  window, in whichever session it is. `ctrl+b b` hides or shows it,
  `sidebar off` in `floe.conf` starts without it, and it hides by itself
  in a terminal under 100 columns wide, so the windows keep room enough.
- An agent that leads others, as it started them with `floe agent start --helper`, gave
  them [tasks](scripting.md#jobs-and-tasks) or leads their [job](jobs.md), has them below it in the sidebar as a
  tree, whichever session they are in, each named after its task if it has one:
  `✓` done, `•` at work, `○` waiting for its turn, with the task it waits for in
  place of its age, such as `← api`, or `← api +1` if there is another, and `!` in red for one that is stuck. One
  that goes on by itself once its task is done has its own name again. In place of
  how long it has worked, the one that gave them has how many are
  done, such as `1/3`. One of those below can lead a job in turn: its agents are
  one level further in, with a count of their own, and until they are done it shows as
  at work, also when its own task is done. Subagents of agents in a tree start below the marker of
  their agent, and with too little room are counted on its line, such as `+2`. All stay together once all is done, until
  their windows close. One whose task is done has no line once its window is closed, also
  while others still work: its task stays in the Jobs tab of `ctrl+b w` and in `floe job show`.
  One whose task is not done keeps its line without a window, until the job is over. An agent that you gave a task yourself
  stays where it was. Nor is an agent below another only
  because that one started it.
- The agents of a [job file](jobs.md) open tiled on a [page](keys.md#pages) of the job, and helpers started with
  `--helper` minimized, so neither takes focus or room on the page you are on. Click one in the sidebar to see its
  window. One that needs an answer stays where it is: the sidebar shows it, and `ctrl+b a` answers it.
- Once there are jobs, `ctrl+b w` has a second tab for them, which `tab` goes to and
  back from: the tasks of each job, with the agent, how far it is, what came of it or
  what its agent asks, what waits for it, and the goal of the job if it has one. Questions can be answered there too, and
  `enter` goes to the agent's window. `r` shows the [receipt](jobs.md#the-receipt) of the selected job: what floe
  itself knows came of it. The status bar counts those that are
  stuck, such as `1 stuck`, and jobs without a leader whose [check](jobs.md#checks) failed.
- When an agent starts waiting, fails, or goes quiet after at least ten seconds
  of work, and you are not looking at it, the
  status bar says so and your terminal shows a desktop notification (OSC 9, which
  iTerm2, Ghostty, kitty and WezTerm show). `notify off` in `floe.conf`
  keeps them off the desktop.
- `ctrl+b e` shows what your agents did while you were away, or in the last hour if
  you were not: a line through time for each, `━` where it worked and `╌` where it
  waited for you, how long it waited, and what it asks or why it failed. `enter`
  goes to its window. When you come back after ten minutes or more and
  something happened, the status bar says how things ended up, such as
  `while away ? 1  ✓ 2`, and a click on that opens the same page. This covers every
  connected machine, and windows that have closed, but not what was
  before the server last started.

Scripts can start, prompt and answer agents as well: see
[Scripting](scripting.md#driving-agents).

## In the sandbox fsb

This is about installing. [Agents in a sandbox](sandbox.md) has how to use them.

An agent that runs in [fsb](https://github.com/thomassbooth/fsb) has a home folder of its
own for each project, without your hooks. Install them for those apart from your own:

```sh
floe agent install claude --sandbox    # for any agent of the table with hooks
floe agent status                      # says what is installed in both places
floe agent uninstall claude --sandbox  # takes out what floe put there, and only that
```

This puts the hooks and the skill in `~/.fsb/setup`, which fsb copies to the home of each project
before a run. So an agent has them from the next run of fsb, and Codex asks you to trust them
once in each project.

- A file that fsb copies takes the place of the one by that name in a project's home. If you
  changed an agent's settings in a sandbox, put those that you want to keep in `~/.fsb/setup` first. The
  copies of older files that floe keeps beside them (`.floe-backup`) go to each home as well.
- The hooks name floe by its path, as a sandbox may not have it on its `PATH`. After you move
  floe, `floe agent status` says that they are out of date. On Linux, a sandbox has a
  floe in your home folder, such as `~/.local/bin/floe`, only with `fsb --read` and that path.
- If a file there is a link to your own settings, outside `~/.fsb/setup`, floe says so and changes
  nothing: the hooks for sandboxes would end up in your own. Put a copy in its place. A link to
  another file in `~/.fsb/setup` is fine.

In a [sandboxed window](configuration.md) floe adds to the command of some agents what they need there,
unless the command says otherwise itself:

| Agent | Added | Why |
|---|---|---|
| Codex | `--no-daemon`, if its help has it | Its daemon is shared by all folders, and so would be outside or in another sandbox |
| Codex, on macOS | `--sandbox danger-full-access` | macOS allows no sandbox in another, so Codex could run nothing. Codex then asks only about commands such as `rm -rf`, and fsb is what holds the others |
| Cursor, on macOS | `--sandbox disabled` | As for Codex |
| OpenCode 2, on macOS | `--standalone` | A sandbox there has the same localhost as you, where your own OpenCode has the port of its server |

It does so only if the agent is the program that the window starts, and not for one started from a shell.

These were tried on macOS in January 2027, against a stand-in for the model:

| Agent | State | Question answered from floe | Subagents | To know |
|---|---|---|---|---|
| Claude Code 2.1.355 | yes | yes | yes | |
| Codex 0.180.0 | yes | yes | yes | Trust the folder and the hooks once in each project |
| Copilot CLI 1.0.129 | yes | no, as outside | yes | |
| Gemini CLI 0.74.1 | yes | yes | yes | |
| Kilo Code 7.11.3 | yes | yes | yes | |
| Kimi Code 2.11.0 | yes | yes | yes | |
| Letta Code | yes | not tried | yes | With `--backend local`; the cloud needs a login |
| Maki | yes | yes | yes | |
| MastraCode 0.52.3 | yes | not tried | not tried | |
| OpenCode 2.5.1 | yes | yes | yes | |
| Qwen Code 0.32.0 | yes | yes | yes | Its shell fails with `posix_openpt failed`, as fsb allows no new terminals on macOS. Set `tools.shell.enableInteractiveShell` to `false` in `~/.fsb/setup/.qwen/settings.json` |
| Cursor, Droid, Qoder | not tried | not tried | not tried | They start, and need a login in the sandbox |
| Pi | not tried | not tried | not tried | One installed in your home folder is not found in the sandbox |

If the hooks of an agent fail with `spawn EPERM` on macOS, a folder on your `PATH` that the sandbox
hides has the program that they start, such as `bash`. Put that folder later on the `PATH`.
