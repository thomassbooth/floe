# Architecture

floe is two processes. The **server** runs in the background and owns every
session, window and program. The **client** is what you run in a terminal: it
draws what the server sends and passes on your keys and mouse. Closing the
terminal only ends the client, so programs keep running.

## The two processes

```mermaid
flowchart LR
    you(["You: keys and mouse"])

    subgraph client["floe - client process, one per terminal"]
        direction TB
        ui["<b>ui</b><br/>Bubble Tea: draws windows,<br/>status bar, overlays"]
        input["<b>input</b><br/>prefix key, arrange and<br/>copy mode,<br/>your own keys"]
        theme["<b>theme</b><br/>colors"]
        settings[("<b>settings</b><br/>settings.json,<br/>floe.conf, keybinds.conf")]
        opener["<b>opener</b><br/>opens links<br/>on the desktop"]
        rclient["<b>remote.Client</b><br/>stands in for the service"]
        ui --> input
        ui --> theme
        ui -- "ConfigSource port:<br/>reread on change" --> settings
        ui -- "OpenLink option" --> opener
        ui -- "ui.Backend port" --> rclient
    end

    subgraph server["floe server - background process, outlives the terminal"]
        direction TB
        rserver["<b>remote.Server</b><br/>one service client per connection"]
        service["<b>service</b><br/>actor: applies commands,<br/>publishes events"]
        domain["<b>domain</b><br/>sessions, pages, windows,<br/>layout rules"]
        terminal["<b>terminal</b><br/>shells, programs, PTYs,<br/>screens, agents"]
        store[("<b>store</b><br/>sessions.json, jobs.json")]
        process["<b>process</b><br/>when agents' processes end"]
        worktree["<b>worktree</b><br/>what git says that<br/>tasks changed"]
        rserver --> service
        service --> domain
        service -- "PaneHost port" --> terminal
        service -- "SessionStore port" --> store
        service -- "ProcessWatcher port" --> process
        service -- "Worktrees port" --> worktree
    end

    you --> ui
    rclient <==>|"Unix socket<br/>messages encoded by <b>protocol</b>"| rserver
    socket["<b>socket</b><br/>where it lives,<br/>lock file"] -.- rserver
```

