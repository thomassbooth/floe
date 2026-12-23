---
name: floe
description: Drive the floe terminal multiplexer from inside one of its windows. Use when FLOE_PANE is set: at the start of every task, to name your window after it in a word or two, and whenever you want to run a dev server, watcher or long build, open helper windows, or start or coordinate other coding agents. Not for use outside floe.
---

<!-- Installed by floe: "floe agent install claude" keeps it up to date and "floe agent uninstall claude" removes it, so edits here are lost. -->

# floe

You are in a window of floe, a terminal multiplexer, and the user is
watching the screen. If `$FLOE_PANE` is empty you are not: say so and do
not use this skill. Check syntax with `floe COMMAND --help` rather than
guessing. Never run bare `floe` or `floe attach`: they take over the
terminal.

## Name your window

Name it after your task in one to three short words, like a branch name,
and rename it when the task changes: `floe rename-window "fix login"`.
Then say in one sentence what you are doing, naming the files or area you
are changing. The user does not see it; other agents do:
`floe agent describe "Fixing the login redirect in auth.go"`.

## Agents in the same repository

Each prompt tells you which other agents work in this repository, on what
and whether they share your checkout. The list does not update while you
work, so look again with `floe agent list --json` before a wide change,
switching branches or committing. If your work overlaps another agent's,
tell the user rather than prompting that agent yourself.

## When to open a window

Open one for what the user would want to watch or use: a dev server, log
or watcher, a long build or test run, another agent on its own branch, or
a program they must type into. For anything else, such as quick commands
and searches, use your own tools.

## Helper windows

```sh
t=$(floe split-right --no-focus -c "$PWD" --name tests)
floe run -t "$t" 'go test ./...; echo "tests done: $?"'
floe wait-output -t "$t" --regex 'tests done: [0-9]+' --timeout 10m
floe read -t "$t" --lines 80
```

- `split-right` suits a wide window and `split-down` a tall one;
  `new-window` floats over the others.
- `floe run` types into the window's shell and does not wait. It refuses
  while a program is running there.
- `floe wait-output` also matches the command line you typed, so match
  something only the output holds, like `tests done: 0` above. It exits
  124 on timeout and 3 if the window closed.
- `--scrollback` makes `read` and `wait-output` include the history.
- A window opened with a command, as in `floe new-window -- make`, closes
  with its output when it exits. Prefer a shell and `floe run`.
- `floe send-keys -t "$t" ctrl+c` interrupts a program. Key names are sent
  as keys and the rest as text; `-l` sends everything as text.

## Worktrees

When your change needs a checkout of its own, such as when the user has
other work in this one, put it inside the repository, never beside it.
From the repository's main checkout:

```sh
git check-ignore -q .claude/worktrees/x ||
  echo '.claude/worktrees/' >> "$(git rev-parse --git-path info/exclude)"
git worktree add -b fix-login .claude/worktrees/fix-login
```

Tell the user where it is and its branch. Once its work is committed,
remove it with `git worktree remove`, which keeps the branch. Never pass
`--force`, which throws away uncommitted work, and remove only worktrees
you made.

## Other agents

```sh
a=$(floe agent start --no-focus --name reviewer --prompt "review the staged diff" --wait -- claude)
floe agent prompt "$a" "now check the tests" --wait --timeout 30m
floe agent read "$a" --lines 60
floe agent list
```

- `--worktree BRANCH` gives the agent a git worktree of its own; without
  it the agent shares your directory.
- Exit code 4, or the status `blocked`, means the agent is waiting for an
  answer. Tell the user what it asks and let them decide: never answer it
  or send it keys yourself unless they say so.
- Exit code 5, or the status `failed`, means the agent's turn failed, as
  when its API is overloaded. The message says why; its work is not done.
- Exit code 6, or the status `quiet`, means floe cannot read the agent's
  screen and it stands still: it is done or waits for an answer. Look with
  `floe agent read` before you go on; floe refuses to prompt it.
- `--wait` ends once the agent and its subagents are done with your prompt,
  also if you prompt it while it still works on something else.
- `floe agent events --steps --json` prints a line for each turn, tool call and
  question of every agent as it happens, until interrupted.
- After a timeout, look with `floe agent read` before prompting again: the
  prompt may have been delivered.

## Rules

- Always pass `--no-focus`, and never run `floe focus-window`, unless the
  user asks to see a window.
- Without `-t` a command acts on your own window. For any other, pass the
  target a command printed, such as `work:3`; never guess it.
- Close windows you opened when done, with `floe kill-window -t "$t"`, and
  no others. Never run `floe kill-server` or `floe kill-session` unless
  the user asks.
