# Configuration

Everything here is optional, and applies as soon as you save.

## Custom keys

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

# And those in copy mode --copy.
bind --copy space page-down
```

| Command | Does |
|---|---|
| `prefix <key>` | Use another prefix key |
| `bind <key> <action>` | Run an action with a key after the prefix. The key leaves whatever it ran before, and the action keeps its other keys |
| `unbind <key>` | Make a key do nothing after the prefix |
| `unbind all` | Remove every binding, to start from nothing |
| `bind --arrange ...`, `unbind --arrange ...` | The same, for arrange mode |
| `bind --copy ...`, `unbind --copy ...` | The same, for [copy mode](keys.md#copy-mode), where the prefix key keeps working and cannot be bound |

Keys are written as `ctrl+a`, `alt+x`, `shift+left`, `H`, `|`, `space`, `tab`,
`enter`, `esc` or `f1` to `f12`. Run `floe keys` to see every action's
name and current keys; some, such as `focus-next`, have no key until you give
them one. Later lines win.

A change applies as soon as you save, and the status bar says "config
reloaded". If a line is wrong, floe says which in the status bar and keeps
the keys it had, or the defaults when floe starts, until it is fixed.

## Settings

Other settings go in `~/.config/floe/floe.conf`, one per line, in the same
style as `keybinds.conf`:

```sh
# Windows jump into place instead of gliding.
animations off

# Dim the windows without focus.
dim-unfocused on

# Draw up to 120 frames a second, for a high refresh rate display.
fps 120

# Run one check of a job at a time, on a machine with little to spare.
checks 1

# Take these programs for coding agents too.
agents mycoder other-agent

# And never these, though floe knows an agent by that name.
not-agents copilot
```

| Setting | Values | Default |
|---|---|---|
| `agents` | names of programs, without their directory, to take for coding agents besides those floe knows, see [below](coding-agents.md) | none |
| `animations` | `on` or `off`: windows glide into place | `on`, or `off` over SSH where frames can arrive late |
| `checks` | how many [checks](jobs.md#checks) of tasks and jobs run at once, over all jobs: a whole number from `1` on. The others wait for their turn. A lower number ends none that runs | `3` |
| `dim-unfocused` | `on` or `off`: draw windows without focus dimmer | `off` |
| `fps` | how many times a second, at most, the screen is drawn: `1` to `120` | `60` |
| `not-agents` | names of programs, without their directory, never to take for coding agents, even if `agents` has them | none |
| `notify` | `on` or `off`: ask your terminal for a desktop notification when an agent needs you | `on` |
| `sidebar` | `on` or `off`: while any session has agents, list them and their subagents on the left, in terminals at least 100 columns wide | `on` |

Changes apply as soon as you save, as with `keybinds.conf`. If a line is
wrong, floe says which in the status bar and keeps the settings it had, or
the defaults when floe starts, until it is fixed. A theme picked in one
terminal shows up in every other one attached.

## Custom themes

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
| `error`, `warn`, `success` | Problems and agents that failed; agents that need you and what a search finds; agents that are done |
| `sidebar-bg`, `sidebar-fg` | The sidebar's background, none if left out, and text, `bar-fg` if left out |
| `sidebar-active-bg` | The background of the focused window's entry in the sidebar; none if left out |
| `sidebar-session` | The names of sessions in the sidebar |

Colors are written `#RRGGBB` or `#RGB`.

## Files

| Path | What |
|---|---|
| `~/.config/floe/settings.json` | Your chosen theme |
| `~/.config/floe/machines.json` | The names and addresses of your other machines |
| `~/.config/floe/keybinds.conf` | Your own keys, if you write one |
| `~/.config/floe/floe.conf` | Other settings, such as animations and dimming |
| `~/.config/floe/themes/*.conf` | Your own themes, if you make any |
| `~/.local/state/floe/sessions.json` | Saved sessions, for after a restart |
| `~/.local/state/floe/jobs.json` | The [jobs](scripting.md#jobs-and-tasks) agents work on, their tasks and the reports |
| `~/.local/state/floe/checks/*.log` | What each check of a job printed when it last ran, for [`floe job output`](jobs.md#the-receipt) |
| `~/.local/state/floe/sessions.json.backup-*`, `jobs.json.backup-*` | Saved sessions or jobs floe could not restore, such as from a newer version, kept as they were |
| `~/.local/state/floe/server.log` | What the server has to say, and what the ones before it did |
| `~/.local/state/floe/server.log.old` | The log before this one, put aside when it grew past 1 MiB |
| `~/.local/state/floe/machine` | A random value, by which floe tells this machine from another |
| `~/.local/state/floe/server-*.lock` | Held by the server while it runs, with where its socket is. One for each computer that shares the directory |
| `~/.local/state/floe/server-*/floe` | A link to the floe that the server runs, by which agents reach it also after an upgrade |
| `$TMPDIR/floe-<uid>/`, on Linux `/tmp/floe-<uid>/` | The server's socket, private to you |

`XDG_CONFIG_HOME` and `XDG_STATE_HOME` are honored. The socket goes in
`$FLOE_RUNTIME_DIR/floe/` if that is set. It is not put in `XDG_RUNTIME_DIR`,
which Linux removes when you log out, while the server and your programs run
on.

One server uses a state directory. Where floe is started with another `TMPDIR` or
`FLOE_RUNTIME_DIR`, it connects to the server that runs already, and so do
`floe kill-server`, the other commands and a floe on another machine. For a floe
apart from yours, set `XDG_STATE_HOME` to another directory as well.

If several computers share your home directory, each has a server of its own, though
they save to the same files. If file locks do not work there, floe still finds its
server, but two that start at the same moment with different runtime directories can
both go on. `server.log` says when the lock could not be taken.