The server can be on another machine, and one client can have connections to
several: see [Other machines](#other-machines).

## The layers

Every package is in one layer, and imports only go down, to a layer below. So the
model knows nothing of the service, the service nothing of the adapters that it
reaches through its ports, and only `cmd/floe` knows them all. An import that goes
sideways, within a layer, needs a reason.

`internal/archtest` fails the tests if an import breaks this, on any platform and in
tests too. Its rules list what each package may import, down to the libraries, and
no rule can allow an import that goes up. Only adapters and what is above them use
files, processes and the network, but for `atomicfile`. What is only for working on
floe, such as `drive` and `e2e`, is in no layer, and nothing in floe may import it.

<!-- Written by make diagram from internal/archtest/rules_test.go. Do not edit. -->

```mermaid
flowchart TB
    subgraph l5["Root"]
        p_floe["<b>cmd/floe</b><br/>builds and connects everything"]
    end
    subgraph l4["Adapters"]
        p_check["<b>check</b><br/>the checks of tasks and jobs"]
        p_cli["<b>cli</b><br/>commands for scripts and agents"]
        p_handover["<b>handover</b><br/>a newer floe in the server's place"]
        p_hooks["<b>hooks</b><br/>what agents report by"]
        p_jobfile["<b>jobfile</b><br/>jobs written as YAML"]
        p_machines["<b>machines</b><br/>saved machines and connections to them"]
        p_opener["<b>opener</b><br/>links on the desktop"]
        p_process["<b>process</b><br/>which processes run, and when they end"]
        p_profile["<b>profile</b><br/>recording profiles"]
        p_release["<b>release</b><br/>downloads of floe"]
        p_remote["<b>remote</b><br/>client and server over a connection"]
        p_sandbox["<b>sandbox</b><br/>fsb, and the runs of sandboxes"]
        p_settings["<b>settings</b><br/>the user's files"]
        p_socket["<b>socket</b><br/>where the server listens"]
        p_ssh["<b>ssh</b><br/>connections to other machines"]
        p_store["<b>store</b><br/>saved sessions and jobs"]
        p_terminal["<b>terminal</b><br/>PTYs and screens"]
        p_ui["<b>ui</b><br/>windows, status bar, overlays"]
        p_worktree["<b>worktree</b><br/>git worktrees, and what changed in them"]
    end
    subgraph l3["Service"]
        p_service["<b>service</b><br/>the actor and its ports"]
    end
    subgraph l2["Translators"]
        p_agentscreen["<b>agentscreen</b><br/>reading each agent's window, and answering it"]
        p_gate["<b>gate</b><br/>messages between a sandbox and the server"]
        p_input["<b>input</b><br/>keys"]
        p_observe["<b>observe</b><br/>events told in floe's own words"]
        p_protocol["<b>protocol</b><br/>messages between client and server"]
        p_script["<b>script</b><br/>the words of commands for scripts"]
    end
    subgraph l1["Model"]
        p_agent["<b>agent</b><br/>what agents are"]
        p_domain["<b>domain</b><br/>sessions, pages, windows, jobs, commands, events"]
        p_heard["<b>heard</b><br/>what an agent says, and the sandbox it may come from"]
        p_lifecycle["<b>lifecycle</b><br/>what comes of what is seen"]
        p_observed["<b>observed</b><br/>the words for what is seen of agents"]
    end
    subgraph l0["Base"]
        p_atomicfile["<b>atomicfile</b><br/>safe file writes"]
        p_harness["<b>harness</b><br/>which agents floe knows"]
        p_queue["<b>queue</b>"]
        p_stage["<b>stage</b><br/>the steps that profiles time"]
        p_theme["<b>theme</b><br/>colors"]
    end
    p_floe --> p_check & p_cli & p_handover & p_machines & p_opener & p_process & p_profile & p_release & p_remote & p_sandbox & p_settings & p_socket & p_ssh & p_store & p_terminal & p_ui & p_worktree & p_domain & p_queue & p_service & p_stage
    p_check --> p_domain & p_heard & p_observed & p_queue
    p_check -.-> p_process
    p_cli --> p_agent & p_domain & p_harness & p_heard & p_input & p_observe & p_observed & p_script & p_stage
    p_cli -.-> p_hooks & p_jobfile & p_process & p_worktree
    p_handover --> p_domain & p_heard
    p_handover -.-> p_store
    p_hooks --> p_agent & p_atomicfile & p_domain & p_harness & p_observed
    p_jobfile --> p_domain
    p_machines --> p_atomicfile & p_domain
    p_machines -.-> p_release & p_remote & p_settings & p_ssh
    p_process --> p_observed & p_queue
    p_profile --> p_stage
    p_remote --> p_agent & p_domain & p_gate & p_heard & p_observed & p_protocol & p_queue & p_stage
    p_remote -.-> p_socket
    p_sandbox --> p_domain
    p_settings --> p_atomicfile & p_input & p_theme
    p_store --> p_atomicfile & p_domain & p_heard
    p_terminal --> p_agentscreen & p_domain & p_harness & p_observed & p_queue & p_stage
    p_terminal -.-> p_process
    p_ui --> p_domain & p_heard & p_input & p_stage & p_theme
    p_worktree --> p_domain & p_queue
    p_service --> p_agent & p_agentscreen & p_domain & p_gate & p_heard & p_lifecycle & p_observed & p_queue & p_script & p_stage
    p_agentscreen --> p_domain & p_harness
    p_input --> p_domain
    p_observe --> p_agent & p_domain & p_observed
    p_protocol --> p_domain & p_observed & p_stage
    p_script --> p_domain
    p_script -.-> p_input
    p_domain -.-> p_heard & p_observed
    p_lifecycle -.-> p_agent & p_observed
    p_observed -.-> p_agent
```

| Layer | Packages | Job |
|---|---|---|
| Root | `cmd/floe` | Builds everything and connects it: `floe` runs the client, `floe server` the server |
| Adapters | `adapter/check`, `adapter/cli`, `adapter/handover`, `adapter/hooks`, `adapter/jobfile`, `adapter/machines`, `adapter/opener`, `adapter/process`, `adapter/profile`, `adapter/release`, `adapter/remote`, `adapter/sandbox`, `adapter/settings`, `adapter/socket`, `adapter/ssh`, `adapter/store`, `adapter/terminal`, `adapter/ui`, `adapter/worktree` | Drive the service, or do for it what takes the system: the terminal UI, the commands, PTYs, files, sockets, other machines and git |
| Service | `service` | Runs the model: one actor goroutine, and the ports through which it reaches the outside |
| Translators | `agentscreen`, `gate`, `input`, `observe`, `protocol`, `script` | Turn what comes from outside into the words of the model and back: keys, scripts, messages, hooks and the screens of agents |
| Model | `agent`, `domain`, `heard`, `lifecycle`, `observed` | What sessions, windows, jobs and agents are, and the rules for them |
| Base | `atomicfile`, `harness`, `queue`, `stage`, `theme` | Building blocks that know nothing of what floe is |

The dashed arrows go sideways, within a layer:

| Package | Imports | Why |
|---|---|---|
| `adapter/check` | `adapter/process` | ending a check ends what it started |
| `adapter/cli` | `adapter/hooks` | floe agent installs and reads hooks |
| `adapter/cli` | `adapter/jobfile` | floe job reads the files of jobs |
| `adapter/cli` | `adapter/process` | a hook is told apart by the processes above it |
| `adapter/cli` | `adapter/worktree` | floe job makes the worktrees of its tasks |
| `adapter/handover` | `adapter/store` | sessions and jobs are handed over in the format they are saved in |
| `adapter/machines` | `adapter/release` | it brings floe to a machine that lacks it |
| `adapter/machines` | `adapter/remote` | a connection to a machine is one to the floe there |
| `adapter/machines` | `adapter/settings` | saved machines are kept and watched as settings are |
| `adapter/machines` | `adapter/ssh` | machines are reached over ssh |
| `adapter/remote` | `adapter/socket` | who connected to a gate is asked of its socket |
| `adapter/terminal` | `adapter/process` | a pane tells which programs run in it |
| `script` | `input` | scripts name keys as the settings do |
| `domain` | `heard` | what agents say is kept with the sandbox it may come from |
| `domain` | `observed` | a command brings what a hook saw |
| `lifecycle` | `agent` | it turns what is seen into the events of agents |
| `lifecycle` | `observed` | it takes in what is seen |
| `observed` | `agent` | what is seen is said in terms of what agents are |

<!-- End of what make diagram writes. -->

## Trying floe

`internal/drive` runs a real floe in a pseudo-terminal, reads its screen through a
terminal emulator and stops its server. It gives floe settings, sessions and a
socket of its own and drops the `FLOE` variables, which would lead to the user's
server. The end-to-end tests wrap it in helpers that fail a test, so there is one
way to start a floe under trial. The command in `internal/drive/cmd` uses it too:
agents that work on floe see a screen with it without writing a test. Floe imports
neither.

## The licenses of libraries

Releases hold `THIRD_PARTY_LICENSES`, with the license texts and notices of Go and
of each module in the binary. `internal/licenses`, a tool of its own that floe does
not import, writes it. It asks `go list` what `cmd/floe` is built from on each
platform in `.goreleaser.yaml`, so modules that only tests need stay out.

A license counts as known only if its terms, without title and copyright lines, are
exactly those of one in `internal/licenses/texts`: a clause added to an MIT license
makes it another license. Go's version is the one in `go.mod`, which releases are
built with. Its text is kept in the repository, as a newer Go on someone's machine
could have another, and is compared with Go's own where that version runs.

## Profiling

`floe profile` asks the server for a recording (`RecordRequest`), and the server
asks every client that offered one with `CanRecord`, so that all cover the same
moment. This stays in `adapter/remote`: the service knows nothing of it. Each
process writes its own CPU profile and execution trace (`adapter/profile`).

`stage` names the steps that output goes through on its way to the screen. They
are timed by the clock rather than by CPU, as lag is often time spent waiting,
which a CPU profile does not show. Unless something records, a step costs one
atomic load. To time another, add a `Stage` and call `Begin` and `End` around it,
in one goroutine.

## A key press, end to end

```mermaid
sequenceDiagram
    autonumber
    actor You
    participant UI as ui
    participant RC as remote.Client
    participant RS as remote.Server
    participant S as service
    participant T as terminal (shell)

    You->>UI: press "ls" + Enter
    UI->>RC: Apply(SendKey)
    RC->>RS: protocol.Apply, as bytes
    RS->>S: Apply(SendKey)
    S->>T: SendKey
    T-->>S: screen changed
    S-->>RS: Changed signal
    RS->>S: View(pane)
    RS-->>RC: protocol.ScreenUpdate, only the cells that changed
    RC-->>UI: Changed()
    UI->>RC: Grid(pane)
    RC-->>UI: grid, from its own copy
    RC->>RS: protocol.Seen
    UI-->>You: redraw
```

The first time the UI needs a pane's screen, `remote.Client` asks for it with a
`GridRequest` and keeps it. From then on the server sends what changes in it
unasked (`internal/adapter/remote/screens.go`), so drawing never waits for the
connection, however far away the server is. Only scrolling does, as the history
stays with the server.

A pane's lines are numbered for good, from 0 for the first that left its screen.
`Grid(pane, top)` asks for a screenful from a line on, or with `domain.Live` for
the screen itself, so a scrolled view stays on its text whatever the program
prints, also once the history is full: the emulator says only how long that is,
so `internal/adapter/terminal/history.go` counts the lines.

A pane's whole state can be written down and a new pane made from it that goes on
as the old one would have (`save.go`, `restore.go` and the format in `saved.go`), for
[an upgrade](#upgrading-the-server). The emulator hides much of its state, and
floe gets at it in three ways: cells and the cursor's place are read, pens, saved
cursors, scroll regions, tabs and whether the next character wraps are found by
writing to the screen and looking at what that did, and modes and character sets,
which cannot be found that way, are followed all along (`hidden.go`). The second
spoils the pane, so saving is the last thing done with one. The repeater keeps a
sequence or character that is half sent from the emulator until the rest comes, so
that it can be written down and none of it is carried out twice.

`Text(pane, from, to)` copies text out of the history and `Search(pane, query)`
finds some in it, which can take a while. So both answer on a channel, the UI goes
on meanwhile, and the server reads the lines off the actor and lets go of the pane
every millisecond, as typing waits for that. A client's next search ends the one
before it, since what is typed can change before it is done, and of more than
`domain.MaxMatches` only the newest are sent.

An update is a `protocol.Patch`: how far the screen moved up, then the cells that
differ, along with the pane's `PaneState`. It is made from the pane as it is when
it is sent and what the client was sent last, so one update covers any number of
changes. The client says `Seen` when it draws one. While some are unseen, more go
out at most 60 times a second, and none once 8 are. So a program that prints
without pause costs a slow client or link no more than it can use, and a window no
one looks at soon costs nothing. Shown again, such a window catches up in one
update.

Events are kept for a client that is slow to read them in the same spirit. One
that carries a whole state, which is a session's layout (`LayoutChanged`), the
sessions (`SessionsChanged`) or the agents (`AgentsChanged`), replaces the older
one still waiting (`domain.Supersedes`), so a terminal behind a closed lid is
kept its newest of each and not every one it missed. The rest each say
something of their own and wait in order.

## The pages of a session

A session (`domain.Session`) has its windows on pages, of which one is on screen. A
page is no more than the number that its windows have in `Window.Page`. So one that
loses its last window is gone, an empty one cannot be, and
`Session.settle` then shows the page of the window that had focus before. Pages
are in the order of their numbers, and a number is not used twice while floe runs.
Only the JSON for scripts has it: to users a page is the windows on it, so commands name one
by a window, as new, or as so many along (`domain.ToPage`).

- What is drawn, tidied, cycled through and brought back is of the current page.
  There is one list of all windows by when they last had focus, and the focused window
  is the latest one that the page shows. So each page remembers its own.
- `Session.Focus` goes to the page of its window. Everything that leads to a window
  ends there: its number, the sidebar, a script.
- A window moved to another page stays minimized, maximized or pinned. Pinned means
  above the others of its page, and not on every page, as each window is on just one.
- A job's page is kept in the session (`Session.jobPages`), and forgotten with the page. The
  windows of a job's tasks and reviewers open there (`Session.PageOfJob`), or on a new page
  if it has none. `Session.TileWith` makes room for each, also while nobody looks.
- A `Snapshot` has the windows of all pages, and `Snapshot.Shows` says which are on
  screen. The programs on the others run on, at the size of their windows.
- The status bar (`ui/pagebar.go`) is laid out at the first of `barSteps` that fits
  beside what is on its right, so it says less instead of being cut off. A
  click on another page is a `CyclePage` by as many as it is along.
- `sessions.json` has the page of each window and the current one. A file from before
  there were pages has neither, and opens as one page.

## Which client and server may talk

Domain types cross the wire as they are and change without a new
`protocol.Version`, so a server refuses a client built from different code.
`buildID` (`cmd/floe/build.go`) names a published release, or a version that
`go install` downloaded, by the version that Go records of its source. That is
the same on every platform, so a client on a Mac can talk to a server on Linux.

Any other build is named by a hash of its binary, and only talks to that same
binary, even if Go recorded a commit for it. In a git worktree inside another
checkout that ignores it, such as `.claude/worktrees`, Go records the commit of
the outer checkout and misses any changes. To try a commit on two platforms, use
`go install github.com/thomassbooth/floe/cmd/floe@<commit>` for each.

## What a sandbox can ask

What `protocol` carries is not for a program that is not trusted. Its messages are in gob,
which Go says is not hardened against hostile input, and the commands in them can do all that
the user can. A program in a sandbox has a socket of its own instead, a gate for each window.
`gate` is the protocol for that, and [docs/gate.md](docs/gate.md) describes it.

- **Nothing in it is a domain type.** It imports nothing of floe's, so a new command or field
  is out of reach until someone adds it there and the server turns it into a command.
- **No request says who makes it.** There is no field for the sender's window, process or
  environment, and one that is not known is refused. A question to another agent goes without the words
  that say who asks, which the server adds.
- **A line is measured before it is decoded.** `shape` walks it once, without taking memory, and
  refuses too many bytes, brackets or values. The count of values is what bounds the decoder, as
  `{}` is two bytes and can stand for a struct of hundreds. Each field has a limit
  after that, in `check`.
- **Whether it is allowed is not decided there.** That a request is well formed says nothing of whether
  the window is the sender's to type into. `service/confined.go` decides that, on the actor, as
  it carries the request out, so that nothing can change in between.
- **Tasks and jobs come as text.** The replies have only what a command has to decide on, and
  the rest as floe prints it, so that `domain.Job` can change without a new version.

The way of a request:

- **The socket** (`adapter/socket`). The gates are in a folder that holds nothing else, each with a
  random name that is never used again, so that a sandbox which is let in to one learns of no other. The path
  that programs are given has its links followed, as sandboxes go by the real one.
- **The connection** (`adapter/remote/gates.go`, `gate_conn.go`). It holds to the limits, and
  a panic ends that connection alone.
- **Who it is.** The gate says which run of a sandbox, and within it the pane is worked out as below. The process is what the system says of the other end of the
  socket, and `cli.SpeakerOf` finds the agent among those above it, but never looks past the server.
- **What it may do** (`service.Confined`). A window is *born* in a sandbox if floe started its program in one.
  Any other that speaks by its gate is a *guest*: a sandbox started by hand, with the user's shell below it, in
  which nothing from a sandbox is ever typed. Windows opened from one another are a *group*, which is what a
  sandbox sees. The folder that one says it works in is not looked into, it is told no git branch, as that is read
  from files that it can make lead anywhere, and a task that it gives has no folder. What it says of an agent is
  kept apart from agents that are not in the same sandbox, whatever process or conversation it names
  (`observed.Origin.Sandbox`), and in a guest's window it is told of no agent but those in the sandbox. An
  answer to a question from a sandbox is not left to a leader outside, and no conversation from a sandbox is
  resumed outside of it after a restart (`persistence.go`).
- **What is not known to be inside is outside.** A job counts as a sandbox's own only if floe opened the windows of
  its leader and of all its agents there. `Party.Left` still says so once one has closed, and nothing does after a restart.
- **What an agent says has a type of its own.** Reports, messages, questions, names of windows, descriptions,
  what a check printed and the folder that an agent is in are `heard.Heard`: the value with the sandbox that it may
  come from. Its fields are hidden from every package, the domain too, so code that takes one for a string does not
  compile. There are four ways out, and each says to whom it goes: `Within` gives it back to the
  same sandbox, `Or` puts a neutral reference in its place for everyone else, `ForUser` takes out what a
  terminal could act on, for the user's screen and commands, and `ForFile` is for floe's own files, which
  keep the sandbox too. fmt and JSON take anything, so what they get of it says only that it is from a sandbox. After a
  restart nobody is in the same sandbox any more. So what floe types of a task into an agent outside
  has the number of a window for a name that is from a sandbox, and says that there is a report from one without
  quoting it, and so do receipts. Any other window goes by its name, and one that was in a
  sandbox does again once it is titled or named from outside. A title
  that a program left behind comes with `PaneNotice.Left`, as it may be the sandbox's (`confinedService.titles`).
  `service` marks what it puts in the domain by `confinedService.source`, but a report or a description that came by
  floe's own socket is from outside, whatever else speaks in that window. `agent`, `lifecycle` and
  `observed` have plain strings, as they only keep apart what each sandbox says.
- **What an agent outside asks for** leaves that out as well (`cli/outsider.go` and `outsider_jobs.go`). That is done by the
  commands, as the server cannot tell an agent from the user who types them: whoever has an agent among the processes above it is
  one. `floe agent read` prints a screen all the same, and warns. So this keeps text out of an agent's way, and is no lock.
- **What the user clicks** in a window with a sandbox is shown before it is followed (`ui/linkquestion.go`), and the outer terminal
  is not given such a link, as it would open it without asking.
- **How much there is of it.** The actor goes through a window's agents at each thing that they say, so the limits on
  requests do not do alone: one in a sandbox could make up agents until every window waits. `Lifecycle.Bound` has only
  so many agents, calls and questions go on at once in a sandbox, `Lifecycle.Trim` forgets those that ended first, and long texts are cut.
  The windows of a sandbox share what there can be (`confinedService.beside`), as they all add to what one observation
  costs. That cost grows little with the agents of other windows, as the live ones are kept by window and by team.
  A call or a question that is long is left out instead (`heldWhole`), as half of it could pass for another. There is
  a limit on the keys of a request, as the actor types them all at once, and on the prompts and tasks that are open, as
  it goes through those each time too. What takes long to work out, such as whether a call is what a dialog asks or where a prompt is in a text, is kept. None of
  these limits holds for an agent outside. Of the observations that make no sense the log gets a few lines a minute for
  each window (`lifeService.log`), as it is cut only when a server starts.
- **Starting programs** is behind the port `service.Sandbox`, which says whether a program can be started in the
  sandbox of a group. Without one, windows cannot be opened from inside. See [Windows in a sandbox](#windows-in-a-sandbox).
- **Jobs.** A job is all inside one sandbox or all outside, and `domain.Jobs.InSandbox` is the one place that
  decides which: the file's `sandbox: true`, being applied from inside, or the user's setting. It refuses what
  would take a job out or put one in, and `Jobs` keeps the names of all that ever were in one, which the store
  saves beside the jobs and a handover passes on, as what ran inside can have written the file that a name is
  applied from. `Job.Sandbox` and `Task.Sandbox` are what is kept, never read back from a file, and `Task.Inside`
  marks a task that was given from inside, which has a limit of its own (`maxInsideTasks`).
  For such a job the server does what the client does for one outside (`service/apply_sandbox.go`): it finds
  the real folder and the root of its project (`Sandbox.Folder`), runs the checks before the work in the sandbox,
  has `worktree.Git` make the worktrees from that root with hooks off (`TreeMake`, and `TreeUnmake` if the job
  does not begin), asks how each agent starts (`Sandbox.Inside`, with `Program.Own` for a run of its own in a
  worktree), opens the windows, and lets the job be there only once it knows the sandbox of each window and all
  are in one (`jobService.together`). Each step comes back to the actor, which never waits for one.
  A check is marked `domain.Check.Sandbox` by the domain, for a job in a sandbox and for any task that a sandbox
  gave or whose agent is in one. `checkService` then asks `Sandbox.Check` for the command that runs it through
  fsb, off the actor, and passes that on as `Check.Args`: `adapter/check` runs those in place of its own shell, knows
  nothing of jobs or fsb, and never runs a check that is marked without them. The adapter refuses a folder that is
  not below the root that fsb finds for it, by the names alone, so that one swapped for a link leads nowhere.
  What the gate's requests about jobs answer is put into words by the port `service.JobWords`, which
  `cli.Words` implements, so that the commands print the same inside and the service knows no formats.

`remote.GateClient` is the other end: a `cli.Server` that puts floe's commands in the words of the gate. So
the commands are the same inside, and `App.Run` refuses those that a sandbox has no use for before they
could, say, start a second server in there. Each side has its own half of the translation, as neither takes the
other's word for what it means, and `adapter/remote/property_gatewords_test.go` holds the two together.

A gate begins with the program of its window (`Options.PaneOpens` of `terminal.Host`) and ends with it, unless it
is the gate of a run, which ends with the run's last window.

### Windows in a sandbox

A window is started in a sandbox by `--sandbox`, by `ctrl+b` `S`, by the setting `sandbox`
(`domain.Sandboxing.Wanted`), or because it is opened from inside one. The service only marks the program
(`domain.Program.Sandbox`, and `Join` with the group for one opened from inside) and the window
(`Window.Sandbox`, which is saved). It asks the port `Sandbox` no more than whether there is an fsb (`Ready`, which
never waits) and whether a folder is of the caller's project (`Inside`), off the actor.

- **The command line** is made where the pane starts, by `Options.Sandbox` of `terminal.Host`, which `cmd/floe`
  gives `sandbox.Runs.Start`. It is always `fsb --own-terminal ... -- PROGRAM`, run as the first program of the
  pane's terminal and never by a shell: `--name`, `--socket` with the gate, `--env` for the variables that floe
  sets, and `--read` for floe's own binary, a file with its links followed and never a folder, as a folder of
  floe's could have a socket in it. The program gets no `FLOE`, so the server's own socket has no name inside.
  The command of an agent first gets what it needs in there (`sandbox.Options.Fit`, which is `Harness.Inside` of
  `hooks`). That runs nothing, as the caller can be in a sandbox: what has to be asked of the program is asked inside.
  If fsb is missing or lacks an option, `Start` fails with what to install, and the host starts nothing:
  `TestAProgramForASandboxDoesNotStartWithoutOne`.
- **A run** (`sandbox.run`) is one sandbox with the windows in it. The folder says which: fsb is asked with
  `--dry-run` for the home and the root of the folder's project, and a window in a project whose run is up joins
  it with `--join`, once the run's socket is there. The worktrees of a repository have one home and a root each,
  and fsb lets nothing join from another root, so each has a run of its own. A run's sockets are fixed when it starts, so it has one gate, that of
  the window that began it, and the pane of that window is the run's *group*. `Runs` tells the service of a pane's
  run (`Service.Sandboxed`) before fsb starts, so that it is known before anything inside can ask.
  The pane keeps the root of the run's project, and that is its folder for a restart (`Host.WorkingDir`): never
  what a program in it printed or changed to, as the sandbox started there would let it write there. A window
  split off it starts where its program is only if that is inside the root, with links followed.
- **A window that can get no sandbox** still opens, unless it was asked for from inside one: floe is never without
  a window. The host starts `floe unboxed` in place of the program (`terminal.Options.Unboxed`), which says why and
  reads nothing, and tells the service (`NoticeNoSandbox`), which marks the window `SandboxWithout`. While the pane
  waits, the host passes no input on to its terminal. Only enter in a `domain.SendKey`, which is a key that the user
  pressed and never one that a command types, has the service call `PaneHost.StartShell`: the host then signals the
  program, which throws away what the terminal still holds and becomes the user's shell. That is saved like a sandboxed window, so a sandbox is tried again at the next
  start. Other windows are refused at once while fsb is missing; a session's first is not.
- **Who speaks at a run's gate** is one of its windows (`confinedService.speaker`): the one that the peer's process is
  found in (`terminal.Host.PaneOf`, by the processes above it, which macOS shows), else the one that it names with
  `from_window`, else the one that began the run. None counts unless it is of that run. The line is the run, as all
  in one run can reach each other inside the sandbox anyway.
- **A sandbox started by hand** is not a run of floe's. What it opens is a new run with that window's gate, in the
  project that the window's shell is really in (`Host.ProcessDir`, not what a program printed), started in the
  project's root so that a folder swapped for a link leads nowhere. Its window gets the gate in `FSB_OPTIONS`
  only once `~/.fsb/options` allows it (`sandbox.Guests`), as fsb does not start at all with an option that is
  not allowed.
  That gate lasts as long as the run: `Runs.Over` keeps it when the window it was typed in closes, and ends it
  with the run's last window. An agent that the watcher sees below a hand-started fsb (`PaneNotice.Guest`, by the
  command lines above its process) counts as a guest at once, whether or not it ever reports by the gate.
- **Inside the pane** fsb is the first process and the program is another, which fsb puts in front of the
  terminal in a process group of its own. The pane takes that for its shell or program (`pane.own`), so `floe run`,
  the working folder and the prompt work as outside. What such a pane copies is dropped unless the setting allows it.
- **When it ends.** Closing the window ends fsb as it ends any first process, and fsb ends what it started.
  After a restart the window is started through fsb again (`SavedWindow.Sandboxed`), and after an upgrade the runs
  are taken over with their names (`HeldConfined.Run`, `Runs.Adopt`), their projects asked for again (`Runs.Learn`).
- **The marks** (`domain.SandboxMark`, `ui/sandboxmark.go`) are worked out by the server and drawn by the client
  where no text of a window comes: before the number on the frame, at the end of the line in the sidebar.

Two of the tests fill every request by reflection: each has to survive the way there, and each of
its texts and lists has to be refused once it is over a limit. A new field without a limit
fails them.

## Upgrading the server

When a client of a later release meets the server, that release takes the server's place
in the same process, by exec. So the programs in the windows stay its children, and their
terminals stay open. No second server ever runs.

```mermaid
sequenceDiagram
    participant C as floe v2 (client)
    participant O as server, v1
    participant K as floe v2, a child
    participant N as server, v2, same process
    C->>O: Hello with the path of its binary
    O->>O: waits until nothing is halfway
    O->>O: stops accepting, reading and writing, and writes all down
    O->>K: can you read this?
    K-->>O: ready
    O->>O: ends checks and git
    O->>N: exec
    N->>N: adopts the panes, then accepts
    C->>N: connects again
```

- **Asking.** `Hello.HandOver` and `Hello.Release` pass between builds, as `Survey` does. An
  older server takes it for any other client and refuses. `giver.handOver`
  (`cmd/floe/handover.go`) goes on only for a release later than its own. Whatever comes of
  it the client connects again, and asks about a restart only if the server is still the older.
- **One at a time.** The actor takes one such request after another. `remote.Server` accepts
  nobody from when the service stands still (`holdAccepting`), so whoever connects then waits in the
  socket for the server that goes on. A second request finds a server that is not older any more.
- **The service** hands over on its actor (`service/handover.go`), which stands still on
  purpose. It first carries out what clients have sent, and saves as it does before it stops.
  It waits while something is halfway that another server could not end (`busy`): a job that is being
  applied, a prompt that floe is about to type, an answer on its way to an agent. That is for 20 seconds
  at most, as an agent that starts can take 15 to read its prompt.
- **The panes.** `Host.HandOver` (`terminal/handover.go`) waits for programs that are just
  starting, then has each pane stop reading and writing its terminal (`tty.go`), so that it
  is known to the byte what was shown and what was typed: what the program has not read goes
  along. `Host.using` keeps all else from looking at a pane meanwhile. `Host.TakeBack` makes the
  panes anew from what was written down.
- **The gates** are passed on in a list of their own, never as sockets that speak gob. Each keeps its
  file, as a sandbox can have that very file and not its path. The next server takes them over before
  the panes, one of which may have ended, and lets connections wait until there is a service to ask.
  Windows that a release without gates opened have none until they are opened again.
- **Programs that end.** The host asks for the end of each program by its process ID, whenever
  a child has ended (`terminal/reaper.go`), rather than wait for it as `exec.Cmd` does, which
  could not be called off. During a handover it does not ask, so one that ends then stays a
  zombie until the next server asks. If the last window closed so, the new server ends at once,
  and the client starts another.
- **The state** (`adapter/handover`) has the sessions and jobs as in their files, the order in which
  windows had focus and were minimized and the last numbers given (`domain.HeldSession`), which
  pane is in which window, whether a file of these must not be saved over, the panes,
  and the numbers of the open files. Its file has no name and is passed on open, as it
  holds what is on people's screens. The number of a pane stays, since programs have it
  in `FLOE_PANE`, and none is given twice. The first byte is the version:
  a newer floe has to read all versions before its own, for which `testdata` has one of each.
- **Before the last step** the new binary, run as a child with `--can-take`, reads all of it and
  makes the sessions and panes in memory. It touches no file of floe's. If it fails, or takes over
  10 seconds, the old server goes on.
- **The last step.** `handover.Replace` leaves open only the lock files, the socket, the
  terminals and the state, and starts no program meanwhile. The new server first has none of them
  passed on to programs (`KeepToSelf`). The locks belong to the open files and the process ID stays,
  so for whoever looks the server never ended.
- **`floe kill-server` meanwhile.** Until the last step the signal calls the handover off, and
  the server ends. During the exec it ends the process at once, whose sessions are saved by then
  (`endSignal`). `specs/Start.tla` has that too.
- **Agents** (`service/held.go`). Of the model of them only `Lifecycle.Standing` is passed on: who
  each is, its conversation, its turn, and the calls and requests that are open. `Lifecycle.GoOn` makes a new model of that, in which
  each keeps its ID and so the ID of its question. With it goes how each window shows (`domain.HeldWindow`), so
  nothing looks different at first. From then on hooks and the screen say what is so: a turn that was
  open counts as one whose end may go unheard (`Reports.EndsUnsaid`), and the first look at an adopted pane
  is always passed on (`terminal/watch.go`). So an agent that ended its turn meanwhile does not show as at work for good.
  Not passed on is the list of agents that are gone. Nothing starts an agent again or resumes its conversation.
- **Jobs** (`Jobs.HandOver`, `Jobs.TakeOver`) go on where they were, unlike [after a
  restart](#jobs-after-a-restart): no task is cut off, given again or counted as brought back. Only checks, reviews and git
  are ended just before the exec, and begin again on whichever server goes on, a review with a new reviewer.
  A check runs with the environment it had, which is passed on in the file without a name and never saved.
- **Hooks that report meanwhile** wait in the socket. One whose connection breaks says it once more, which does
  no harm if it was heard, as it has the time at which it happened. By then the server is of another build, to which only that
  build can talk, so the hook has the floe that `FLOE_BIN` leads to go on in its own process
  (`cli/carry_on.go`), with what it has read and the time. A `floe agent observe` that runs for as long as
  its agent does the same, at once if a question is open, and says that again. Until then nobody can pass on an answer: one that is
  given waits, and a question that nobody says again within 10 seconds is only to be answered in its window (`sayAgain`).
- **`FLOE_BIN`** is a link in the state directory that each server points to its own binary
  (`cmd/floe/binlink.go`). The path that a program was given can be gone after an upgrade.

A terminal other than the one that asks loses its connection, as does a command that waits.
Should the new server fail after the exec, its programs end, and the next `floe` restores
what was saved.

## Other machines

A server on another machine differs from the one here only in how it is reached.
`machines.Connector` opens the connection, and from there on it is a
`remote.Client` like any other. `floe --remote HOST` has just that one.

```mermaid
flowchart LR
    subgraph here["This machine"]
        ui2["<b>ui</b>"] --> rclient2["<b>remote.Client</b>"]
        rclient2 --> link["<b>ssh.Link</b>"]
        link <-->|"pipes"| ssh2(["the user's ssh"])
    end
    subgraph there["HOST"]
        bridge["<b>floe bridge</b><br/>ssh.Serve"] <-->|"Unix socket"| rserver2["<b>remote.Server</b>"]
    end
    ssh2 <==> bridge
```

ssh runs a hidden command there, `floe bridge`, which finds or starts the server
as any client does and copies bytes both ways. Shells print things when they
start, so the bridge first says a line that nothing else would, with its
version. `adapter/ssh` has both ends of that and nothing of the protocol. While
connecting, ssh has the terminal, as it may ask for a password. After that
what it says is only kept, to explain a connection that is lost. One `ssh.Link`
is one connection to one machine; whoever wants more, or another after one is
lost, dials again.

**Several of them.** The UI has the user's machines from its `ui.Machines` port,
which `cmd/floe/machines.go` puts before a `machines.Keeper`. It never deals with
ssh: a machine on the list has a state and, while connected, a `ui.Backend`.

```mermaid
flowchart LR
    model["<b>ui.Model</b>"] --> v0["view: this machine"] --> c0["<b>remote.Client</b>"]
    model --> v1["view: workbox"] --> c1["<b>remote.Client</b>"] --> l1["<b>ssh.Link</b>"]
    model -- "ui.Machines port" --> keeper["<b>machines.Keeper</b><br/>a goroutine per machine"]
    keeper --> file[("machines.json")]
    keeper -. "makes, and makes again" .-> c1
```

- *The Keeper* (`adapter/machines/keeper.go`) follows the saved file, connects
  to each machine and makes a lost connection again. When to try is in
  `retry.go`, which is pure: a second at first, twice as long each time up to 2
  minutes, give or take a quarter so that machines lost together are not all
  tried together, and at once after sleep. What only a person can change, such as
  a floe that is missing, is tried only when they select the machine.
- *Asking.* `ssh.DialQuietly` runs ssh with `BatchMode=yes` in a session of its
  own, with no terminal to ask on. Only what ssh prints tells that it would have
  had to ask (`ssh/failure.go`), so another ssh than OpenSSH may show as "cannot
  reach". When the user selects such a machine, Bubble Tea lets go of the
  terminal and `ssh.DialAlone` runs ssh as the job in front, so that ctrl+c ends
  that ssh and nothing else. The connection it makes is then used like any other.
- *Suggestions* (`Keeper.Suggest`) come one by one while the prompt for an address
  is open (`ui/suggestions.go`), and `Model.endSearch` ends the search however that
  closes. `ssh/hosts.go` reads the user's ssh config. `ssh/announced.go` runs
  `dns-sd` or `avahi-browse`, since the service behind each gets answers that a
  firewall would keep from floe. Of what the network says, only a host name and a
  port are taken, and only if they can be nothing else.
- *A view* (`ui/view.go`) is all the UI knows of one machine: layout, sessions,
  agents, how far each pane is scrolled. Session 1 of two machines is not the
  same, so nothing of the kind may be in `Model` itself. Every message from a
  connection says which one it is from, and `Model` embeds the view that is on
  the screen. A machine comes onto it only once its layout and screens are here:
  until then, what is typed still goes where it seems to.
- *A machine that is not on the screen* costs little. Until it is first opened
  its server sends lists of sessions and agents, but no layouts or screens. After
  that it stays attached, and as nothing is drawn, it is sent no more than a few
  screens of each pane. What it sends is drawn only if it looks different
  (`changesNothing` in `ui/around.go`).
- *All at once* (`ui/around.go`): the sidebar, the list of agents, the counts and
  `ctrl+b g` go over `Model.around`, which has each machine once, also when two
  entries lead to the same one. With several machines the client picks the next
  agent, in the order that `Server.NextAgent` has on one. Times of agents are by
  the clock of their machine, and `Welcome` has what that says, so the client can
  take off the difference.
- *The sidebar* has one layout for one machine or several
  (`ui/sidebarmachines.go`): a row for each session, agent and machine without
  sessions to list. Where not all fits, `fitRows` (`ui/sidebarfit.go`)
  goes through `sidebarSavings`, the least useful lines first and row by row from
  the bottom, and stops once the rest fits. Only if that is not enough does
  `leaveOut` choose who shows. With no machine saved, all is as if there were no
  list. Nothing in it moves but the ages, so it is redrawn only when the next of
  those changes (`tickSidebar`).
- *Zoomed out* (`ui/zoomedout.go`) is an overlay over the whole screen, status bar
  included, with the agents in the order of the sidebar. The windows under it stay
  as they are, so going back is only closing it. Its rows come from one `layout`
  for drawing and clicks, which leaves out whole agents before it cuts one short.
- *A trip* (`ui/trip.go`) goes to a window of another machine in one step. The
  client asks that server to show it, and the screen changes only once the
  layout with that window and its screens are here. Here the user means what they
  type for the target, so it is held until then, and goes to that window by its
  number. If another window there got the focus on the way, the client asks for the
  target once more as it arrives. If the target is gone, the user stays and reads so.
  `specs/Trip.tla` has the order of the steps.

**Floe there.** Before the bridge starts, the command that finds floe there also
tells of the machine and of every floe on it (`ssh/find.go`). If there is none,
or it or its server is another build, the error carries that as a
`machines.Need` (`machines/need.go`), which decides without asking anyone else
whether to install, update or restart floe there or to leave it, and has the
texts. Only `Keeper.Install`, after a yes, acts on it.

- `adapter/release` downloads the binary for another platform to this machine, and
  the same platform gets this very file. `ssh.Install` then does all else in one
  connection: a script (`ssh/install.go`) reads that many bytes into a temporary
  file beside `~/.local/bin/floe`, checks their number, runs it once for its
  version, renames it into place and becomes its bridge. Someone else can have
  changed floe there since the question, so the script looks before it is sent
  anything and again just before the rename. If floe there is neither the release
  that the question named nor the one being sent, it tells of the machine anew and
  changes nothing.
- `floe bridge replace N` first stops the server there if that is an older
  release, the way `floe kill-server` does, unless more than N programs run in it:
  then it says how many. Without N, which is what older floes send and what a
  question that could not tell the number leads to, any number may stop. To restart a
  server without an install, the command that finds floe runs it only if it is still
  of the release that the question named. A plain `floe bridge`, which is all that
  background connections run, never does.
- A server of another build still answers what it runs (`remote.Survey`), which
  is how the question can say what stops.
- Either refusal comes back as a `Need` that is `Anew`, and the user is asked again
  with what is so now.
- What other machines' startup files, ssh or floes print is cleaned of control
  characters before it reaches the terminal.

**Finding the server.** A `socket.Place` has the socket of a server started from here and
the state directory. The server locks a file beside its socket, and one in the state
directory, which says where the socket is, as `TMPDIR` and `FLOE_RUNTIME_DIR` can be others
for whoever looks. So all look there first, except programs in floe's windows, which go by
`FLOE`. What the file says can be of a server that has ended, so it counts only while it is
locked. The socket it names can also be another floe's by now, as when macOS has removed old
files of a server that still runs. So a client connects only if the lock beside the socket has
no other PID, while `floe kill-server` ends the server all the same. `Dial` checks the
directory of that socket as it does its own.

The file is named after the time that the computer was started, on Linux also after the
namespace of the host name, so that computers and containers that share a home directory do not
take each other's server for their own, and none is left locked by a restart. Where the file
cannot be locked, the lock beside the socket it names tells. `specs/Start.tla` has the order of
the steps.

**Which machine.** The server's `Welcome` says which one it is on, with an ID
that `store.Machine` makes from a random value in the state directory and the
system's own ID. `ui.Machine.Elsewhere` is whether that is another than this one.
Whatever makes sense only on one machine goes by it: the client's process ID,
the files of `floe profile`, links to files and to localhost. The name shown is
only what the user typed.

**Whether it is there.** A connection can be dead for long without ending. So a
client with `KeepAlive` on, which only a remote one has, pings every 5 seconds,
and `remote.Server` answers by itself, without the service. Anything that
arrives counts as a sign of life (`adapter/remote/pulse.go`).

- After 10 seconds without one, `Client.Connected` is false. `Grid` then returns
  the last screen, `Request` fails at once, and `Apply` drops what the user does.
  Only what says how the client is, such as its size, still goes out. What was
  sent just before, not knowing, does arrive if the connection comes back.
- After 15, the server tells the service that the client is silent, and it no
  longer counts as watching: an agent that finishes is unseen. When it is back,
  that stays so until someone types there.
- After 10 more, the `Keeper` gives up the connection and makes another, unless
  that would take a login. `floe --remote` leaves it to ssh's own keepalive, which
  ends the connection after some 45 seconds, and floe with it.

Silence is counted in steps that passed, not read off a clock. Go's clock
stands still while a Mac or a Linux machine sleeps, but need not everywhere, so a
jump in the time of day is taken for sleep, and the other side gets its full
time to answer once more.

## The server's log

The server logs to its stderr, which the client that starts it opens as
`server.log`. It adds to what is there, so that what a crashed server said is
still to be read after the next one starts; a log past 1 MiB becomes
`server.log.old` first. The actor logs too and must not wait for the disk, so
`serverLog` (`cmd/floe/serverlog.go`) takes each line at once, with the time it
was logged, and writes it from a goroutine of its own. If the disk takes
nothing, up to 1 MiB waits and later lines are dropped; once it does again, a
line says how many are missing there.

The log is flushed before the server lets go of its lock, so it is whole by the
time `floe kill-server` returns, but for no more than a second, as a stuck disk
must not keep the server from stopping. A panic in the actor flushes it too,
since the runtime writes the trace straight to stderr. After one in any other
goroutine, or a fatal error of the runtime, the last lines logged can be
missing.

A panic in one of a pane's own goroutines ends that pane and nothing else, as
the server holds the programs of every window and reads whatever they print
(`adapter/terminal/contain.go`). The trace is logged, the program is killed as
when its window is closed, and the pane's exit carries an error that says floe
failed, which the service shows like that of a program that could not start.
The watcher's look at one pane is contained too, but ends nothing: the pane is
sound, so it only keeps the title and state it last had.

On the actor, the work that only follows what agents do is contained as well
(`service/agent_contain.go`): taking in what one reported, reading the
screens, putting what came of it on the windows, and typing a prompt or an
answer to one. A panic there is logged and that piece of work is dropped, so
what floe shows of the agents may be wrong until it is next told, and whoever
sent the prompt or answer is told it failed, while the layout and what is
saved are as they were. Any other panic in the actor, or in what a caller does with a pane on
its own goroutine, such as copying its screen, still ends the server.

## A script's command

Each of floe's commands for scripts, such as `floe split-right` or
`floe run`, is a short-lived client of its own. The commands are listed in
`adapter/cli/commands.go`, which also makes one for every key binding a
script can use, with the words `script` turns into a command, named as
the bindings are. A command resolves its `-t` target to a window with
`ListWindows`, or a session with `ListSessions`, then sends one command
wrapped in `domain.Scripted`, with that window's pane, or the session, or
else the pane from `FLOE_PANE`. It waits for the result, prints what it
says and exits. `cli` knows the server only as its `cli.Server` port;
`cmd/floe/commandline.go` gives it the connection, and what else it needs
of floe's processes. A command never attaches to a session, so it cannot change
anyone's screen size or which session they see. The service turns the
pane into its session and window, aims the command at that window instead
of the focused one, and decides what a script may send
(`service/scripted.go`). Then it runs the command exactly as if a key had
sent it.

A few commands exist only for scripts. `CreateWindow` opens a window and
answers with it; with `Background` the domain's `Session.Background` puts
it just behind the focused window and gives focus back, so no one's typing
goes astray. With `Minimized`, `Session.StartMinimized` hides it instead, and
with `Tiled` it gets room among the others of its page. With
`Page` it opens on a new page or on that of another window, and with either of
the two the page on screen stays. `SendKeys` types a list of keys checked by `script.ParseKeys`
before anything is sent. `RunCommand` asks the `PaneHost` port whether the
shell is at its prompt, and types the line only if so. A shell in front may
still be starting, or be about to put a command in front, and that command would
read the line. So once an enter was typed, `TypeLine` (`terminal/line.go`) also
wants proof that the shell waits for its next line: it sleeps, nothing typed is
unread, it waits for no child in its own process group, such as that of a
`$(...)`, and the terminal is as the shell has it while it edits a line. Bracketed
paste, for a shell that asks for it, must have gone off and on again. A shell
that does not edit its lines, such as dash, must have no command of its own
running. Those are a few system calls that never wait. The service refuses the
line until then with `ErrLineBefore`, and `floe run` asks again for up to 5
seconds. `floe wait-output` reads the screen with `Grid`, which
goes to the terminal adapter directly, never through the actor. As with any
client, the service then signals its connection once that screen changes, and
it reads it again. `CreateSession` with `Detached` lays out a
session no one views in `Server.DetachedArea` and starts its first
window, so scripts can work in it at once.

## An agent's state

Two sources say what a coding agent in a window is doing. `terminal`
watches each pane every half second, and `agentscreen` makes sense of what it
finds. That is rules over text and nothing else, so it knows no pane: the
watcher hands it the program in the foreground, the rows of the screen and the
title. It tells the agent by the program's path and arguments
(`internal/harness`), seeing through what
starts it, such as `npx` or `sudo` (`launchers` in `agentscreen/command.go`),
or by `FLOE_AGENT`,
and for an agent it knows classifies the bottom of the live screen and its
title with that agent's rules, which are data in its `screen_*.go`. The watcher tells the
service with a `NoticeAgent` when what it sees changes, including when a
shell is back at its prompt. The agent can also say for itself: a hook of
its own, put in place by `floe agent install`,
runs `floe agent report --hook`, which puts the hook's event in the words of
floe's own model and sends that as `ObserveAgent`. A plugin of floe's has `floe
agent observe` do so.

All that floe does with a harness's hooks is one `Harness` in
`adapter/hooks/harness.go`: where they go, how to install them and tell how they
stand, and how to read what one says. The commands in `adapter/cli` go through
that list and name no harness. A hook with a `--kind` that is not on it is never
read as another's: only a state that its command names counts. One without a
`--kind` is Claude Code's, as older versions of floe installed those. A harness
without an entry can have its own hook or plugin say what happens with
`floe agent observe`, described [below](#agents-that-say-what-happens-in-floes-words).

Every function that touches an agent's files gets the `Home` they are in
(`adapter/hooks/home.go`): the user's own, or `~/.fsb/setup` for agents in the sandbox fsb
(`--sandbox`). The `Home` does all reading, writing and removing, so that the second has one
place that refuses a link out of it, and puts floe's path in the commands, as hooks in a sandbox
may find no floe on `PATH`. `FLOE_BIN` still goes first there, so whoever sets that for a
sandbox has to name a file that the sandbox can run.

The window that an `ObserveAgent` is for is its `Pane`. The service puts that on
each of its observations, whatever window they name, so a sender cannot mix the two
up.

`lifeService` (`service/agent_life.go`) keeps that model, described
[below](#the-model-of-agents), and three things feed it: what hooks observe, the
end of an agent's process, and the screen, by way of `reconcileService`.
`agentService` (`service/agents.go`) turns it into what a window shows.

### What floe knows of a harness

`internal/harness` lists the coding agents floe knows: the name that tells each
from the others, what people call it and how to recognise its program. Where
another well-known program has the same name, `shared` says which arguments are
the harness's own: `copilot svc deploy` is the AWS Copilot CLI. What
floe can do with one is in the packages that do it, each with a table keyed by
those names. A harness is only in those that have something for it:

| Table | What it is for |
|---|---|
| `agents` in `agentscreen/agents.go` | All that its window tells and takes, one entry for each harness: |
| - `screen` | Telling its state from its screen, by the rules in its `screen_*.go`. Others go by `genericScreen` |
| - `title` | Its task and conversation, from its title (`agent_title.go`) |
| - `dialogs` | Its `Driver`, which reads its questions (`dialog_*.go`) and answers them by typing (`answer_*.go`). That also takes hooks that report tool calls |
| - `resume` | The command that brings back a conversation |
| `harnesses` in `adapter/hooks/harness.go` | Its hooks |
| `Answers` in the harness's `hooks.Harness` | Answering its questions through its plugin, which takes no driver |

`agentscreen/harness_test.go` looks at them together. It fails for a
question that is read but that no hook tells the call of, and keeps the table in
`docs/coding-agents.md` of what floe can do with each agent in step. A name in any table that
`internal/harness` does not have fails a test too. An agent of any other name,
as from `FLOE_AGENT` or `--kind`, is in no table and goes by that name
everywhere.

### From the model to the window

The model says what agents are; the domain's `Agent` and `Task` are what the UI,
the notifications and `floe agent` show of them. An `agentShow`
(`service/agent_show.go`), one per pane, works out the second from the first and
adds only what is a matter of showing. The UI never sees the model:

- Of several agents in a pane it shows the one that most needs someone, then the
  one whose screen it is, then the newest. One that another agent runs, as with
  `claude -p` from a script, counts with the one that runs it and never takes the
  window.
- The state is that of the agent and all that runs inside it (`TeamStatus`):
  blocked when a subagent asks, and at work while one still runs, even after the
  agent itself has stopped.
- A subagent is listed from its start until a minute after its end
  (`taskLinger`), whatever prompts come meanwhile. A new conversation in the same
  program leaves those that finished behind.
- The end of the last subagent often wakes the agent that started it, which Claude
  Code says some 70 ms later with a prompt of its own. So an agent that rested
  while its subagents worked counts as working for two seconds more (`wakeGrace`),
  and is not said to be done twice. The end of its own turn shows at once.
- With the shell at its prompt no agent shows, but one with a process of its own
  is not gone: put in the background, it shows again, subagents and all, once it
  is back or does something.
- A turn that failed (`Lifecycle.Failure`) is a mark on an idle agent, `Failed`,
  with the reason as its `Message`, and not an `AgentState`: the agent can take a
  prompt like any other, and scripts that wait for `idle` must not wait for good.
  It shows once the whole team is at rest, since a subagent's end can wake the
  agent, which may then recover. It lasts until the next turn or conversation.
  Looking at the window only ends the call for attention. A subagent's failure
  shows on its own line alone, as it is for the agent that runs it to deal with.
  [Which kind](#which-kind-of-failure-it-was) it was goes along as `Failure`, for
  scripts and the service alone.

The watcher also finds the git branch an agent works on: it looks up the
agent process's directory every few seconds, on a goroutine of its own, and reads the repository's `HEAD` on every look, so a checkout
shows at once (`adapter/terminal/git.go`). An agent can move, as into a
worktree, without its process moving, so the directory its hooks name wins
(`PaneHost.SetAgentDir`) until it exits. It rides on `NoticeAgent` as
`Branch`. Where there is no branch, `Dir` carries the directory's name
instead, for the sidebar. `Path` always carries the directory's absolute
path, for scripts.

Where no rule matches, the watcher goes by whether the screen keeps changing
(`agentscreen/motion.go`). The pane looks at its screen as output comes, as
looking every half second could meet a spinner at the same frame each time.
Changes that follow a key, a paste, a mouse event or a resize do not count, nor
does a screen that goes round between no more than three states, as with a
blinking cursor or a small animation, nor a clock or a timer such as `12:34`. A
spinner of more frames counts, as nothing tells it from an animation of as many.
A second of changes is work, and so is a new line now and then, three times with
less than ten seconds between them. Five seconds without a change, or ten for a
program that writes such lines, is
`AgentQuiet`. That can mean an agent is done or asks something, so it is a state
of its own, and only of what shows: in the model the turn stays open, since no one
knows that it ended. `reconcileService.quiet` says when it shows, which is not for
an agent known to say itself that it rests. A prompt is refused then, and
`floe agent wait` ends with an exit code of its own.

An agent whose idle rules are not known to match whenever it rests can have
`otherwise` in its rules say what such a screen stands for instead. Its screen is
then never watched for changes.

The server reads `agents`, `not-agents` and `checks` in `floe.conf` itself, as it finds the agents and runs the checks, and
again when the file changes (`followConfig` in `cmd/floe/server.go`).

A state on the notice is `Sure` if a rule matched that was seen to fit the real
program, which `seen` in the harness's `screenRules` says. That corrects what
hooks say. Any other rule comes from a program's source or documentation, or is
one of the generic ones, and what it finds is a guess, as is what the screen's
movement tells. `seenScreens` in `agentscreen/harness_test.go` has a screen for each state
that rules marked `seen` can tell. Idle rules have to be as strict as blocked ones
all the same, since a guess corrects some agents too. Claude Code
titles itself idle while it asks, so its idle rule also checks that no dialog is
open.

What a blocked agent asks takes both sources too. The hook that announces a
tool call carries it as a `ToolCall`, and the watcher has the dialog on
the screen read into a `Dialog` (`Driver.Read` in `agentscreen`). Only where one of
the calls that the model has open for the agent fits everything the dialog shows is there a
`Question` (`domain/question.go`), so neither a half-drawn screen nor a call
queued behind another passes for one. Whether a call fits is up to the driver
for the kind of agent, the same one that read the dialog; without one,
nothing the agent asks can be answered from outside. A dialog that fits a
subagent's call gives none, as does one that names a subagent, but the window is
blocked all the same. An option whose reach the dialog does not tell for certain is
in the question as `InWindow`: it keeps its number, but floe does not pick it. Where the row to type in
shows words of the agent's own while it is empty, the driver puts them in the
question as `EmptyText`, and no typed answer may start with them. Once floe has typed an answer it takes the request for
settled, as no hook says so before the call is over.

`AnswerAgent` answers it (`service/answers.go`). The driver's `Plan` works
out one key at a time from the dialog as it is, and the actor types it when a
change of the screen or a timer finds that the last key did what it should,
that the call is still open, that the dialog has looked the same for a moment
and that no one else is typing. `PaneHost.TypeAt` types only if the screen is
still the one that was read. What remains is the instant in which the program
has moved on but its output has not arrived. That is also why text goes in
without enter, which follows once the text shows in its place.

An agent that hangs reads every key once it goes on, so a second one could answer
what it asks next. `answerService` therefore keeps the last key that floe or anyone
else typed into a dialog. Until the call is over, another dialog shows or this one
reacts to the key, it types nothing more there and says to answer in the window. A
screen that merely changed is no proof, as a new size changes it too.

The other route needs no screen. A plugin can tell of a request in full and take
the answer to it ([below](#answers-by-the-id-of-a-request)). `agentShow` then
holds a `heldRequest` with its `Question`, and `AnswerAgent` goes to
`replyService` (`service/replies.go`) instead. Such a request comes before a
dialog, and only the first of those that the window's agents wait for counts, as it
is the one whose text the window shows. A subagent's request is as good as the
agent's own here, since the ID says whose it is.

The answer sheet (`ui/answersheet.go`) and the list of agents
(`ui/agentpreview.go`) answer with the same command. Both go by `ui/reading.go`: a
key there is easily pressed by mistake or as another question comes. So it counts only if
all of that question was on the screen for a moment (`answerPause`) before. Scrolling
stops at the first line that has yet to be on the screen, so keys that come faster
than that skip nothing. How far that is counts in characters and not in lines, which
are others once the screen has another size. Bubble Tea does not say when it writes a
frame, and leaves out those that another follows at once. So a page counts once it
has stood for `pagePause` after Bubble Tea took its frame, which `handedOverMsg` tells.

`agentService` puts the result on the window with
`Session.SetAgent`. The domain adds what depends on the window: since when,
what the agent says it is doing, and the mark on an agent that finished or
failed while no one was looking. No one is looking when no client shows the
window, or when every terminal showing it is in the background: the UI turns the
terminal's focus reports into `TerminalFocus`. Clients see agents in their layouts, and a client
that asks with `Watch`, attached or not, is sent the whole list as
`AgentsChanged` at once and whenever it changes, and the sessions as
`SessionsChanged` likewise. That is what the UI counts and alerts
from, and what `floe agent wait` and `events` follow without attaching.
A client that only asks something and leaves, as a hook or most commands do,
never watches, so that the many of them cost the server nothing to keep told.
What happens in between, such as each tool call, only those who ask are sent
(see [below](#from-the-model-to-clients)).
What agents did of late is kept by `pastService` (`service/past.go`), in memory
only: each change of state since the user was last away, or in the last hour, with a
limit for each agent. Away is ten minutes in which no attached client sent
anything that only a user does (`userDid`), so a client that connects again by
itself does not count. The client the user comes back to is sent `CameBack`, if
agents did something meanwhile, and asks each machine for `PastAgents` to say so
in the status bar and on its page (`ui/past.go`, `ui/pastpage.go`).
Desktop notifications are the server's call, since only it sees every
terminal: when an agent comes to need someone, it sends `AgentNeedsYou` to
one client alone, unless that client shows the agent's window in a terminal in
front of the user. `Server.ClientToNotify` picks the one used last. A terminal
that shows [another machine](#other-machines) says so with `TerminalFocus.Aside`:
it counts as watching nothing here, and is told only if no one is at a terminal
that shows this machine. `floe agent start`
opens its window with `CreateWindow`, running a program instead of a
shell, and `prompt` is `PromptAgent`.

Claude Code's first hook says it is idle before it reads keys, up to half a
second before on a busy machine. Typed then, a prompt and its enter reach it
as one paste, which it puts in its input box and does not submit. So the
service holds a prompt (`service/prompts.go`) until `PaneHost.ReadsPrompts`
says the agent has turned on bracketed paste, and refuses it if that never
comes. Agents without `Pastes` in `internal/harness` get it at once.
What the service knows of an agent can lag behind its window, and enter picks
the first answer of most dialogs. So `PaneHost.Prompt` looks at the screen
itself, under the lock that its output needs, and types only if it shows no
question.

An agent can also ask something before its first prompt, such as whether to trust its
folder. `floe agent start --prompt` marks its prompt `First`, and `driverService` keeps one
that is refused for that (`promptFirst`) until the agent rests, so it goes in by the same
rules as a task and before any. Any other prompt to a blocked agent is still refused.

What floe types into an agent on its own account goes through `driverService`
(`service/driver.go`), which works for any agent and knows nothing of jobs or tasks. It says
whether floe may type into one, and from when on if only time is missing (`openFrom`), or wakes whoever uses it by then
(`free`). What it types can be held until the agent reads keys, so `sendWhile` asks once
more, right before it is typed, whether there is still reason to, and types nothing if the
agent has had a turn since, another took its place or someone typed there. It also keeps when it last typed
into each pane, and which turn came before that, for telling what came of it. An agent has
`startGrace` to start on what was typed.

Which agent a window shows is for the terminal adapter to know, and how to read
that agent's window for `agentscreen`. `ReadsPrompts`, `Prompt`
and `Dialog` go by the program that the watcher last saw in front of the pane. The
name that the agent goes by in the service, which its own report may have made
up, only stands in where the watcher does not know the program.

An event name that Claude Code does not know makes it warn at each start, or
reject its settings. So `claudeEvents` (`adapter/hooks/claude.go`) gives the
newer events the version that added them, and install and status run
`claude --version` (`adapter/hooks/claude_version.go`) to see which it knows.
When that gives no answer, newer events are not added, but those already there
stay and count as current. After a downgrade, install takes them out.

`floe agent install` also writes floe's skill, `adapter/hooks/skill.md`, which is
built into the binary. It goes to `~/.agents/skills/floe`, which most agents read,
unless the agent's `skillDir` says otherwise, as Claude Code's does. These are plain
files with the same text, not links to one: links are one more thing to go wrong in
someone's dotfiles. The cost is that MastraCode, which reads both directories, refuses
to load a skill by a name that it finds twice. A mark in the file
says it is floe's, so a later install replaces it and uninstall removes it
while a file of someone else's by that name is left alone
(`adapter/hooks/skill.go`).

OpenCode and its fork Kilo Code run plugins in JavaScript, which floe has built
in (`adapter/hooks/opencode`). They are files of floe's alone (`ownFiles` in
`adapter/hooks/files.go`), marked as the skill is, in a directory that the agent
reads. Of the user's settings only `tui.json` changes, by one line, see below. A plugin keeps one `floe agent
observe` running and writes lines to it. `agent.js` is what they share: it
follows every session it hears of, but tells floe only of the one the window
shows and its subagents, and tells all over again to a floe that it had to
start anew. What else there is depends on who knows that session:

- OpenCode 2 has one server for all windows, so `tui.js` runs in the window's
  terminal interface. It hears events, and looks at OpenCode's own lists
  for what no event told: what went on before it came, or while the server was
  gone. Leaving a session ends its turn without saying how, not the
  conversation, as another window can show the same one.
  It also answers what OpenCode asks, by the ID of the request. `asks.js`
  puts a request in full, from its details and the tool call that it is for, which
  can come a moment later. Whatever it does not know for certain to be all of it
  gets no `items`: an edit that moves a file, a form with a field that has rules
  floe would not show, a tool that a program calls. "Always allow" is left
  out where OpenCode would save more than what is shown, as for every edit.
- OpenCode 1 and Kilo Code have a server in the window's process, where `server.js`
  runs, which `v1.js` and `kilo.js` make a plugin of. It does nothing in a server
  on its own. Only the terminal interface knows the session on screen, and it is
  another thread of the process, with plugins of its own that it loads only from
  the `plugin` list of the user's `tui.json`. So the install names `shown.js`
  there (`windowPlugins` in `adapter/hooks/opencode.go`), which tells `server.js`
  over a `BroadcastChannel` where the interface is, with what it has of that
  session: one opened from the list had no event. For OpenCode the line names the
  directory, whose `package.json` leads OpenCode 1 to `tui.js`, the file that
  OpenCode 2 loads, which has both. OpenCode 2 copies the line to its own settings
  when it first starts, and finds the same directory by it. Until the interface
  speaks, as when only a prompt is run, `server.js` takes the session last prompted
  for the one shown.
  Kilo Code says once more that it is busy after its last message, which is no new
  step, so a turn's end stays known through that.
  It also answers, with `v1-asks.js`, and `kilo-asks.js` for what Kilo Code does
  otherwise: what only a person may approve, its background processes, and an
  edit's patch with its lines as they are, where OpenCode 1 gives only one without
  the indentation that all lines share. What OpenCode 1 always allows it forgets
  when it ends. The input of a call is what
  the hook before each call was given, as the request leaves out such as its
  directory. It replies with the client of the instance that heard the request, as no
  other knows it, and takes only `true` for accepted: Kilo Code says `false` where it
  wants a person. It could be told that one answered, but a script can answer
  through floe too, so such requests get no `items`. Their client has no method
  for questions, only a private one that takes any route. Without that they get no
  `items` either.

`testdata/opencode-2.5.1` has what the plugin heard in a real OpenCode and what
it said. One test plays that to the plugin, where there is a JavaScript to run it
with, and another gives what it said to a lifecycle. `testdata/kilo-7.11.3` is the same
for Kilo Code, which asked for the calls of a stand-in model, and
`testdata/kilo-7.11.3-window` has it with where its interface was, as a user
moved between sessions. For OpenCode 1 (1.19.6)
the events are written after its source, not recorded, in
`testdata/opencode-1-by-source` without its interface and in
`testdata/opencode-1-window-by-source` with it. After a change to a
plugin, `go test ./internal/adapter/hooks -run 'SayWhatTheyHear|SaysWhatItHears' -record`
writes what it says now.

A skill is only read when a task calls for it, so an agent would not know to name its
window. `startNote` (`adapter/hooks/note.go`) tells it that, when to read the skill and
to look for other agents before a wide change. An agent gets it once, not with each prompt:
floe adds nothing to what the user sends. It is the same text everywhere, so
no hook has to ask the server for it. Claude Code adds what a `SessionStart` hook prints
to its context, and runs that again after `/clear`, a resume and compaction,
which are when the note may be lost. Most others with such a hook take the same JSON or a field
of their own (`Report.Context`). They go by whatever a hook prints, so only the command for that
event may print (`hookFile.start`, `heardHook`), and all others stay silent. What differs:

- Codex, Qoder and Droid keep the note in the session, so a resumed one gets none
  (`startsWithoutNote`), nor does Copilot's or Kimi Code's. Kimi Code runs no such hook after compaction.
- Qwen Code puts it in the system prompt in place of the last, so it gets it every time.
- Gemini CLI takes it out of a session that it resumes. Its hook runs then too, but 0.74.1 puts the
  old messages in after that, and the note is gone. It ignores it after `/clear`.
- Cursor runs its hook only for a new chat. Antigravity's has to print one JSON document in any case, so
  its command prints an empty one where floe says nothing.
- Codex's shared server runs the hooks of windows outside floe as well. So its hook gets the note only
  if `FindConversation` finds the window, which is also what the commands that the note names need.
- OpenCode 1 and Kilo Code make their system prompt anew for each request, to which `server.js` adds
  the note (`experimental.chat.system.transform`), but not for a subagent or the request that titles a
  session. Maki's plugin registers it as a hint for the system prompt.
- OpenCode 2 could keep it with a session (`session.instructions.entry.put`), but a command that its
  server runs has the `FLOE_PANE` of the window that started that, and nothing leads from the
  `OPENCODE_SESSION_ID` it also has to the right one yet.
- Grok's docs say that it ignores the output of `SessionStart`, and MastraCode 0.52.3 drops what that returns.

Codex 0.180.0, Gemini CLI 0.74.1, Kimi Code 2.11.0, Qwen Code 0.32.0, Maki 0.8.2 and Kilo Code
7.11.3 were run with a stand-in for the model, which got the note once with each request. The others
go by their docs and code.

Pi's extension returns it as a message that does not show
with the first prompt, and again after compaction, but only with a screen (`ctx.mode`): a
`pi -p` is mostly run by another agent, whose window it would rename.

An agent's own title can tell what it is doing: how to read the task from it is part of
its entry in `agents` (`agentscreen/agent_title.go`). A title the shell set before the agent
started does not count (`pane.titledBy`). `Agent.About` is what the agent writes with
`DescribeAgent`, and a new conversation clears it.

Of any agent whose hooks pass on what the
user typed, `observed.Prompted` keeps the last of that for its conversation, and
`Agent.Prompt` shows it where there is no `About`. It stays out of what other agents
and scripts are told, as nobody wrote it for them. It starts no turn and
does not count as a sign that an agent tells of its turns: MastraCode says it before
the run, and its older versions say nothing of that.

### From the model to clients

What a window shows is a level, and the events of the model are edges. Each
`Happening` that comes of an observation (`lifecycle/happening.go`) says when it
happened and to whom, and `followAgents` passes them on once the windows are up to
date:

- `stepService` (`service/agent_steps.go`) puts them in the domain's words, as an
  `AgentStep`, for the clients that sent `FollowSteps`, as `floe agent events
  --steps` does. No one else is sent any, as tool calls are many. Where a child
  only turns out to be another's, the model ends its execution and starts one,
  but nothing happened to it, so that is left out (`Happening.Moved`).
- A newer step does not replace an older one, so they are no matter for
  `Supersedes`. At most `MaxStepsQueued` wait for a client, in the server as in the
  client's own process. What does not fit is lost, and one `StepsLost` stands in
  its place (`Coalescing.Limit`).
- `promptTurnService` (`service/prompt_turns.go`) finds the turn of a prompt, for
  `prompt --wait`. The server does this, as only it knows when it typed, and sees what
  happens and what the window shows in one order. It sends `PromptFollowed` to the
  client that asked. At the end that has what the agent last `Said`, which goes to no one
  else and is not kept: `floe agent ask` prints it.
- For each agent a `promptLog` (`service/prompt_log.go`) has what was typed into it, by
  whomever, and its turns and subagents of late. Which turn has which prompt is worked out
  from that anew each time, by when things happened and not by when floe heard of them, so
  late news needs no repairs. `Lifecycle.Taken` has what the agent says that it took in:
  - Where a harness hands on the text of its prompts (`observed.Prompted`), only that
    counts. A hook can cut it, drop its line breaks or put several prompts together. One
    like Antigravity's tells the last again when a subagent wakes the agent, so a text that
    is told again is a new prompt only if something typed is still to be taken in.
  - Any other agent is taken to have the prompts in the order they were typed. If the user
    typed too, or a subagent may have woken the agent, there is no telling.
  - A prompt that nothing was said of was taken in by the turn that went on when it was
    typed or began since, if no other starts within two seconds of news of its end
    (`heldGrace`). If that turn is known to be about something else, or several could have,
    floe waits for `startGrace` and then says that there is no telling (`Unsure`).
- The last message of a turn answers what the turn took in last. So a prompt has no sure
  answer if its turn took in another after it, or may have: one typed before the end of the
  turn that nothing is heard of within `startGrace`.
- What subagents find is part of the work, and wakes the agent to take it in. A turn that
  it began by itself belongs to a prompt if a subagent that was started for that prompt had
  just ended. One from before the prompt makes it another's, and if both ended there is no
  telling. A turn that floe has a failed one go on in belongs to it as well.
- The wait still ends once the whole team rests, `wakeGrace` included, or once the agent
  begins on something else after the work on the prompt is over. For an agent that does
  not report its turns (`Reports.Events`), or whose reports do not reach its window, the
  client goes by changes of state.

### Jobs and tasks

A `domain.Task` (`domain/task.go`) is one agent's work, and has the rules for how far that is. A
`domain.Job` (`domain/job.go`) is a goal, the tasks that lead to it and an optional leader, who
hears what comes of them. It holds its own tasks and crew, and what concerns the tasks of one job
is a method on it. `domain.Jobs` (`domain/jobs.go`) is the collection: it finds the job or task that
something is about, by name, by ID or by the pane of an agent or a leader, and hands the call on.
Itself it keeps only what is across jobs: their order, the numbers for new jobs, tasks and checks, which
task each agent was last handed, and the rules that need all jobs, such as which job a task joins
and whom an agent may lead. A task can come after one of another job, or work in a
worktree where another has something frozen, so a job asks for that through the interface `outside`,
which `Jobs` answers. What is typed is in `domain/job_text.go`.

What the situation of a task means is decided in the domain too (`domain/decide.go`), and
`jobService` (`service/jobs.go`) only looks, acts and says what came of that. After every round of the
actor it goes through the agents that something may have to be decided about, each a `Matter`:

1. It sums up how the agent gets on as an `AgentView` (`jobService.view`): whether one shows and
   since when it does not, its state, how its last turn ended, and whether floe may type to it. That
   goes only by the state that a window shows, by `floe task` and by what the end of a turn
   said, so it holds for any harness.
2. `Jobs.Decide` has the job say what is to be done, given that and the time, as a list of
   `Action`s: hand over the task, remind, tell of a failed check, have the agent go on, stop, tell the leader, or look
   again at a time (`ActLook`). It changes nothing, and goes by what is true now and not by what
   just happened, so that once all of it is done there is nothing more to do.
3. `jobService.carryOut` does that. What is typed is a `Message`, always through `driverService`.
   The job says whether there is still reason to type it (`Jobs.Stands`), and hears whether it was typed
   (`Jobs.Said`) or why not (`Jobs.Unsaid`).

- That happens three times in a round: for reviewers (`Jobs.InReview`), for agents at work or stuck
  (`Jobs.AtWork`), and for those that there is something new for (`Jobs.ToSpeakTo`). Before the last,
  questions find whose they are and those that wait with `--wait` get their answer, so that nobody is typed
  what they have just been told. The agents come by the age of their tasks and not job by
  job, each looked at only once the one before is dealt with: one agent can lead a job and work for another,
  and what it is typed first keeps the rest from being typed. A bug there is contained like any other
  work on agents.
- A job is running or paused (`Job.State`, `domain/job_pause.go`), which is saved, with why. All else that shows of how far
  it is follows from its tasks. The agents of a paused job are in none of the three lists, `Jobs.ToCheck` and
  `Jobs.ToScope` leave it out, and so do `Jobs.Next`, `News` and `Finished`, as an agent can have to do with other jobs too.
  What floe was about to type no longer stands (`Jobs.Stands`, `Jobs.ToTell`). What agents say changes their tasks as ever,
  and as each round goes by what is true now, there is nothing to catch up on when the job goes on. A pause ends the checks
  that run, and gives each task that waits for one another `CheckID`, so that the end of the old run counts for nothing.
  `Job.Since`, when it last went on, is the earliest from which an agent's rest counts, and `Job.resume` moves the times of its reviews.
  While it is paused `Jobs.Minded` and `Jobs.Awaited` do not hold its agents at work, as nothing is coming for them.
- What the service remembers is only what it saw: since when an agent at work is gone, which turn
  of it failed last, and whether one that is stuck has rested since, which it notes also while the job is paused. Which window a reviewer opens in is up to
  `jobService.openReviewer`.
- Whether a task shows as needing the user, asking its leader or quiet is decided in the same way: `jobService.shown`
  looks up the agent in its window, and `Jobs.Shown` says what that means for the task. It is worked out for whoever
  looks, and never kept.
- An agent that rests may only wait for something that it left running and that
  is no agent, such as its tests in the background. `observed.TurnEnded.Waits`
  says so, and `Lifecycle.Waits` keeps it until the next turn. Its task then stays
  open after the reminder. The agent itself still shows as at rest, as what runs
  may as well be a server that never ends.
- Which tasks belong together is stored and not worked out. `Jobs.home` picks the job when a
  task is given: the open one that its giver leads, or a new one. A job begun that way
  has no name of its own, and `Job.Title` is what its leader's window is called now.
  What a leader gives once all of that is settled is something new, unless a task from before comes back (`Jobs.regroup`). A job with a name
  also stays without tasks, and keeps a task that is given again.
- `floe job apply` sends one `ApplyJob` with the whole `JobSpec`. `Jobs.Plan`
  (`domain/job_apply.go`) says what that comes to, or refuses it, and `Jobs.Apply` does it. Who may is
  the collection's to say, and what becomes of a job that is there the job's (`Job.plan`, `Job.apply`).
  `Jobs.Handing` refuses to change a task that floe is typing to its agent just then, which the service sees. The
  client asks with `DryRun` first, as only it can find programs and make worktrees, and does so
  just for the agents that the plan opens. `service/apply.go` then opens their windows and waits,
  without holding up the actor, for `NoticeStarted` from each. Only then is there a job, if the plan
  is still the same. If one does not start, those opened are closed, and the client removes the
  worktrees it made.
- The client also keeps a job that was piped in as `.floe/jobs/NAME.yaml` (`cli/job_save.go`). It looks
  whether another is there before anything is opened, and writes only once the job was applied. The
  root is that of the checkout that holds the job's folder (`worktree.Root`), not of where an update is
  run, so that a job has one file. That it cannot be written is no reason to fail, as the agents are at work by then.
- The leader of a job with a name is told once that all of it is done (`Job.Told`, which is saved, so also after a restart), and again if tasks were added since, apart from
  the news of its last task, which it may have heard by waiting for it.
- A task keeps what its file says of `check` and `retry`, and the command, branch and folder of its
  agent. A job keeps its criteria and folder. The one `check` of a job file is a criterion without a name (`domain/criterion.go`).
- A check with a `before` is tried before a job is applied, by the client: `JobPlan.Prove` names those that are new, `cli/job_apply.go`
  runs them in the job's folder with a `check.Runner` of its own, as nobody has worked there yet and the user watches that
  terminal, and sends what came of them as `ApplyJob.Trials`. The rule is the domain's all the same: `JobPlan.Refuted` says
  what does not hold, and the service refuses a job without trials before it opens a window. `CheckEnd.Ran` tells a check that
  said itself how it went from one that floe ended or could not start, which shows nothing.
- The receipt of a job is `Job.Receipt` (`domain/receipt.go`): lines with an indent and a kind, made only from what
  floe recorded itself, which `floe job show` prints and the Jobs tab draws (`ui/jobreceipt.go`), so both say the
  same. An agent's report is no part of it. What feeds it:
  - `check.Runner` writes all that a check prints to a file of its own per run (`check/kept.go`), in the folder
    that the composition root gives it, which is `store.OutputsDir`. It keeps `keptEnds` of the start and of the
    end, and never fails a check over that file. `CheckEnd.Run` is a `domain.CheckRun`: when, how long, the exit
    code and where the file is. The domain keeps that record, with the task or criterion (`Trial` for the run
    before the work, which the client's runner made), and never reads the file. So nothing of it is in `jobs.json`
    but its path, and the actor does not wait for the disk.
  - `floe job output` asks for the job, and reads the file at the path itself: a command always runs on the
    machine of its server. A client that shows another machine's jobs could not, so the Jobs tab only says the
    command and on which machine to run it.
  - `store.Jobs.Save` removes the files that no saved job names, once they are older than `outputGrace`: a run is
    over before the job hears of it, and one from before the work before there is a job.
  - `Task.scopeEnded` keeps, each time floe lists what a task changed, what it found (`Task.Looked`: when, how many
    paths the task is charged with, whether all was as it may be, and what was frozen for it then) and adds the
    kinds of breach to `Task.Breaches`: of what its job froze, of what another job froze in its worktree, of its
    `touches`, and a link to a folder. The lines that the agent is told and those kinds come from the same switch
    (`Scope.breach`, `breachSince`), so the receipt cannot count by other rules than the gate, and `Scope.changed`
    spares what a task merged as they do. A receipt calls a task unchanged only if `Looked.Frozen` has all that
    the job has frozen now.
  - What floe found of a task outlives it: `Task.inherit` carries it to the task that takes its place when it is
    given again (`Task.Past` has how often, and the tries of before), and `Job.drop` leaves a `Dropped` with
    the job for one that is dropped.
  - What a file or an agent wrote goes through `receipt.text`: names are quoted, and each further line of a text
    is a `ReceiptMore` that begins with floe's mark, so none can pass for a line of floe's. `floe job apply`
    prints only what the job is held to (`cli.printHeld`), and `floe job show` the receipt.
  - `Job.Proof` (`domain/proof.go`) is its short form, from the same fields, with no times so that a job always gives
    the same text. `floe job proof --markdown` (`cli/job_proof.go`) puts it in a fence longer than any run of backticks in it.
  - When an answer that came from a window with an agent is taken, `answerService.answered` has the jobs log it
    (`Jobs.Answered`) if the one that asked has a task, one that is stuck included. That is `floe agent answer` alone, so the log does not
    claim what a leader typed to an agent in another way.
- A task whose agent says it is done is `TaskChecking` until its check passes, and a job whose tasks are
  all done waits for those of its criteria, which run in turn as they share its folder, and all of them also after one failed
  (`Criterion.State`, `Job.pending`). `Jobs.ToCheck` says which checks have to be running
  now, and `checkService` (`service/checks.go`) starts and stops them to match after every round, through the
  `CheckRunner` port. It keeps the order in which they came to be wanted and starts no more than `checks` in `floe.conf` allows. One that waits is
  still `TaskChecking` or `CheckRunning`: that it does is only noted on what clients are sent (`Job.MarkQueued`). So nothing has to remember to stop one when its task is dropped or given again. Each run has a
  `CheckID` of its own, and `Jobs.Checked` ignores what comes of one that is not the current run.
- What a task may change is the domain's to say (`domain/scope.go`): `Scope` has what its job has `Frozen` and what it
  `Touches`, as globs, and `Scope.Breach` the paths that may not have changed. Git only reports paths, behind the `Worktrees`
  port, which is shaped as `CheckRunner` is and which `adapter/worktree` implements (`worktree.Git`), so the actor runs no git
  and never waits for it. `treeService` (`service/trees.go`) asks two things through it. Right before a task with a worktree
  is typed to its agent, the commit that is checked out there (`TreeHead`), which `Jobs.Ground` keeps as `Task.Base`, also
  over a restart. One that is held to a scope stops if its worktree has changes by then, as nobody could tell them from its own.
  And once the agent says it is done, what differs from that commit (`TreeChanges`): the task is `TaskChecking` with
  `Scoping` set, `Jobs.ToScope` says which such requests have to be running, and `Jobs.Scoped` takes what came of one. A breach
  is a `CheckFailure` with `Scope` set, and from there on all is as after a check that failed. Otherwise the task's check
  runs, under a new `CheckID`, and once that has passed (`Task.Checked`) the changes are listed once more, as the check or
  the agent can have made more. A task keeps a `Base` only if its worktree was as in that commit, so that one without a
  scope at its start is never charged later with what lay there: `Job.Unheld` names those that so are held to nothing.
- `worktree.List` (`adapter/worktree/changes.go`) does not go by the index or the settings of the worktree, which its
  agent owns: skip-worktree, a clean filter, `core.fileMode`, `core.worktree` or `.git/info/exclude` would each hide a
  change. It never asks git where the files are: the root is the task's folder, which must hold a `.git` and, by its
  common git folder, belong to the repository in the job's folder (`TreeRequest.Repo`). Git gets none of the server's
  `GIT_*` variables, that root as `GIT_WORK_TREE` and a few settings pinned. It reads the base commit and `HEAD` from
  the store and what is staged with `ls-files --stage`. The files it walks itself, following no link, and compares each
  with the base by size, kind and the hash that git would give its bytes, so a path of the base that the walk does not
  come by, as behind a link, has changed. Git only says which of the new files are ignored, with no index and with one
  file of rules made from the `.gitignore` files of the base commit (`rooted`), so no rule added since hides any. A
  changed path that is a link to a folder is also reported as such (`TreeResult.Links`), and is a breach whatever the
  scope, as nothing looked behind it. Git runs in a process group of its
  own with a `WaitDelay`, so that the limit holds whatever it started. Each answer also says what is checked out
  (`TreeResult.Branch`), and the domain takes only the task's own branch for its work, as that is what gets merged: a
  commit left on the branch while another is checked out would pass otherwise.
- Git that floe runs never goes into a repository inside the folder it is asked about (`worktree/guard.go`). An agent,
  or a sandbox, can make one in its checkout and stage it with `git add`, and a plain `git status` outside then obeys
  that repository's own config: the program that its `core.fsmonitor` names runs as the user. So every git of
  `adapter/worktree` is set to watch no files through a program, to take a repository inside for a folder that it does
  not look into (`diff.ignoreSubmodules`, `submodule.recurse`), and, where the server runs it, to run no hook, as floe
  lists a submodule by running git in it. `worktree.EnsureGuarded` is how a worktree is made for a repository that a
  sandbox works in. Which repository a folder is of, the adapter does not find out there: `cmd/floe` hands it
  `sandbox.RepositoryOf` as its `worktree.Ask`, which goes by the lines `root`, `project` and `write` of `fsb --dry-run`,
  and `held` in `guard.go` is the one way from a request for a sandbox to the folders that git runs with
  (`GIT_DIR`, `GIT_COMMON_DIR`, `GIT_WORK_TREE`) and that `plant.go` writes in, through no link. No git writes there:
  see `own` and `plant.go` for how files, a branch and a worktree come to be. `floe agent start --worktree` asks the
  server first (`domain.PlantTree`): it settles whether the window will be in a sandbox, and if so makes the worktree
  the same way, so the client's own git (`worktree.Ensure`) is only for a window outside. The same answers place a job's
  file (`cli.placeOf`) and the branch that a sandboxed window shows (`terminal.Options.HeldHead`).
  `archtest/sandboxgit_test.go` lists every function that starts git and every call of the user's own way from outside the
  adapter, and fails for one that is not listed. It goes by names in the source: it does not follow whether a request
  is marked as a sandbox's, nor see git started through a shell or files of git's read without it.
  The branch that a window shows is read from `HEAD` by floe itself (`terminal/git.go`), with no git at all.
- A task may merge the work that it builds on. When floe finds a task done after a listing, it keeps the commit that
  its branch was at (`Task.Tip`, from `TreeResult.Head`), which no agent can make up. For that, a task that is held to
  nothing is listed too if one that is limited comes after it (`Jobs.awaited`), and then nothing that the listing says
  fails it. A request for a task that is limited names the tips of all tasks before it (`Task.before`, `TreeRequest.Merged`),
  and the adapter runs the same listing against each (`TreeResult.Merged`). A changed path that does not differ from one of
  those commits, in what is committed, staged and on disk, is that task's work (`TreeResult.asMerged`): `Scope.Breach`
  and `BreachSince` leave it out, unless it is frozen. The rule is on content alone, so it does not matter how the
  work came there, and what else is merged or rebased in is charged as before. Each such commit costs one more listing. For a file that two
  earlier tasks changed, the adapter also has git merge the known tips, one after the other (`worktree.MergeOf`, `git
  merge-tree --write-tree`), into a store of objects that is gone afterwards, and reports what differs from that as
  one more `TreeMerged`, with the paths git could not merge among them. To the domain it is one more commit to be as.
  The files that git put together from more than one side are read again and hashed in every commit it went by
  (`readAgain`), as the merged file would else be made of a forged one. On floe's own 900 files a listing takes a
  quarter of a second, and one against three earlier commits with their merge under two.
- What that listing still rests on. The base commit's id is floe's own record, and nothing that git's store says is
  taken on trust from there: the commit, every tree below it, `HEAD`'s and the `.gitignore` files are read with
  `cat-file --batch` and each is hashed again to the id it was asked for (`objects`), as git does not check all that it
  reads and the agent can write a file into the store under any name, loose, packed or through `alternates`. `HEAD` and
  the index are the agent's: `HEAD` is what is judged, and the index only ever adds changes. A submodule is not skipped:
  its folder is empty, or the same listing is run in it against the commit that the base names, or all in it is new.
  The one call in which git looks at the disk says which new files are ignored, and can only take paths away: it gets
  the rules on its input and an empty index as `/dev/fd/3`, both files in `TMPDIR` that are unlinked before a byte is
  written, so that only one who opened them in that instant could change them, and whoever can do that as the same
  user can write floe's saved jobs as well. A folder that cannot be read fails the listing unless a rule of the base
  ignores a folder above it. Files are opened without following links or waiting for a pipe, and what counts is the
  file that was opened. The cost: every file of the base commit is read and hashed at each listing, twice for each time
  an agent says it is done, about two seconds for 30000 small files. What it does not hold against is time: the check
  runs in the agent's own worktree, between two listings, so a process that changes a file for the check and puts it
  back is not seen. A check on files the agent cannot write, such as a scratch checkout, would close that. Requests are numbered with the checks, so that what comes of an old one
  is not taken for another's. Whether the job's folder is in git at all is asked by the client, which has `jobfile.Place`
  say the line.
- What a job is held to is the user's to change once the job is there, and that rule is the domain's too
  (`domain/authority.go`). `Job.Authors` says who last set its criteria, what is frozen and its `Decisions`, the user or
  an agent, and is saved with the job. `Jobs.Plan` refuses a spec from an agent that has any of the three otherwise
  than the job, or where the job has none (`Job.overreach`), its leader and one that takes the job over included. A spec
  that leaves one out says nothing of it. `JobPlan.Sets` is whose each becomes, and `Adopted` what the user makes
  their own unchanged, by applying what an agent wrote. `Jobs.DropJob` refuses an agent a job that is `Guarded`, of
  which any is not an agent's own, as it could begin the job again with less. A job from before this was kept has
  `NoAuthor` for what it has: floe says of that neither that the user set it nor that an agent did, and guards it.
- What is frozen follows the worktree, not the job or a task's name. `Jobs.Scope` (`ScopeIn`, which the commands
  use too) adds what every job has frozen that has or had a task in the task's worktree (`Job.worksIn`), and
  keeps which job that was (`Scope.Others`), for the texts. A task has two commits. `Base` is where it began
  itself, and `First` where the work in its worktree began, if a task was there before it: `Job.apply` sets that
  from the task there or from `Job.Bases`, which keeps it for tasks that were dropped (`Job.footing`), and
  `Job.plan` refuses the task if it is not known. Such a task is grounded anew, and floe asks git for what
  differs from both commits (`TreeRequest.First`, `TreeResult.FirstPaths`). `Scope.BreachSince` holds what is
  frozen against `First`, whoever changed it, and what the task touches only against `Base`, so that a second task
  is not charged with the work of the first. `Jobs.hold` has a task that is given by hand, by anyone and into
  any job, go on in the worktree that its agent works in if something limits that (`Jobs.settle`): that of the
  agent's newest task, by pane or folder, with its commits and its `Touches`, or that of a dropped task in the
  agent's folder, as `Bases` keeps no agent. It refuses an agent a limited task for an agent without a
  worktree. All of this ends when the job is dropped, which for a guarded one is the user's to do. What it does
  not close is a new branch made from one where something frozen was changed: nothing is compared with a commit
  of the job.
- Who applies is what `jobService.giver` says, as for every command about jobs: the agent in the pane that the
  command names, if one runs there, and else the user. The pane is the client's word, from `FLOE_PANE`. The server
  does not know which process is at the other end of its socket, so an agent that runs floe without that variable,
  or types into a shell, passes for the user, and `Authors` then says that the user set it. The rule keeps an agent from weakening a gate in passing, not one that
  sets out to deceive: agents run as the user. The checks of a `Guarded` job keep the environment of the user's
  apply (`jobService.apply`), so that no agent's `PATH` decides what `make` is.
- What a job with a name has taken is counted in one place, `domain/cost.go`, and worded by nobody: `Job.Cost` has
  how many tasks it began with (`Planned`, set by the first `Jobs.Apply` or `Jobs.Give` that brings it tasks), how
  many it has, its agents (`Crew`, each that `Job.seat` took in, once, also after its window closed or its task was
  dropped), how often a task was given again (`Regiven`, counted where `Task.inherit` counts `Past.Times`, and kept when such a
  task is dropped) and since when (`Begun`). Tasks that were dropped are counted as the receipt lists them, from `Dropped`. All are saved with the job, and
  `Job.recount` has a job from before that count from the tasks it has. `Jobs.Tidings` adds the line to what a leader
  is told of a report once the job has had more tasks than it began with (`Cost.Grown`), and never to a task. It only
  tells: nothing is refused by it. A leader's texts (`Job.Charge`, `Jobs.Tidings`, `Job.Outcome`) point back to the
  plan and the goal, as the skill does.
- Decisions are typed where the goal is: `Jobs.Brief` has them for each task and `Job.Charge` for a leader that is
  opened (`Job.settled`). One that takes a job over reads them in what `floe job apply` prints.
- `Task.Tries` counts what failed against `Retry`, in `Task.tryAgain`. After a failure the task is at work again with
  `Untold` set, until floe has typed `Jobs.Setback` to its agent.
- A failed turn counts too, for a task of a job with a name (`Job.turnFailed`, in `domain/retry.go`). By its
  [kind](#which-kind-of-failure-it-was) the task stops or gets a `RetryAt`. It is `TaskWorking` all the while, so that all
  that holds for one at work does, a restart included. `jobService` remembers which turn failed (`failedTurn`) and goes by its ID, as the end of a turn can be
  heard before its start, and so that none counts twice. What the agent did since is `TurnView.SinceFailure`. If it has had
  another turn, the retry is off. Its try is given back only if someone wrote to the agent (`driverService.wroteSince`), or one that keeps failing by itself
  would go on for ever. If the agent or its
  conversation is another, the task stops. Otherwise floe types `Jobs.Resumption` once it is time and the agent can be typed to.
- Whatever floe has to say of a task at work, it stops the task instead if a draft is still in the window by then
  (`Task.say`), as that would be sent along. It goes by the text that was typed and the enter after it, so a
  draft that was deleted counts still, and one that was fetched with the arrow keys does not.
- What floe types can be held until the agent reads keys. `jobService.say` gives `driverService.sendWhile` the
  reason to type it, which is that nothing has become of the task by then (`Jobs.Stands`).
- Until its task has stopped, the failure of such an agent does not show: `agentService.hold` has its window say that it is at
  work, before anything is published, so the sidebar, notifications, the list of what happened and scripts all agree. Only
  what the job is told of an agent at work goes by it as it is (`actual`). If that changes what shows, `mindTasks` looks at the jobs again, as
  the agent's next task can be waiting for it.
- The same hold (`heldRest`) keeps an agent at work that rests after it said that its task is done, while the task is
  `TaskChecking`, `Scoping` or not, and then until it has heard of a failure (`Untold`): `Jobs.Awaited` names those panes.
  It begins once the agent rests and ends with its next turn, or as soon as it shows as anything but at rest, for one that
  does not tell its turns apart, or when the task is over. So the agent is never seen to be done between a check that
  failed and what floe types of it, and calls the user once, when the task is done or has stopped. `Agent.Checked` is set
  while floe is still looking, and `Session.SetAgent` then has `Agent.Message` say `checking`, the word of the task's state,
  which is all that the clients show of it: no row of the sidebar has room for it. The leader is not held.
- A task with a reviewer (`Task.Review`, the rules in `domain/review.go`) is `TaskReviewing` once its check passed and
  the second listing found nothing: `Task.passed` is the one place that says whether a task is done or its review
  begins. `Task.Round` is the review that goes on, in phases, and `Task.Reviews` what is kept of those that ended,
  which is all that the receipt has of them. Nothing new crosses a port:
  - The checkouts are two more kinds of request on the `Worktrees` port, `TreeScratch` and `TreeDiscard`, which
    `Jobs.ToScope` and `treeService` keep running as they do the listings. `worktree.Git` makes one
    (`worktree/scratch.go`) as a repository of its own in the folder that the composition root gives it,
    `store.ScratchDir`, with the objects of the task's repository as its alternates and nothing else of it: no
    branch, no remote and no hook. It is not a git worktree, as one shares the refs, so that a reviewer could move
    the task's branch from it. With no commit in the request it first lists the task's worktree, and makes the
    checkout of what is committed there, whatever else lies in it. It removes only
    folders of its own run, and what earlier runs left when it starts. `treeService` remembers the folders that
    git made and has those removed that `Jobs.Scratches` no longer names, so that a review which ends in any
    way, a dropped task included, leaves none.
  - The reviewer's window is opened by the actor as those of a job's agents are (`Service.openBeside`, `createWindow`),
    with `Task.ReviewArgs`: the client found the program when it applied the file (`ApplyJob.Reviewers`), as for
    `Agents`. `Task.mindReviewer` has it typed `Jobs.ReviewBrief` once the agent reads keys, and reminded once.
    `jobService.reviews` kills the panes that `Jobs.Reviewers` no longer names. The reviewer is `Hushed` when it rests.
  - The reviewer answers with `ReviewTask`, which `Jobs.Review` takes only from the pane of the reviewer of a task.
    That is the client's word, from `FLOE_PANE`, as who applies is.
  - The command of a finding runs through the `CheckRunner` port: `Jobs.ToCheck` names it once git has made a
    second, clean checkout (`Round.Proof`), and `Jobs.Checked` hands what came of it to `Task.proven`. Only a run
    with `CheckEnd.Ran` that failed counts, and then goes the way of a failed check, with `CheckFailure.Review`
    set, so that the retries, the hold of the agent and what is typed are those of a check. `Finding.Run` keeps
    the run as a task keeps that of its check, and `store.Jobs` keeps its file.
  - Work that is not committed goes back to the agent like a breach, but only what floe finds before the task's
    check runs: a task with a reviewer is always looked at then, and again after its check, whether that passed
    or failed (`Task.Failing`), with `TreeRequest.Uncommitted`. `Task.looked` tells the two apart, `Task.Committed`
    keeps a restart from taking what the check left for the agent's, and `Task.Left` is what the receipt counts
    and what is not held against the agent the next time.
  - The window of a reviewer has to open within `ReviewerOpenGrace` of `Task.ReviewBegan`, which is saved and
    outlives a restart: `jobService.openReviewer` gives up after that if the session has no room for a window.
    A reviewer that opens is counted among the job's agents by `Job.seat`, as every other is.
  - A reviewer that is lost is replaced once (`maxReviewers`), and then the task is done with `ReviewMissed`, as it
    is when a reviewer is overdue (`MaxReviewTime`) or `MaxDismissed` findings did not count (`ReviewWaived`).
    `Task.Unreviewed` is what the receipt, the Jobs tab and the leader's tidings go by, so that no task passes for
    reviewed that was not. After a restart `Jobs.Restore` has a task that was `TaskReviewing` checked again, and
    returns the reviewers, those that waited included, whose windows `jobService.restore` closes.
  - `Jobs.Awaited` gives the state for which an agent is held at work, and `Agent.Reviewed` has its message say
    `reviewing`.
  - The reviewer whose finding counted is kept: `Task.proven` sets `Task.Finder`, `Task.FinderDir` to the
    folder that it was opened in, where its program runs, and `Task.FinderLast` to the checkout of the round of
    that finding, where it stands. `Jobs.Reviewers` and `Jobs.Scratches` go on naming them, so that neither its
    window nor those folders go, and the checkout of a round between the two does. `Task.FinderRead` is the
    task's text as that reviewer was told it: `Job.reviewAgain` types the text again if it is another by then,
    and says from the `Fate` of its last finding that the task was given again and by whom. For the next round `Task.openReview` goes by whether
    an agent still shows in that window, and then `Jobs.ReviewerKept` makes it the round's
    reviewer with `Round.Again`, for which `Jobs.ReviewBrief` is another text, with the fresh checkout to go to.
    Otherwise a new one opens, and `Jobs.ReviewerGone` ends the wait of the first. `Task.inherit` carries the finder to a task that
    is given again in the same worktree, and `Task.reviewOver`, a closed window and `Jobs.Restore` end it
    (`Task.noFinder`): the folders are not saved, so after a restart a new reviewer opens.
  - What a reviewer says of the task's limits is in `Verdict.Paths`. No exit code and no diff can tell where a
    problem is to be put right, so `Jobs.Review` goes by those: `Scope.againstLimits` holds them to the globs
    that hold the agent, and a finding against them is refused before any command runs, with an error that is
    the one time the reviewer is told. It counts as dismissed (`Reviews.Refused`, `Reviews.Refusals`) and so
    towards `MaxDismissed`. `jobService` marks the state as changed though the command failed.
  - `Finding.Fate` is what became of a finding that counted, which `Task.reviewOver` settles from the outcome
    and the commit alone, and `Reviews.unsettled` notes on the way that the task was given again or stuck.
    `Reviews.settled` gives the findings of an earlier floe theirs when they are loaded, those of dropped tasks
    too. `PassedLater` is all that floe knows of a later commit: the receipt does not call it put right.
  - What an agent does for a task that is `TaskStuck` is an `Answered` with `Decided`: `Job.decided` is called
    from `Jobs.Give`, `Jobs.Drop` and `Jobs.Apply`, the three things that floe sees itself, and keeps the report of
    the task as `Answered.Stuck`. The user's own doings are not kept there.
  - A task that is done after a review has the commit that was reviewed as its `Tip` (`Task.reviewOver`), and
    not the one that floe saw when it looked at what changed, so that a later task is told to merge what a
    reviewer saw. What reviewers found outlives the task as the rest of what floe found does: `Task.inherit`
    keeps `Reviews.past`, which is the counts and the findings without how the last review ended, as that was
    said of other work, and `Dropped.Reviews` keeps all but the files with what the commands printed. In the
    receipt, what a reviewer wrote and the command go through `receipt.text`, so that their further lines are
    marked as the lines of any text that floe did not write.
- A retry is due by the time of day, and floe looks every minute (`Task.retryLook`), as Go's timers can stand still while the machine
  sleeps, which is what it does during many a usage limit.
- `retryHaste` shortens these waits in the binary that the end-to-end tests build, with the tag `hastyretry`. It is a tag
  and no variable of the environment, so that no floe that anyone installs can be set to it.
- `adapter/check` starts a check through `nice`, whose process the shell then takes over, so that nothing of it ever runs at
  normal priority. It runs in a session of its own, so that it has no terminal, and ends it by the session and not
  just the process group: tools such as `timeout` make a group of their own. What left the session is followed by
  parent (`process.Family`), looked up before the first signal, as a child of one that has ended is nobody's.
  So what has detached itself wholly, as a daemon does, stays. Processes are told apart by when they started too, so
  that none is signalled that got a used ID. If a check does not end within seconds of being killed, such as one that
  runs as root, it counts as failed and is left behind, so that it holds up neither the next one nor floe's stop. It takes away the variables that say which
  window a program is in. The environment is that of whoever applied the job last. As it can hold secrets, only `checkService`
  has it, in memory, so after a restart a check gets the server's.
- What an agent asks about its task is for its leader, and so is what it asks in the rest of the turn in
  which it said that the task is over (`Jobs.AskAbout`). Whose a question is follows the same pattern as what a
  job wants done (`domain/asking.go`). `questionService` (`service/questions.go`) sums up as an `AskView` what it saw: since
  when the question is asked or unread, how its leader gets on and whether that was told. `AskView.Decide` says in an
  `AskRuling` whether it is the leader's or the user's, whether the leader is to be told now and when to look again, and the
  service carries that out and keeps the `Standing` for the next time. That is done
  anew in each round, so none can be lost with a leader, and marks the window (`Agent.AsksLeader`). The agent stays `AgentBlocked`, so nothing is typed into its dialog. `Agent.ForUser` is
  what the user sees at a glance instead. `agentService.asked` says whether it is surely a choice, both here and
  for whether an agent may answer it.
- An agent that comes to rest with its task done is `Hushed` too, as `Jobs.Hushes` says, if it has a leader. That
  hears of the task, and calls the user as it rests itself. One that is stuck, or that rests without a word, calls as ever.
- One that its leader left unanswered, or that was asked longer than `questionPatience` ago, loses that mark but is `Hushed`:
  it shows as asking and calls nobody. `Agent.Calls` decides on notifications, in the service and in the UI.
  What is known of a question goes by its ID, or by what the agent waits for until floe has read it. So the user is
  called for it once, however often it changes hands.
- A leader is told of a question once. The exceptions are one that never began a turn on it, which is told
  once more before the user is called, one whose turn failed on it and one in a new conversation.
- `Jobs.handed` is the task each agent was last given. Its word, and its going on
  after it was stuck, are about that one and no older one, unless it names another. All that floe types about a
  task has its number (`Task.ref`), as the check of an older one can fail after the agent was given the next, which
  can have the same name. A word that can be about either is refused.
- Coming to rest says nothing about a task being done, so only the agent's word
  makes it that. The waits before floe acts on a rest are `TaskGrace` and, after
  someone interrupted the agent, `InterruptedGrace`.
- An agent leads one open job at a time (`Job.Open`, `Jobs.mayStart` and `mayReopen`). `Jobs` checks
  that, as it knows the jobs, and `Server.MayLead` and `MayWorkFor` (`domain/leading.go`) how deep the
  tree of agents gets, as only the windows say who works for whom. `Assign` moves nobody against
  those. An agent's word that it is stuck after all is never refused, so two jobs of one leader can still
  be open, as they can in a `jobs.json` from before these rules. Both then go on, and the sidebar counts them
  together. It lists those deeper than `deepestLevel` with the ones they work for.
- Clients that watch get every job with its tasks in `JobsChanged`, with long texts cut
  short. The client puts them with their agents itself: `ui/jobs.go` places those agents
  in the sidebar and `ui/joblist.go` is the
  tab of `ctrl+b w`. A window
  remembers the leader of its agent (`Window.Leader`), also over a restart. That is only
  ever assigned (`Server.Assign`), by `floe agent start --helper`, with a task or with a job from a file, and never
  worked out from who started whom: whoever is asked to start an orchestrator is not whom
  it works for. The sidebar goes by nothing else, for as long as both have a window.
- `jobs.json` is saved with the sessions, by the same goroutine. A window is found
  again after a restart by its session and number, as those are kept, so an agent
  whose conversation is brought back can still end its task. A task that changes state is saved at once
  (`jobService.takeStanding`), not after `saveDelay`, as a crash saves nothing on the way out. A job
  that was done before floe ran checks is not checked (`CheckOver`). `store/jobs_v1.go` reads the file of floe up to 0.25, where
  a task was a job, and puts together what belonged together. Version 2 had one check for a job, which is read as its only criterion.
- floe's own text would send what someone has written in the agent's window along
  with it. `activityService` notes text that was typed and not sent, and `driverService.openFrom` keeps
  away from it for `draftGrace`.
- `ShowTask` with `Wait` is answered once the task is over or stuck. If the agent that gave
  the task waited, it is not told again: the service says who asked, and `Jobs.Reported` whether that is the
  leader. `ShowJob` is the same for a whole job (`Jobs.ReportedAll`). It and
  `DropJob` can be about a task, for agents that learnt floe when a task was called a job:
  `Jobs.FindEither` says which a name means.

### Jobs after a restart

This is for a server that ended, and its agents with it. Over [an upgrade](#upgrading-the-server) they run on, and so do the tasks.

`Jobs.Restore` keeps the state of each task, and marks those waiting, at work or stuck as `CutOff` (`Recovery`, in
`domain/recovery.go`). A check or review begins again. What becomes of a task that was cut off is decided like all else, by
`Jobs.Decide` from what shows in its window, so that running it again does nothing twice:

- `AgentView.Return` says whether the agent that shows is back in the conversation it had. `persistenceService.returned`
  works it out from the conversations brought back and the one that the agent says it is in.
- An agent that is back is typed `Job.carryOn` once it rests. Where none came back, `driverService.enter` types the command that
  started it (`Task.CommandArgs`) into the restored shell, and the new agent gets `Jobs.Brief` with a note of the earlier work.
  A task without a command stops.
- `Task.Recovery` moves on with each step (`Jobs.Revived`, `Jobs.told`), which is what keeps it from being taken twice. It is not
  saved: another restart cuts the task off again.
- `Task.Revivals` counts how often a task was brought back, and is saved. A turn that went well, a new state by the agent's word, or
  giving the task again sets it back. At `maxRevivals` the task stops instead (`noFurther`), or one that crashes floe would do so for ever.
  Its leader is told to ask the user what becomes of it (`Task.askTheUser`). Nothing enforces that, and floe never pauses a job by itself.
- Only `Restore` marks a task `CutOff`. `jobService.noteAgents` notes that an agent showed in its window since
  (`Jobs.AgentSeen`), also while its job is paused. So an agent that exits while floe runs is not started again.
- `Jobs.LostLeaders` are the leaders that have yet to show. One that does not within `InterruptedGrace` loses its jobs as if its
  window had closed. One that does is told `Jobs.RestartNews` once, when no task is `CutOff` any more but those that wait or are stuck.

### The model of agents

`internal/agent` is floe's own model of agents, which knows no harness, and which
harnesses are translated into.

```
Agent         a logical worker, and who spawned it
└ Execution   one run of it: on a harness, perhaps inside another's
  ├ Turn      one stretch of work: completed, failed, interrupted or over somehow
  │ └ Tool call
  └ Request   input, permission or who knows what, that only a person can give
```

- An agent outlasts its executions, one of which can be live at a time. It is
  exited without one, and another brings it back. Only `AgentRetired` is for
  good. A new execution is the same agent only where that is known, never
  because it looks alike.
- Who spawned an agent never changes, and is not whose execution it runs
  inside. That can be another agent's execution, as for a background subagent,
  or one turn of it, as for a subagent the turn waits for.
- What ends takes all inside it along, and nothing that ended opens again:
  executions and turns are numbered upwards, so late news of an old one is
  refused. If a turn was wrongly taken for over, what follows is a new one. Only
  how a turn ended can still be told where that was not known.
- `Roster.Apply` is the only way to change anything. It returns every event
  that came of the one it was given, which are the history: the roster keeps
  only what is current.
- What is not known is said to be so, and never put down as the likeliest:
  `ExitUnknown` for an execution, `EndUnknown` for a turn (`TurnOver`) and
  `KindUnknown` for a request (`AttentionRequested`), which shows as
  `StatusNeedsSomeone`. `RequestResolved` is for an answer someone is known to have
  given and `RequestWithdrawn` for a request that went without one, as when its
  turn is cut short. `RequestClosed` says only that it is no longer open.
- Status is worked out from what is open. `Agent.Status` is about one agent;
  `Roster.TeamStatus` is about it and all that runs inside its execution, and
  leaves out agents it spawned that run on their own.
- A completed turn does not say that the work is done, which is not for this
  model to know. Nor is a parent about to wake for a finished subagent, which is
  why what shows waits a moment.

`internal/lifecycle` feeds that model. An adapter puts what it hears or sees
in the words of an `Observation` (who, when, which turn, and a claim such as
`TurnEnded`), leaving out its harness's quirks but not judging what it means.
One without a claim, or whose claim says nothing that can have happened, such as
an end without a reason, is refused as `ErrInvalid` before anything is changed:
clients send these, and a mistake in one must not reach the model. Then:

- The correlator says whose it is. A process, by its PID and start time, is one
  execution, unless the adapter says that several agents share it, as in a
  server: then each is a conversation in it, and all end with it. Failing a
  process a conversation tells, then a window with one agent in it, and
  otherwise nothing does: it never guesses. An execution whose process
  is gone gets no more news. One that ended with what it ran inside, while its
  own process did not, comes back with its next sign of life.
- The turn tracker says which turn it is about. Only something beginning can
  open a turn, or bring in a child, as news of an end can come long after. A
  harness's own ID for a turn settles most of it; without one, only a prompt
  opens a turn. A new turn ends the one before it if no one said that it ended,
  which leaves open how: the end may only have gone unheard.
- Without an ID, an end that comes while nothing goes on is either that of a turn
  whose prompt is late, or the last one's, said again. An older prompt that comes
  after it is taken for that turn's, which is over at once, or it could look
  busy for good. If it was not, the next tool call shows that the turn goes on.
- Nothing waits to be put in order. Each observation is judged by when it
  happened, and ends are remembered, so that a beginning they overtook is known
  to be late. IDs may be used again: what begins after such an end is new. What
  begins at the very instant of an end counts as before it, but for a turn: that is
  a new one if its beginning is heard after the end, as one hook can say both.
- An execution that starts again does not take up news from before the last one
  ended. Only that its process is gone counts whenever that was.
- A call that has only its tool's name for an ID may be one of several that are
  open. An end then ends one of them, and what is asked about such a call is settled by
  the end of the last, as nothing tells which one asked. The other way round, a
  question could look answered while the agent waits. An end that goes unheard
  leaves it to the turn's end, the answer or the screen to settle that.
- A child is made by its ID, not by its parent's announcement, which only gives
  it its details. It is taken to be waited for unless said to be in the
  background, and then ends with the turn it began in. If none was known to go on,
  as when floe first hears of an agent in the middle of one, it ends once its
  parent is next said to have ended a turn or to rest.
- Children can have their own, to any depth. Whose a child is, the harness says
  (`Origin.Parent`), or the only agent of the process that announced such a one.
  If two did, or none, it counts as the lead's, whose process it is. Once its
  parent is known after all, it goes on inside that by a new execution, with all
  that was open in it; `SpawnedBy` stays what was known when it came. A parent
  that is the child itself or below it is not believed, and the child stays where
  it was. Every such claim goes through `setParent`, which keeps agents a tree.
- A child is over once its work is, so what it left in the background cannot run
  inside it and runs inside the lead instead. That goes on if the child finished,
  but not if it was stopped or lost, as nothing may tell of it again. Whether a
  child still runs is for its own parent to say (`ChildrenLeft`), and for the next
  one up only once that is gone.
- What is over is remembered for as long as an ended agent is, and all older news
  is late from then on. So forgetting brings nothing back, and nothing piles up.
- An agent can also say no more than what it does now, which is `NowIs`: a
  level, where every other claim is an edge. The lifecycle has happen what must
  have, such as a turn that starts or a request that is settled. The latest one
  counts, and an older one is late. It adds nothing to a request that something
  tells more of, and does not say how a turn ended or a request was settled.
- Several calls can ask at once in the same words. Requests without a name of their own
  are told apart by their call or its mark, and one that says neither is taken for any
  in the same words, as a harness can tell of one request twice.
- `Reports` is what an agent has been known to tell of itself, for whoever has to
  judge what its silence means. Events are for an adapter that follows its harness
  through its whole life, so the first one, whichever it is, is taken to mean that
  it will tell of the rest too. A state is only known to be told once it was. So
  an adapter for a harness that tells just some of it, such as the end of each
  turn, should say `NowIs`. One that tells of all but how some turns end, as many
  do when they are interrupted, says so with `EndUnsaid` on each `PromptTaken`,
  and then the screen may end a turn even by a guess.

Both packages have to hold for any harness, not only those floe knows. So the
tests of `lifecycle` put the same made-up histories through harnesses of
different shapes, such as one process for all agents, no IDs, or nothing but
prompts and ends, and expect the same to show. A harness that fits none of these
is a new shape there, and never a special case in the model.

The first adapter is `ClaudeObservations` (`adapter/hooks/claude_observe.go`).
It is a plain function from one hook to what it says happened: it remembers
nothing, and the time, process and window are for the caller to add. Its tests
replay real sessions (`testdata`). What it absorbs of Claude Code's:

- A turn's `prompt_id` is its ID, but a subagent's hooks have the parent's and
  `SessionEnd` one that no turn had, so those are dropped.
- `PermissionRequest` does not name its call, so both carry a mark made of the
  tool and its input. The notification that follows after six seconds may be
  about a subagent without saying so, so it only reminds: `StillWaits` adds
  nothing to a request that is known, and never opens a turn.
- A subagent's hooks have its ID, also those of its own Agent calls, so what it
  starts is known to be its.
- `Interrupt` (since 2.1.335) is how it says that escape ended a turn.
- A subagent that is stopped has no `SubagentStop`: the result of `TaskStop`
  names it. `Stop` lists what still runs in the background, so the end of any
  other that went unheard is known by then (`ChildrenLeft`).
- A teammate of an agent team (experimental, 2.1.290 on) is a subagent that takes
  one message after another: `SubagentStart` begins each, `TeammateIdle` ends it,
  and the Agent tool's result, `teammate_spawned`, says that it goes on behind its
  lead. `Stop` lists it by the ID of its task, which may not be the one its hooks
  have, so while one runs that list says nothing of who is gone. The teammates of an older
  version, whose result names them otherwise, are as they were: subagents that
  end with their lead's turn.
- A form or a link of an MCP server's has hooks of its own (since 2.1.76):
  `Elicitation` as it opens and `ElicitationResult` once it is answered, long
  before its call ends. Neither names the call, and only some have an ID, so
  the request goes by one name, as Claude Code shows one at a time. Where another
  hook answers, `ElicitationResult` does not run, and the notification that the
  answer was sent settles it.
- Without those hooks a form, like a sandboxed command that wants the network, only
  has its notification, six seconds late, which names no call. The next result of
  a call settles them.

Where the installed Claude Code lacks some of these, floe leaves their hooks out,
and less is known: a permission asked for only shows with its notification.

`CodexObservations` (`adapter/hooks/codex_observe.go`) is the second, for hooks
that run `floe agent report --hook --kind codex`. Without them Codex is known from
its screen alone, which does not show that a subagent goes on once Codex itself
rests. Codex's (0.180.0):

- By default, one background server (`codex app-server`) runs the hooks of all
  its windows. It has the environment of the window that started it, so
  `FLOE_PANE` is wrong for the others, and it outlives them all. So a hook that
  such a server ran (`CodexShared`) names no window, only its conversation, and
  the window has to say which one it shows (see "Which window a conversation is
  in").
- It runs a hook only once the user trusts it, and knows it by its place in
  `hooks.json` and a hash of what it is. So `CodexCommand` must not change
  without need, and an install updates floe's hooks where they are rather
  than moving the user's.
- It passes over events that it does not know, so the install asks for no version.
- `SessionStart` comes with the first prompt, not when Codex starts, so until
  then it is known from its screen alone.
- A `turn_id` is that of the agent the hook is about, subagents included. Those
  always run in the background, and can be given more to do after
  `SubagentStop`.
- `PermissionRequest` has more in its tool input than the call does, so the mark
  is made of the command alone. Nor does Codex say that permission was given, and
  a command that it stops waiting for goes on with no `PostToolUse`. So what it
  asks is said with `AnswerUnsaid`, and counts as answered once the dialog that
  its screen showed is gone and nothing was asked since, though no rule for
  Codex's screen is sure.
- A subagent that is closed has no `SubagentStop`: the call to `close_agent`
  names it. Nor has one whose turn fails: the result of `wait_agent` says which
  of those waited for failed, were shut down or are gone. It leaves out one
  that was interrupted, which stays as running until Codex ends.
- With the second version of its tools for subagents (`multi_agent_v2`, off by
  default, read from its source and not run), a subagent has a `task_name`,
  which stands for what it does when it has no message, and the role it is
  asked to have is the kind its own hooks name, which tells two started side
  by side apart. These tools name an agent by its task and the hooks by an ID
  that no tool gives, so one that `stop_agent` or `interrupt_agent` ends still
  shows as running.
- No hook runs at the end of a turn that fails. `PostModelRequest` comes after
  each request to the model, and says when one failed, but not whether Codex
  makes it again, nor does the error's text. So a failed request only marks the
  prompt `EndUnsaid`: for the rest of that turn a screen at rest ends it, as for
  an agent that does not say when it stops. That end is not known to be a
  failure. The next prompt says it anew, so a later turn is not ended this way.
- `PermissionRequest` runs before Codex's own reviewer of approvals decides, and
  does not say whether that or a person will. Only a `permission_mode` of
  `bypassPermissions` shows that no person may be asked, so then nothing is
  said, and a dialog that comes after all is seen on the screen. With a
  reviewer and any other mode, the window needs someone until the call is over.
- `PreToolUse` comes before what asks about the call, with the very command that
  this shows. So that is all it takes to answer it. What asks about a patch names
  its files but not the changes, so floe does not answer that.
  Nor does Codex show in which directory a command would run, which can be any that the
  model names. The hook's `cwd` tells, so floe shows that (`QuestionItem.Dir`), and has
  no question without it.
- `/new` ends nothing. On leaving, a `SessionEnd` comes for every conversation
  there was, so the end of its process is what counts.

`AntigravityObservations` (`adapter/hooks/antigravity_observe.go`) is for
Antigravity CLI. Its hooks go under a name of floe's own in a file that maps names
to hooks. As its documentation has it (1.6.3):

- `PreInvocation` comes before every call of the model, not only the first of a
  turn. So it is taken as a prompt each time, which adds nothing to a turn that
  goes on.
- `Stop` says how a turn ended, a cancelled one included. One that ends at a limit
  of model calls or tokens counts as failed, so that what it said last is not
  taken for its answer.
- No hook tells of a permission prompt, so only the screen shows it.
- A subagent is a conversation of its own that names its root. Versions before
  1.5.22 do not name it, and floe then says nothing rather than take a subagent
  for the agent itself.
- Its server (`agy server`) runs the hooks of several windows and nothing says
  which, so floe goes by the screens of those.
- A hook has to print JSON, or it counts as failed.

`GrokObservations` (`adapter/hooks/grok_observe.go`) is for Grok CLI, whose source
(xai-org/grok-build, 1.0.45) says:

- It reads every file in its directory of hooks, so floe has one of its own there.
  It runs no hook that names an unset variable without a default, hence
  `${FLOE_PANE:-}` in `grokCommand`.
- A `promptId` is a turn's ID, but only prompts and ends carry it. The end of a turn
  that was interrupted can come after the next prompt.
- `Stop`, `StopFailure` and `StopCancelled` tell a turn's end between them. A few
  turns, such as one that is rewound, have none; for those there is `idle_prompt`,
  a minute later.
- What a subagent does has the subagent's session ID, and `subagentType` to tell it
  from the lead's. A permission prompt has neither, so whose it is stays open.
- `SubagentStart` has the description of every subagent, also of one that a loop
  starts by no call. It does not say whether the lead waits for it, so each counts
  as in the background until the result of a `spawn_subagent` call says otherwise.
- A `Stop` hook of the user's can keep the turn going, and `stopHookActive` is no
  help: it is false at the first `Stop`, which may be the one that is refused. So
  floe takes each `Stop` as the end, and the next tool call brings the turn back.
- That permission was given is not said. Calls are got ready one by one, so the next
  one tells that whatever was asked is settled.
- With a leader (`grok agent leader`), one process runs the hooks of several
  windows, and nothing says which, so floe goes by the screens of those.
- A command always starts in the hook's `cwd`, wherever the one before it went (tried
  with 1.0.45 and 1.0.116). Its card does not say so, nor that it runs in the
  background, so `GrokCall` tells both, and gives no call that has an argument it does
  not know.

Letta Code has no adapter but a mod (`adapter/hooks/letta_mod.mjs`), JavaScript
that Letta runs in its own process, which writes to `floe agent observe`. Its
events (`src/mods/types.ts` in letta-ai/letta-code, 0.34.117) come only for a turn
that finishes: one that is interrupted or fails has no end, and an approval no
event. Approvals show from its screen. The mod says with each prompt that the
turn's end can go unsaid, so floe also takes its screen's word that it rests. Its hooks in
`settings.json` tell no more, and one for `PermissionRequest` that succeeds allows
the call, so floe must never install that. A subagent is a process of its own, in
which the mod does nothing. No event tells of one, but what every handler gets has a
list of them all as they are now (`ctx.subagents.list()`, in 0.34.124, of which
ones that are over drop out after half a minute). So the lead's mod reads that with
each event and, during a turn or while one runs, twice a second, and says who is new
and who is done.

Maki (0.8.2) runs Lua plugins in its own process. Floe's (`adapter/hooks/maki`) is a
package in the directory for those that a user puts in place by hand, so the user's
`init.lua` stays as it is. `MakiObservations` (`adapter/hooks/maki_observe.go`) reads
what it says:

- A job of Maki's has no stdin, so each event goes through the environment to a
  `floe agent report --hook` of its own, one after the other.
- The plugin puts a layer around the slot `permission.prompt`, the only place that has the
  whole call. The layer returns what the one below it does. Maki skips a layer, with
  a warning, if its plugin lacks a permission that the tool has, so the manifest asks for
  all that tools can have.
- Nothing says that a prompt was answered, only that the session no longer waits
  (`SessionStatusChanged`), and it stops for an instant between two prompts. So if it
  waits again with nothing new asked, the plugin repeats what is not done yet.
- A turn that the user stops may have no `TurnEnd`. That the session is idle ends it.
- Of a subagent only a change is told, and floe hears of the session on screen alone.
  So when another comes to show, the plugin lists those at work in it
  (`maki.task.list()`, `TasksShown`), and the others count as gone.
- A subagent's `TurnComplete` names its task. It is left out, or what a subagent
  said last could pass for the answer of the turn.
- The calls of a `batch` or a script have no ID, so the plugin makes one up.
- Edits are not told in full: Maki's `edit` also takes an old text that is not
  quite what the file has, so what it replaces is not known beforehand.

Some have nothing that floe could install without being wrong at times:

- Devin CLI runs hooks for prompts, tools, permission and `Stop`, but its
  documentation has none for a turn that is interrupted or fails, nor says how to
  tell a subagent's from its own.
- Hermes Agent (1.0) runs the plugins of all windows in one gateway, which does
  not know the window. Its windows do report the conversation as Codex's do (OSC
  7577), so a plugin could work once `titleReader` reads that.

`KimiObservations` (`adapter/hooks/kimi_observe.go`) is for Kimi Code (2.11.0):

- Its hooks are `[[hooks]]` tables in a TOML file that also holds the user's own
  settings. floe reads just enough TOML (`adapter/hooks/toml.go`) to tell the
  tables apart and what their strings say, and adds or cuts out whole tables as
  text. It refuses a file that has its hooks in another form. Floe's hooks are known by
  their command, as Kimi Code rewrites the file and may drop comments. A plugin would
  need no edit, but has to be installed from within Kimi Code.
- Versions before 2.11.0 do not say which agent a hook is about, so a subagent's `Stop`
  looks like the turn's. Nothing is read from those but the end of a session, and
  floe does not install hooks for them. One event that a version does not know makes it
  refuse the file.
- `TurnStarted` and `Stop` come for a subagent as for the main agent, with `agent_id`,
  so those are the start and end of it. `SubagentStart` and `SubagentStop` name no ID,
  and the latter does not come for one that failed.
- `PermissionRequest` has the input that the call will run with and, in `display`,
  its whole path or directory. `KimiCall` (`kimi_call.go`) reads those for
  answering, and refuses a call with a field it does not know, as the dialog may not
  show that. What it knows the dialog to leave out goes in `ToolCall.Note`, which
  the question shows. Two open calls that look the same in the dialog but differ in
  that give no question, as Kimi Code asks about calls made at once in any order.
- `UserPromptSubmit` comes before another hook can refuse the prompt, and then no end
  follows, so only `TurnStarted` counts.
- Only what the `Agent` tool returns says which subagent a call started. Until then they
  are matched in the order of the calls.
- `TaskStarted` comes for all that goes on in the background, and for each subagent of
  `AgentSwarm`. A swarm's are the only tasks that are not `detached`, and theirs alone
  have the ID of the subagent, so that names it: "Review the packages #2 (explore)". One
  of kind `question` is a question asked in the background, whose call ended at once.
  No hook tells of its answer, so it stays until the screen shows no dialog or the turn
  ends.
- `Notification` can be installed, but 2.11.0 never runs it. A subagent that times out
  or is stopped has its turn cancelled, and `Interrupt` comes for that as for a person's
  escape.
- `kimi web`, `kimi server` and `kimi acp` run the hooks of all their sessions with the
  `client_type` of the terminal program, and Kimi Code names its process `kimi-code`,
  which wipes its arguments. So nothing tells such a server in a floe window from the
  agent, and its sessions are taken for that window's.

`MastraObservations` (`adapter/hooks/mastracode_observe.go`) is for MastraCode (0.52.3):

- `run_id` is not a turn's: a question, plan or request for a directory ends a run as `suspended`,
  and the answer starts another. That is one turn here, so the run's ID is not used
  as its name. Its `Stop` says `complete` for a suspended run, so only `AgentEnd`
  counts. `Stop` has a field `assistant_message` for what the agent said, but
  MastraCode never fills it (0.52.3, and 0.53.0-alpha.19), so `floe agent ask`
  reads the answer off the screen.
- If the user stops a turn that is suspended, there may be neither an `Interrupt` nor an
  `AgentEnd`, only a question that was `dismissed`. So that ends the turn, and if the
  user only skipped the question, the next `AgentStart` begins another.
- `PreToolUse` and `PostToolUse` have no ID for the call, and its name stands in.
  Requests do have one, and say when they are settled. But one ID can stand for several:
  whether it may ask a question, that question, and all that a program of the agent's
  asks to do. So a request is named by the ID and `permission_kind`, and the call that
  it is about, whose text answers are checked against (`mastracode_call.go`), by a hash of
  its input as well.
- Nothing without a `run_id` counts. Versions before 0.28.0 send none and do not say
  that a turn starts, and one that runs without its screen sends none either.
- A subagent is known by the call that started it. Its own calls look like
  its parent's.

#### Extensions that run inside the agent

Pi and OMP load JavaScript of the user's into their own process, so floe's part
there is an extension that writes to one `floe agent observe` for as long as a
session runs ([below](#agents-that-say-what-happens-in-floes-words)). The file is all
floe's (`ownFiles` in `adapter/hooks/files.go`), and is made of `extension_link.js`, which
both have, and `pi_extension.js` or `omp_asks.js` and `omp_extension.js`. OMP began as Pi, but their events
are no longer the same:

- Pi's (1.11.0) `agent_end` can be followed by a retry, so its `agent_settled` ends a
  turn. Versions without that get no events at all, as their turns would never end.
  Dialogs of extensions (`ui_prompt_start`) are the only thing Pi waits for. One
  that confirms is a request for permission, as Pi has it too, about the call that
  runs if there is only one. A screen that an extension draws itself (`custom`) is
  left to the screen rules: Pi says the same for a viewer or a loader as for one
  that asks.
- Pi's `before_agent_start` has the prompt of a run, also one that an extension
  sent (`pi.sendUserMessage`), and nothing comes for what is typed while it works.
  Its `input` has both and says whose it is, so that tells the two apart and gives
  a steer or a queued message as the last prompt.
- The note at the start of a session is a message in Pi's session, and every
  resume, reload or fork gets an extension anew. So it is given only when
  `buildContextEntries` of the session, which is what the model gets, has none.
- Pi has no subagents, but the package pi-subagents (0.91.0) does, and tells of them
  on Pi's event bus, as its `docs/observability.md` says. A run in the foreground
  has `task:subagent:lifecycle` for its start and end. One in the background has
  `subagent:async-started` and `subagent:async-complete`, and several of those come
  as a workflow: a run that only holds the others, with `subagent:child-status` to
  say which of its tasks each is. None of these has the task, so that is taken from
  the arguments of the `subagent` tool call where it is plain which one it was, and
  the agent's own description stands in otherwise. The background ones are Pi
  processes that load every extension again with `PI_SUBAGENT_CHILD=1`, in the
  window of the Pi that started them, so there floe's stays silent.
- The package @tintinweb/pi-subagents (0.27.0) runs its agents as sessions in Pi's
  own process, where floe's extension says nothing, as for any session but the
  first. It tells of every one on the bus, as its README's "Events" says:
  `subagents:started`, `subagents:completed` and `subagents:failed`, with the agent
  that started a nested one. Nothing there says which call started an agent or
  whether that waits for it, and the package's settings decide that too. So an
  agent is taken to be waited for by the one `Agent` call that runs with its
  description, until `subagents:created` says that it runs in the background, which
  comes after the start, or before it for one that is queued. Those of a workflow
  and those that no call fits are in the background. The end of Pi's session stops
  them all.
- OMP's (19.8.12) `agent_end` says itself whether the run goes on (`willContinue`),
  also when all it waits for is work in the background (`awaitingAsyncWork`): a
  job's result or a subagent then starts the next loop of the same run, and Esc
  ends the run with an `agent_end` of its own. So only one without `willContinue`
  ends the turn.
- OMP runs a copy of the extension for each subagent, perhaps in a thread of its own,
  and `ctx.agent` says which. The start and the end of a subagent are on the event bus
  of the session that started it. A subagent is never asked for permission.
- OMP's answers approvals and plan reviews, by their IDs (`ctx.resolveToolApproval` and
  `ctx.resolvePlanReview`, from 19.5.0). `omp_asks.js` puts them in full. It goes by the
  arguments of the tool call, as the prompt that OMP gives cuts them and has only the
  path of an edit, but checks that the two agree. Edits that do not hold the text they
  change, by line or in words, get no `items`. A plan is read from its file, which OMP
  goes by too, and again before it is approved.
- Both can be told to use one directory, by `PI_CODING_AGENT_DIR`. So the files have
  names of their own, and each does nothing in the other agent.
- An extension of someone else's can run more sessions in the process. The first one
  is the window's, and the others say nothing.

Their tests play scripts of events (`testdata/extensions`) to the extensions with node
or bun, or with the runtime that `FLOE_TEST_JS` names, and are skipped without. What the
extensions write is kept beside the scripts and goes through a lifecycle in any case.

Copilot, Cursor, Droid, Gemini CLI, Qwen Code and Qoder have hooks that run a command as
well, each read in a file named after its agent. What a few of them need is in
`adapter/hooks/shared.go`. Their tests are shaped after documents and sources,
not captured, but for Gemini CLI's and the tool calls of Qwen Code. `quietHook` prints nothing and never fails, as some agents refuse
a tool call over either.

Copilot CLI's (`copilot.go`, 1.0.129):

- It reads every file in its directory of hooks, so floe has one of its own.
- An event named in PascalCase gets Claude Code's field names. `subagentStart`
  has no such form, and does not name its event.
- It runs no hook when it is interrupted or a tool is refused (`EndUnsaid`).
- `PermissionRequest` runs for every call, asked for or not, so only the
  notification says that someone is needed. It does not name the call, and nothing
  says that permission was given or refused, so the call's result settles it, or the
  beginning of the next call. A subagent's calls do not, as there is no telling
  whose the request was: its parent's do, once it is done.
- A subagent's tool hooks have a session of their own, and older versions do not
  say whose they are. So a tool call names no conversation. Since 1.0.114 they
  name the subagent, and the call is that one's. The general-purpose subagent
  runs neither `subagentStart` nor `SubagentStop`, so its first call begins it,
  and it ends with the turn that waits for it.
- The `task` tool's `mode` is `sync` or `background`. A call in the background is
  over at once, perhaps before its subagent is heard of, so what it announces is
  not tied to the call.
- The notifications `agent_completed` and `agent_idle` are of subagents in the
  background. The hook has no field for the agent, but the message is what the
  lead is told, which ends with `agent_id "..."` to read the answer by. That
  ends the subagent: an idle one comes back with its next call. A message
  without it says nothing. Only this ends a general-purpose one in the
  background.
- `/clear` runs `SessionEnd` though Copilot goes on, so that only ends the turn.

Cursor CLI's (`cursor.go`, 2026.12.15):

- Its editor reads the same file. The CLI's version is a date, so a hook with any
  other version is not taken for the window's agent.
- Older versions put a here-document after the command, which only feeds the last
  part of a list, so the command is in braces.
- A subagent's tool hooks have its own conversation and nothing says whose it is.
  So there are none for tools.
- A prompt may be queued during a turn. The hooks do name turns, but if the first
  is interrupted the other never starts, so floe passes the names over.
- A background subagent has no `subagentStop`, so none is said to be in the
  background, and each ends with the turn at the latest.
- The CLI (2026.12.23) finds a subagent's transcript by its `subagent_id`, as a conversation's,
  so the `parent_conversation_id` of one that a subagent started is that
  subagent's ID. `subagentStart` first says it as the window's agent has it, with
  its task, and then with its parent, which moves it there: what the window's
  agent says of a child would else make it its own.
- `subagentStop` has `status`: `completed`, `aborted` or `error`.

Droid's (`droid.go`, 1.40.0):

- Its own `/hooks` saves in `hooks.json`, but an event there puts the same event
  in `settings.json` out of use, so floe's hooks go in `settings.local.json`.
- An interrupt runs no hook (`EndUnsaid`), but a notification says once it has
  been at rest for a minute.
- A tool call has no ID and no end if it fails, so floe shows none. Its hooks for
  tools tell that the permission asked for before is settled, which nothing else
  does. A subagent's calls have its own session, and the notification that asks has
  the session that waits. So a request is named after its session, and only a call
  of that session settles it.
- A subagent is a session that names the one that called it as it starts and
  stops, which is since 1.29, but not as it ends. It never says what it is for: the
  `Task` call of whoever starts it does, which is announced. That has the type too,
  but a child only matches an announcement by its kind, and one that nobody
  announced needs a name, so each is a `subagent` named after its description.
- A `Task` does not wait: the subagent runs in the background and its report comes
  by itself, in a turn that Droid starts without `UserPromptSubmit` if it is at
  rest. Nothing tells whose call a tool hook is without knowing the sessions, which
  the reader does not, so only the screen shows that turn.
- A subagent that is stopped runs no `SubagentStop`. `SessionEnd` with any reason
  but that of `/clear` is said as the end of a subagent with that session, which
  the window's own session is not.
- A `Task` with `resume` goes on in an earlier subagent's session, whose
  `SessionStart` looks like that session opened by hand. Neither shows.

Gemini CLI's (`gemini.go`, 0.74.1), all from running it:

- No hook tells of a refused call, an interrupt or a failure (`EndUnsaid`), but the
  screen shows that the turn is over, as it is after a refusal.
- A tool call has no ID, so floe makes one up from the tool and its input
  (`callID`). `BeforeTool` runs for every call of a step at once, before any dialog,
  and `Notification` says that a dialog comes, not for which call.
- Its dialog for a command shows nothing but the command. Where it runs, and
  whatever parameter floe does not know, comes from `BeforeTool` (`ToolCall.Note`).
  Two open calls can then look the same and differ, and floe answers neither.
  So every command has to be reported, whatever is in it.
- No hook names a subagent. The main agent starts one with the tool
  `invoke_agent` and waits for it, so that call stands for it from `BeforeTool`
  to `AfterTool`, with its name and the first line of what it is asked. Its own
  calls and dialogs look like the main agent's, and count as that. It runs no
  `BeforeAgent` or `AfterAgent`, and cannot start another. This is from the code
  of 0.74.1, not from running it.
- `timeout` is in milliseconds. A hook without a `name` shows as its whole command.

Qwen Code's (`qwen.go`, 0.31.0) and Qoder CLI's (`qoder.go`, 1.2.4) have Claude
Code's field names, but:

- `PermissionRequest` of either also runs where no one is asked, so floe goes by
  the notification, which comes with the dialog. Qoder's names the tool call. Qwen
  Code's does not. It runs `PreToolUse` for every call of a step before the first
  dialog, and then shows one dialog after the other.
- Qwen Code has no event for an interrupt, but its usual interface says when it
  comes to rest. The other one does not, so `EndUnsaid` stays.
- Qwen Code runs `StopFailure` below a process of its own that can outlive it, so
  the agent is one further up (`Harness.Between`, which `Harness.AgentOf` goes by).
- Qwen Code names a subagent after its kind and the call that starts it, and has
  it run in the background unless told not to. `Stop` lists those that still run.
  `SubagentStop` has the same list, but only what it says is over counts there:
  that it has those in the foreground too, which run on beside the one that
  stops, is only known of 0.32.0. It is the one word of a subagent that the user
  stopped while the main agent rests.
- Qwen Code in automatic mode can refuse a call by itself, after `PreToolUse` and
  with no `PostToolUse`. `PermissionDenied` ends it, with the model's ID for the
  call under both names.
- Qwen Code runs `UserPromptSubmit` only for what a person sent. A turn for the
  news of a subagent, a cron job, a goal or a teammate has no hook at its start,
  and as hooks tell of its turns the screen's guess does not count for one.
  `MessageDisplay` would tell, but runs about five times a second for as long
  as it answers, so floe does not install it.
- `qwen serve`, a channel and an editor each run Qwen Code with `--acp` for the
  sessions of their clients, whose hooks inherit the window of whoever started
  it. Such a process is `Shared` (`qwenShared`), so what it says is held for a
  window that shows the conversation, and none does.
- Qoder's `QueryEnd` comes at the end of every turn, however that ends. Its
  reason `max_turns` is an end like any other, and `repeated_tool_call_denied`,
  for a call that the user refused and the model made again, counts as an
  interrupt, as Qoder CLI has it itself (1.2.6).
- Qoder tells of a form of an MCP server's with `elicitation_dialog`, of the
  answer with `elicitation_response`, and with `elicitation_complete` of one
  that was filled in elsewhere, as in a browser. Either of the last two settles it.
- Neither says that a subagent is stopped, and Qoder never lists them. So none of
  Qoder's is said to be in the background, nor do its tool calls count: one would
  bring it back after its parent's turn, for good. What it asks counts as the
  main agent's.
- Its settings may have comments. So floe edits those of all but Claude Code and
  Codex as text (`adapter/hooks/jsontext.go`), where what is not its own stays as
  it is, byte for byte.

Uninstalling cannot tell from the file alone whether an empty `"hooks": {}` was the
user's. So the backup of the last file without floe's hooks is not overwritten by
one that has them (`beforeFloe` in `hookfile.go`): what was in that stays, and if the
rest says the same, the file gets its old layout back too.

#### Which kind of failure it was

`TurnEnded.Kind` says what it takes for work that failed to go well: only time
(`agent.Passing`), a usage limit that resets (`Limited`) or someone who sees to the
account (`NeedsPerson`). It ends up as `Failure` and `Resets` of the pane's
`domain.Agent`, which is where the service finds it, and shows nowhere on the screen. A
`Passing` that is wrong would have work tried again that should not be, so each adapter
goes by the codes of its agent, and by text only where that is a sentence of the
agent's own or of its documentation. Anything else is `FailureUnknown`, which is also for a prompt
that is too long, a model that does not exist and a refusal.

Two things misled more than one agent's own code. A status of 429 is a plan that is used up
as often as too many requests at once. And what an agent calls retryable includes
that, so floe never goes by it.

Claude Code says that it goes on by itself once its limit has reset, but no hook or transcript of that was seen. So
`limitGrace` is a guess at how long it takes, and floe goes only by whether a turn has begun since. Also untested:

- Claude Code may show a menu after a limit, such as "Stop and wait for limit to reset". That is from memory, not from a capture.
  floe would take it for a question, so it would not type, and the retry would wait until someone answers.
- No retry was tried with a real agent, nor on a Mac that really slept during a wait.
- How often a real agent's hooks tell of the end of a turn before its start.

What each one tells, by its source unless it says otherwise. Of these, only the limits, broken connections
and expired login of Claude Code were seen for real:

| Agent | Passing | Limited | Needs a person | Left unknown, and why | Source |
|---|---|---|---|---|---|
| Claude Code | `server_error`; `rate_limit` that says "not your usage limit" | `rate_limit` with "You've hit your ... limit · resets", and the time in that | `authentication_failed`, `billing_error`, `oauth_org_not_allowed`, `account_on_hold`, `cloud_credential_error` | any other `rate_limit`; `unknown`, which has had network failures among others | transcripts of 2.1.308 to 2.1.355, its documentation of hooks, `cli.js` of 2.1.112 |
| Qwen Code | `server_error`, but for `auth_unavailable` | `billing_error` with "Quota exhausted: " or credits that "are expected to reset" | `authentication_failed`, any other `billing_error` that names no quota | `rate_limit`, also for a quota; network failures have no code | `classify-api-error.ts`, 0.32.0 |
| Qoder CLI | `overloaded`, `server_error` | | `billing_error`, `oauth_org_not_allowed`, `authentication_failed` but for a 403 | `rate_limit` and a 403, also for a plan; network failures have no code | bundle of 1.2.6 |
| Grok CLI | `rate_limit` with status 503 or 529; `server_error` with 500, 502 or 504, of a model that stopped or is overloaded | `subscription:free-usage-exhausted` | `authentication_failed`, status 402, `:spending-limit]`, "Unauthorized (401)" | any other 429; the rest of `server_error`, also for faults of its own | `turn_end.rs` and `error.rs`, 1.0.45 |
| Kimi Code | `APIProviderOverloadedError`, `APITimeoutError`, `APIConnectionError`, a bare 500, 502, 503 or 504, too many requests | the documented sentences for its 5-hour, weekly and monthly limits, which have no time | credit, key and login, by sentence | any other 429 | `agentExternalHooksService.ts` and `status.ts`, 2.11.0; its error reference |
| Maki | its sentences for overloaded, a lost connection, a timeout and a 5xx | | its sentence for signing in, status 402 | "rate limited", which it says of a spending limit too; a 500, which it makes up for what it does not know | `maki-providers/src/error.rs` and `retry.rs`, 0.8.2 |
| Pi | status 408 or 5xx, `overloaded_error`, no connection | codes of plans; ChatGPT's limit where it says when to try again | status 401 or 402, `insufficient_quota`, no key or login | any other 429. Pi gives no more than a text | `pi-ai`, 1.11.0 |
| OMP | the flags `Transient` and `Timeout` of `errorId`, without `RetriesExhausted` | the flag `UsageLimit` with a time to try again | the flags for a login or the account, `UsageLimit` with status 402 | `UsageLimit` without a time, also for money; any other 429; any flag of a request that is wrong | `error/flags.ts` of `pi-ai`, 19.8.12 |
| OpenCode 1, Kilo Code | `APIError` with status 408 or 5xx, or the code of a lost connection | the codes of used-up plans, with `resets_at` | `ProviderAuthError`, status 401 or 402, codes of billing | any other 429 or 403, though `isRetryable` | `v1/session.ts` and `message-v2.ts`, 1.19.6; 7.11.3 |
| OpenCode 2 | `provider.internal` with status 408 or 5xx or that speaks of nothing exhausted, `.transport`, `.timeout` | `.chatgpt-limit`, `.go-limit`, `.free-limit`, `.budget-limit`; `.quota` with `retryAfterMs` | `.auth`, `.go-access`, `.go-active`, `.chatgpt-workspace-limit` | `.rate-limit`, which a provider can call a plan's limit; any other `.quota` | `to-session-error.ts`, 2.5.1 |
| Antigravity | | | | all: `error` is a text that nobody has seen. Its limits of calls and tokens are of the run and not of a plan | documentation, binary of 1.6.4 |
| Copilot CLI | | | | all: `ErrorOccurred` has a text without a code. 1.0.129 seems to say `recoverable` of every error, and then floe hears of no failure | binary of 1.0.129, not run |
| Cursor CLI, MastraCode | | | | all: they say only `error` | bundles of 2026.12.23 and 0.52.3 |
| Codex | | | | no hook ends a turn that fails. The `error` of `PostModelRequest` does tell a usage limit from the rest, so it could be used once floe takes that for the end | `protocol/src/error.rs`, 0.180.0 |
| Gemini CLI | | | | no hook tells of a failure. By its source `AfterAgent` runs after most, so they may show as done | `core/client.ts`, 0.74.1, not run |
| Droid, Letta Code | | | | no hook or event tells of a failure | documentation of 1.42.0; bundle of 0.34.124 |

#### Whose hook it is

Some harnesses run the hooks in Claude Code's settings as their own. floe's hook
for Claude Code then says nothing (`hooks.RunByAnother`), or that agent would be
taken for Claude Code and what its own hooks say be refused. It goes by what the
process was started with, and where that does not tell, by `FLOE_AGENT`.

A hook runs in a shell that the agent started, so the hook's grandparent is the
agent's process, and those above it tell whether that agent is itself run by
another (`adapter/process`). `lifeService` has every process it hears of watched,
so that an agent that is killed ends too. It forgets agents a day after they
stopped running. A sweep once a minute sees to that, and what is asked at every
tool call goes only by the agents that run (`Roster.Live`), so what is remembered
does not make the rest slower. `BenchmarkAToolCall` measures it. The reply to `ObserveAgent` says whether another agent runs this
one (`RunByAnother`), whose hook then has nothing to say about the window.

#### Which window a conversation is in

An `ObserveAgent` without a pane is about a conversation whose window its sender
does not know. `placeService` (`service/agent_place.go`) finds the window that
shows it and adds that window's agent process, so from then on it is as if the
agent had run the hook itself. It never guesses, from the directory or the time:
what no window claims is held, within bounds, and goes in with the time it
happened once one does. The tool calls that came with it are held too, so what one of
them asks can be answered from then on, and not before: two windows can ask for
the same command. A subagent stays with the window whose agent started it,
even after that went on to another conversation.

The terminal adapter takes the conversation from what the agent's window prints
(`agentscreen.Conversation`), which no other window can print for it:

- OSC 7577 is for terminals that bring programs back: a program that finds
  `OSC7577_TOKEN` in its environment reports the command that resumes it, signed
  with that token (`terminal/resume.go`). floe gives each pane a token of its own
  and runs none of these commands. Codex (0.176 on) reports `codex resume ID`, but
  only between turns, and only if that would bring back the same settings:
  `tui/src/app/terminal_resume.rs` in openai/codex. It never does with full access to the
  disk or a `CODEX_HOME` other than `~/.codex`. It takes it back on `/new`.
- Codex's title can hold the ID, cut to 29 characters, if the user asks for that.

The commands that a shared server's agents run have the wrong `FLOE_PANE` too. So
`connectServer` (`adapter/cli/commands.go`) goes by the conversation, which Codex puts in
`CODEX_THREAD_ID` (`Harness.ConversationEnv`), once a process above is such a server, and asks
for its window with `FindConversation`. A subagent's ID is that of its own
conversation, so its parent's window is found by `hasChild`. A window that went on to
another conversation no longer counts for the last one, which may be resumed in a window
that does not say so yet. Codex's sandbox on Linux gives a command process IDs of its own,
which hides the server above it. So the conversation also counts where floe's own server
has no PID (`socket.Apart`). That goes for a Codex without a shared server too, as
nothing there tells the two apart. Its hooks run outside the sandbox and do know their
window, so the conversation is found by them from the first prompt on
(`placeService.told`), until the shared server speaks of it. If no window is known,
`serverConn.own` fails, and so does whatever needs the window. An agent that starts
another gets it without the server (`Harness.Alone`), as a task can end in the first turn.

While the window of an agent says nothing, though it did before, its reports no
longer reach it. Its screen then decides at once, as for an agent without hooks
(`placeService.lost`).

#### Agents that report only their state

`floe agent report STATE` sends a `NowIs`, or `Ended` for `none`. Which process is the agent is not known then. The agent may
have run the command itself, by a shell or by a script of its own, or someone
typed it at the window's prompt, and to watch a shell that is gone at once would
end the agent early. So the observation names no process, only those above it:

- If one of those is known from hooks to be an agent, and `--kind` says nothing
  else, the report is that agent's, so one that has both stays one.
- Otherwise it is the agent in the window, or a new one there. One that floe only
  saw on the screen is taken to be the same, whatever `--kind` calls it.
- Such an agent ends when it says `none`, when the window's shell is back at its
  prompt, or with the window. If it was only suspended, its next report brings in
  a new one.
- `none` ends an agent with hooks as well, but its process still runs, so its
  next sign of life brings it back. If its screen is all that says it is still
  there, that takes two seconds, since an agent that leaves shows a moment longer.

A hook that an older floe installed may name a state. It counts if the hook's
event says nothing.

#### Agents that say what happens in floe's words

`floe agent observe` is a neutral way into `lifecycle`, for a harness that floe has
no adapter for. `observe` reads its lines, whose format is in
[docs/observe.md](docs/observe.md), and is as strict as an adapter is lenient: whoever
writes them has to find out what is wrong. `adapter/cli/agent_observe.go` adds
whose they are:

- The process is only ever what `--pid` says. A hook's command is often run by a
  shell, but one that has nothing else to do can replace itself with floe, whose
  parent is then the agent. A plugin's floe is the agent's own child. So nothing
  tells for sure from below, and without `--pid` the processes above are only
  given as `Outer`, as for a state.
- An agent's `ended` leaves its process out. That still runs, and if it counted as
  gone, nothing more would be heard of a next conversation in it. The end of the
  process is for the watcher to see.
- `--shared` is `Origin.Shared`. Unlike Codex's, such agents have to name
  their windows, since floe has no way to read the conversation from theirs.
- Whatever begins comes with a `Began` for the agent itself, as a plugin can be
  loaded in the middle of a conversation, and one without a process is only
  brought in by that or by a state.
- One floe can run for as long as the agent, so it reads all that the server
  sends to its clients, to let go of it and to notice when the server is gone. After
  [an upgrade](#upgrading-the-server) it connects again as the newer floe.
- Everything counts as of when its line is read, unless the line says. Those of the
  same millisecond are put a nanosecond apart, since most of what begins at the very
  time that something ended counts as before it.

Two that report on the same agent would contradict each other, so floe refuses the
names of harnesses that it has hooks for. Under any other name, the correlator
holds a live process to the harness that it was first heard of on: what a second
one says of it is refused as `ErrUnknown`, and `server.log` tells of it. Without
`--pid`, such a one counts as an agent that runs inside the first.

##### Answers by the ID of a request

An `asked` that is `answerable` has all of a question, and floe answers by writing
to the stdout of the `floe agent observe` that said so; the plugin writes back
what came of it. That pipe is there already, only the plugin has the other end, and it
ends with either of them. A port or a socket of the plugin's own would need a
password and a way to find it, and outlive a crash. A hook that is run for one event
is gone before anyone answers, so it does not say `answerable` and is sent nothing.

- `observe` checks that the question is whole and refuses to cut it.
  `domain.ObserveAgent` carries it to the service, `domain.PassAnswer` the
  answer to that one client, and `domain.AnswerPassed` what came of it.
- `lifecycle.Asking` finds which request of which agent the harness's ID is. The
  question's own ID is a hash of that and of its words, so an answer cannot reach
  a request asked in other words than the ones that were read.
- `replyService` never waits. The client that passed an answer on has ten seconds to
  say what became of it, and its answers fail when it goes. The question
  stays if the plugin refused or said nothing, and goes with the client. Over
  [an upgrade](#upgrading-the-server) it stays, for the client that says it again.
- What settles a request anywhere, in the window too, withdraws the question. If that
  happens as an answer is on its way, the agent itself decides which came first and the
  plugin says `gone`.
- `answerWriter` in `adapter/cli/agent_observe.go` writes from a goroutine of its own
  and drops what a plugin does not read, so that one cannot hold up the server's
  events.

What `observe` leaves out is what a harness's events do not need once someone
translates them: `NobodyWaits`, which only a look at the screen can tell,
`StillWaits`, a reminder that its author can drop, and `Mark`, as a call can have
any ID that both sides agree on.

#### Putting right what no one reports

No harness reports everything: Claude Code does not say that a permission was
given until the call it was for is over, for one. What goes unheard once would
stay wrong for good, so `reconcileService` (`service/agent_reconcile.go`) holds
the lifecycle against the pane's screen, and `adapter/process` against the
processes that still run.

Most harnesses have no hooks that floe knows. Of an agent on one of those the
screen is all there is, so the same loop brings it in, follows it at once, even
where the state is a guess, and lets it go with its window. Only work after rest
has to show for a moment (`blinkGrace`), as Codex's title says so for an instant
when it starts, and what worked is done after. If a hook does
report on it later, that is known to be the same agent, and the screen only
corrects from then on:

- It goes by how things are, not by how they change, so it does not matter
  whether the screen or the hook was first.
- Which of a pane's agents its screen shows (`inFront`) does not hang on the name,
  as a wrapper can report under one of its own. The agent whose process is in front
  is the one, else the one of the harness that the screen is read as, else one that
  reports without a process or runs below the one in front. An agent with another
  process is in the background, and the screen says nothing of it.
- The two must have disagreed for two seconds: a hook can be slow, and a dialog
  takes a moment to show.
- A screen that floe is sure of always counts. Any other is a guess. One that shows
  a question counts for an agent that has never said by its states that it asks,
  since only a rule that matched says so. Else a guess never overrides an agent that is followed by its events, however few
  came yet, except to end a turn or a request of one whose turns can end without
  a word (`Reports.EndsUnsaid`). Of one that reports states, it corrects just what that has never been
  known to say (`Reports`): that it works, for one that only says when it is done,
  or that it rests, for one that only says when it works. That also takes a screen
  that a rule matched before, or there is no telling that floe can read it. An
  agent that has only said `working` so far, on a screen that then looks idle, can
  show as idle too early, until it first says so itself. From then on its word
  stands.
- A guess does not settle a request that the agent reports itself, as it may be one
  that no rule reads, unless its dialog was on the screen and has gone since. It
  does settle one that only the screen told of (`OnlySeenToAsk`), once that shows
  no dialog any more: the agent never reported it, so it will not say it is over.
- What it finds amiss goes in as an observation like any other, such as
  `NobodyWaits` or `TurnEnded`, as of two seconds ago. So it never undoes what was
  reported since, which the screen had no time to show. If that is still amiss
  later, its turn comes.
- A dialog that was on the screen and gives way to work was answered, which needs
  no waiting: whatever asked before that dialog came is settled at once. What asked
  since waits its turn, as its own dialog may be next.
- A correction that the lifecycle refuses is older than what it knows. It is tried
  again after two seconds if it is still due, however little it had to wait at
  first, so no timer is ever set for the present moment.
- `server.log` tells of each correction: `agent in pane 7: its screen says working, so took
  in a observed.NobodyWaits that no one reported`.

News is judged by when it happened, and what hooks say comes with the time on the
wall, which can be put back. So the service keeps its own time for agents
(`agentClock`): it stands still when the clock on the wall goes back, goes on from
there, and moves what hooks say along. The steps that clients are sent have the
time on the wall again.

### Where the screen rules come from

The strings in `agentscreen/screen_*.go` were checked in December 2026
against:

- Claude Code: its 2.1.332 binary (`strings`) and screens captured in a
  floe pane, plus [herdr's rules](https://github.com/herdrdev/herdr/blob/master/distribution/agent-detection/claude.toml) (Apache-2.0).
  The newer dialogs: the strings of 2.1.355 and its changelog.
- Claude Code's dialogs, for answering them: screens and keys of 2.1.355
  running in a floe window.
- Codex's permission to run a command, for answering it: screens, keys and hooks
  of 0.180.0 running in a floe window with a stand-in for its model, and
  `approval_overlay.rs` and `list_selection_view.rs` in
  `codex-rs/tui/src/bottom_pane`. Three things there shape its reader
  (`agentscreen/dialog_codex.go`) and driver (`agentscreen/answer_codex.go`). The
  command and the reason, which the model wrote, are indented as the options are, so
  either can imitate a dialog. In a short window, "[… 43 lines]" stands for a part of
  the command, but options can be missing without a sign, so the last has to be a
  "No". And a wrapped option drops the space it was wrapped at, or had none, as
  after a `/`, so what "commands that start with" allows is told by the command.
- Gemini CLI's and Qwen Code's dialogs, for answering them: screens, keys and hooks
  of 0.74.1 and 0.31.1 with a stand-in for their models, also in floe windows. Both
  hide rows, mostly with a sign, so the reader wants the header of the call and all
  that it shows has to be the same as in the call. Gemini CLI can also show an
  empty box. Qwen Code lets the top scroll out of sight without a sign, can lose
  a character where it wraps a row, and draws a scroll bar over the last column.
- Maki's prompts for permission and its questions, for answering them: screens and keys
  of 0.8.2 running in a floe window with a stand-in for its model. What the version after
  it adds, such as `Alt+Q hide`, is from its source. A prompt too tall for the
  window loses its keys at the bottom without a sign. Its reader
  (`agentscreen/dialog_maki.go`) returns such a one as `Clipped`, so that the
  agent shows as blocked but has no question. A prompt has only the parts of a
  command that are not allowed yet, so those are compared (`Parts`), and what floe
  shows is the call. If two open calls of the agent fit it, there is no question.
- Kimi Code's dialogs, for answering them: screens, keys and hooks of 2.11.0
  running in a floe window with a stand-in for its model. Its reader is
  `agentscreen/dialog_kimi.go` and its driver `agentscreen/answer_kimi.go`. A digit
  answers at once and the next request takes its place, so each dialog gets one
  key. Even a single question ends with a page that sums up the answers, which is
  submitted only if it has the ones meant. "Approve for this session" allows every
  later edit of the file, so it is left to the window. A subagent's
  dialog looks like the agent's own, and only the hook tells them apart. The older
  kimi-cli draws boxes, which are not read, and runs none of floe's hooks.
- MastraCode's approvals and questions, for answering them: screens, keys and hooks of
  0.52.3 with a stand-in for its model. What it asks is a card in the chat and the
  answers are in the panel at the bottom, so its reader
  (`agentscreen/dialog_mastracode.go`) needs both. An approval takes a letter with no
  confirmation, and a capital `Y` turns off all approvals for good, so the reader leaves that
  out and the driver (`agentscreen/answer_mastracode.go`) types only `y` or `n`. A list has no
  numbers, and an answer that wraps looks like another, so the driver matches the rows
  with what the hook said, and sees the arrow arrive before each next key. In
  a short window a long list pushes out its question and its hint. That still counts as
  asking, but cannot be answered from floe.
- Grok Build's commands and questions, for answering them: screens, keys and hooks of
  1.0.116 and 1.0.45 running in floe's terminal with a stand-in for its model. What
  shapes its reader (`agentscreen/dialog_grok.go`) and driver
  (`agentscreen/answer_grok.go`):
  - What a number does differs between versions and between commands. 1 approves
    everything from then on in 1.0.45, and in 1.0.116 that option is last and has no
    number, which the others skip. So the driver goes by labels alone.
  - A window that is too small hides options, the title or the command without a sign.
    So the title and the option that approves everything have to be there, and every
    number be accounted for. The title is hidden
    before what Auto-review said of the command is.
  - 1.0.45 does not mark a command's rows, so one can imitate the options.
  - A digit answers a question and goes on to the next, and after the last submits them
    all, with those left open dropped. So floe goes back to the first. The cursor shows
    only by its color, but the footer says `Enter:edit` on the row to type in, where a
    digit would be text.
  - Where several answers can be picked, a digit ticks one in 1.0.116 and submits in
    1.0.45, and both look the same, so floe does not answer those.
  - grok-dev has the same program name. It runs none of floe's hooks, and nothing it
    draws fits the reader.
- Codex: `codex-rs/tui/src/bottom_pane/approval_overlay.rs` and the TUI's
  snapshot tests in [openai/codex](https://github.com/openai/codex), and
  herdr's `codex.toml`. Its questions and forms: `request_user_input` and
  `mcp_server_elicitation` there.
- Gemini CLI: `ToolConfirmationMessage.tsx`, its snapshots and
  `LoadingIndicator.tsx` in
  [google-gemini/gemini-cli](https://github.com/google-gemini/gemini-cli).
  Qwen Code began as a fork of it but has dialogs of its own by now:
  `packages/cli/src/ui` in [QwenLM/qwen-code](https://github.com/QwenLM/qwen-code).
- Cline: `apps/cli` in [cline/cline](https://github.com/cline/cline).
- Copilot: the JavaScript in its npm package, `@github/copilot` 1.0.129.
- Qoder CLI has no rules of its own, as its package hides what its screens say.
- Amp: herdr's `amp.toml`.
- OpenCode: `packages/tui` in
  [anomalyco/opencode](https://github.com/anomalyco/opencode), and Kilo Code in its
  fork, [Kilo-Org/kilocode](https://github.com/Kilo-Org/kilocode).
- Cursor's agent: the JavaScript in its own package, 2026.12.15.
- Aider: `aider/io.py` (`confirm_ask` and the `> ` prompt) and `waiting.py` in
  [Aider-AI/aider](https://github.com/Aider-AI/aider).
- Pi, OMP and MastraCode: [earendil-works/pi](https://github.com/earendil-works/pi),
  [can1357/oh-my-pi](https://github.com/can1357/oh-my-pi) and `mastracode/tui` in
  [mastra-ai/mastra](https://github.com/mastra-ai/mastra).
- Kimi: [MoonshotAI/kimi-code](https://github.com/MoonshotAI/kimi-code), and
  [kimi-cli](https://github.com/MoonshotAI/kimi-cli) before it.
- Grok: [xai-org/grok-build](https://github.com/xai-org/grok-build), and
  [superagent-ai/grok-cli](https://github.com/superagent-ai/grok-cli), which has the
  same program name.
- Hermes, Letta and Maki:
  [NousResearch/hermes-agent](https://github.com/NousResearch/hermes-agent),
  [letta-ai/letta-code](https://github.com/letta-ai/letta-code) and
  [tontinton/maki](https://github.com/tontinton/maki).
- Kiro: the JavaScript in its 3.14.0 program, and its open predecessor,
  [aws/amazon-q-developer-cli](https://github.com/aws/amazon-q-developer-cli).
- Droid, Devin and Antigravity, whose source is closed: their docs and changelogs,
  and screens that people put in public issues.
- Muse Code: the strings of its 1.5.4 program and its docs. How they are laid out
  is assumed.

Only the rules for Claude Code were checked against the program as it ran, so
they alone are marked `seen`. Others were run too, but for their hooks or plugin and
the screens on which they ask, and not for the rest. To mark another, capture its
screens at rest, at work and asking, and add them to `seenScreens`. Where a rule fails to match, the agent shows as
`quiet` or by whether its screen changes.

## Why the split was cheap

The UI only knows the `ui.Backend` port, and the service only knows its own
clients. Putting `remote.Client` behind the port and `remote.Server` in front
of the service moved the service into another process without changing
either of them.

## Where new things go

| To add | Start in |
|---|---|
| A panel that takes the keyboard, such as a picker or a prompt | `adapter/ui/overlay.go`: implement `overlay` and open it from `runAction` with `openOverlay`, which refuses when the terminal is too small to show it. A list draws itself in a `listBox`, which gives up its frame before its rows |
| Something drawn beside the windows, like the sidebar (`adapter/ui/sidebar.go`) | `placement` in `adapter/ui/placement.go`: the UI tells the server its area is narrower and keeps the server's snapshot as `layout` and a copy moved right by `sessionX` as `snap`. It moves `sessionX` only once the server's snapshot for the new area arrives, so windows never show cut off for a moment. Everything else works in screen cells on `snap`; only commands that carry a position back to the server, `PlaceWindow` and `ResizeWindowEdge`, take the offset off, with `toServer` |
| Something the mouse does | `adapter/ui/mouse.go`, which routes presses to `hittest.go` and `scroll.go`. What follows the mouse until the button is let go is a `gesture` (`gesture.go`), as in `drag.go`, `selection.go` and `sessiondrag.go`; a press starts one with `begin`. One that is about a window keeps a `windowRef` to it and is a `forWindow` (`windowref.go`), as is an overlay about one, so that `dropStale` ends it when a layout comes without that window: it closed, or the server shows another session |
| Something copy mode does | `adapter/ui/copymode.go`, with its key in `copyBindings` in `input/keymap.go`. The cursor and the selection are a `domain.Place`, a line by its number for good, so they stay on their text while the program prints. `fitCopyMode` runs after every move and before a draw, and puts them back on lines that still exist. The mouse selection in `selection.go` is in cells of what a window shows, as it lasts no longer than that. A search is in `search.go`: what is on the screen is matched as it is drawn, with the same `domain.Finder` as the server uses, so it follows each key, while the server is asked for the rest once typing pauses. The matches are sorted, so nothing the UI does may walk them all |
| A key binding | `input/keymap.go`; its name then works in `keybinds.conf`, and as a command for scripts, such as `floe tidy`, once `aim` in `service/scripted.go` allows its command. The words it takes are in `script` |
| A command for scripts | `adapter/cli/commands.go` lists them by group, for `floe help`; each takes `-t` and sends `domain.Scripted`, through `serverConn.script` for a window or `onSession` for a session. A new domain command for it also goes in `aim` |
| A command or event between client and server | `domain/command.go` or `event.go`, then `protocol/register.go`. A command that only rearranges or relabels a session's windows is carried out by `Session.Apply` in `domain/session_apply.go`; one that starts or stops programs, by `applyTo` in `service/actor.go`. A zero window ID means the focused window, which `Session.Target` works out. One that names a window also gets a `Session` and a `window()` method: each session numbers its windows from one, so the UI says which session it pointed at, and `applyTo` refuses the command with `ErrOtherSession` if the client is shown another by then. A test in `protocol` fails if one names a window without it. An event that carries a whole state, so that a newer one makes it stale, belongs in `domain.Supersedes`: a client that falls behind then gets only the newest |
| Something that a program in a sandbox can ask for | `Begin` in `service/confined.go` decides who may, and `carryOut` in `adapter/remote/gate_client.go` has floe's own commands ask it. A type with a `check` in `gate/request.go`, `observe.go` or `job.go`, in `requests`, and a row in `docs/gate.md`, which a test looks for. Any change to what is there is a new `Version` |
| A command whose sender needs to know how it went | Send it with `Request` rather than `Apply`: the result comes back on a channel instead of as a `CommandFailed` event. An overlay gets it by implementing `awaiter` |
| Something the UI knows of a session, a window or a pane | `view` in `adapter/ui/view.go` rather than `Model`, as each machine has its own |
| A window rule, such as how windows snap | `domain/session_arrange.go`, or `session_focus.go` for focus and marks |
| A setting in `floe.conf` | `adapter/settings/config.go` to read it and `Files.Load` in `adapter/settings/files.go` to fill in its default, which `openConfig` in `cmd/floe/config.go` picks. Then `ui.Config` and `useConfig` in `adapter/ui/config.go`, which applies it again whenever the file changes |
| A field in a job file | `domain/jobspec.go`, with what can be wrong with it in `Validate`, then `adapter/jobfile/jobfile.go` to read it and the tables in `docs/jobs.md` |
| An agent floe recognises | `internal/harness`: its name, its product's name and the names its program goes by. Then only [the tables](#what-floe-knows-of-a-harness) it has something for, and the tables in `docs/coding-agents.md` and `README.md`, which a failing test prints |
| How an agent's screen looks when blocked, working or idle | its `screen_*.go` in `agentscreen`, which its entry in `agents` in `agents.go` names, with test screens beside it |
| What an agent says in its title | A reader in `agentscreen/agent_title.go`, as `title` in its entry in `agents` |
| An agent whose hooks floe reads | `adapter/hooks/harness.go`: an entry in `harnesses`, with a function that puts its events in the words of `observed` |
| Something else that any agent can tell floe | A claim in `observed/observation.go`, if the model lacks it, then an event in `observe/observe.go` and `docs/observe.md` |
| An agent whose questions floe can answer by request | Its plugin says `answerable` and takes answers, as in `docs/observe.md`, and `Answers` in its `hooks.Harness` |
| An agent whose questions floe can answer by typing | A `Driver` in `agentscreen`, as `dialogs` in its entry in `agents`: its reader in a `dialog_*.go` and what answers in an `answer_*.go`. Then hooks that report its tool calls, with an example in `harness_test.go` there |
| An agent whose conversations come back after a restart | `resume` in its entry in `agents` in `agentscreen/agents.go`, if its hooks tell the conversation's ID |
| A field saved with a window | `domain.SavedWindow` and the file format in `adapter/store`. The round-trip tests in both fail until they give the new field a value |
