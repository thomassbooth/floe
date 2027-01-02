# The gate: floe from inside a sandbox

**Experimental.** This describes the protocol that floe's own commands speak from inside a
sandbox. It may still change from one version of floe to the next.

floe's own socket gives whoever reaches it the full power of the user: any program can
be started through it. So a sandbox is never let in there. Each window has a second socket
instead, its **gate**, and a program in a sandbox talks to floe only through that. The gate
has a small protocol of its own, which `internal/gate` encodes, decodes and checks.

You need none of this to use floe. In a sandbox, run the same `floe` commands as
elsewhere. They use the gate when `FLOE_GATE`, which has its path in every window, is set and
`FLOE` is not. So a sandbox has to let its programs connect to that one socket, and pass on
`FLOE_GATE` but not `FLOE`.

## Who is asking

**A request never says who makes it.** It has no field for the sandbox, process, agent or
session it comes from, and one that adds such a field is refused. The server knows the sandbox
by the socket and the process by what the system says of the connection.

One sandbox can have several windows: those that floe started in the same run of it. They share
the gate of the window that began the run, since a sandbox's sockets are fixed when it starts.
Within the run the server takes the window to be the one that it finds the sender's process in.
Where the system does not tell, as on Linux, it goes by `from_window`, and else by the window
that began the run. A window of another sandbox, or of none, is never taken for the sender's,
whatever it says. So the line that nobody crosses is the run, not the window: all that
runs in one run can reach each other inside the sandbox anyway.

What is well formed here is not yet allowed. The server decides for each request whether
that window may make it. This package only makes sure that the server never has to handle
anything else.

## The format

One JSON object per line, in UTF-8, both ways:

```json
{"v":1,"id":7,"do":"run","with":{"window":3,"command":"make test"}}
{"v":1,"id":7,"do":"done","with":{}}
{"v":1,"id":8,"do":"close_window","with":{"window":1}}
{"v":1,"id":8,"do":"refused","with":{"code":"not_allowed","text":"this window was not opened from yours"}}
```

