# Contributing to floe

Bug reports, ideas and pull requests are all welcome.

## Reporting a bug

[Open an issue](https://github.com/thomassbooth/floe/issues/new/choose) and say
what you did, what you expected and what happened. `floe version` and the name of
your terminal help a lot. So does the end of `~/.local/state/floe/server.log`, but
read it before you paste it, as it can name your directories.

If floe gets an agent's state wrong, say which agent and which version of it. What
its screen showed is what floe went by, so a screenshot is worth a lot.

For a security problem, see [SECURITY.md](SECURITY.md) instead.

## Changing the code

For anything larger than a fix, open an issue first, so that we can agree on it
before you spend time on it.

You need the Go version in [go.mod](go.mod), or any since 1.21, which downloads
that one by itself.

```sh
make build    # build ./floe
make check    # formatting, vet, licenses, unit tests and end-to-end tests
make help     # every target
```

- Run `make check` before you open a pull request. Nothing on GitHub runs the
  tests for you. The end-to-end tests need `vi`, `less`, `git` and `lsof`.
- Start a bug fix with a test that fails because of the bug, if you can as a user
  would see it, in `e2e/`.
- After building, run `./floe kill-server` before you try the new floe. It
  stops every program in floe, so do it from another terminal.
- [ARCHITECTURE.md](ARCHITECTURE.md) says how the code is laid out, and
  [AGENTS.md](AGENTS.md) has the rules it keeps to, for people as much as for
  coding agents.

The title of a pull request becomes its line in the release notes, so write what
changes for the user, such as "Detach with ctrl+b d".

By contributing you agree that your work is under the [MIT license](LICENSE).
