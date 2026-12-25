# floe

A terminal multiplexer with free-floating windows. Drag them, resize them,
snap them to the edges of the screen, or tidy them into a grid with one key.
Sessions run in a background server, so closing your terminal never stops
your programs: run `floe` again and everything is where you left it.

<img width="1189" height="695" alt="image" src="https://github.com/user-attachments/assets/4be1d43d-c097-401f-b738-1fb77e90bee3" />


## Features

- **Free windows.** In arrange mode, or anytime with ctrl held, drag a title
  bar to move a window and drag an edge or corner to resize it. The title
  bar of the focused window has minimize (_), maximize (□) and close (×) buttons.
- **Minimize.** Tuck a window away with `ctrl+b m` while its program keeps
  running. Its tab stays in the status bar, in italics, still showing when
  it is busy or rings the bell; click it or press `ctrl+b M` to bring the
  window back.
- **Pinned windows.** Keep a small window, such as tests or logs, on top with
  `ctrl+b p` while you work in the windows behind it. It shows a ◆ in its title
  and tab, moves and resizes as usual, stays put when you tidy, and floats
  over a maximized window.
- **Named windows.** A window's title follows the running program until you
  give it a name with `ctrl+b ,` or a double-click on its title bar or tab.
  The name stays through anything the program does and comes back after a
  restart.
- **Hyperlinks.** Links that programs print, such as from `ls --hyperlink` or
  `delta`, reach your terminal, which can open them. A click also opens one
  from inside floe, or a ctrl+click in a program that uses the mouse itself.
  So does one on a plain `http://` or `https://` address, such as a dev server's.
  Over SSH, or for a link to a local file, it copies the link instead.
- **Focus you can see.** The window you are typing in has a bright frame and the
  only buttons. `dim-unfocused on` in `floe.conf` dims the others as well.
- **Snapping.** Drop a window on the left or right edge to fill that half of
  the screen, or near the top or bottom of an edge for a quarter. `ctrl+b =` tidies every window
  into a layout that fills the screen.
- **Arrange mode.** Move and resize windows from the keyboard or the mouse.
  Turn it on with `ctrl+b A` or by clicking `arrange` in the status bar.
- **Smooth.** Windows glide into place when you split, tidy, snap, maximize
  or open them. Turn it off in `floe.conf`.
- **Sessions that survive.** Detach with `ctrl+b d` or just close the
  terminal; programs keep running in the background server. Layouts and
  working directories are also saved to disk, so they come back after a
  reboot (with fresh shells, and Claude Code back in its conversations).
- **Several sessions.** Name them, switch between them from a list, and
  attach to the same session from more than one terminal.
