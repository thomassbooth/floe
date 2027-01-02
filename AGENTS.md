# AGENTS.md

Notes for coding agents working on floe, a terminal multiplexer with
free-floating windows. Read [README.md](README.md) for what it does and
[ARCHITECTURE.md](ARCHITECTURE.md) for how the code is laid out.
`ARCHITECTURE.md` is long: read "The two processes", "The layers" and "Where new
things go", then only the sections on what you change. Find those by their
headings (`grep -n '^## ' ARCHITECTURE.md`), not by reading it through.

## Commands

```sh
make build        # build ./floe (gitignored)
make test         # unit, architecture and end-to-end tests
make test-short   # skip the slower end-to-end tests
make check        # all of it: gofmt, vet, licenses, unit tests with -race, e2e; two minutes on half the cores
make specs        # check the TLA+ models in specs/; needs Java
make bench        # compare speed with origin/main, or BASE=<commit>; a minute
make drive ARGS="ctrl+b %"  # press keys in a trial floe and print its screen; see the skill verify-floe
make help         # every target
```

Nothing on GitHub runs the tests, so run `make check` before calling a change
done, and `CGO_ENABLED=0 GOOS=linux go vet ./...` on a Mac.
After changing `go.mod`, or which libraries floe imports, run `make licenses`.
`install.sh` is the one-line installer the README points to; run
`shellcheck install.sh` after changing it.

## Layout

| Path | What |
|---|---|
| `cmd/floe` | Composition root: `floe` runs the client, `floe server` the server |
| `internal/domain` | Sessions, their pages and windows, layout rules, and the commands and events. Imports only `observed`, for what hooks observed, and `heard` |
| `internal/agent` | Floe's own model of agents: executions, turns, requests and the rules for them. Imports nothing and names no harness. `internal/service` turns it into the domain's `Agent`, which is what shows |
| `internal/observed` | The words for what is observed of an agent: whose it is and what it says happened. All that the hooks, the wire and the domain know of floe's model of agents. Imports only `agent` |
| `internal/lifecycle` | Turns what is observed of agents, late, repeated or missing, into the events of `agent`. Names no harness either: one that works in a way of its own is a new entry in `shapes` in its tests, not a special case. `service` keeps one and shows what comes of it |
| `internal/heard` | The type of what an agent says, such as a report, a message or the name of its window, with the sandbox that it may come from. Nothing gets at it but by a few functions that say to whom it goes. Imports nothing |
| `internal/harness` | The coding agents floe knows by name, which key the tables of what it can do with each |
| `internal/service` | One actor goroutine that owns all state, plus the ports it needs |
| `internal/agentscreen` | Per kind of agent, from text alone: which one a program is, what its screen and title say it is doing, the dialog it shows, which tool call that is about and the keys that answer it. Pure: it gets rows, titles and arguments, and knows no PTY |
| `internal/adapter/ui` | Bubble Tea client: windows, status bar, overlays |
| `internal/adapter/cli` | Floe's commands for scripts and agents: their flags, waiting, output and exit codes |
| `internal/adapter/remote` | Bridges the `ui.Backend` port and the service over a Unix socket. Also serves the gate of each window, by `internal/gate` and never gob, and is the client of one for floe's commands inside a sandbox |
| `internal/adapter/machines` | The other machines the user saved, the connections to them, made again when lost, those that could be added, and what it takes to have floe there |
| `internal/adapter/jobfile` | Reads the YAML file that describes a job, as `docs/jobs.md` says, into a `domain.JobSpec`, and says the line of each mistake. The only package that knows YAML |
| `internal/adapter/sandbox` | Starts programs in sandboxes of fsb: finds it, asks it which project a folder is, builds its command line, also the one that runs a check inside, and knows the runs that are up and the one gate of each. Says, by what fsb reports, whether a folder is the root of a project and a repository of its own, which is all that floe's git for a sandbox goes by. Also the lines of `~/.fsb/options` that let a hand-started fsb reach floe. fsb knows nothing of floe, and only this package knows fsb's options |
| `internal/adapter/check` | Runs the shell commands that tasks and jobs have to pass, or the command it is given for one in a sandbox, without a terminal, and ends them with what they started, except what has detached itself as a daemon does. Keeps what each printed in a file of its own. Knows nothing of jobs |
| `internal/adapter/handover` | Has a newer floe take the place of the running server in the same process: the file with all that it passes on, the question whether the new one can read it, and the exec with the files that stay open. What an older release wrote has to stay readable |
| `internal/adapter/release` | Floe's own releases: which is later, and the binary of one for a platform, downloaded and checked. Knows nothing of ssh |
| `internal/adapter/*` | The rest are adapters to the OS: PTYs and the watcher of what runs in them, files, settings, the socket, opening links, ssh to another machine, the hooks and extensions that agents report by and floe's skill, git worktrees, what changed in them and the checkouts of floe's own that reviewers work in, recording profiles |
| `internal/protocol` | Messages between client and server, gob encoded |
| `internal/observe` | The JSON by which any agent's hook or plugin tells floe what happened, as `docs/observe.md` describes it |
| `internal/gate` | The requests that a program in a sandbox can make of the server and the replies, as lines of JSON with strict limits, as `docs/gate.md` describes them. Whoever writes them is not trusted: it never panics or takes much memory, and refuses all that it does not know. Imports nothing |
| `internal/stage` | The steps from output to screen that `floe profile` times |
| `internal/input`, `script`, `theme`, `queue` | Pure helpers: keys, the words of floe's commands for scripts, the keys of `floe send-keys` and window targets, colors, a queue |
| `internal/process`, `atomicfile` | What several adapters need of the system: which processes run and when they end, safe file writes |
| `internal/archtest` | Fails the tests if an import breaks the layering, by the rules in `rules_test.go`, and writes the diagram of the layers |
| `internal/licenses` | The tool behind `make licenses`. Not part of floe |
| `internal/drive` | Runs a real floe in a terminal nobody sees, apart from the user's own, and reads its screen. The end-to-end tests stand on it. Not part of floe |
| `internal/drive/cmd` | The command behind `make drive`: does the steps it is given and prints the screen after each |
| `e2e` | Runs the real binary in a pseudo-terminal and checks the screen |
| `specs` | TLA+ models of what several processes do in any order: going to another machine, and starting and ending the server. The `.md` beside each says which code it stands for and how to run it. Change them with that code |
| `scripts` | `changelog.sh` writes `CHANGELOG.md` for releases, `bench.sh` is `make bench`, `specs.sh` is `make specs` |

