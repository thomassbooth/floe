# Installing and upgrading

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

## After upgrading

The server runs on in the background when you close floe, so after an upgrade
the old one is still there. A server only talks to clients of exactly the same
release, on whatever platform, so the next `floe` has the new release take its
place. Everything in your windows runs on: shells with their variables, editors,
long commands and coding agents, with their screens and history. For a moment
nothing moves, and then you are back where you were.

- Other terminals that show a session are let go of. Run `floe` there again.
- Commands that wait, such as `floe job wait`, end with an error. Run them again.
- [Checks and reviews](jobs.md) that floe runs for a job begin again. Its tasks go on.
- While floe is applying a job or typing a prompt to an agent, it finishes that first, for
  up to 20 seconds.

If the new release cannot take over, the old one goes on, and `server.log` in
[the state directory](configuration.md#files) says why. floe then has to restart it:

- With nothing but idle shells in its windows, it does so at once. Your windows
  and layouts come back, with fresh shells.
- With anything else running, or a session open in another terminal, it lists
  what would stop and asks first. If you say no, everything goes on as it was.
  Of the programs that stop, only Claude Code with floe's hooks installed comes
  back by itself, in [its conversation](coding-agents.md).

Only running `floe`, `floe attach` or `floe new` at a terminal does this, and only
from a later release. Other commands, and a build of your own, tell you to run
`floe kill-server` instead, so that trying one out never stops your programs.
