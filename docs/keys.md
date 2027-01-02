# Keys and mouse

The prefix key is `ctrl+b`, as in tmux
(see [Custom keys](configuration.md#custom-keys) to change it):
press it, let go, then press the key for what you want. All the keys show
until you do. Press `ctrl+b` twice to send `ctrl+b` itself to the program in the window.

## Windows

| Keys | Action |
|---|---|
| `c` | New window, centered, half the size of the space for windows |
| `S` | New window as with `c`, with its shell in a [sandbox](configuration.md#sandboxes) |
| `\|` or `%` | Split the focused window, new window on the right |
| `-` or `"` | Split the focused window, new window below |
| `h` `j` `k` `l` or arrows | Move focus to the window in that direction |
| `H` `J` `K` `L` or shift+arrows | Resize the focused window (repeatable) |
| `=` | Tidy the windows on screen into a layout that fills the screen |
| `z` | Maximize the focused window, or put it back |
| `m` | Minimize the focused window; its program keeps running |
| `M` | Bring back the most recently minimized window |
| `p` | Pin the focused window on top of the others, or unpin it |
| `,` | Name the focused window; an empty name goes back to the program's title |
| `x` | Close the focused window |
| `A` | Enter arrange mode |
| `[` | Enter copy mode |
| `/` | [Search](#search) the window's history |

## Pages

A session starts with one page. Give windows that belong together a page of their
own, and only those of one page are on screen at a time.

| Keys | Action |
|---|---|
| `>` | Go to the next page; after the last comes the first |
| `<` | Go to the previous page |
| `!` | Move the focused window to a new page |
| `}` | Move the focused window to the next page |
| `{` | Move the focused window to the previous page |

- The programs on the other pages keep running, and tidying, moving focus by
  direction and bringing back a minimized window leave them alone.
- Moving a window leaves you where you are. `>` goes after it.
- A page has no name: you know it by its windows, whose numbers are on the
  [status bar](#the-status-bar). It goes away with its last window.
- Going to a window goes to its page, whether by its number, the sidebar,
  `ctrl+b g` or a script.
- Pages are kept with the session when floe stops.

## Sessions

| Keys | Action |
|---|---|
| `s` | List sessions and switch between them |
| `C` | New session |
| `$` | Rename the current session |
| `(` `)` | Previous or next session |
| `d` | Detach: leave everything running and return to your shell |
| `q` | Kill the current session and every program in it |

## Agents

| Keys | Action |
|---|---|
| `a` | [Answer](coding-agents.md) the agents that ask something, one after the other, longest waiting first, on any of your [machines](machines.md) |
| `g` | Go to the agent that most needs you: blocked first, then failed, then done, longest waiting first, on any of your [machines](machines.md). Press again for the next |
| `w` | List every agent in every session of every machine; enter or a click goes to one. In a wide enough terminal it shows more about the one selected, and [answers it](coding-agents.md) with `1` to `9`. `tab` goes to their jobs and the tasks in each, if there are any. There `r` shows the [receipt](jobs.md#the-receipt) of the selected job, and `r` again its tasks: `space` and `b` page through it, `j` `k` or arrows go by a line |
| `e` | Show what your [agents](coding-agents.md) did while you were away, or in the last hour: when each worked, waited for you, finished or failed. `j` `k` or arrows choose, enter or a click goes to one, and `esc` goes back |
| `o` | Zoom out: fill the screen with [every agent](coding-agents.md) on every machine and its subagents. `j` `k` or arrows choose, enter or a click goes there, and `esc` goes back to where you were |

## General

| Keys | Action |
|---|---|
| `r` | List your [other machines](machines.md): open, add, rename or remove one |
| `t` | Pick a theme, with a live preview |
| `b` | Hide or show the sidebar of agents and their subagents in this terminal |
| `i` | Copy the IP address of the machine in front of you, to reach it from another. The list of keys that `ctrl+b` opens shows it |

## Arrange mode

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

## Copy mode

`ctrl+b [` puts a cursor on the focused window's text, to select and copy from
the keyboard, also from the history above the screen. The program runs on, while
the window stays on the text you are reading. The keys are those of vim:

| Keys | Action |
|---|---|
| `h` `j` `k` `l` or arrows | Move the cursor |
| `w` / `b` / `e` | Next word, previous word, end of the word; a blank line counts as a word |
| `0` / `$`, or home / end | Start, end of the line |
| `g` / `G` | Top of the history, bottom of the screen |
| `ctrl+u` / `ctrl+d` | Half a page up, down |
| page up / page down | A page up, down |
| `v` | Select from here; again to stop selecting |
| `V` | Select whole lines |
| `y` or `enter` | Copy what is selected and leave |
| `/` / `?` | [Search](#search) down, up from the cursor |
| `n` / `N` | The next match, the previous one |
| `esc` or `q` | Leave without copying |

- Leaving goes back to the newest output. If you turn to another window instead,
  copy mode ends and the window stays scrolled to where you were.
- After `ctrl+b`, the usual keys work in copy mode too, so `ctrl+b z` gives the
  text the whole screen.
- A click moves the cursor, the wheel scrolls, and dragging copies as it does
  outside copy mode, even if the program uses the mouse. Pasting does nothing.
- What you copy goes to the clipboard of the terminal you are at, also over SSH
  and from [other machines](machines.md).
- floe does not know where a long line was wrapped to fit the window, so copying
  one adds a line break there, as it does with the mouse.
- A full-screen program, such as an editor, has no history, so copy mode covers
  what is on its screen. It ends when such a program starts or stops.

### Search

`ctrl+b /` searches the focused window's history, from the newest output up. It
opens copy mode with the search already started; in copy mode, `/` searches down
and `?` up.

- Matches show as you type, with the current one brighter, and the status bar
  counts them, such as `3 of 12`. `enter` keeps the match and stays in copy mode;
  `esc` goes back to where you were.
- `n` goes on in the direction of the search and `N` the other way. Past the last
  match they go on from the other end.
- With `v` or `V` before a search, the selection extends to the match.
- The text is searched for as you type it, not as a pattern. Upper and lower case
  are the same unless you type a capital.
- Of more than 10,000 matches, the newest 10,000 are kept, and the count says
  `10000+`.
- A match is within one row of the window: text that wraps onto the next row is
  not found across the two. Of a full-screen program, only the screen is searched.

## Mouse

| Do this | To |
|---|---|
| Drag a title bar, in arrange mode or with ctrl held | Move the window |
| Drag an edge or corner, in arrange mode or with ctrl held | Resize the window |
| Drop a window on the left or right edge | Snap it to that half, or a quarter near the top or bottom |
| Click − / □ / × in the focused window's title bar | Minimize / maximize / close the window |
| Click a window's number or name on the status bar | Go to that window, bringing it back if minimized |
| Click beside the numbers of another page on the status bar, or on its dots | Go to that page |
| Click an agent in the sidebar | Focus its window, bringing it back if minimized, in whichever session and on whichever machine it is |
| Click a session's name in the sidebar | Switch to that session |
| Drag a session's name in the sidebar | Move the session up or down the list; `esc` cancels |
| Middle-click a number on the status bar | Close that window |
| Click the session name | Open the session list |
| Click `2 need you` on the status bar | List every agent |
| Click `ctrl+b a answer` on the status bar, or the question before it | Answer the agents that ask something |
| Click an answer or the agent after `Then`, while answering | Pick that answer, or go on to that agent |
| Scroll the wheel | Scroll back through the window's history, or move through what is open under the mouse |
| Drag over text | Select it and copy it to the clipboard |
| Double- / triple-click | Select a word / a line; keep holding and drag for more of them |
| Double-click a title bar, or a number on the status bar | Name that window |
| Double-click a session's name in the sidebar | Rename that session |
| Click a [machine](machines.md) without agents in the sidebar | Go to it, connecting first if need be |
| Click the name of another machine on the status bar | List your machines |
| Click a link or a web address in the focused window | Open it, or copy it if it is a local file or you are on SSH |
| Ctrl+click a link | The same, in any window, even if its program uses the mouse |
| Click or ctrl+click a link in a window of a [sandbox](sandbox.md) | See the whole address first: `y` opens it, any other key does not |

## The status bar

```
 shop    1  2  9 make watch  10 release notes  │  3 4 5 6 7 8  │  11 12
```

- Each page is a group, and the groups keep their order whichever page is on
  screen: its numbers are bright and spaced out, those of the others dim. Here
  windows 1 and 2 are on screen, 9 and 10 are minimized, and there are two more pages.
  The title of each window starts with its number.
- The number of the focused window is in the accent color. That of a window with an
  agent that needs you is amber, and that of one that rang the bell while you
  were not looking is red, whichever page they are on.
- Beside the name of a minimized window, `•` marks a program that is busy printing
  and `!` one that rang the bell. Without the sidebar, the state of its
  [agent](coding-agents.md) is there too.
- In a narrower terminal the other pages become a dot for each window, `•` for one
  that needs you or rang. Then the names get shorter, and last only numbers are
  left, those of minimized windows in italics. Where not even those fit, the
  windows beside the focused one become dots too, and at the end one dot stands
  for them all and one for all other pages. A window that needs you keeps its dot
  amber throughout, and a click on that goes to its page.
- The keys beside a mode, such as arrange mode, make way before the windows do.

## Titles and borders

- A window is titled after the program in it until you name it. The name stays
  through anything the program does, and comes back after a restart.
- A pinned window stays put when you tidy, and floats over a maximized one. It does
  so on its own page only. Its title says `· pinned` after the name.
- Windows that were split, snapped or tidied share the border between them. On
  a border that one window shares with the one below, the title is the lower
  window's to click and drag, and the line beside it resizes the one above.
- Programs can copy to your system clipboard (OSC 52), even over SSH.

## Commands

```sh
floe               # attach to the server, starting it if needed
floe attach work   # attach to the session called work
floe new -s work   # make a session and attach to it
floe --remote box  # show the floe that runs on another machine
floe ls            # list the sessions
floe kill-server   # stop the server and every program in it; layouts are kept, and jobs carry on when floe starts again
floe keys          # list every key binding and the name to change it by
floe profile 5s    # record what floe spends its time on, if it is slow
floe help          # every command; floe COMMAND --help for one
```

`floe kill-server` also ends what runs in the background of a window, or was started there with `nohup`. That
takes up to about four seconds for programs that do not end when told to. Only what has detached itself, as a daemon
does, and what floe may not end, such as a command run with `sudo`, stays.

Those for scripts and agents are in [Scripting](scripting.md).