## Rules that the code relies on

- **Layering.** Imports only go down the layers in `ARCHITECTURE.md`, in tests
  too. Every package needs a rule in `internal/archtest/rules_test.go`: its
  layer, and each package and library that it may import. An import within a
  layer needs a reason there. When the check fails, first ask whether the code
  is in the right place: a port in the lower layer is often the answer, and a
  new entry only then. Run `make diagram` after changing the rules.
- **Adapters live in `internal/adapter`.** Whatever drives the service
  (the UI, the commands, the socket bridge) or is driven by it (PTYs, files, the desktop)
  goes there; what is in the lower layers stays directly under `internal`.
- **The actor owns the state.** `Service.Run` is the only goroutine that
  touches service state. Other goroutines send it requests or signals; they
  never reach into it. It must also never wait: anything that can block on
  a program, a client or the disk goes through a queue to a goroutine of its
  own, or one stuck program freezes every window.
  `TestAWindowThatStopsReadingDoesNotFreezeTheOthers` checks this.
- **What an agent says is `heard.Heard`.** It may come from a sandbox, and no agent outside may
  be typed or told it. Mark it where it comes in, with the pane's `source`, and let it out by the function that
  names who gets it: `Within` or `Or` for an agent, `ForUser` only for the user. fmt takes one without an error, and
  then prints no word of it.
- **Ports, not implementations.** The service talks to the outside through
  interfaces in `internal/service/ports.go`, and the UI through
  `ui.Backend`. Keep new OS or process concerns behind a port.
- **New commands and events cross the wire.** Anything that goes between
  client and server must be registered in `internal/protocol/register.go`.
- **Client and server must match.** A server refuses a client from a
  different build: another release, or for one built here, any other binary.
  After rebuilding, run `floe kill-server` before trying the new binary by
  hand. `make drive` needs none of that: its floe is apart from yours.

## Performance

- After changing how output is read, sent or drawn, run `make bench` with
  nothing else busy and put its table in the pull request.
- When something is slow, run `floe profile 5s` while it is.

## Testing

- Bug fixes start with a test that reproduces the bug the way a user would
  see it, usually an end-to-end test in `e2e/`. Then fix it.
- Give a rule one end-to-end test at most, which shows that the parts work
  together, and cover its variations in `domain`, `service` or `ui`. A bug fix
  still starts with a test as the user sees it, as above.
