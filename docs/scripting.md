# Scripting

Scripts, and coding agents, drive floe with commands named as in tmux.
Each sends one request to the server and exits when it is done:

```sh
t=$(floe split-right --no-focus --name tests)  # prints the new window: 1:2
floe run -t "$t" 'make test; echo "tests done: $?"'
floe wait-output -t "$t" --regex 'tests done: [0-9]+' --timeout 10m
floe read -t "$t" --lines 20
floe kill-window -t "$t"
```

| Command | Does |
|---|---|
| `ls [--json]` | List the sessions: names, windows and attached terminals |
| `attach [-t] [NAME]` | Show a session in this terminal |
| `new [-s NAME] [-c DIR] [-d] [--json]` | Make a session and attach to it, or with `-d` leave it running and print its name |
| `rename-session [-t SESSION] NAME` | Rename a session |
| `kill-session [-t] [NAME]` | End a session and every program in it |
| `new-window [-t SESSION] [--new-page] [OPTIONS] [COMMAND...]` | Open a window floating on top of the others, or with `--new-page` on a page of its own, and print its target |
| `split-right`, `split-down` `[-t TARGET] [OPTIONS] [COMMAND...]` | Split a window, open one beside or below it and print its target |
| `rename-window [-t TARGET] NAME` | Name a window |
| `focus-window [-t TARGET] [--switch] [--json]` | Focus a window, bringing it to the front; with `--switch`, if no terminal shows its session, the one used last switches to it; with `--json`, print the process ID of the floe client that shows it |
| `next-page`, `prev-page` `[-t TARGET]` | Show the next or the previous [page](keys.md#pages) of the session |
| `to-new-page`, `to-next-page`, `to-prev-page` `[-t TARGET]` | Move a window to a page of its own, the next page or the previous one |
| `move-to-page [-t TARGET] WINDOW` | Move a window to the page that another window of its session is on |
| `kill-window [-t TARGET]` | Close a window and end its program |
| `send-keys [-t TARGET] [-l] KEYS...` | Type into a window: key names such as `enter`, `esc` or `ctrl+c` as keys, anything else as text, everything as text with `-l` |
| `run [-t TARGET] COMMAND...` | Type a command into a window's shell and press enter, only while the shell is at its prompt |
| `read [-t TARGET] [--lines N] [--scrollback]` | Print the text on a window's screen, and its history with `--scrollback` |
| `wait-output [-t TARGET] (--match TEXT \| --regex RE) [--timeout D] [--scrollback]` | Wait until a window shows a line that matches, and print it. TEXT can end in spaces, as a prompt does; `--regex` sees lines without the spaces at their end |

The commands that open a window take `-c DIR` to start in, else the
current directory; `--name NAME`; `--no-focus`, which opens the window
behind the focused one so whoever is typing there carries on; and `--json`
to describe the window as JSON instead of printing its target. They run
COMMAND instead of a shell if given, and the window closes when it exits.
`--sandbox` starts the shell or COMMAND in a [sandbox](configuration.md#sandboxes), and fails
if there is no `fsb` to start it with. `--no-sandbox` starts it outside of one, whatever the
setting `sandbox` says. From inside a sandbox every window opens in that sandbox, and
`--no-sandbox` is refused.

A window that opens with `--no-focus`, or moves, leaves the page on screen as it is, and
`focus-window` goes to the page of its window. `agent list --all --json` lists every window
with its `page`. That number only tells which windows are on the same page, and pages are in
its order: commands name a page by a window on it.

Every action a key can do from a script is a command too, named as its
[key binding](configuration.md#custom-keys) is: `focus-left`, `focus-next`,
`resize-right [CELLS]`, `move-left [CELLS]`, `tidy`, `maximize`,
`minimize`, `restore`, `pin` and the rest. Those that open something on
screen, such as `theme`, or change which session a screen shows, such as
`next-session`, only work from the keyboard; `focus-window --switch` is
how a script takes a terminal to another session. `floe help` lists every
command and `floe COMMAND --help` says what one takes.

A target names a window as `SESSION:WINDOW`, such as `main:3` or
`main:logs`, or just by its number or name in the current session. Run
inside floe, a command acts on the window, or the session, it runs in,
even when another window has focus, so a script in a background window
never disturbs the one you are typing in. floe tells each program its
window through `FLOE_PANE`. Run outside floe, a command acts on the
focused window of the most recently used session, except that `send-keys`,
`run`, `read` and `wait-output` need a target. An empty target, as from a
shell variable that is not set, is refused rather than taken as this window.
Only `attach` and `new` start a server.

`run` refuses to type while a program runs in the window, so no command ends up as that
program's input. If the shell is not done with the line typed before, as when it is still starting,
`run` waits up to 5 seconds for it and then refuses too. To run several commands one after
the other, give them to one `run`: `floe run -t "$t" 'make && make test'`.

A command that fails says why on stderr and exits with a status that says
how: 1 when something went wrong, such as no server or no such window; 2
for a mistake in the command itself; 3 when the window it waited on
closed; 4 when an agent it waited on is blocked, waiting for an answer;
5 when that agent's turn failed; 6 when it went quiet, so is done or waiting
for an answer; 124 when it timed out. `floe msg COMMAND`,
from before these were commands, still works.

## Driving agents

Scripts and other agents can drive agents too:

```sh
floe agent list                    # every agent, its window and status
floe agent start --no-focus --worktree fix-login --prompt "fix the login bug" -- claude
floe agent prompt main:3 "now add a test" --wait
floe agent ask main:3 "which port does it use?"  # wait, and print only its answer
floe agent wait main:3 --until blocked
floe agent answer main:3 --id ID 2 # pick the second option of its question
floe agent read main:3 --lines 20  # the text on its screen
floe agent events --json           # every change, as it happens
floe agent events --steps          # and every turn, tool call and question
floe agent help                    # everything, with exit codes
```

An agent may ask something before it takes a prompt, such as whether to trust its
folder. floe then keeps the `--prompt` it was started with, says so, and types it once
you have answered in the agent's window.

A window is named `session:window`, such as `main:3` or `main:logs`, or
just by its number or name in the current session. `--worktree BRANCH`
runs the agent in a git worktree of that branch, made if needed beside the
repository in `<repo>-worktrees/<branch>` (for an agent in a
[sandbox](sandbox.md#weaker-than-it-looks) only at the root of its project), and `--no-focus` opens its
window behind the focused one. With `--helper` it opens minimized. `prompt` is refused while the agent is
blocked, so it never answers a question by mistake, or `quiet`, as it may be
asking one, and when the window's
shell is at its prompt, so the shell never runs it as a command.

Where a window is in a [sandbox](configuration.md#sandboxes), `list` has a column `SANDBOX`. What an agent in one
says can be written by hostile code, so floe does not tell it to an agent outside that runs `list` or `events`: the name,
message, description, directory, branch, question and subagents' words are left out, a note on stderr says so, and in
`--json` that entry has `text_left_out`. The same goes for what an agent asks when `floe agent wait` or `prompt` ends with 4, and for
[tasks and jobs](#jobs-and-tasks). `--sandbox-text` shows them all the same. At your own prompt you always see
them. This keeps such text out of an agent's way and is no lock: `floe agent read` and `wait-output` show the text of any window, and
`floe agent ask` the answer, and only say on stderr that it is from a sandbox.

With `--json`, `list` and `events` also say where each agent works and what
it has started: `dir`, its directory's absolute path, `branch`, its git
branch, `sandbox`, which is `sandboxed` in a window that floe started in a [sandbox](configuration.md#sandboxes),
`guest` with one that was started by hand and `bare` for an agent in none though the setting asks for one, or a window that could get none,
`description`, what it says it is doing, and `subagents`, oldest
first, those running and those that finished in the last minute. Each has a
`state` and `since`, and where known an `id`, `kind`, `description` and the
`message` it is blocked on. An agent whose last turn failed has the `status`
`failed` and the reason as its `message`. One that rests while floe
[checks its task](jobs.md#checks) has the `status` `working` and the `message` `checking`, or `reviewing` while another agent [reviews it](jobs.md#review). Its `state` is `idle`, as it can take
another prompt, with `failed` set to true, which a subagent can have too. Where the
agent tells floe what kind of failure it was, `failure` is `passing` (it is
overloaded, or the network is down), `limited` (a usage limit is used up, until the
time in `resets` if that is known) or `needs_person` (to sign in, pay or be given
access). `wait`
for `idle` or `done` and `prompt --wait` end then, but exit with 5. Whatever is
unknown or empty is left out. `events --json` prints a line when any of these
change; without `--json` it prints only changes of status.

`prompt --wait` ends once the agent and its subagents rest. With the
agent's hooks installed, or for an agent that uses `floe agent observe`, floe
follows the very turn that the prompt starts, or the one that takes it in, so one
typed while the agent still works is waited for as well. If that turn ends and no
other starts within two seconds, it took the prompt in. Several can wait for one agent
at a time: each waits for the turn with its own prompt. A subagent that the agent had
started for something else is waited for too, unless the agent turns to other work first.
Any other agent is judged by the changes of its state.

`ask` prompts the agent, waits as `prompt --wait` does and prints the last thing it
says, so one agent can ask another what it knows. An agent that is asked by
another is told who asks, that it is not you, and to change nothing for it. It cannot
ask others until it has answered, so agents never wait for each other in a circle.
What the agent says about anything else, such as another's question, what you typed
yourself or what a subagent from before found, is never printed as the answer. That goes
for a turn that took in something newer after the question too, as its last message answers
that. If floe cannot tell which answer is to the question, `ask` says so and exits with 1. That can take
ten seconds after the agent came to rest, as its next turn may still begin.
Floe's skill has an agent ask questions on its own when another would know. It gives
work only to agents that it opened for it, and to others only if you say so. An agent
whose hooks do not hand over what it said has the text on its screen printed instead, and a line on stderr says so.
[Which do](agents.md#asking-an-agent) is listed for each.

### Jobs and tasks

A task is a piece of work that one agent says itself is done, and that others can
follow on from:

```sh
floe task give work:2 "Add GET /export to the API" --name api
floe task give work:3 "Add an export button that calls it" --name button --after api
floe task give work:4 "Review both" --name review --after api --after button
floe task list                     # who does what, and how far it is
floe task wait button              # until it is done, and print its report
floe task show api                 # its prompt and its report
floe task drop button              # forget it
```

floe types a task into its agent once that rests, and once the tasks it comes
`--after` are done, along with their reports. The agent ends it with one of:

```sh
floe task done "GET /export takes from and to, and returns CSV"
floe task stuck "There is no test database"
```

An agent that gave a task is told, once it rests, that it is done, stuck or
stopped. So one agent can hand out work, and go on or end its turn meanwhile.

- Agents that work together have a leader, and are below it in the sidebar. An agent
  gets one in two ways: another starts it with `floe agent start --helper`, or gives it
  a task. Who only started it does not matter, so an agent can start another that leads
  agents of its own. One that leads others keeps them when it is given a task, and they
  move below whoever gave it along with it.
- An agent leads one job at a time: what it gives while that is open is part of it. For
  another goal it has floe open a new leader, with `leader:` in a [job file](jobs.md#who-leads).
- An agent with a task that is waiting, working or stuck cannot start a job, and one two levels
  below the top cannot lead others at all. floe refuses that before it opens anything, and
  says what to do instead. None of this holds for what you do yourself.
- An agent does its tasks one at a time, in the order they were given. While it
  works on one it cannot give any.
- `done` and `stuck` are about the task that the agent was last given. To end an
  older one that was stuck or stopped, name it: `floe task done --task api "On 8080"`.
  What floe types into an agent has the task's number instead, as in `--task '#7'`, which no other task has. While
  the agent has two to go on with, as when the check of an older one failed, floe refuses a word that names
  neither, and a name that two of its tasks have.
- If a [job file](jobs.md#checks) gives the task a check, `done` returns at once and floe runs that. The task is
  `checking` until it passes, or `check queued` while the check [waits for others to end](jobs.md#checks). If it fails, floe tells the agent, which goes on. A task given with `floe task give` has none.
  If the file says [what the task may change](jobs.md#what-a-task-may-change), floe looks at that first, and the task is `checking` then too.
  Its agent has the status `working` all the while, with `checking` as its message, and `floe agent wait` waits until that is over.
- If the file gives the task a [`review`](jobs.md#review), the task is `reviewing` once its check has passed: floe opens
  another agent in a checkout of what the task's branch has committed. That agent ends with `floe task pass`, or with
  `floe task fail "PROBLEM" --run 'COMMAND'`, or `--script FILE` for a command of more lines. Both work only in the
  window that floe opened for it. floe runs the command in a clean checkout, and only if it fails does the task go back
  to its agent, as after a check that failed. The task's agent has `reviewing` as its message meanwhile. The reviewer's
  window stays open then, and floe has the same reviewer look again once the agent says that the task is done.
- For a task that is [limited in what it may change](jobs.md#findings-and-the-limits-of-a-task), `floe task fail` also
  needs `--path PATH`, once for each path that the task's agent would have to change to put the problem right. If one
  of them is frozen or not among what the task touches, the command fails and says why: the finding is refused, does
  not count and takes no try, and floe does not run its command. floe goes by the reviewer's word for the paths.
- A task of a job with a name whose agent's turn failed can be `retrying`: floe [asks the agent to go on](jobs.md#turns-that-fail)
  after a while. With `--json`, `retry_at` says when and `turn_failure` why. Its agent
  has the status `working` until then, and `failed` only once the task has stopped.
  That goes for what is in its [job file](jobs.md), and for what the agent that leads it gives with `floe task give`
  while the job is open. Any other task stops when a turn fails.
- One that comes to rest with its task open is reminded of it once. If it rests
  again, or its turn fails, it exits or its window closes, the task has
  `stopped`: floe cannot tell whether it is done. A task goes on while its agent
  rests only until something that it left running ends, such as its tests in the
  background, if the agent tells floe of that. Claude Code does.
- What comes after a task that is stuck or stopped waits until you decide. Help its
  agent, which can still say that it is done, or give a task of the same name again,
  which takes its place. One that [a finding holds](jobs.md#what-only-you-can-change) an agent can give only to an agent in its worktree.
- A question with choices that the agent of a task opens goes to the agent that
  [leads it](jobs.md#who-leads), which is told how to answer once it rests. The task `asks leader`
  until then, and nobody calls you. If the leader is in `floe task wait` or `floe job wait`, that ends
  with the question on stderr and exits with 4. A helper without an open task asks you.
- While its agent waits for an answer of yours a task `needs you`, also one that it has yet to
  start on. floe types nothing into the agent then, nor while it is `quiet`, nor for two
  minutes after someone typed there without sending it. If you began to type while the
  agent worked, the two minutes start when it comes to rest. If the text is still there after that, floe
  does not remind the agent or tell it that its check failed, as that would send the text too: the task stops.
- Tasks and reports are kept when floe restarts, the last 200 or so, and those not done
  [carry on by themselves](jobs.md#when-floe-restarts), also after `floe kill-server`, which does not end a job.
  Pause or drop a job to stop it. A task given to an agent that you started by hand stops
  if floe cannot bring back its conversation.

This works with any agent that can run a command and that floe sees come to
rest. `list` and `show` take `--json`. `wait` exits with 4 if the task is stuck or asks you as its leader, 5
if it stopped or its job is paused, and 3 if it was dropped.

With a [job file](jobs.md) you say it all at once: the goal, the tasks, what comes after
what and which agents do them. floe opens the agents and hands out the tasks:

```sh
floe job apply export.yaml         # begin it, or update the one of that name
floe job apply export.yaml --lead  # the agent that runs this leads the job
floe job apply export.yaml --outside  # outside any sandbox, whatever the setting sandbox says
```

`apply` prints the job with the window of each agent, and exits with 1 without having done
anything if any of it cannot be. A job piped in with `-` is
[saved in the project](jobs.md#where-jobs-are-kept), to edit and apply again.

A job whose file says `sandbox: true`, or that an agent in a sandbox applies, is [all in that
sandbox](jobs.md#jobs-in-a-sandbox) and stays there. In a project where programs have run in a sandbox, a new
job that would run outside is refused until you add `--outside`. From inside a sandbox the commands for jobs
and tasks are the same, and know of the jobs of that sandbox only.

Tasks make up a job. The tasks that an agent gives are one job, which it leads, until all
of them are over: what it gives then begins a new one. Such a job goes by the name of the
agent's window. Those you give yourself are a job without a leader, called `you`. A job from
a file has the name and the leader that the file gives it.

```sh
floe job list                      # who leads each, how much is done and what needs someone
floe job show export               # its goal, its leader, what it has taken, its receipt and its tasks
floe job proof export              # in short, how much of it floe saw itself, to show when it is over
floe job output export tests       # all that the check of a criterion printed when it last ran
floe job wait export               # until all of it is done, and print the reports
floe job pause export              # hand out, check and review nothing until it is resumed
floe job resume export             # go on, from how its tasks are by now
floe job drop export               # forget it and its tasks
```

`wait` ends as soon as a task is stuck or has stopped, with the same exit codes, and with 5 if the job's
own check failed or the job is [paused](jobs.md#pausing-a-job). With `--json`, a paused job has the `status` `paused`, by whom as `paused` and since when as `paused_since`. `check_failure` has how a check failed and the end of its output, or with `scope` set the paths that a task
[may not change](jobs.md#what-a-task-may-change) and did. `frozen` and `touches` are what the file says of those, `base` the commit that a task began from, and `first` the one that the work in its worktree began from, if a task was there before it: what is frozen is told against that. `tip` is the commit that the branch of a task was at when floe found it done, which it keeps for a task that comes after: what that one [merges of it](jobs.md#what-a-task-may-change) is not charged to it. `cost` is what a job with a name [has taken so far](jobs.md#what-a-job-has-taken): `planned_tasks` that it began with, the `tasks` it has now, those `dropped`, the `agents` it opened or took in, how often a task was `given_again`, and for how many `seconds` it has run. `decisions` are what the job has as [settled](jobs.md#decisions), and `set_by` says who last set its `criteria`, what is `frozen` and its `decisions`, each `user` or `agent`: [only you](jobs.md#what-only-you-can-change) can change those. floe goes by the window that a command is run from: `user` is whatever was applied from a window without an agent, or from outside floe. `criteria` has each of a job's
[criteria](jobs.md#criteria) with its `status`: `passed`, `failed`, `running`, `not run` or `no check`. If a job
has a goal, each agent is told it along with its task.

`floe job show` prints the [receipt](jobs.md#the-receipt) of a job: what floe itself knows came of it, from exit
codes, what changed on disk and its own records. `floe job proof JOB` prints the [proof](jobs.md#the-proof), its short form:
what is `shown` by a check that floe ran and that passed, what is `on someone's word`, and what `failed`, is `not done` or was
`dropped`. It exits with 0 whatever it says: for an exit code use `floe job wait`. With `--markdown` it is a block of code to put in a pull request:

```sh
gh pr create --title "Export any report as CSV" --body "$(floe job proof export --markdown)"
```

`floe job output JOB [CRITERION] [--before]`, or with `--task TASK`,
prints all that a check printed when it last ran, and exits with 1 if floe has no run of it or kept nothing.
With `--task TASK --finding N` it prints that of the command of the Nth finding of the task's reviewers that counted. With
`--json`, a criterion has `check_run` for its last run after the work and `before_run` for the one before it, and a
task with a check `check_run`: when it `ended`, `took_ms`, whether it `passed`, its `exit_code`, or `how` it ended
if it did not exit by itself, the file with its `output`, how many bytes it `printed`, and `cut` if the middle of
those is not kept. A task also has how many paths it `changed` when floe last `looked` and when that was, how often it was `given_again` under its name with the `earlier_tries` that failed before, and how often floe found that
it had changed what its job froze (`frozen_breaches`) or another job froze in its worktree (`others_breaches`), left its `touches` (`touches_breaches`) or made a link to a folder (`link_breaches`). A task with a [`review`](jobs.md#review) has the command as `review`, and `reviewed`: its `status`, which is `pending` before
the first review has ended, `running`, `passed`, `found` if a finding counted and the task went back, `waived` if the task
passed as none of the findings counted, or `missed` if it is done without a review, with `why`; the `commit` that was
reviewed and when the last review `ended`; how many `reviews` there were and how many findings `counted` and were `dismissed`; how many paths its check left in no commit, which no reviewer saw (`check_left`); the window of the `reviewer`
at work, or of the one that waits to see its finding put right; and `findings`, the last that counted, each with its `problem`, `command`, `commit` and `run`, which is as
`check_run`, the `paths` that its reviewer said would have to change, and `since`, what became of it: its `status`, which is `open` until a review of the task has ended
since, `passed later` if a reviewer then passed a later commit, which is not to say that it is put right, `not acted on` if one passed the same commit or `never passed` if the task was done without that, with the
`commit` and when (`at`), `same_reviewer` if the one that handed it in passed the task, how often the task was `given_again` before that, and `stuck` if its agent said that it was.
`refused` counts those of `dismissed` that floe refused as they named what the task may not change, and `refusals` are the last of them, each with its `problem`, the `paths` with why, its `commit` and when.
A dropped task has `reviewed` too, without the reviewer. In `check_failure`, `review` is set if the command of a finding failed and not the task's check. `answers` are the
questions that an agent answered in place of you, each with its `task`, its `asker`, who it was answered `by`, when,
and the `question`, `options` and `answer` of each part, and `answers_lost` how many earlier ones are no longer kept. One with `did` is what an agent decided for a task whose
agent had said that it was stuck: `gave again`, `dropped` or `applied`, which is the job's file, with the tasks that this `added` and `changed`, and why the task was `stuck`, in
its agent's words, since `stuck_at`. `dropped` are the
tasks of the job that were dropped, each with its `status` then, its failed `tries` and the same counts of breaches, and `dropped_lost` how many earlier ones are no longer kept.

For an agent outside, `floe task` `list`, `show` and `wait` and `floe job` `list`, `show`, `wait` and `proof` leave out what a
program in a [sandbox](sandbox.md) can have written: names, prompts, reports, what checks printed and all that the file of a job in
a sandbox says. What floe knows itself stays, such as states, exit codes and commits. Such a task or job goes by its number, as in `#7`, which every
command takes in place of a name. `floe job output` is refused for one. `--sandbox-text` shows it all.

A task was once called a job. `floe job give`, `done` and `stuck` still work, and `show`,
`wait` and `drop` also take the name of a task. If a job and a task go by the same name, that
means the task, unless the job was given its name and does not only go by its leader's window.

### What agents do

`events --steps` also prints what each agent and subagent does, for scripts that
need more than its state:

```
15:04:05 main:3 claude turn_started
15:04:07 main:3 claude tool_started Bash
15:04:07 main:3 claude asked permission Claude needs your permission to use Bash
15:04:12 main:3 claude turn_ended failed API overloaded
```

With `--json` such a line has an `event`, which the others do not, and the `time`
it happened, which can be before that of a line already printed:

| `event` | With |
|---|---|
| `agent_started`, `agent_ended` | `how`: `finished`, `crashed` or `stopped` |
| `child_started`, `child_ended` | the same, of an agent that another one runs, such as a subagent, and its `description` |
| `turn_started`, `turn_ended` | `turn`, `how`: `completed`, `failed` or `interrupted`, and `why` it failed |
| `tool_started`, `tool_ended` | `turn`, `call` and `tool` |
| `asked` | `request`, `kind`: `input` or `permission`, and the `message` |
| `settled` | `request`, `how`: `answered` or `withdrawn` |
| `steps_lost` | nothing: some are missing here, as whatever reads this was too slow |

`how` and `kind` are `unknown` where floe cannot tell, and a second `turn_ended`
for the same `turn` can still say how it ended. `agent` has the agent's `id`,
which stays the same while the server runs, its `kind`, the `parent` that runs it
and, as `subagent`, the `id` that `list --json` gives it. `turn` is unique to the
agent. Without hooks or `observe`, floe sees little more than turns.

With the hooks of an agent installed that has "yes" under Answers, `floe agent
list --json` and `events --json` give what it asks while blocked under `question`:
its `id`, its `kind` (`choice` or `permission`) and its `items`, each with its `text`
and `options`. `floe agent answer` answers it, with one answer for each item:
`2` picks an option, `1,3` several where `multi` is true, and `text:SOME
WORDS` gives an answer of your own where `free_text` is. An `id` that the agent no
longer asks, as when someone was faster in its window, exits 1 and answers nothing.
While the question is for the agent's leader, its `status` is `asks leader` and its `state` still `blocked`.

Permission is for you to give. From a window where an agent runs, `floe agent
answer` refuses to answer a question of kind `permission`, or one that may be, and `floe send-keys` to type
into any agent that is waiting for an answer. This keeps agents from approving
each other's work by mistake; it is no protection from a program that hides which
window it runs in. Your own scripts, run from a shell, are not held back.

- Claude Code, Codex, Gemini CLI and Qwen Code are answered by typing in their window. floe checks before
  each key that the window still shows that very question, and otherwise types
  nothing more and exits 1. It leaves out `question` whenever it is not sure: for a
  subagent's question, a dialog too tall for its window, and permission for
  anything but running a command and, but for Codex, writing or editing a file.
  An option with `in_window` can only be picked in the window. `dir` says where a
  command would run if the agent's own dialog does not, as in Codex. Whatever else
  the dialog leaves out of a call is in `text`, after "Not in the window:" (Kimi
  Code and Grok have it elsewhere, see below). While two calls of an agent are open that
  look the same in its window and are not, floe leaves out `question`.
- Kimi Code is answered in the same way: its questions, and permission to run a
  command or to write or edit a file, if its window shows all of it. In fullscreen
  mode it shows only the first six rows, so a longer command or file has to be
  answered there. `header` adds what its dialog leaves out, such as that a command
  runs in the background or that text goes at the end of a file. "Approve for this
  session" and "Reject with feedback" can only be picked in the window.
- MastraCode is answered by typing in its window too, under the same checks: its
  questions, whether it may use a tool, and whether it may use a directory. Its plans
  are left to its window, and so is a list too long to show at once. floe never turns
  on its YOLO mode, and does not offer that. Without that mode MastraCode asks whether
  it may ask a question before it does, so there are two to answer.
- Grok is answered by typing too, with the same checks. Allowing a command always, or
  everything from then on, can only be done in its window, and so can its edits, as it
  shows no more of them than the file. In a small window it leaves out rows without
  saying so, and then floe leaves out `question`.
- OpenCode 2 is answered through floe's plugin, whatever its window shows, and so
  are its subagents. floe leaves out `question` where the plugin cannot tell all of
  what is asked, and the option to always allow something where that would
  allow more than is shown, such as every edit.
- OMP is answered through floe's extension, whatever its window shows. floe leaves out
  `question` for the forms that OMP asks its own questions with, and wherever it cannot
  tell all that an approval allows. To approve for the session takes the window.
- Kilo Code is answered in the same way. Commands of a skill, leaving the sandbox and
  what an organization manages have no `question`: Kilo Code wants a person to
  approve those, in its window. To reject turns down all that the session asks for.
