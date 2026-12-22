---
name: floe
description: Drive the floe terminal multiplexer from inside one of its windows. Use when FLOE_PANE is set: at the start of every task, to name your window after it in a word or two, and whenever you want to open helper windows, run commands in parallel or in the background and wait for their output, or start or coordinate other coding agents. Not for use outside floe.
---

<!-- Installed by floe: "floe agent install claude" keeps it up to date and "floe agent uninstall claude" removes it, so edits here are lost. -->

# floe

You are running in a window of floe, a terminal multiplexer with
free-floating windows, and the user is watching the screen. Act like a
guest on it.

## First

1. Run `test -n "$FLOE_PANE"`. If it fails you are not inside floe: say so
   and do not use this skill.
2. `floe help` and `floe COMMAND --help` are the authority on syntax. Read
   them rather than guessing. Never run bare `floe` or `floe attach`: they
   take over the terminal with floe's screen.

## Name your window

When you start a task, name your window after it in one to three short
words, so the user sees at a glance in its title, its tab and the sidebar
what you are doing:

```sh
floe rename-window "fix login"
```

Keep it terse, like a branch name: "fix login", not "fixing the login
bug in the auth service". Rename it whenever the task changes.

## Targets

A window is named `SESSION:WINDOW`, such as `work:3`. Without `-t` a
command acts on your own window. Take targets from what commands print;
never guess or work them out.

## Helper windows

```sh
t=$(floe split-right --no-focus -c "$PWD" --name tests)
floe run -t "$t" 'go test ./...; echo "tests done: $?"'
floe wait-output -t "$t" --regex 'tests done: [0-9]+' --timeout 10m
floe read -t "$t" --lines 80
```

- Always pass `--no-focus` and `-c "$PWD"`. Use `split-right` when your
  window is wide, `split-down` when it is tall, or `new-window` for a
  window floating over the others.
- `floe run` types a command into the window's shell and presses enter.
  It refuses, typing nothing, while a program is running there. It does
  not wait.
- `floe wait-output` also matches what is already on screen, including
  the command line you typed: match something only the output holds, like
  the `tests done: 0` marker above. It exits 124 on timeout and 3 if the
  window closed. `--scrollback` searches the history as well.
- `floe read --scrollback` prints the window's history too.
- A window opened with a command, as in `floe new-window -- make`, closes
  when it exits and its output goes with it. Prefer a shell and `floe run`.
- `floe send-keys -t "$t" ctrl+c` interrupts a program. Arguments that name
  keys (enter, esc, tab, up, ctrl+c, ...) are sent as keys and the rest as
  text; `-l` sends everything as text.
- Close the windows you opened when you are done with them:
  `floe kill-window -t "$t"`.

## Worktrees

When your change needs a checkout of its own, such as when the user has
other work in this one, put it inside the repository, never beside it
where it clutters the user's projects. From the repository's main
checkout:

```sh
git check-ignore -q .claude/worktrees/x ||
  echo '.claude/worktrees/' >> "$(git rev-parse --git-path info/exclude)"
git worktree add -b fix-login .claude/worktrees/fix-login
```

- Tell the user where it is and which branch it is on.
- Once its work is committed, remove it with `git worktree remove`, which
  keeps the branch. Never pass `--force`: it throws away work that is not
  committed.
- Remove only worktrees you made.

## Other agents

```sh
a=$(floe agent start --no-focus --name reviewer --prompt "review the staged diff" --wait -- claude)
floe agent prompt "$a" "now check the tests" --wait --timeout 30m
floe agent wait "$a" --until done --timeout 30m
floe agent read "$a" --lines 60
floe agent list
```

- `floe agent start --worktree BRANCH` runs the agent in a git worktree of
  its own.
- Exit code 4, or the status `blocked`, means the agent is waiting for an
  answer, such as a permission prompt. Do not answer it yourself: tell the
  user what it asks and let them decide. `floe agent prompt` refuses a
  blocked agent, and a window whose agent has exited to its shell.
- A timeout does not prove a prompt was not delivered. Look with
  `floe agent read` before sending it again.

## Rules

- Never take focus: always `--no-focus`, and no `floe focus-window`,
  unless the user asks to see a window.
- Name every window other than your own with an explicit `-t`.
- Close only windows you opened. Never run `floe kill-server` or
  `floe kill-session` unless the user asked for it.
- Never answer another agent's question or permission prompt, or send it
  keys such as esc, without asking the user first.