| Field | |
|---|---|
| `v` | The version of the protocol, `"v":1` |
| `id` | A number from 1 to 9007199254740992 that the sender picks, another for each request. Replies have that of their request, or 0 if the line did not say one |
| `do` | Which [request](#requests) or [reply](#replies) it is |
| `with` | Its fields. It can be left out of a request without any |

Several requests can be open on one connection, and the replies come in any order: one that
waits holds up no other. Closing the connection ends its waits.

A field that is not listed here is refused, and not ignored: a sender that means
something by it would otherwise take it that floe does too. A line of another version is
refused with `other_version`, whatever else it says, so a change to any of this is a new
version.

Write each field once and in lower case. floe's reader takes `"Name"` for `"name"`, and the last of two.

## Requests

`window` is always the `id` of a window as `windows` lists it. Without it the request is about
the window that it comes from. Fields in *italics* can be left out.

### What an agent does

| `do` | Fields | Reply |
|---|---|---|
| `observe` | `agent`: what the agent is called, `events`: [what happened](#events), in order, *`dir`*: the folder that it works in now, which the server does not look into, *`call`*: [the tool call](#calls-and-questions) that begins with these, *`question`*: [all that is asked](#calls-and-questions) with these, if the sender can pass on an answer | `noted`, and `pass_answer` once someone answers |
| `report` | `state`: `idle`, `working`, `blocked` or `none`, *`agent`*: what it is called, *`message`*: what a blocked one asks | `done` |
| `describe` | `text`: a sentence on what the agent is doing, or `""` | `done` |
| `answered` | `answer`: the ID that `pass_answer` had, `how`: `accepted`, `refused` or `gone`, *`why`* | `done` |

### Windows

| `do` | Fields | Reply |
|---|---|---|
| `from_window` | `window`: the one that the sender is in, which floe has in `FLOE_PANE`. For the requests after it on this connection, and only among the windows of the sender's own sandbox | `done` |
| `list_windows` | *`since`*: the `seq` of a reply. The next then comes once that is no longer how it is | `windows` |
| `rename_window` | *`window`*, `name`: or `""` to go by the window's title again | `done` |
| `open_window` | `dir`: an absolute path, *`split`*: `right` or `down`, to take that half of *`window`*, *`name`*, *`command`*: a program by its absolute path, and its arguments, else a shell, *`new_page`*, *`helper`*: the agent in it works for the sender's, and it opens minimized, *`worktree`*: a branch, for which floe makes a git worktree if there is none | `opened` |
| `close_window` | *`window`* | `done` |
| `run` | *`window`*, `command`: typed into the window's shell with enter, if that is at its prompt | `done` |
| `send_keys` | *`window`*, `keys`: each is `{"text":"..."}` to type or `{"key":"ctrl+c"}` to press | `done` |
| `read_window` | *`window`*, and for the screen *`since`*: the `seq` of a reply, to have the next once the window shows something else. For lines from before: *`from`*: the number of the first, *`lines`*: how many at most, up to 1000 | `screen` |

A window opened from a sandbox is in the sandbox, and never takes focus. Where nothing has focus, as
all windows of the page are minimized, it opens minimized too. There is no field for
that, nor a request to focus one. There is none for its environment either. That would reach
the program that starts the sandbox, which is outside of it. To set a variable, run
`/usr/bin/env NAME=VALUE PROGRAM`.

To wait for some output, read the screen, look for it, and read again with `since`. So the
server never runs a search that someone in a sandbox wrote.

### Agents

| `do` | Fields | Reply |
|---|---|---|
| `prompt` | *`window`*, `text`, *`follow`*: say what becomes of it, *`first`*: the agent was started for this, so keep it if the agent asks something first | `typed`, then `followed` with `follow` |
| `ask` | *`window`*, `question`. floe adds which agent asks | `typed`, then `followed` |
| `answer` | *`window`*, `question`: its `id`, `answers`: one for each item, either `{"picks":[2]}`, counted from 1, or `{"text":"..."}` | `done` |

### Tasks and jobs

`form` is `plain` or `json`: the reply then has the text that the floe command prints, without or
with its `--json`. It can be left out where the reply has more than that text.

| `do` | Fields | Reply |
|---|---|---|
| `give_task` | *`window`*, `name`, `prompt`, *`after`*: the names of tasks to be done first | `task` |
| `end_task` | `report`, *`task`*: a name, else the one last given, *`stuck`*: it is not done, and the report says why | `task` |
| `pass_task` | none | `task` |
| `fail_task` | `problem`, `command`: what shows it by failing, *`paths`*: what would have to change | `task` |
| `list_tasks` | `form` | `text` |
| `show_task` | `task`, *`wait`*: reply once it is done, stuck or stopped, or its job is paused, *`form`* | `task`, or `leader_asked` with `wait` |
| `apply_job` | `job`: [the job](#a-job), `dir`: the folder of one that begins, *`lead`*: the sender's agent leads it, *`plan`*: only say what there is to do, *`programs`*: how to start its agents | `job`, or `planned` with `plan` |
| `list_jobs` | `form` | `text` |
| `show_job` | `job`, *`wait`*: reply once all of it is done, or it does not get there by itself, *`form`* | `job`, or `task` if the name is that of a task, or `leader_asked` with `wait` |
| `pause_job` | `job` | `done` |
| `resume_job` | `job` | `done` |
| `job_output` | `job`, and for a check other than its own *`criterion`*, *`before`*: the run before the work, *`task`*, *`finding`*: the number of one of that task's, *`from`*: the byte to go on from | `output` |
| `job_proof` | `job` | `text` |

### What there is no request for

Anything that is not above. In particular: sessions, other machines, profiles, upgrades and
ending the server, moving focus, and moving or sizing windows. Nor can a task or a job be
dropped, and `floe agent events` has nothing to go by but `list_windows` with `since`. A process
that runs the agents of several windows cannot say which window it means, as nothing but
its word would tell.

## Events

Each of the `events` has `what` happened and, if known:

| Field | |
|---|---|
| `at` | When, as in `2026-01-31T09:30:00.123Z`. Without it, when the server read the line |
| `conversation`, `child`, `parent` | Whose it is, as in [observe.md](observe.md#fields): `child` is the subagent it is about, and `parent` the one that started that |
| `turn` | The agent's own ID for the turn |

The rest goes by what happened. An event with a field that is not in its row is refused.

| `what` | Fields |
|---|---|
| `began` | `kind` of a subagent, `call` that started it |
| `ended` | `how`: `finished`, `crashed`, `stopped` or `unknown` |
| `now_is` | `state`: `idle`, `working`, `needs_input`, `needs_permission` or `needs_someone`, `text` that it asks |
| `prompt_taken` | `unsaid`: the end of the turn can go without a word |
| `prompted` | `text` |
| `turn_ended` | `how`: `completed`, `failed`, `interrupted` or `unknown`, `why`, `failure`: `passing`, `limited` or `needs_person`, `resets`, `said`, `waits` |
| `tool_began` | `call`, `tool`, `mark`: the same in the call and in a question about it |
| `tool_ended` | `call` |
| `asked` | `request`, `kind`: `input` or `permission`, `text`, `call`, `mark`, `unsaid`: the answer can go without a word |
| `still_waits` | `kind` as for `asked`, `text` |
| `settled` | `request` or `call`, `withdrawn` |
| `nobody_waits` | none |
| `child_announced` | `call`, `kind`, `about`, `background` |
| `child_described` | `of`: the subagent, and as for `child_announced` |
| `children_left` | `running`: the IDs of those that still run. Without it none does |

These are what floe's hooks tell of an agent. They are not the events that a plugin writes to
`floe agent observe`, which [observe.md](observe.md) describes: that command turns those
into these.

```json
{"v":1,"id":1,"do":"observe","with":{"agent":"myagent","events":[{"conversation":"c1","turn":"t1","what":"tool_began","call":"x1","tool":"shell"}]}}
{"v":1,"id":1,"do":"noted","with":{}}
```

## Calls and questions

A `call` has an `action`: `ask`, `run`, `create`, `edit`, or `use` for any other tool. Besides
it can have its `id`, the `dir` that it runs in, a `path`, what is `new` and the `old` that
this replaces, the `parts` that the agent's own dialog shows, what it is `about`, a `note` of what
that dialog leaves out, and for `ask` the `items`.

A `question` has `items`, and `permission` if it asks to allow something. Each item has its `text`
and can have a `header`, a `dir`, `parts`, `options`, and `multi`, `free_text` and `empty_text`:
what shows in the field for an answer in words while that is empty. An option has a `label`, and can have a
`description` and `in_window`, if it can only be picked in the agent's window. In `windows` a
question also has the `id` by which it is answered. In a request it has none.

```json
{"v":1,"id":2,"do":"observe","with":{"agent":"myagent","events":[{"conversation":"c1","what":"asked","request":"r1","kind":"permission","text":"Run make?"}],"question":{"permission":true,"items":[{"text":"make all","options":[{"label":"Allow once"},{"label":"Reject"}]}]}}}
{"v":1,"id":2,"do":"pass_answer","with":{"answer":"a1","conversation":"c1","request":"r1","answers":[{"picks":[1]}]}}
{"v":1,"id":3,"do":"answered","with":{"answer":"a1","how":"accepted"}}
```

## A job

`job` has the fields of [a job file](jobs.md), with three differences: its name is in `name`, lists of
named things are lists in which each has its `name`, and a command is a list of its words. The
sender reads the file, so the server never reads YAML from a sandbox.

`programs` has a `leader` command, and `agents` and `reviewers`, each of them a list of a `task` and the `command` for
it. These begin with a program's absolute path, as only the sender can look one up
in the sandbox. Ask with `plan` first to learn which are needed.

There is no field for what a check did before the work. The server runs those checks itself,
in the sandbox, as it makes the worktrees.

```json
{"v":1,"id":4,"do":"apply_job","with":{"job":{"name":"csv","goal":"Download reports as CSV","tasks":[{"name":"api","agent":["claude"],"prompt":"Add GET /export","check":"make test"}]},"dir":"/src/shop","plan":true}}
{"v":1,"id":4,"do":"planned","with":{"new":true,"agents":["api"]}}
```

## Replies

| `do` | Fields |
|---|---|
| `done` | none |
| `refused` | `code`, `text`: why, for people. Nothing was done |
| `noted` | *`by_another`*: the window belongs to an agent that runs the one observed |
| `pass_answer` | `answer`: its ID, `request`, *`conversation`* and *`child`* as the sender told them, `answers`: as in `answer` |
| `windows` | `seq`, `windows`: see below |
| `opened` | `window`, *`worktree`*: the folder of one that was made, *`new_branch`*: its branch was too |
| `screen` | `seq`, `lines`, `from`: the number of the first of them, `top`: that of the first on the screen, `oldest`: that of the first that floe still has |
| `typed` | *`kept`*: the agent gets it once what it asks is answered, *`followed`*: `followed` replies are to come |
| `followed` | *`started`*, *`over`*: this is the last, *`agent`*: as it was then, *`said`*: its answer, *`unsure`*: floe cannot tell which that is |
| `task` | `task`: see below, *`text`* |
| `job` | `job`: see below, *`text`* |
| `leader_asked` | `text`: what an agent that the sender leads asks, and how to answer |
| `planned` | *`new`*: a job begins, *`dir`*: the folder of one that there is, *`leader`*, *`agents`* and *`reviewers`*: whose programs to look up |
| `output` | `what`: which run that was, and how it went, `text`, *`next`*: the byte where the rest begins |
| `text` | `text` |

Each of the `windows` has an `id`, its `session`, `number` and `page`, and can have a `name`, `yours` for
the one that the request came from, and an `agent`. That has its `state` and `status`, and
can have `kind`, `failed`, `failure`, `resets`, `since`, `message`, `dir`, `about`,
`question` and `subagents`, of which each has `id`, `kind`, `about`, `state`, `failed`, `since` and
`message`. The words are those of `floe agent list --json`.

A `task` has its `name`, `state` and `status`, and can have a `report`, a `failure`: how its
check last failed, its `agent`, and `paused`: why its job is. A `job` has its `name` and `status`, and can
have `over`, `paused`, `failure`, `yours` if the sender's agent leads it, and its `tasks`.

Why a request was `refused`:

| `code` | |
|---|---|
| `bad_request` | It makes no sense, or the line does not |
| `unknown` | There is no such request |
| `other_version` | The line is of another version of the protocol |
| `too_long` | The line is over a limit, or the reply would be |
| `too_many` | The sandbox has as much open, or asks as often, as it may |
| `not_allowed` | No one in a sandbox may do that, or not to that window |
| `only_user` | That is for the user to answer |
| `gone` | The window, question, task or job is no more |
| `none` | There is no such thing |
| `blocked`, `quiet` | The agent waits for an answer, or may do |
| `busy` | The shell is not done with the line before. Try again |
| `failed` | Anything else |

## Limits

A line over the first of these ends the connection, as there is no telling where the next one
begins. Whatever is over another is refused.

| | At most |
|---|---|
| A request | 1 MiB |
| A reply | 8 MiB |
| Brackets within each other in a request, in a reply | 8, 10 |
| Values in a line | 20,000 |
| A text, such as a prompt or a command | 256 KiB |
| A name or an ID | 256 bytes |
| A path | 4096 bytes |
| Arguments of a program | 1000 |
| Keys in a `send_keys`, each character of a text being one | 1000, of which 10 can be keys by name or line breaks |
| Events in an `observe`, subagents in one | 100, 1000 |
| Items of a question, options of one, parts of a call or an item | 50, 100, 1000 |
| Tasks of a job, tasks that one comes after | 200 |
| Criteria, decisions, globs in a list | 200, 40, 100 |

Names and paths are one line without control characters. What is typed, run or given to an agent can have line breaks and tabs,
but no other control characters: a key is pressed by its name in `send_keys`. That holds for the
`report` of a task and for `describe` too, which other agents get to read. Only `observe`, and the
`message` of `report` and the `why` of `answered`, can have any, as an agent's hook passes on what it
was given and floe compares some of that with the window. The server cleans it before it shows it or types it into another agent.

A branch has to be one that git allows, so none leads out of the folder that worktrees are in.

The server has limits of its own. Those on connections, requests, bytes and events are for each window's gate, and those
on what goes on or is kept for a sandbox over all its windows:

| | |
|---|---|
| Connections | 32. One more is refused with `too_many` and closed |
| Requests without their last reply | 64, of which 16 on one connection. One more is refused with `too_many` |
| Requests in a second, a new connection being one too | 50, after a burst of 200 |
| Bytes in a second, both ways together | 4 MiB, after a burst of 16 MiB |
| Events in a second, a `report` being one too | 200, after a burst of 2000 |
| Agents, subagents, tool calls and questions of one sandbox that go on at once | 512 together. What begins beyond that is not shown |
| Agents of one sandbox that are over and can be taken up again | 500 |
| What is kept of each text in an event | 4000 bytes, and all that an agent `said` at the end of a turn |
| A call, or a question, that can be answered from outside its window | 16,000 bytes of text in all, 10 items, and 200 parts and options. A longer one is left out, and has to be answered in its window |
| Calls that are held for that | 64 of one window, and 1,024,000 bytes of text of one sandbox. The oldest of the window make way |
| Prompts and questions that the agents in one sandbox have yet to deal with | 128. One more is refused with `too_many` |
| Tasks given in one sandbox that are not over | 64. One more is refused with `too_many` |
| How long a reply can wait to be read | 10 seconds, after which the connection ends |
| Windows that one sandbox has open | 32 |
| Jobs of one sandbox, over or not | 16. One more is refused with `too_many`, until the user drops one |
| Tasks that were given from inside any sandbox and are kept once they are over | 200, apart from the 200 of the user's own |

Asking too fast is not refused: the server reads on more slowly, so that nothing is lost.

## What is allowed

- **See.** The windows of the same sandbox, and no others.
- **Name.** Its own window, and those it can act on.
- **Read, type into, prompt and close.** Only windows that were opened from its own, and the agents of
  a job that it leads. Never its own, and never a window whose sandbox was started by hand in the
  user's shell, as what is typed there can end up outside.
- **Ask.** The agents in the same sandbox, but for one whose sandbox was started by hand.
- **Focus.** Nothing moves it. What is opened is in the background.

- **Jobs.** `apply_job` begins a job [in the sender's sandbox](jobs.md#jobs-in-a-sandbox), or changes one of
  its own. Only an agent that floe started in the sandbox can, and never one in a sandbox that was started by hand.
  The server runs the checks before the work in the sandbox and makes the worktrees itself, from the root of the
  project, and takes nobody's word for what came of either. The job's folder has to be in the project. The other
  requests about jobs see and change only jobs that were applied from the same sandbox, and answer for any other
  as for one that is not there.
