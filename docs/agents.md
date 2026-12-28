# What each agent tells floe

`floe agent install NAME` has an agent tell floe what it does, instead of floe
going by its screen alone. This is what it adds for each, and what floe then
still has to see on the screen. Claude Code and Codex are in the
[Coding agents](coding-agents.md).

Outside floe none of it does anything. `floe agent uninstall NAME` takes it out
again, and `floe agent status` says what is installed where. Unless it says
otherwise below, start an agent that already runs again for it to take effect.

Where floe adds hooks to a file of settings, it keeps the old file beside it,
with `.floe-backup` at the end of its name. Uninstalling takes out only what floe
added. If you changed nothing since, the file is as it was byte for byte. When
floe changes a file that has its hooks already, that one is kept as
`.floe-backup-2`, so the first still has what you had before floe.

"Needs" is the oldest version that says enough. The versions that floe was written
for are in [ARCHITECTURE.md](../ARCHITECTURE.md).

| Agent | What floe adds | Needs |
|---|---|---|
| OpenCode | a plugin, in `$OPENCODE_CONFIG_DIR/plugins` or `~/.config/opencode/plugins`, and its path in the `tui.json` beside that | - |
| Kilo Code CLI | a plugin, in `$KILO_CONFIG_DIR/plugins` or `~/.config/kilo/plugins`, and its path in the `tui.json` beside that | - |
| Pi | an extension, in `$PI_CODING_AGENT_DIR/extensions` or `~/.pi/agent/extensions` | 0.80.5 |
| OMP | an extension, in `$PI_CODING_AGENT_DIR/extensions` or `~/.omp/agent/extensions` | - |
| Letta Code | a mod, in `$LETTA_MODS_DIR` or `~/.letta/mods` | - |
| Maki | a plugin, in `$XDG_DATA_HOME/maki/site/pack/floe/start` or `~/.local/share/maki/site/pack/floe/start` | 0.8.2 |
| GitHub Copilot CLI | a file of hooks, in `$COPILOT_HOME/hooks` or `~/.copilot/hooks` | - |
| Grok CLI | a file of hooks, in `$GROK_HOME/hooks` or `~/.grok/hooks` | 1.0.4 |
| Antigravity CLI | hooks named `floe`, in `~/.gemini/config/hooks.json` | 1.5.22 |
| Cursor CLI | hooks, in `~/.cursor/hooks.json` | - |
| Droid | hooks, in `~/.factory/settings.local.json` | 1.29 for subagents |
| Gemini CLI | hooks, in `~/.gemini/settings.json` | 0.74 |
| Kimi Code CLI | hooks, in `$KIMI_CODE_HOME/config.toml` or `~/.kimi-code/config.toml` | 2.11.0 |
| MastraCode | hooks, in `~/.mastracode/hooks.json` | 0.28.0 |
| Qwen Code | hooks, in `$QWEN_HOME/settings.json` or `~/.qwen/settings.json` | - |
| Qoder CLI | hooks, in `$QODER_CONFIG_DIR/settings.json` or `~/.qoder/settings.json` | - |

All of them tell of turns and of what you last asked, and most of how each turn ended, of
tool calls, questions, permission and subagents. What is different:

- **OpenCode** 2 loads the plugin at once, also in the windows it already runs
  in. Its windows share a server that keeps sessions running when you leave
  them. A floe window stands for the session on its screen, so it is at rest once
  you leave a running one, and at work again when you come back. The plugin says
  nothing of a question that an MCP server asks outside a session, nor of
  `opencode run`.

  floe can answer what it asks, also for its subagents. If you installed the plugin
  with a floe that could not, run `floe agent install opencode` again. Left to
  the window are edits that move a file, forms that are more than a question, and
  tools that a program of the agent's calls. So is "Always allow" for edits and for
  whatever else OpenCode would allow beyond what it shows. "Reject" also turns down what
  else the same step asks for, as it does in OpenCode.
