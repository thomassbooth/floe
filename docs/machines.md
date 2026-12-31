# Other machines

Press `ctrl+b r` for the list of your machines, and `a` in it to add one. Its
address can be anything `ssh` takes: a host from your ssh config, or
`me@example.com`. `enter` or a click shows the sessions of the floe there. The
windows and programs run there. They are drawn here, so your theme, keys and
other settings, the clipboard, notifications and web links are those of the
machine in front of you. Only which programs count as
[agents](configuration.md#settings) is up to the `floe.conf` there.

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

## floe on the other machine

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
  question says how many there are, if the floe there can tell. If more run by
  the time you say yes, none is stopped, and floe asks again. Windows and
  layouts are kept.
- floe updates only what it put there. For one from Homebrew, a Linux package,
  `install.sh` or `go install`, it shows the command to run there.
- It never goes back to an older release: if floe there is newer, update this one.
  That holds too if someone else updates it while you are being asked: floe looks
  again before it replaces or restarts anything.
- A build that is not a release can go only to a machine with the same system and
  processor.

`floe machine` changes the list from a script, without connecting to anything:

```sh
floe machine add me@example.com --name work
floe machine list          # or --json
floe machine rename work office
floe machine remove office
```

The list is in `~/.config/floe/machines.json`, which you can edit too. If there is
anything in it that floe cannot make sense of, floe says what, leaves the file as it is
and saves no machines until that is put right.

To show just one machine, without a list or saving anything:

```sh
floe --remote workbox               # the session used last
floe --remote workbox attach work   # the session called work
floe --remote workbox new -s work   # a new one
```

That floe does not reconnect: once ssh gives up, after most of a minute, it ends
and says why. Inside a floe window `--remote` is refused; use another terminal.
