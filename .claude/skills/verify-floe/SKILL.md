---
name: verify-floe
description: Try the real floe and see its screen, one command that builds this checkout, presses keys and prints what a user would see after each. Use it after any change to floe's windows, overlays, status bar, sidebar, keys, mouse or layout, to look at a screen or a size before changing it, to reproduce a bug before writing its test, and whenever a claim that "it works" needs evidence from the running program. Only for work on floe itself; the skill called floe is for using it.
---

# Verify floe

Run this from the root of the checkout. It builds floe from it, starts it in a
terminal nobody sees and prints the screen after each step:

```sh
go run ./internal/drive/cmd -size 80x24 ctrl+b % 'echo hi' enter
```

It has settings, sessions and a server of its own, and stops them at the end, so it
cannot reach the floe the user works in. Do not start a trial floe in another way,
and never stop floe by its name.

## Steps

| Step | What it does |
|---|---|
| `ctrl+b`, `enter`, `%` | Presses a key, by the names that `floe send-keys` takes |
| `'echo hi'` | Types any other text |
| `text:enter` | Types the text, also if it names a key |
| `click:10,5` | Clicks a column and row, counted from 0 |
| `resize:60x20` | Changes the size of the terminal |
| `'wait:some text'` | Waits up to 10 seconds for the text, and fails without it |

- `-last` prints only the last screen. Use it once the steps before are known to work.
- `-set 'sidebar off'` adds a line to `floe.conf`, and can be repeated. Animations
  are off unless you set `animations on`.
- `docs/keys.md` has floe's keys.

After each step it waits until floe has printed nothing for 0.2 seconds. Use `wait:`
for anything slower, such as a program that starts. The command line you typed is on
the screen too, so wait for what only its output holds.

## What counts as evidence

- Quote the command and the part of the screen that shows it. Passing unit tests say
  nothing about the running program.
- Look at the whole screen, not only at what you changed: borders that join, text cut
  off, a status bar that still fits.
- Try a small terminal too, such as 60x15, and a large one, such as 200x50.
- For a bug, show it on `main` first, in a worktree of its own, then the same steps
  with the fix.
- What must stay true belongs in a test in `e2e/`. This command only looks.

## What it does not show

- Colors, bold or faint text, and the cursor. Check those in an end-to-end test, with
  helpers such as `bgAt`.
- `shift+enter`, `ctrl+enter` and `super`, which this terminal cannot send.
- Real agents, and other machines. The end-to-end tests have stand-ins for both.