- **Other machines.** Save the machines whose floe you use and switch between
  them from a list, [over ssh](#other-machines), with your settings here and
  only what changes on screen sent across. The agents of all of them show
  side by side.
- **Mouse everywhere.** Click a tab to focus its window, middle-click a tab to
  close it, scroll back through history with the wheel, and select text to
  copy it. Programs that use the mouse, such as editors, get it too.
- **Clipboard.** Programs can copy to your system clipboard (OSC 52), even
  over SSH.
- **Live titles.** Windows are named after the program running in them.
  A tab shows a dot (•) while its program is busy printing, such as a build
  or an agent at work, and a mark (!) when a window you are not looking at
  rings the bell.
- **Themes.** Eight built in, with a live preview picker: Violet, Catppuccin
  Mocha and Latte, Tokyo Night, Gruvbox, Nord, Rosé Pine and Dracula, and
  any [of your own](#custom-themes). Until you pick one, floe matches your
  terminal's light or dark background.
- **Help when you need it.** Press the prefix and a popup lists every key.
- **Your own keys.** Change the prefix and any binding in a small config
  file, in the style of tmux.
- **Coding agents.** floe knows when Claude Code, Codex, Gemini CLI and
  other agents run in its windows, and whether each is working, done or
  waiting for you. A window whose agent needs an answer stands out,
  `ctrl+b a` answers them one after the other without leaving where you are,
  `ctrl+b g` jumps to the one that has waited longest, and the terminal
  you used last can notify you, even about the window on screen while you
  are in another app. Scripts, or other agents, can start agents in worktrees
  of their own, prompt them and wait for them with `floe agent`.
- **Scriptable.** tmux-style commands such as `floe split-right`,
  `floe run` and `floe wait-output` let scripts and coding agents open
  windows without taking your focus, run commands in them and read what
  they print. `floe agent install claude` teaches Claude Code to use them,
  and to name its window after what it is working on.

## Install

floe runs on macOS and Linux.

**macOS, with Homebrew:**

```sh
brew install thomassbooth/tap/floe
```

**Linux or macOS, with one command:**

```sh
curl -fsSL https://raw.githubusercontent.com/thomassbooth/floe/main/install.sh | sh
```

It downloads the latest release for your system, checks it against the
release's checksums and installs it to `/usr/local/bin`, or `~/.local/bin`
without sudo. Set `FLOE_VERSION=v0.2.0` for a particular release or
`FLOE_INSTALL_DIR` for somewhere else. Run it again to upgrade.

**Linux, with your package manager:** download the package for your system
from the [latest release](https://github.com/thomassbooth/floe/releases/latest)
and install it. Use `amd64` for most PCs and `arm64` for ARM machines such as a
Raspberry Pi.

```sh
sudo apt install ./floe_<version>_amd64.deb              # Debian, Ubuntu
sudo dnf install ./floe_<version>_amd64.rpm              # Fedora, RHEL
sudo apk add --allow-untrusted floe_<version>_amd64.apk  # Alpine
```

**By hand:** download the archive for your system from the latest release,
unpack it and put `floe` somewhere on your `PATH`.

**With Go** 1.26 or newer:

```sh
go install github.com/thomassbooth/floe/cmd/floe@latest
```

**From source:**

```sh
git clone https://github.com/thomassbooth/floe.git
cd floe
make && sudo make install   # or: make install PREFIX=~/.local
```

For the best results use a terminal with true color and mouse support, such
as WezTerm, Ghostty, kitty, iTerm2 or Alacritty.

## Usage

```sh
floe               # attach to the server, starting it if needed
floe attach work   # attach to the session called work
floe new -s work   # make a session and attach to it
floe --remote box  # show the floe that runs on another machine
floe machine list  # list the machines that ctrl+b r opens; also add, rename, remove
floe ls            # list the sessions
floe kill-server   # stop the server and every program in it; layouts are kept
floe keys          # list every key binding and the name to change it by
floe agent <cmd>   # see, start, prompt and wait for coding agents
floe profile 5s    # record what floe spends its time on, if it is slow
floe help          # every command; floe COMMAND --help for one
```

The other commands are for scripts and agents: see [Scripting](#scripting).

Everything else happens inside floe. The prefix key is `ctrl+b`, as in tmux
(see [Custom keys](#custom-keys) to change it):
press it, let go, then press the key for what you want. All the keys show
until you do. Press `ctrl+b` twice to send `ctrl+b` itself to the program in the window.

### Windows

| Keys | Action |
|---|---|
| `c` | New window, centered, half the size of the space for windows |
| `\|` or `%` | Split the focused window, new window on the right |
| `-` or `"` | Split the focused window, new window below |
| `h` `j` `k` `l` or arrows | Move focus to the window in that direction |
| `H` `J` `K` `L` or shift+arrows | Resize the focused window (repeatable) |
| `=` | Tidy all windows into a layout that fills the screen |
| `z` | Maximize the focused window, or put it back |
| `m` | Minimize the focused window; its program keeps running |
| `M` | Bring back the most recently minimized window |
| `p` | Pin the focused window on top of the others, or unpin it |
| `,` | Name the focused window; an empty name goes back to the program's title |
| `x` | Close the focused window |
| `A` | Enter arrange mode |

### Sessions

| Keys | Action |
|---|---|
| `s` | List sessions and switch between them |
| `C` | New session |
| `$` | Rename the current session |
| `(` `)` | Previous or next session |
| `d` | Detach: leave everything running and return to your shell |
| `q` | Kill the current session and every program in it |

### Agents

| Keys | Action |
|---|---|
| `a` | [Answer](#coding-agents) the agents that ask something, one after the other, longest waiting first, on any of your [machines](#other-machines) |
| `g` | Go to the agent that most needs you: blocked first, then failed, then done, longest waiting first, on any of your [machines](#other-machines). Press again for the next |
| `w` | List every agent in every session of every machine; enter or a click goes to one. In a wide enough terminal it shows more about the one selected, and [answers it](#coding-agents) with `1` to `9` |
| `e` | Show what your [agents](#coding-agents) did while you were away, or in the last hour: when each worked, waited for you, finished or failed. `j` `k` or arrows choose, enter or a click goes to one, and `esc` goes back |
| `o` | Zoom out: fill the screen with [every agent](#coding-agents) on every machine and its subagents. `j` `k` or arrows choose, enter or a click goes there, and `esc` goes back to where you were |

### General

| Keys | Action |
|---|---|
| `r` | List your [other machines](#other-machines): open, add, rename or remove one |
| `t` | Pick a theme, with a live preview |
| `b` | Hide or show the sidebar of agents and their subagents in this terminal |
| `i` | Copy the IP address of the machine in front of you, to reach it from another. The list of keys that `ctrl+b` opens shows it |

### Arrange mode

Arrange mode takes over the keyboard until you leave it, so you can lay out
windows without pressing the prefix each time.

| Keys | Action |
|---|---|
| `h` `j` `k` `l` or arrows | Move the focused window |
| `H` `J` `K` `L` or shift+arrows | Resize the focused window |
| `tab` / `shift+tab` | Focus the next or previous window |
| `=` `z` `m` `M` `p` | Tidy, maximize, minimize, restore, pin |
| `c` `\|` `-` `x` | New window, split, close |
| `esc`, `enter`, `A`, `a` or `q` | Done |

### Custom keys

Put your own keys in `~/.config/floe/keybinds.conf`. Each line is one
command, and lines starting with `#` are comments:

```sh
# Use ctrl+a, like screen.
prefix ctrl+a

# Split with v and s instead.
bind v split-right
bind s split-down
unbind |
unbind %

# Keys in arrange mode take --arrange.
bind --arrange w move-up
```

| Command | Does |
|---|---|
| `prefix <key>` | Use another prefix key |
| `bind <key> <action>` | Run an action with a key after the prefix. The key leaves whatever it ran before, and the action keeps its other keys |
| `unbind <key>` | Make a key do nothing after the prefix |
| `unbind all` | Remove every binding, to start from nothing |
| `bind --arrange ...`, `unbind --arrange ...` | The same, for arrange mode |

Keys are written as `ctrl+a`, `alt+x`, `shift+left`, `H`, `|`, `space`, `tab`,
`enter`, `esc` or `f1` to `f12`. Run `floe keys` to see every action's
name and current keys; some, such as `focus-next`, have no key until you give
them one. Later lines win.

A change applies as soon as you save, and the status bar says "config
reloaded". If a line is wrong, floe says which in the status bar and keeps
the keys it had, or the defaults when floe starts, until it is fixed.

### Settings

Other settings go in `~/.config/floe/floe.conf`, one per line, in the same
style as `keybinds.conf`:

```sh
# Windows jump into place instead of gliding.
animations off

# Dim the windows without focus.
dim-unfocused on

# Draw up to 120 frames a second, for a high refresh rate display.
fps 120

# Take these programs for coding agents too.
agents mycoder other-agent

# And never these, though floe knows an agent by that name.
not-agents copilot
```

| Setting | Values | Default |
|---|---|---|
| `agents` | names of programs, without their directory, to take for coding agents besides those floe knows, see [below](#coding-agents) | none |
| `animations` | `on` or `off`: windows glide into place, and agents at work spin in the sidebar | `on`, or `off` over SSH where frames can arrive late |
| `dim-unfocused` | `on` or `off`: draw windows without focus dimmer | `off` |
| `fps` | how many times a second, at most, the screen is drawn: `1` to `120` | `60` |
| `not-agents` | names of programs, without their directory, never to take for coding agents, even if `agents` has them | none |
| `notify` | `on` or `off`: ask your terminal for a desktop notification when an agent needs you | `on` |
| `sidebar` | `on` or `off`: while any session has agents, list them and their subagents on the left, in terminals at least 100 columns wide | `on` |

Changes apply as soon as you save, as with `keybinds.conf`. If a line is
wrong, floe says which in the status bar and keeps the settings it had, or
the defaults when floe starts, until it is fixed. A theme picked in one
terminal shows up in every other one attached.

### Custom themes

Make a theme of your own by putting a file in `~/.config/floe/themes/`,
named after the theme, such as `midnight.conf`. It starts from a built-in
theme and changes the colors you set:

```sh
# ~/.config/floe/themes/midnight.conf
label       Midnight
base        tokyo-night
accent      #7AA2F7
sidebar-bg  #0B0C12
```

It shows up in the theme picker (`ctrl+b t`) after the built-in ones as
soon as you save it, and while it is on screen your edits show as you save
them. A mistake keeps the theme as it was and says which line in the
status bar.

| Setting | What |
|---|---|
| `label` | The name the picker shows; the file's name if left out |
| `base` | The built-in theme to start from, such as `nord`; `violet` if left out |
| `dark` | `on` or `off`: whether it suits a dark terminal background; as its base if left out |
| `accent` | The focused window's frame, badges and selections |
| `border`, `title` | Frames and titles of windows without focus |
| `bar-fg`, `bar-dim` | Text and quieter text on the status bar, the sidebar and popups |
| `bar-bg` | The terminal background the theme is made for. The status bar is drawn on it only in a terminal of the other kind, light or dark |
| `panel-bg` | The background of popups and lists; between `bar-bg` and `active-tab-bg` if left out |
| `badge-fg` | Text on the accent color |
| `active-tab-bg` | The selected row of a list |
| `error`, `warn`, `success` | Problems and agents that failed; agents that need you; agents that are done |
| `sidebar-bg`, `sidebar-fg` | The sidebar's background, none if left out, and text, `bar-fg` if left out |
| `sidebar-active-bg` | The background of the focused window's entry in the sidebar; none if left out |
| `sidebar-session` | The names of sessions in the sidebar |

Colors are written `#RRGGBB` or `#RGB`.

### Mouse

| Do this | To |
|---|---|
| Drag a title bar, in arrange mode or with ctrl held | Move the window |
| Drag an edge or corner, in arrange mode or with ctrl held | Resize the window |
| Drop a window on the left or right edge | Snap it to that half, or a quarter near the top or bottom |
| Click _ / □ / × in the focused window's title bar | Minimize / maximize / close the window |
| Click a tab in the status bar | Focus that window, bringing it back if minimized |
| Click an agent in the sidebar | Focus its window, bringing it back if minimized, in whichever session and on whichever machine it is |
| Click a session's name in the sidebar | Switch to that session |
| Drag a session's name in the sidebar | Move the session up or down the list; `esc` cancels |
| Middle-click a tab | Close that window |
| Click the session name | Open the session list |
| Click `2 need you` on the status bar | List every agent |
| Click `ctrl+b a answer` on the status bar, or the question before it | Answer the agents that ask something |
| Click an answer or the agent after `Then`, while answering | Pick that answer, or go on to that agent |
| Scroll the wheel | Scroll back through the window's history, or move through what is open under the mouse |
| Drag over text | Select it and copy it to the clipboard |
| Double- / triple-click | Select a word / a line; keep holding and drag for more of them |
| Double-click a title bar or tab | Name that window |
| Double-click a session's name in the sidebar | Rename that session |
| Click a [machine](#other-machines) without agents in the sidebar | Go to it, connecting first if need be |
| Click the name of another machine on the status bar | List your machines |
| Click a link or a web address in the focused window | Open it, or copy it if it is a local file or you are on SSH |
| Ctrl+click a link | The same, in any window, even if its program uses the mouse |

### Other machines

Press `ctrl+b r` for the list of your machines, and `a` in it to add one. Its
address can be anything `ssh` takes: a host from your ssh config, or
`me@example.com`. `enter` or a click shows the sessions of the floe there. The
windows and programs run there. They are drawn here, so your theme, keys and
other settings, the clipboard, notifications and web links are those of the
machine in front of you. Only which programs count as
[agents](#settings) is up to the `floe.conf` there.

| Keys in the list | Action |
|---|---|
| `enter` or a click | Open the machine, or try again to reach it |
| `a` | Add a machine |
| `r` | Rename it |
| `e` | Edit its address |
| `x` | Remove it from the list, after asking; nothing there is touched |
| `esc` or `q` | Close the list |

- It takes `ssh` here and the same release of floe on both machines. floe uses
  your own ssh config, keys and agent. It starts the server there if none runs,
  and installs or updates floe there only when you say yes to that (see
  [below](#floe-on-the-other-machine)).
- While you add a machine, floe suggests the hosts in your `~/.ssh/config` and the
  machines on your network that take ssh, such as a Mac with Remote Login on.
  `↑` and `↓` or a click fill one in, and typing leaves out the others. An
  address can say it all, as in `me@192.168.1.20:2222`. If it does not say whom to
  log in as, and is not a host in your ssh config, floe asks, with your name here
  filled in. floe looks only while it
  asks for the address, and connects to nothing before you add it. On Linux,
  looking at the network takes `avahi-browse`, from the package `avahi-utils` or
  `avahi-tools`.
- The status bar begins with the name of the machine you are on, unless it is
  the one in front of you. A click on it opens the list.
- While agents run on any of your machines, the sidebar shows them all: those of
  this one at the top, then the others in the order of the list, whichever you are
  on. A session on another machine says so beside its name, such as `on workbox`. A
  machine without agents has a line of its own. A click on an agent, a session or
  such a machine goes there. What is on screen stays until that is ready, and what you
  type on the way goes to it, or nowhere if it cannot be reached.
- A machine that is not connected shows its state beside its name instead of its
  agents. A click on the name logs in, or tries again and goes there once it
  connects, unless you do something else meanwhile.
- With too little room for all, agents that need you show first, on whichever
  machine they are, and the last line counts what is left out.
- `ctrl+b g`, `ctrl+b w`, `ctrl+b o` and the count on the status bar cover every connected
  machine. The other lists, such as that of the sessions, are of the one you are
  on.
- Going from one machine to another, each is as you left it. Everything runs on
  while you look elsewhere, and after you detach or close your laptop.
- floe connects to your machines when it starts, and again whenever a
  connection is lost, trying less and less often, at most some 2 minutes apart.
  Selecting a machine tries it at once.
- When the machine you are on stops answering, "disconnected" shows beside its
  name. What was on screen stays, but what you type is dropped rather than sent
  all at once later. When it is back, you go on in the same session.
- "needs login" means that ssh has to ask you something, such as a password or
  whether to trust a new machine. It asks only when you select that machine:
  floe steps aside and comes back when ssh is done, or when you press `ctrl+c`.
  floe neither sees nor saves what you type there. If a machine always asks, a
  key in your ssh agent saves you that.
- "no floe" and "other floe" mean that floe has to be installed or updated
  there, or here. Select the machine, and floe offers to do it or says what you
  can do.
- A link to a file, or to `localhost`, there is copied, not opened: here it
  would lead to something else.
- Notifications come from every connected machine and name it. If you are at a
  terminal on that machine itself, that one shows them instead.
- Commands for scripts act on the machine they run on, so run them there.
- On a Linux machine where logind is set to `KillUserProcesses=yes`, logging out
  ends the server there, as it does tmux.

#### floe on the other machine

When you select a machine without floe, or with an older one that floe put
there, floe asks whether to install or update it. `floe --remote HOST` asks the
same, if it is at a terminal.

- It goes in `~/.local/bin` there, over ssh, which may ask for your password once
  more. That takes no admin rights, and no internet there: a machine with the
  same system and processor as this one gets a copy of the floe you are running.
  For another, floe downloads that release from GitHub to this machine and checks
  it against its checksum.
- The old one is replaced only once the new one is there in full and runs. If
  anything fails before that, or you press `ctrl+c`, nothing there has changed.
- An update restarts the server there, which stops the programs in it. The
  question says how many there are, if the floe there can tell. Windows and
  layouts are kept.
- floe updates only what it put there. For one from Homebrew, a Linux package,
  `install.sh` or `go install`, it shows the command to run there.
- It never goes back to an older release: if floe there is newer, update this one.
- A build that is not a release can go only to a machine with the same system and
  processor.

`floe machine` changes the list from a script, without connecting to anything:

```sh
floe machine add me@example.com --name work
floe machine list          # or --json
floe machine rename work office
floe machine remove office
```

To show just one machine, without a list or saving anything:

```sh
floe --remote workbox               # the session used last
floe --remote workbox attach work   # the session called work
floe --remote workbox new -s work   # a new one
```

That floe does not reconnect: once ssh gives up, after most of a minute, it ends
and says why. Inside a floe window `--remote` is refused; use another terminal.

### Scripting

Scripts, and coding agents, drive floe with commands named as in tmux.
Each sends one request to the server and exits when it is done:

```sh
t=$(floe split-right --no-focus --name tests)  # prints the new window: 1:2
floe run -t "$t" 'make test; echo "tests done: $?"'
floe wait-output -t "$t" --regex 'tests done: [0-9]+' --timeout 10m
floe read -t "$t" --lines 20
floe kill-window -t "$t"
```

| Command | Does |
|---|---|
| `ls [--json]` | List the sessions: names, windows and attached terminals |
| `attach [-t] [NAME]` | Show a session in this terminal |
| `new [-s NAME] [-c DIR] [-d] [--json]` | Make a session and attach to it, or with `-d` leave it running and print its name |
| `rename-session [-t SESSION] NAME` | Rename a session |
| `kill-session [-t] [NAME]` | End a session and every program in it |
| `new-window [-t SESSION] [OPTIONS] [COMMAND...]` | Open a window floating on top of the others and print its target |
| `split-right`, `split-down` `[-t TARGET] [OPTIONS] [COMMAND...]` | Split a window, open one beside or below it and print its target |
| `rename-window [-t TARGET] NAME` | Name a window |
| `focus-window [-t TARGET] [--switch] [--json]` | Focus a window, bringing it to the front; with `--switch`, if no terminal shows its session, the one used last switches to it; with `--json`, print the process ID of the floe client that shows it |
| `kill-window [-t TARGET]` | Close a window and end its program |
| `send-keys [-t TARGET] [-l] KEYS...` | Type into a window: key names such as `enter`, `esc` or `ctrl+c` as keys, anything else as text, everything as text with `-l` |
| `run [-t TARGET] COMMAND...` | Type a command into a window's shell and press enter, only while the shell is at its prompt |
| `read [-t TARGET] [--lines N] [--scrollback]` | Print the text on a window's screen, and its history with `--scrollback` |
| `wait-output [-t TARGET] (--match TEXT \| --regex RE) [--timeout D] [--scrollback]` | Wait until a window shows a line that matches, and print it |

The commands that open a window take `-c DIR` to start in, else the
current directory; `--name NAME`; `--no-focus`, which opens the window
behind the focused one so whoever is typing there carries on; and `--json`
to describe the window as JSON instead of printing its target. They run
COMMAND instead of a shell if given, and the window closes when it exits.

Every action a key can do from a script is a command too, named as its
[key binding](#custom-keys) is: `focus-left`, `focus-next`,
`resize-right [CELLS]`, `move-left [CELLS]`, `tidy`, `maximize`,
`minimize`, `restore`, `pin` and the rest. Those that open something on
screen, such as `theme`, or change which session a screen shows, such as
`next-session`, only work from the keyboard; `focus-window --switch` is
how a script takes a terminal to another session. `floe help` lists every
command and `floe COMMAND --help` says what one takes.

A target names a window as `SESSION:WINDOW`, such as `main:3` or
`main:logs`, or just by its number or name in the current session. Run
inside floe, a command acts on the window, or the session, it runs in,
even when another window has focus, so a script in a background window
never disturbs the one you are typing in. floe tells each program its
window through `FLOE_PANE`. Run outside floe, a command acts on the
focused window of the most recently used session, except that `send-keys`,
`run`, `read` and `wait-output` need a target. Only `attach` and `new`
start a server.

A command that fails says why on stderr and exits with a status that says
how: 1 when something went wrong, such as no server or no such window; 2
for a mistake in the command itself; 3 when the window it waited on
closed; 4 when an agent it waited on is blocked, waiting for an answer;
5 when that agent's turn failed; 6 when it went quiet, so is done or waiting
for an answer; 124 when it timed out. `floe msg COMMAND`,
from before these were commands, still works.

### Coding agents

floe recognises these coding agents when one runs in a window, even through
node, python, `npx` and the like, or on Linux `sudo`. macOS does not let floe see
what `sudo` runs:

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
- **Hooks.** The agent can tell floe exactly what it is doing, see below.
- **Answers.** `floe agent answer`, `ctrl+b a` and `ctrl+b w` can answer its
  questions, with its hooks installed. For some that is not all of them:
  - Codex: permission to run a command, once floe knows which conversation its
    window shows, see below.
  - Grok: xAI's Grok Build only, its commands and its questions with one answer to
    pick.
  - Kilo Code: with the plugin of this floe, see below.
  - Kimi Code: version 2.11, not the older Python program of that name.
  - Maki: permission to run a command or write a file, and its questions.
  - OMP: approvals and plans to review, from version 19.5 on.
  - OpenCode: version 2 only.

For an agent floe does not know, add its program to `agents` in
[`floe.conf`](#settings). For one started by a wrapper, set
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
floe exactly what they are doing, through their hooks or a plugin. Run this once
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
its window ask. If you installed the hooks with an older floe, run the
install again to add those for subagents, permission and interrupts.
Before floe can answer OpenCode, Kilo Code or OMP, that has to be run again for
each, as in `floe agent install opencode`. Restart Kilo Code and OMP after it.

The install also adds floe's skill for Claude Code, in
`skills/floe/SKILL.md` beside its settings. With it, Claude Code in a floe
window names its window after its task, in a word or two you see in the
title, the tab and the sidebar, and runs dev servers, watchers and long
builds in windows of their own, where you can see and stop them, without
taking your focus. It also knows how to read those windows, and how to
start and coordinate other agents. It never answers another
agent's question for you. So that it does not forget, the hooks remind
it of its window's name with each prompt you send.

Each prompt also tells Claude Code which other agents work in the same git
repository, its worktrees included: their window, status, branch, running
subagents, whether they share its checkout, and a sentence each agent
wrote about its own work with `floe agent describe`. You see that sentence
in the list of agents (`ctrl+b w`), zoomed out (`ctrl+b o`), and in the JSON of `floe agent list` and `floe agent events`.

Run the install again after upgrading floe to bring the hooks and the skill
up to date; a skill by that name that floe did not write is left alone.
Run it after upgrading Claude Code too: some hooks only work in newer
versions, so floe asks `claude --version` and installs those yours knows.
`floe agent status` says when the hooks are out of date.

Codex's hooks go in `$CODEX_HOME/hooks.json`, or else `~/.codex/hooks.json`.
Codex runs them only once you trust them: at its next start it says "Hooks
need review", where you pick "Trust all and continue", or look at them first.
Type `/hooks` in Codex to do that later. Updating floe leaves them as they
are, so it does not ask again.

Codex shares one background server between its windows, whose hooks say which
conversation they are about but not which window. From 0.176, Codex tells the
terminal which conversation its window shows, so floe matches the two. It
does so only once a conversation's first turn is over, and not at all if Codex was
started with settings that `codex resume` would not bring back, such as `--yolo`, or
over ssh. Until then floe goes by the screen, which does not show subagents, and
what Codex asks has to be answered in its window: floe does not guess which of
your windows a command is from. To have it know from the start, type `/title` in
Codex and add "Thread ID". floe leaves the ID out of the window's name, but other
terminals show it. `codex --no-daemon` has no such server, so floe knows from the
start there too.

What each of the other agents tells floe, where its hooks or plugin go and which
version it takes is in [docs/agents.md](docs/agents.md). Some of them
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
[docs/observe.md](docs/observe.md) describes it.

When the server starts again, after a reboot or `floe kill-server`, each window
that had Claude Code open runs `claude --resume` with the conversation it was in,
in the same directory. That takes the hooks, as they say which conversation it is,
and one you have sent a prompt in. What it was in the middle of is not picked up:
it waits for your next prompt. Options you started it with, such as `--model`, are not
given again.

What you see:

- A window whose agent is waiting for an answer gets a `?` before its title, and
  how long it has waited on its bottom border. The one that `ctrl+b a` or
  `ctrl+b g` goes to next says so there.
- `✓` marks an agent that finished while you were not looking, until you
  look. `•` marks one at work, which in the sidebar spins. These marks are in the sidebar, or on the tabs of
  windows when there is no sidebar.
- `~` marks an agent that went quiet after some work while you were not
  looking, until you look. It is done or waiting for an answer: floe cannot
  tell which, so it never says "done" of it and types no prompt into it.
- `✗` marks an agent whose turn failed, as when its API is overloaded, with
  the reason on its window's bottom border, until its next turn. floe cannot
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
- `ctrl+b w` lists every agent. In a terminal wide enough, what the selected one
  asks is beside the list, and `1` to `9` answer it there too. One that asks nothing
  has what it says it is doing there, or else what you last asked of it after a `›`, and its subagents.
- An answer counts only once all of the question has been on the screen, which for
  a long one takes `space` to scroll. For a permission that is the command, or the file and what
  changes in it. What floe cannot show in full, such as several questions at once
  or an edit in OpenCode that moves a file, has to be answered in the window. So
  has an answer marked "only in its window", as floe cannot tell exactly what that allows.
- `ctrl+b o` zooms out: the whole screen lists the agents of every machine, each
  under its session, in the order of the sidebar. Beside its name and for how long
  it has been so are what it asks, why it failed or else what it says it is doing or, after a `›`, what you last asked of it, its branch or directory, and
  under it each of its subagents, the finished ones dimmed. A narrow terminal has
  these below each other. With too little room for all, the first and last lines
  count the agents left out, and the machines that are not connected are named at
  the bottom.
- While any session has an agent, a sidebar on the left lists the agents,
  and the windows make room for it. Each session's agents are listed
  under its name, which has a color of its own and is bold for the session
  you are in, so an agent waiting elsewhere is in view too. Each has a line: its state as a colored marker,
  its name and for how long it has been so. One at work has a spinner, or a plain
  `•` with `animations off`, and one at rest is dim with a `○`. One that asks or went
  quiet is in bold and the color of a warning. A bar on
  the left marks the focused window. Under an agent that failed is the reason, and
  under any agent are the subagents it started, as a small tree: `•` at
  work, `?` asking, `✗` failed and `✓` finished. More than three finished ones are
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

Scripts and other agents can drive agents too:

```sh
floe agent list                    # every agent, its window and status
floe agent start --no-focus --worktree fix-login --prompt "fix the login bug" -- claude
floe agent prompt main:3 "now add a test" --wait
floe agent ask main:3 "which port does it use?"  # wait, and print only its answer
floe agent wait main:3 --until blocked
floe agent answer main:3 --id ID 2 # pick the second option of its question
floe agent read main:3 --lines 20  # the text on its screen
floe agent events --json           # every change, as it happens
floe agent events --steps          # and every turn, tool call and question
floe agent help                    # everything, with exit codes
```

A window is named `session:window`, such as `main:3` or `main:logs`, or
just by its number or name in the current session. `--worktree BRANCH`
runs the agent in a git worktree of that branch, made if needed beside the
repository in `<repo>-worktrees/<branch>`, and `--no-focus` opens its
window behind the focused one. `prompt` is refused while the agent is
blocked, so it never answers a question by mistake, or `quiet`, as it may be
asking one, and when the window's
shell is at its prompt, so the shell never runs it as a command.

With `--json`, `list` and `events` also say where each agent works and what
it has started: `dir`, its directory's absolute path, `branch`, its git
branch, `description`, what it says it is doing, and `subagents`, oldest
first, those running and those that finished in the last minute. Each has a
`state` and `since`, and where known an `id`, `kind`, `description` and the
`message` it is blocked on. An agent whose last turn failed has the `status`
`failed` and the reason as its `message`. Its `state` is `idle`, as it can take
another prompt, with `failed` set to true, which a subagent can have too. `wait`
for `idle` or `done` and `prompt --wait` end then, but exit with 5. Whatever is
unknown or empty is left out. `events --json` prints a line when any of these
change; without `--json` it prints only changes of status.

`prompt --wait` ends once the agent and its subagents rest. With the
agent's hooks installed, or for an agent that uses `floe agent observe`, floe
follows the very turn that the prompt starts, or the one that takes it in, so one
typed while the agent still works is waited for as well. If that turn ends and no
other starts within two seconds, it took the prompt in. Any other agent is judged
by the changes of its state.

`ask` prompts the agent, waits as `prompt --wait` does and prints the last thing it
says, so one agent can ask another what it knows. An agent that is asked by
another is told who asks, that it is not you, and to change nothing for it. It cannot
ask others until it has answered, so agents never wait for each other in a circle.
Claude Code's skill has it ask questions on its own when another agent would know, but give
others work only if you say so. An agent whose hooks do not hand over what it said
has the text on its screen printed instead, and a line on stderr says so.
[Which do](docs/agents.md#asking-an-agent) is listed for each.

`events --steps` also prints what each agent and subagent does, for scripts that
need more than its state:

```
15:04:05 main:3 claude turn_started
15:04:07 main:3 claude tool_started Bash
15:04:07 main:3 claude asked permission Claude needs your permission to use Bash
15:04:12 main:3 claude turn_ended failed API overloaded
```

With `--json` such a line has an `event`, which the others do not, and the `time`
it happened, which can be before that of a line already printed:

| `event` | With |
|---|---|
| `agent_started`, `agent_ended` | `how`: `finished`, `crashed` or `stopped` |
| `child_started`, `child_ended` | the same, of an agent that another one runs, such as a subagent, and its `description` |
| `turn_started`, `turn_ended` | `turn`, `how`: `completed`, `failed` or `interrupted`, and `why` it failed |
| `tool_started`, `tool_ended` | `turn`, `call` and `tool` |
| `asked` | `request`, `kind`: `input` or `permission`, and the `message` |
| `settled` | `request`, `how`: `answered` or `withdrawn` |
| `steps_lost` | nothing: some are missing here, as whatever reads this was too slow |

`how` and `kind` are `unknown` where floe cannot tell, and a second `turn_ended`
for the same `turn` can still say how it ended. `agent` has the agent's `id`,
which stays the same while the server runs, its `kind`, the `parent` that runs it
and, as `subagent`, the `id` that `list --json` gives it. `turn` is unique to the
agent. Without hooks or `observe`, floe sees little more than turns.

With the hooks of an agent installed that has "yes" under Answers, `floe agent
list --json` and `events --json` give what it asks while blocked under `question`:
its `id`, its `kind` (`choice` or `permission`) and its `items`, each with its `text`
and `options`. `floe agent answer` answers it, with one answer for each item:
`2` picks an option, `1,3` several where `multi` is true, and `text:SOME
WORDS` gives an answer of your own where `free_text` is. An `id` that the agent no
longer asks, as when someone was faster in its window, exits 1 and answers nothing.

- Claude Code, Codex, Gemini CLI and Qwen Code are answered by typing in their window. floe checks before
  each key that the window still shows that very question, and otherwise types
  nothing more and exits 1. It leaves out `question` whenever it is not sure: for a
  subagent's question, a dialog too tall for its window, and permission for
  anything but running a command and, but for Codex, writing or editing a file.
  An option with `in_window` can only be picked in the window. `dir` says where a
  command would run if the agent's own dialog does not, as in Codex. Whatever else
  the dialog leaves out of a call is in `text`, after "Not in the window:" (Kimi
  Code and Grok have it elsewhere, see below). While two calls of an agent are open that
  look the same in its window and are not, floe leaves out `question`.
- Kimi Code is answered in the same way: its questions, and permission to run a
  command or to write or edit a file, if its window shows all of it. In fullscreen
  mode it shows only the first six rows, so a longer command or file has to be
  answered there. `header` adds what its dialog leaves out, such as that a command
  runs in the background or that text goes at the end of a file. "Approve for this
  session" and "Reject with feedback" can only be picked in the window.
- MastraCode is answered by typing in its window too, under the same checks: its
  questions, whether it may use a tool, and whether it may use a directory. Its plans
  are left to its window, and so is a list too long to show at once. floe never turns
  on its YOLO mode, and does not offer that. Without that mode MastraCode asks whether
  it may ask a question before it does, so there are two to answer.
- Grok is answered by typing too, with the same checks. Allowing a command always, or
  everything from then on, can only be done in its window, and so can its edits, as it
  shows no more of them than the file. In a small window it leaves out rows without
  saying so, and then floe leaves out `question`.
- OpenCode 2 is answered through floe's plugin, whatever its window shows, and so
  are its subagents. floe leaves out `question` where the plugin cannot tell all of
  what is asked, and the option to always allow something where that would
  allow more than is shown, such as every edit.
- OMP is answered through floe's extension, whatever its window shows. floe leaves out
  `question` for the forms that OMP asks its own questions with, and wherever it cannot
  tell all that an approval allows. To approve for the session takes the window.
- Kilo Code is answered in the same way. Commands of a skill, leaving the sandbox and
  what an organization manages have no `question`: Kilo Code wants a person to
  approve those, in its window. To reject turns down all that the session asks for.

## Files

| Path | What |
|---|---|
| `~/.config/floe/settings.json` | Your chosen theme |
| `~/.config/floe/machines.json` | The names and addresses of your other machines |
| `~/.config/floe/keybinds.conf` | Your own keys, if you write one |
| `~/.config/floe/floe.conf` | Other settings, such as animations and dimming |
| `~/.config/floe/themes/*.conf` | Your own themes, if you make any |
| `~/.local/state/floe/sessions.json` | Saved sessions, for after a restart |
| `~/.local/state/floe/sessions.json.backup-*` | Saved sessions floe could not restore, such as from a newer version, kept as they were |
| `~/.local/state/floe/server.log` | What the server has to say |
| `~/.local/state/floe/machine` | A random value, by which floe tells this machine from another |
| `$TMPDIR/floe-<uid>/` | The server's socket, private to you |

`XDG_CONFIG_HOME`, `XDG_STATE_HOME` and `XDG_RUNTIME_DIR` are honored.

## After upgrading

The server runs on in the background when you close floe, so after an upgrade
the old one is still there. A server only talks to clients of exactly the same
release, on whatever platform, so the next `floe` replaces it:

- With nothing but idle shells in its windows, it does so at once. Your windows
  and layouts come back, with fresh shells.
- With anything else running, or a session open in another terminal, it lists
  what would stop and asks first. If you say no, everything goes on as it was.
  Of the programs that stop, only Claude Code with floe's hooks installed comes
  back by itself, in [its conversation](#coding-agents).

Only running `floe`, `floe attach` or `floe new` at a terminal does this, and only
from a later release. Other commands, and a build of your own, tell you to run
`floe kill-server` instead, so that trying one out never stops your programs.

## Development

```sh
make test         # unit, architecture and end-to-end tests
make test-short   # skip the slower end-to-end tests
make check        # every test, and gofmt and vet
make bench        # compare its speed with that of origin/main
make help         # every target
```

GitHub runs no tests, so run `make check` first. To release, push a tag such
as `v0.1.0`: GoReleaser builds the archives, publishes a GitHub release and
updates the Homebrew tap, and [CHANGELOG.md](CHANGELOG.md) is regenerated
from the release notes.

The end-to-end tests run the real binary in a pseudo-terminal, each with its
own server, settings and state, so they never touch yours. See
[ARCHITECTURE.md](ARCHITECTURE.md) for how the code is laid out.

## License

MIT, see [LICENSE](LICENSE).