- End-to-end tests build the binary once in `TestMain` and give each test
  its own `XDG_CONFIG_HOME`, `XDG_STATE_HOME` and `FLOE_RUNTIME_DIR`, so they
  never touch your real settings, sessions or server. Use `launch` or
  `launchWith` in `e2e/e2e_test.go`, which use `internal/drive`, rather than starting floe another way.
  They stop the test's server afterwards, and fail the test if it will not.
  That binary has the tag `hastyretry`, by which floe waits a sixtieth of the time
  before it tries a task again, and `slowmotion`, by which windows glide ten times
  as long.
- The test of hooks that git's config names needs a git of 2.54 or later: the one on the `PATH`, or else the one that
  `FLOE_TEST_GIT` names. Without either it is skipped, and says so.
- Tests that start a sandbox need an `fsb` that is built, named by `FLOE_TEST_FSB`, and are skipped without it.
  They never use the one on the `PATH`, which is the user's own: `launchBoxed` in `e2e/sandboxwindow_test.go`.
- Start each end-to-end test with `t.Parallel()`, or the suite takes minutes
  longer. Leave it out only of one that measures a delay or watches an
  animation: Go runs those by themselves, before the rest, and `make check`
  starts the unit tests only once they are over.
- Unit tests of `hooks`, `service`, `ui`, `terminal` and `lifecycle` start with
  `t.Parallel()` too, unless they set the environment or count what the whole
  process does, such as its goroutines or what it logs.
- Do not write a script as an executable of its own in a test. macOS scans
  each new one when it first runs, one at a time for the whole machine, which
  once took half of all the time the tests ran. Use `writeProgram` in
  end-to-end tests and `writeScript` in those of `hooks`, which make each a
  link to one launcher.
- A test that draws or waits by the clock sets its own, as `newSearcher` does:
  on a busy machine the real one runs ahead of the test.
- `property_*_test.go` hold floe to rules over many inputs, and `orders_*_test.go` to
  rules over events in any order. A new command, event, mishap or saved field goes
  into the steps or inputs of those that cover its code, or they stay green without
  trying it. Leave a case out only for a bug that is still there, and name it.
- After changing code that a model in `specs/` stands for, change the model and its
  `.md` too and run `make specs`. The first line of each `.cfg` says what to expect.
- Service tests use the fake host in `internal/service/harness_test.go`.
- Wait for what should appear on screen (`waitFor` and friends); do not
  sleep for a fixed time. A flaky test is a bug, so fix it rather than
  retrying.
- Keep both platforms working: PTY, process and socket code has
  `_darwin.go` and `_linux.go` variants.

## Style

- Match the surrounding code. Comments are full sentences in plain English
  and explain why or what something is for, not how.
- Comment sparingly: every comment is read again each time someone opens
  the file, people and agents alike. Write one only when it says something
  the name, signature and code do not, such as an invariant, a reason, a
  trap or a reference. Never restate the name or narrate the code.
- Doc comments on exported identifiers, one or two sentences. Unexported
  identifiers get one only when the reason they exist is not obvious.
- Long background, such as where detection rules came from, belongs in
  `ARCHITECTURE.md` or the commit message, not in the code.
- In prose, docs and commit messages, use a plain dash `-`, never an em dash.
- Keep `docs/` and `ARCHITECTURE.md` in step with behavior: new keys go in the
  tables of `docs/keys.md`, new packages in the layout table above and in the
  rules of `internal/archtest`, which `make diagram` draws.

## Commits and releases

- Subject: one imperative sentence about what changes for the user, such as
  "Detach with ctrl+b d" or "Let a failed release be re-run". No prefixes
  like `feat:`, no trailing period.
- Body, when needed: plain prose on what the user sees now and why.
- Do not add an agent as co-author.
- Merge pull requests by squashing, so each one lands on main as a single
  commit whose subject is the pull request's title.
- A pull request's title is its line in the release notes and the
  changelog, so write it like a commit subject. Label a fix `bug` to list
  it under Fixes, and a change users never see (a refactor, tests, tooling)
  `internal` to leave it out.
- Releases are made by pushing a `v*` tag. That publishes
  whatever is tagged, untested, so run `make check` first. GoReleaser builds
  the archives, publishes the GitHub release with GitHub's notes and updates
  the Homebrew tap. Then the Changelog workflow regenerates `CHANGELOG.md` from every release's notes and commits it to
  main. Never edit `CHANGELOG.md`; to fix an entry, edit the release's notes
  on GitHub and run the Changelog workflow from the Actions tab. Try a
  release locally with `make snapshot`.