- **OpenCode** 1 and **Kilo Code** have two plugins of floe's: one in their server,
  which tells floe what the sessions do, and one in their terminal interface, which
  knows the session on screen. So a window follows you to a session that you open
  from the list, and is at rest on the home screen. The interface loads only the
  plugins that `tui.json` lists under `plugin`, so the install adds floe's there and
  keeps what you had as `tui.json.floe-backup`. Without that line, as after an
  install by an older floe, and in `opencode run` or `kilo run`, floe takes the
  session to be the one you last prompted. One that shows the sessions of a server
  elsewhere, as with `opencode attach`, says nothing.

  floe can answer what both ask, also for their subagents. If you installed the
  plugin with an older floe, run `floe agent install opencode` or `floe agent install
  kilo` again and restart the agent. "Allow always" counts in every project for Kilo
  Code and until it is restarted for OpenCode 1, as in their own dialogs, and
  "Reject" turns down everything else that the session is asking for. Left to the
  window is what Kilo Code lets only a person approve (commands of a skill, leaving
  the sandbox, what an organization manages), edits too large to show, tools that a
  program of the agent's calls in OpenCode 1, and "Allow always" where that is more
  than what is shown, as for edits.
- **Pi** has no permission requests and no subagents of its own. Those that the
  packages [pi-subagents](https://github.com/nicobailon/pi-subagents) and
  [@tintinweb/pi-subagents](https://github.com/tintinweb/pi-subagents) run show
  under its window, with what each was asked, or else what kind of agent it is. The
  dialogs that your other extensions open during a turn count as questions, and
  one that asks you to confirm as a request for permission, from Pi 0.84.4 on. A
  screen that an extension draws itself, such as a viewer or a loader, counts as
  neither. What you type while Pi works is what you last asked of it, and what an
  extension sends for you is not. Type `/reload` in one that already runs.
- **OMP** also tells of plans to review, but not of other extensions' dialogs. While
  it waits for work in the background that it goes on from by itself, its window
  stays at work. A profile (`OMP_PROFILE`) has extensions of its own, so install it
  for each.

  From version 19.5 on floe can answer approvals and plans to review. If you installed
  the extension with a floe that could not, run `floe agent install omp` again and
  restart OMP. OMP's own dialog cuts a long command and of an edit names only the
  file, but floe shows all of it. Left to the window are the forms that OMP asks its
  questions with, edits by line number, what a tool runs by itself, and "Approve for
  this session", which allows whatever else the tool is used for. An answer you type
  to a plan is what to change in it. An approved plan runs on the model picked in the
  window.
- **Letta Code** tells of turns that finish, of tool calls and of its subagents, those
  in the background included, where it lists them for a mod, as 0.34.124 does. One can
  show half a second late, as Letta has to be asked for them. Approvals floe sees on
  its screen, and that a turn you interrupt or that fails is over.
- **Maki** runs several sessions in a window, and floe hears of the one it shows, with
  the subagents at work in it. Those of its other sessions go on unseen. Type
  `/reload` in one that already runs. The plugin asks for every permission that a
  Maki tool can need, as Maki leaves it out of a tool's prompt otherwise. It never
  answers a prompt itself.

  floe can answer its questions, and its prompts to run a command or write a file. Maki's
  prompt lists only the parts of a command that you have not allowed yet, so
  floe shows the whole command and where it runs. "Allow" and "Deny" are for that one call:
  the options that last longer are left to the window. So are edits, as Maki also makes
  one that only nearly fits the file, commands in the background, what a subagent asks,
  and whatever does not fit in the window.
- **Codex** runs no hook at the end of a turn that fails, such as on a usage limit or
  a lost connection. Once a request to its model has failed, floe goes by the screen
  for when the turn is over, and shows it as done, not as failed. A subagent that
  fails ends once the main agent waits for it. One that you interrupt stays listed
  until Codex exits. So does one that the main agent stops with the newer tools for
  subagents (`multi_agent_v2`). When Codex has its own reviewer decide on approvals,
  the window still says it needs you until the command is over, unless Codex may ask
  nobody at all.
- **Copilot** runs no hook when you interrupt it, so floe goes by the screen for
  that. That you allowed something shows once the call is over, with the next one or
  on the screen. A subagent in the background stays in the sidebar when the turn
  ends. A general-purpose subagent shows from its first tool call, and until the
  turn ends, or in the background until Copilot says it is done.
- **Grok** does not say that you allowed something: that shows with its next tool
  call or on its screen. `floe agent answer` works with xAI's Grok Build. The other
  program called `grok`, grok-dev, is known from its screen alone.

  When windows share its leader (`grok --leader`, or `use_leader` in its config) floe
  goes by the screen alone, so it shows no subagents or tool calls and has nothing to
  answer. If a `Stop` hook of your own keeps Grok at work, nothing tells floe so: it
  shows the turn as over until Grok's next tool call, and `floe agent ask` prints what
  Grok had said by then.
- **Antigravity** has no hook for permission, which floe sees on its screen. When
  windows share its server (`agy --server`) floe goes by the screen alone.
- **Cursor** tells of turns and of subagents in the foreground, also those
  that a subagent starts. Tool calls, questions and permission floe sees on its
  screen. Cursor's editor reads the
  same file, but the hooks say nothing there.
- **Droid** tells of turns, permission and subagents, each named after its task, but
  not of other tool calls. A subagent goes on when the turn that started it is over.
  When its report then has Droid start a turn by itself, no hook says so, and floe
  goes by the screen. One that picks up an earlier subagent's session does not show.
  That you allowed something shows once the call is over, with Droid's next one or
  on its screen. It runs no hook when you interrupt it, so floe goes by the screen
  for that.
- **Gemini CLI** runs hooks only in folders that you trust. It has none for a call
  that you refuse or a turn that is interrupted, so floe goes by the screen for those.
  A subagent shows from the call that starts it until that is over, and what it
  does or asks in between shows as the main agent's. While hooks run, it says
  "Executing Hook: floe".

  floe can answer its permission to run a command and to write or edit a file, if all
  of that shows in the window. Its other questions are left to the window.
- **Qwen Code** has floe answer permission to run a command or to write or edit a
  file, and its questions, if all of it shows in the window. A change to a file that
  hides lines ("ctrl-s to show more lines") is left to the window, and so is writing
  over a file that is there. A turn that it starts by itself, as on the news of a
  subagent or for a goal, shows only once it calls a tool or is over. The sessions
  of one that `qwen serve`, a channel or an editor runs (`--acp`) are those of its
  clients and show in no window.
- **Kimi Code** does not tell when a question that it asks in the background, while it
  goes on working, is answered. floe shows it until the dialog is gone from the window
  or the turn ends, and it is answered there. `kimi web` and `kimi acp` in a floe window show the sessions
  of every browser tab or editor as that window's agent: run them outside floe. One that
  already runs takes up the hooks by itself.
- **MastraCode** does not say why a turn failed. A subagent that goes on in the
  background shows as ended with the turn. Type `/hooks reload` in one that
  already runs.
- **Qoder** does not say when a subagent in the background is stopped, so one no
  longer shows once the turn that started it is over.

## Turns that fail

floe has a task of a [job with a name](jobs.md#turns-that-fail) tried again only if its agent says what kind of failure
it was. These do, once `floe agent install` has set them up:

| Agent | Overloaded or no connection | A usage limit |
|---|---|---|
| Claude Code | tried again if its server is at fault. It does not tell a lost connection from other failures | waits for the reset |
| OpenCode, Kilo Code, Pi | tried again | waits, if it says when it resets |
| OMP | tried again, unless OMP itself gave up trying | waits, if it says when it resets |
| Kimi Code, Maki | tried again | stops |
| Grok, Qoder, Qwen Code | tried again if its server is at fault | stops |

An agent of your own does if its hook [says the kind](observe.md#kinds-of-failure). Of the others floe does not know why
a turn failed: Antigravity, Codex, Copilot, Cursor, Droid, Gemini CLI, Letta Code, MastraCode, and those without hooks.

## The note at the start

Once its hooks or plugin are installed, an agent in a floe window is told so when a session
starts: to name the window, when to read floe's skill, and to look for other agents before a
wide change. The note is for the model and is not part of what you type. If you installed
them with an older floe, run `floe agent install NAME` again. That is not needed for Claude
Code, Pi or Codex.

These get it: Claude Code, Codex, Pi, OpenCode 1, Kilo Code, Maki, Copilot, Antigravity,
Cursor, Droid, Gemini CLI, Kimi Code, Qwen Code and Qoder. With some it is not always there:

- **Codex** windows share a server by default, and floe learns only after a while which window
  a session is in. Until then Codex is not told, so mostly it is once it compacts the
  session. To have it told from the start, type `/title` in Codex and add "Thread ID", or
  start it with `--no-daemon`.
- **Gemini CLI** loses the note after `/clear` and when you resume a session in its window.
- **Kimi Code** is not told again after it compacts a session.
- **Kilo Code**, **OpenCode** 1 and **Maki** are not told where they only run a prompt, as with
  `kilo run` or `maki -p`, since that is mostly for another agent, whose window it is.

These do not get it:

- **OpenCode** 2 has one server for all windows, and floe's commands that an agent runs there
  act on the window that started it. The note would have it name the wrong one.
- **Grok** and **MastraCode** ignore what a hook adds at the start of a session.
- **OMP** and **Letta Code**: not tried yet.

## Floe's skill

`floe agent install NAME` also puts floe's skill where that agent looks for one. It
teaches the agent to name its window, run servers and long builds in windows of their
own, and share work with other agents.

| Agent | Where |
|---|---|
| Claude Code | `$CLAUDE_CONFIG_DIR/skills/floe` or `~/.claude/skills/floe` |
| Letta Code | `skills/floe` in `$LETTA_CONFIG_DIR`, `$LETTA_HOME` or `~/.letta` |
| GitHub Copilot CLI | `$COPILOT_HOME/skills/floe` if that is set, or else the shared one |
| Gemini CLI | `$GEMINI_CLI_HOME/.agents/skills/floe` if that is set, or else the shared one |
| All others | `~/.agents/skills/floe`, the shared one |

The text is the same everywhere, and an install brings floe's older ones up to date for
the other agents too. Uninstalling leaves the shared one in place while another agent with floe's
hooks reads it. A skill named `floe` that floe did not write is left alone.

- **Codex** shows its model only the name of a skill since 0.176, so it seldom reads it
  by itself. Ask it to use the floe skill.
- **Gemini CLI** asks you before it reads a skill.
- **Qoder CLI** reads the shared directory since 1.1.11, unless you turn that off in its
  settings.
- **MastraCode** and **Cursor CLI** also read Claude Code's skills, so they find two if
  you installed both. MastraCode then fails to load the skill by its name.

## Asking an agent

`floe agent ask` prints the last message of the turn that answers. How floe gets it:

| Agent | From |
|---|---|
| Claude Code, Codex, Gemini CLI, Grok, Kimi Code, Qwen Code, Qoder | the hook that says the turn is over |
| OpenCode, Kilo Code, Pi, OMP, Letta Code, Maki | floe's plugin, extension or mod |
| Copilot, Cursor, Droid, Antigravity | the end of the transcript that the hook names |
| MastraCode, and any agent without floe's hooks | the screen |

The first answer of a new Codex conversation comes from its screen too, as Codex runs
no hook before its first turn.

Hooks of the first group need nothing new. For the second, run `floe agent install NAME`
again if `floe agent status` says it is out of date. When a transcript does not end in an
answer, or cannot be read, floe prints the screen.

## How sure this is

These were tested by running them: OpenCode 2.5.1, Grok 1.0.45 and 1.0.116, Kimi
Code 2.11.0, MastraCode 0.52.3, Maki 0.8.2, Kilo Code 7.11.3, OMP 19.8.14, Gemini
CLI 0.74.1 and Qwen Code 0.31.1. The others were written from their documentation
and source, and tested with input shaped after those. Asking was tested by running Claude Code 2.1.355,
Codex 0.180.0, OpenCode 2.5.1 and Pi 1.11.0, and for the others with input shaped
that way. If floe shows one of them wrong, please
[open an issue](https://github.com/thomassbooth/floe/issues) with its version.

## Agents that are not here

floe goes by the screen of any other agent. Devin CLI and Hermes Agent
have hooks too, but those leave out things that floe would then show wrong, such
as a turn that was interrupted, or which window it was in.
