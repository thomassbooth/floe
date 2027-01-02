# Job files

A job is a goal that several agents work towards. A job file says what the goal is
and splits the work into tasks, each for an agent of its own. It is YAML, and

```sh
floe job apply export.yaml         # or - for standard input
```

carries it out. You can also give agents work [with commands](scripting.md#jobs-and-tasks).

**Apply only files you trust**, as with a Makefile: the commands in one run as you.

With the tasks written out, floe starts each once those it comes after are done:

```yaml
job: csv-export
goal: People can download any report as CSV
check: make test
tasks:
  api:
    agent: codex
    prompt: Add GET /export to the API, with tests
    check: go test ./api/...
    worktree: csv-api
  button:
    agent: claude --model opus
    after: [api]
    prompt: |
      Add an export button to the report page that calls GET /export.
      Show an error if it fails, as the print button does.
    retry: 1
```

With only a goal and a leader, that agent plans the tasks:

```yaml
job: csv-export
goal: People can download any report as CSV
leader: claude --model opus
```

## Where jobs are kept

Agents write each job to `.floe/jobs/NAME.yaml` at the root of the project, and edit and
apply that file to change it. The root is that of the git checkout, so a worktree has its
own, or outside git the job's folder. You can keep a job file anywhere else too: floe does not copy it.

- A job from standard input is saved there once it was applied, with any `/` in its name as `-`.
  If floe cannot write there it says so, and the job goes on.
- floe never writes over such a file. If it differs from what is piped in, nothing is applied:
  edit the file and apply that.
- floe gives `.floe` a `.gitignore` of its own that has git ignore all of it, unless there is one. To
  commit your jobs, change that one: floe leaves it as it is.

The file is only the plan. How far a job is, `floe job show` says, and what came of it its [receipt](#the-receipt).

## What apply does

It first runs the checks that the file says something of [before the work](#criteria), and goes on only if that holds.
Then it opens a window for each task's agent, all at once and tiled on a [page](keys.md#pages)
of the job, in the session it is run from or that `--session` names. The page you are on stays
as it is. Each window is named after its task: click it in the sidebar, or press `ctrl+b >`, to see
it. Tasks added later open on the same page, or on a new one once that has gone. A leader's window
opens behind the one you are in. floe
types a task into its agent once the tasks it comes after are done, with the goal and their
reports. The agent then [says itself](scripting.md#jobs-and-tasks) that it is done or
stuck.

Either all of a file is carried out or nothing. If there is a mistake in it, a program is not
on your `PATH` or an agent does not start, floe says which, closes the windows it had
opened and removes the worktrees it had made.

The job's folder is the one that apply is run in when the job begins. The agents get
the environment of whoever applies the file.

### Who leads

A leader hears when a task is done, stuck or has stopped, and once all are done judges whether
the goal is met and reports to you. floe tells it to show the job's [proof](#the-proof) then, in its report and in
the pull request if it opens one, as `floe job proof NAME --markdown` prints it, with its own judgment beside it and not in it. If the job's checks failed and it
leaves it at that, it is to show you the proof too. With each report floe tells it to keep to its plan, and [what the job has taken](#what-a-job-has-taken) once it has grown. There is one only if you say so:

- `leader:` in the file has floe open that agent, in a window named after the job. It is told
  the goal and the tasks, or that it is to plan them, which it does by applying a file itself.
- `floe job apply FILE --lead`, run by an agent, makes that agent the leader. No other is
  opened then, whatever the file says.

An agent that is done with a task sends you no [notification](coding-agents.md) if it has a leader: that hears of it, and calls
you as it comes to rest itself. The sidebar still marks the agent as done, until its window
is closed: then its line goes, and the task stays in `floe job show` and the Jobs tab of `ctrl+b w`.

An agent leads one job at a time. While that is open it adds what serves the same goal to that
job's file, and for another goal applies a file with a `leader:`, without `--lead`. That
leader works for nobody: it is not below the agent that applied the file. Once all tasks of its job are
done, or have stopped and it knows, an agent can lead another. One whose own task is
not done cannot start a job, and one two levels below the top cannot lead any.

What its agents ask goes to the leader too, and not to you. It answers what is settled already
and asks you the rest in its own window. floe passes on a question with choices that it can read
and [answer from outside](scripting.md#driving-agents), once the leader rests. Meanwhile you are
not called: the agent shows as at work, and its task `asks leader` in the Jobs tab, where you can
answer as well. An agent that says its task is done or stuck still asks its leader for the rest of that turn.

A question that the leader has not answered when it rests shows as asking, in the sidebar and in `ctrl+b a`,
as the leader may have asked you in its own window. Once the leader works on, it is with the leader again.
After ten minutes without an answer it shows as asking even while the leader works. You get no notification for
either. floe calls you, once for each question, if it cannot read it, if the leader's window closes or its turn
fails, if the leader goes quiet before it was told, or if it does not begin on what floe tells it. Permission is always yours to give.

Without either, the news is yours, in the sidebar and the Jobs tab of `ctrl+b w`.

### Applying it again

As long as floe still has a job of that name, done or not, applying it updates it. Only you and
its leader can do that, and the leader only for the tasks: what the job is held to is
[yours alone to change](#what-only-you-can-change).

- Tasks that are new are added, and those that have yet to begin are changed. One with another
  `agent` or `worktree` gets a new agent. The one opened for it before stays open, and floe says where.
- A task that never began, as its window was closed, gets a new agent if you change it.
- A task that has begun, or is done, cannot change: floe says which, and then changes nothing
  at all. Add a task under another name for what is new.
- An agent cannot change the `check` or `review` of a task that [a finding holds](#what-only-you-can-change), also if that has yet to begin.
- What is done stays done and never runs again. A new task can come after one that is done, and
  gets its report: keep that one in the file as it is. The new task opens a job that was done again, and its leader hears again once all is done.
- A task that is gone from the file stays part of the job, and floe says so. `floe task drop`
  forgets it. The job's `check` or `criteria` stay too if the file has neither. If it has any, they take the place of all there were.
  So it is with `frozen` and with `decisions`.
- `leader` counts only while the job has none. If its leader's window has closed, the news is
  yours, until an agent takes the job over with `--lead`.
- The same file twice changes nothing, but that a job whose tasks are all done is [checked](#checks) again.

A task that has stopped is not tried again this way. [Give it again](scripting.md#jobs-and-tasks),
or drop it and apply the file. To run a whole job again from the start, drop it first:

```sh
floe job drop csv-export
floe job apply export.yaml
```

The windows of its old agents stay open.

### Pausing a job

```sh
floe job pause csv-export
floe job resume csv-export
```

To stop a job for a while, pause it, and to be rid of it, [drop it](scripting.md#jobs-and-tasks). While it is paused, floe hands out, checks and reviews nothing for it, asks no agent to go on after a
[failed turn](#turns-that-fail), and tells its leader and its agents nothing.

- **An agent in the middle of a turn** ends it. floe does not interrupt it. What it then says with `floe task done` or
  `floe task stuck` is kept, and floe acts on it once the job goes on.
- **A check, or the command of a reviewer's finding, that is running** is ended, and runs from the start once the job goes on.
  That takes none of the task's tries.
- **A reviewer** keeps its window and what is left of its time.
- **What an agent asks its leader** waits too. You can answer it in the agent's window.
- **New tasks** can be given, and the file applied again. They wait like the others, though their agents are opened.
- **`floe job wait` and `floe task wait`** end with 5, and say that the job is paused.

Once the job goes on, floe goes by how its tasks are then. No agent is held to have rested, or to have been interrupted, for
as long as the job was paused.

Only you and the job's leader can pause or resume it. A job that is over cannot be paused. `floe job list`, `floe job
show` and the Jobs tab of `ctrl+b w` say that a job is paused, and whether by you or its leader. floe pauses none by itself. It stays paused when floe
[restarts](#when-floe-restarts), and floe does nothing for it until you resume it.

### Jobs in a sandbox

A job is all inside one [sandbox](configuration.md#sandboxes) or all outside. It is in one if its file says
`sandbox: true`, if it is applied by a program that is in a sandbox, or if the setting `sandbox` has agents start
in one and you do not pass `--outside`.

```sh
floe job apply export.yaml            # in a sandbox if the file or your setting says so
floe job apply export.yaml --outside  # outside, whatever the setting says
```

- **Everything of it runs inside:** the agents, the checks of its tasks and its criteria, also those before the
  work, the commands of reviewers' findings and the reviewers themselves. A check that writes outside the project
  fails to, as the agent's own commands do. The receipt and the proof say of each run that it was `in a sandbox`.
- **floe does the groundwork itself.** The checks before the work, the worktrees and the reviewers' checkouts are
  run and made by the server, not by whoever applies the file, as that may be a program in the sandbox. Each
  worktree gets a sandbox run of its own, which is part of the same sandbox. A reviewer's checkout is a
  worktree of the repository at no branch, so that the sandbox can read it. A reviewer that stays after a finding
  gets the next commit in the same folder, made anew, as its sandbox reaches no other: what it left there is gone. git that floe runs on such folders
  runs none of the repository's hooks, and goes into no repository that an agent made inside.
- **It stays there under its name.** A job that is or ever was in a sandbox cannot be applied with `--outside`,
  also after it was dropped and after floe restarts: what ran in there can have written its file. To run it
  outside, read the file and apply it under another name. A job that began outside is never put in a sandbox
  either.
- **Nothing crosses the line.** An agent outside cannot lead a job that is in a sandbox, so `--lead` is refused
  for one unless it is run from inside. An agent in a sandbox gives tasks only to windows of its own sandbox. A task
  that is given from inside, or to an agent in a sandbox, has its check run in the sandbox whatever job it is
  of, and such tasks count against a limit of their own, not yours.
- **Applied from inside**, the job's folder has to be in the project of that sandbox, its worktrees are made
  beside the repository as always, and the agent that applies it has to be one that floe started there: a sandbox
  that you started by hand in your own shell cannot apply one.
- **Without `fsb`**, or with one that is too old, nothing of the job starts and floe says what to install. It
  never runs any of it outside instead.

In a project where programs have run in a sandbox, a new job that would run outside is refused until you add
`--outside`: its agents and checks would reach all that you can, and its file may have been written in there.
floe asks that for the job's folder, for the folder of its file and for all folders above them, so it makes no
difference where you apply the file from.

For a job in a sandbox, the git that floe runs outside, to make worktrees and to tell what a task changed, runs no
hook and none of the filters or merge drivers of the repository's config, fetches nothing that is missing, and takes
no folder for a repository that has no `.git`. floe does not list what to switch off: it has the files written, and
commits merged and compared, by git in an empty repository of its own that reads the objects of yours and no config
but its own. Nor does any git write into your repository for such a job, as that runs hooks, since git 2.54 also those
that a config names: floe writes the worktree and a new branch itself, and only asks git. A repository that keeps its
branches as `reftable` gets no worktree for a sandbox. A worktree is so checked out as git holds the files, in full also where you have a sparse checkout: what
Git LFS keeps is a pointer there. This needs git 2.45 or later. With an older one floe does not run git there, and says so.

Which repository that is floe does not find out from the folder. It asks fsb, with `fsb --dry-run`, and works only in
the repository that fsb reports for the root of the project: a `.git` file, a link or a `commondir` in a folder can be
the work of what ran in a sandbox, and lead to another repository of yours. So a job in a sandbox gets a worktree, a
branch or a reviewer's checkout only if the folder that you apply it in is the root of its project and fsb takes that
for a repository of its own. In a folder below the root, in one that fsb takes for a plain folder, in a repository
that lies in another, a submodule included, and in one that lies in a folder where programs have run in a sandbox,
floe refuses and says why: apply the job at the root of its project, or
leave out `worktree` and `review`. In the repository itself floe writes through no link, be it in the place of its
worktrees, its branches or a folder of them. Nor does it look into a submodule that an agent fetches in its worktree,
or into a repository that it makes there and commits as one: the files in it count as work that is not committed.

### When floe restarts

This is for when the server ends, and the agents with it. When [a newer floe takes its
place](install.md#after-upgrading) they run on, and so do their tasks: none is given again, and nobody is told. Only a check
or review that was under way begins again, a review with a new reviewer.

**A job that runs carries on by itself** once floe is back, whether the server crashed, the machine was started again or you
ran `floe kill-server`. That command stops the server and every agent, but no longer ends a job: the next time floe starts,
its agents are started and work on. To stop a job, pause it or drop it first.

- **A task at work** goes on in its agent's old conversation, if floe [can bring that back](coding-agents.md): floe tells the
  agent that it was cut off, to see how far it got and to go on.
- **If the conversation is not back** within two minutes, or there is none to bring back, floe starts the task's `agent` command
  again, in the same window and folder. The new agent is given the task, with a note that earlier work may be in its folder.
- **An agent that you started by hand**, and gave a task with `floe task give`, has no command that floe knows. If its
  conversation is not back, the task stops. So it does if the window is gone.
- **A task that waited** still waits. When its turn comes and its agent is gone, floe starts that again first.
- **A task that was stuck** is still stuck, and one that was being checked or reviewed is checked again, then reviewed by a new reviewer.
- **The leader** is told once which tasks carried on, which began again and which stopped. If no agent shows in its window
  within two minutes, the job goes on without a leader, as when its window is closed, and the news is yours.

An agent that is started again gets the environment of its window's shell, not what `floe job apply` was run with.

If floe has brought a task back three times and it got no further, the next restart stops that task, as it may be what brings
floe down. `floe task show`, `floe job show` and `floe job wait` say why. The rest of the job goes on, and what comes after the task
waits. It got further if a turn of its agent ended well since, or the agent said that it is done or stuck. Whether to give it
again or drop it is for you to decide, and floe tells the job's leader to ask you. Given [again](scripting.md#jobs-and-tasks), it
can be brought back three times more.

Only a restart does this. An agent that exits while floe runs is not started again, as you may have quit it: its task stops.

## What a job has taken

A leader can add tasks and agents as it goes, and each costs you attention. So floe counts, for each job with a name:

- **how many tasks it began with**: those of the file that first began it, or of its leader's first plan if it began with only a goal,
- **how many it has now**, and how many more were dropped, as the receipt lists them,
- **how many agents** it has opened or taken in, each once: one that gets a second task of the job costs nothing,
- **how often a task was given again** under its name, as the receipt says of each task, and **how long** the job has run, until its last task was done.

```
So far: began with 5 tasks and has 29, 3 more dropped, in 15 agents, 2 given again, over 3h
```

`floe job show` has that line above the receipt, the Jobs tab of `ctrl+b w` has it below the goal, and `--json` has it as `cost`. Once a
job has had more tasks than it began with, those dropped included, floe adds the line to what it tells the leader with each report. Nothing is
refused by it: it is there so that you and the leader see what the job has grown to. floe [tells a leader](#who-leads) to
plan the whole job at the start, reviews included, to send a fix back to its author, and to name work that the goal
does not ask for in its report, for you to decide.

Dropping a task or closing a window takes no agent out of the count, and a dropped task still counts as one that the job had. The count is kept when floe restarts. A job from before
floe counted begins with the tasks and agents that it has. Tasks given without a job file are not counted.

## The job

| Field | | If left out |
|---|---|---|
| `job` | The job's name | Required |
| `goal` | What is to be true in the end. Every agent of the job is told | Required |
| `leader` | The [command](#commands) that starts an agent to lead the job: it decides on tasks, helps those that are stuck and judges whether the goal is met | No agent is started to lead, and news goes to you |
| `check` | A shell command that has to pass once all tasks are done, for the job to be done: see [checks](#checks). Short for one of the `criteria`, so a job has either | The job is done once its tasks are |
| `criteria` | What has to hold in the end, each below its name: see [criteria](#criteria) | Only the `check` counts, if there is one |
| `frozen` | A list of paths that no task may change, such as `[e2e/**, Makefile]`: see [what a task may change](#what-a-task-may-change) | Nothing is frozen |
| `decisions` | A list of what is settled already. Every agent of the job is told: see [decisions](#decisions) | Nothing is told as settled |
| `sandbox` | `true` to have all of the job in a [sandbox](#jobs-in-a-sandbox): its agents, its checks and its reviewers | As the setting `sandbox` says for agents, and in one if it is applied from inside one |
| `tasks` | The tasks, each below its name | Allowed only with a `leader`, who then plans them |

## A task

| Field | | If left out |
|---|---|---|
| `agent` | The [command](#commands) that starts the agent | Required |
| `prompt` | What the agent is to do | Required |
| `after` | A list of the tasks that have to be done first, such as `[api, button]` | The task waits for none |
| `check` | A shell command that has to pass before the task counts as done: see [checks](#checks) | The agent's word is enough |
| `retry` | How often to try again if the task's check or a turn of its agent fails, or it changed what it may not, all together, or `0` for never: see [turns that fail](#turns-that-fail) | `3` |
| `worktree` | A branch, to work in a git worktree of its own | The task is done in the job's folder |
| `touches` | A list of paths, which are all that the task may change: see [what a task may change](#what-a-task-may-change) | It may change all that is not `frozen` |
| `review` | The [command](#commands) that starts an agent which reviews the task before it is done: see [review](#review). Needs a `worktree` | Nobody reviews it |

## Criteria

A goal says what you want in words. Criteria say how anyone can tell that it is met, so that you
decide that once, before the work, and not by reading what the agents did after it:

```yaml
job: csv-export
goal: People can download any report as CSV
leader: claude --model opus
criteria:
  export:
    says: GET /export returns the report as CSV
    check: go test ./api/... -run Export
    before: fails
  tests:
    check: make test
    before: passes
  wording:
    says: An error reads as the one of the print button does
```

| Field | | If left out |
|---|---|---|
| `says` | What has to hold, in words. The leader is told | The `check` says it all. A criterion needs one of the two |
| `check` | A shell command that shows it: see [checks](#checks) | No command can tell, so the leader judges it, or you |
| `before` | What the check does before any of the work: `fails` if the work is to make it pass, `passes` if the work must not break it | floe does not run it before the work |

`before` is what makes a check worth trusting. One that passes before anything was done would pass
whatever the agents do, such as a test that is not there yet and so finds nothing to run. And one that
fails already cannot show that the work broke nothing. So `floe job apply` runs each check that has
a `before` first, one after the other in the job's folder, and says what it runs. If one does not do
what the file says, or does not run to its end, nothing is started: floe names it and prints the end of
its output. Such a check runs as you, at once, so here too apply only files you trust.

- A check that `fails` before the work may do so for another reason than you think, such as a mistake in the command. floe cannot tell those apart.
- These checks run as those after the work do, without a terminal, at low priority and for 30 minutes at most. `ctrl+c` ends the one that runs, and nothing is applied.
- Applying the file again runs only those that are new or whose `check` or `before` changed. Once
  a task of the job has begun there is no "before" any more, so such a change is refused: take out `before`, or drop the job and begin again.
  That holds also if the task was dropped or given again since, as its agent may have changed something. Where floe no longer knows whether
  a dropped task had begun, it counts as begun.

Once all tasks are done floe runs the checks, in the order of the file, and all of them also if one fails. `floe job show` then
has each criterion with how its check went, and what those that failed printed. The job is done once all have passed. One without a
check is told to the leader along with the goal, to judge. Without a leader that is yours to do.

## What a task may change

A check can be made to pass by changing what it tests with. `frozen` names what no agent is to change, and
`touches` all that one task is to:

```yaml
job: csv-export
goal: People can download any report as CSV
frozen: [e2e/**, "**/*_test.go", Makefile]
tasks:
  api:
    agent: codex
    prompt: Add GET /export to the API
    worktree: csv-api
    touches: [api/**, go.mod, go.sum]
    check: make test
  docs:
    agent: claude
    prompt: Say in the handbook how to export a report
    worktree: csv-docs
```

When an agent says that its task is done, floe first looks at what changed in the task's worktree since the
agent was given the task: what was committed since, what is staged, what is on disk, and files that are new.
If any of that is frozen, or not among what the task touches, the task is not done. floe types the paths to
the agent as it does the output of a check that failed, and that takes one of the tries that `retry` allows. The
agent puts them back as they were, says again that it is done, and floe looks again. Only once nothing is
left does the task's check run, or is the task done if it has none. Once the check has passed floe looks once
more, as the check itself can change files, such as one that formats or generates code, and so can the agent
while it runs. The task is `checking` all the while, or `check queued` while its check [waits for its turn](#checks), and
`floe task show` and `floe job show` say how it last failed, as for a check.

A path counts unless it is as it was in the commit that the task began from in all three: in the commit that is
checked out now, in what is staged, and on disk. So a change that was committed counts until a later commit
puts the file back, also if the file on disk is as before, and a file that a commit deleted counts though
a copy of it lies there. One that was changed and put back, committed too, does not count.

floe does not take the worktree's word for it. It reads the two commits and itself walks the files in the
task's folder, byte for byte, and does not go by what the worktree's index or git settings say of them or of
where they are, as the agent can change those.

**What frozen holds for, and what not.** floe looks twice: before the check and after it. So `frozen` holds for
what is in the worktree at those two moments, and for what the task's branch has. It does not hold while the
check runs: a program that the agent left running can change a frozen file for the time of the check and put
it back before floe looks again, and floe does not see that. The check reads the files in the agent's own
worktree, which the agent can write to at any time.

- **Paths** are from the root of the worktree, with `/`. `*` and `?` stand for any characters and for one, within
  a folder, and `[a-z]` for one of those. `**` between slashes stands for any number of folders, also none:
  `**/*_test.go` is every such file, and `*_test.go` only those at the root. A path that is a folder is all in
  it, so `e2e`, `e2e/` and `e2e/**` are the same. There is no `!` for exceptions. Put one that starts with `*`
  in quotes, as YAML takes that for something else.
- **A task needs a `worktree` of its own** in a file with `frozen`, and if it has `touches`: floe can only tell
  what a task changed where nobody else works. Two such tasks cannot share one, and the job has to be in a git repository.
- **The worktree has to be on the task's branch**, the one that `worktree` names, both when the agent is given
  the task and when it says that it is done: that branch is what gets merged, so floe goes by what it has.
  With another branch checked out there, or a commit by itself, the task is not done, and the agent is
  told to check its branch out again.
- **A task can merge the work it builds on.** When a task is done, floe notes the commit that its branch is at.
  A task that comes `after` it, or after one that does, can merge that branch: a path that it has exactly
  as in that commit, in what is committed, staged and on disk, is the earlier task's work, and not counted
  against what this one `touches`. A file of the earlier task that it changes after the merge counts, as
  any other does. A rebase onto that commit is the same to floe as a merge of it, as only the content counts.
- **Of two tasks that changed one file**, such as a `go.mod` or a list of routes, the later task has what
  neither left: there floe goes by what git itself makes of the noted commits when it merges them, one after
  the other. A path that is exactly that is not counted either. Where git could not merge by itself and
  the task did, the path is the task's change, and has to be among what it `touches`.
- **floe goes by the commit that it noted**, and not by the branch, so what is added to the other branch later
  is not covered. The agent is told the commits with its task, to merge those by their names and not
  the branches, and again if it is sent back for a path that came with more.
- **What else a task merges in is charged to it.** All other that differs from the commit it began from counts,
  whoever wrote it: what comes with a merge of a branch that is not of a task before it, with a rebase onto
  one, or from a task whose commit floe does not know, as it was done before the later task was in the job,
  or has no worktree. And `frozen` is not loosened by a merge: no task may have changed what is frozen, so
  none can bring such a change in.
- **The worktree has to be clean** when the agent is given the task, as floe notes its commit then. If files there are
  changed or new, the task stops instead, and its leader hears which, or you. Commit them or take them
  out, and give the task again.
- **What the commit ignores does not count**, such as what a build leaves behind: new files that the `.gitignore`
  files ignore as they were in the commit that the task began from. A rule that was added since hides
  nothing, in a `.gitignore` or elsewhere, so what the agent has git ignore still counts. One exception:
  a rule that a task before it committed, and that came with the merge of that task's commit, does hide
  new files, as it would for that task. Such a file is on no branch. Nor do your own
  rules outside the worktree, such as a global one for `.DS_Store`. A file that git tracks counts whatever ignores it.
- **Files are compared as they are on disk.** Where git changes them on the way, with line endings that it
  converts or a filter such as that of Git LFS, they differ from the commit, and count as changed.
- **No new link to a folder.** floe follows no link, so a path that is now a link to a folder, new or pointing
  elsewhere than before, is never allowed, whatever `touches` says: nobody looked at what is behind it. A file
  of the commit that is now behind such a link counts as changed.
- **Not in a sparse checkout.** Every file that the commit has and the folder lacks counts as changed, so a
  task with a scope cannot begin in a worktree that has only some of its files checked out.
- A repository inside the worktree hides nothing, nor does a folder named `.git` further down: all files in
  them count as new ones.
- **A submodule** has to be as the commit has it: its folder empty, as before it is fetched, or a checkout of
  the commit that is checked in with nothing changed in it, which floe looks at as it does the worktree. A file
  in one that is not fetched counts as new, and a change in one that is counts under its path.
- A folder that cannot be read makes floe unable to tell, unless it is in one that the commit ignores.
- The worktree has to stay a worktree of the repository that the job was begun in. If its `.git` is gone or
  leads elsewhere, floe cannot tell what changed, which goes back to the agent like a breach.
- `frozen` stays when a file that is applied again leaves it out, as a leader that plans the tasks may. [Only you](#what-only-you-can-change)
  can change it. What a task `touches` cannot change once it has begun.
- **A task that began before something was frozen** is held to that too, from the commit it began from, if its
  worktree had nothing uncommitted then. If it had, or it has no worktree, or git could not tell, floe
  cannot say what the task changed, and holds it to nothing: `floe job apply` names those tasks. To hold
  one to it, give it again in a clean worktree.
- **What is frozen follows the worktree**, not the job or the name of a task. For a task that is added in a
  worktree where another task of the job works or did, also one that was dropped since, floe looks at two
  things. What is frozen has to be as in the commit that the work there began from, whoever changed it: the
  task is told which path and which commit, and puts it back. What the task `touches` counts only from where
  the task itself began, so it is neither charged with the work of the task before it, nor told to undo it.
  If floe does not know the first commit, the file is refused: give the task a branch of its own. If the task
  that has the worktree has not begun, floe says to drop it first.
- **A task given with `floe task give`** to an agent that works in such a worktree goes on there, whoever gives it
  and whatever job it becomes part of, also once the job with `frozen` is done: it is held to what is frozen, from the
  commit that the work there began from, and to the `touches` of the task there. `floe task give` says so at once,
  with the paths. A task that is given again keeps its own `touches`, whoever gets it. floe finds the worktree by
  the agent's task, or by the folder that the agent is in if the task there was dropped, which it knows of the
  agents it recognises. An agent cannot give a task that is so limited to an agent without a
  worktree: floe says to add it to the file, with a `worktree`. One that you give yourself to such an agent is
  held to nothing.
- **Two jobs in one worktree** are both held to what either froze there. `floe job apply`, `floe task give`,
  `floe task show` and what floe types to the agent name the job that froze a path, if it is not the task's own.
- This lasts as long as floe has the job. Once you drop it, nothing is frozen in its worktrees any more.

## Decisions

What you have decided already need not be asked or argued again. `decisions` lists it:

```yaml
job: csv-export
goal: People can download any report as CSV
leader: claude --model opus
decisions:
  - The export is CSV, not Excel
  - Dates are in UTC, also in file names
  - "No new dependency: use encoding/csv"
```

floe tells them to each agent with its task, below the goal, and to the leader when it is opened, as
settled and not to be reopened. `floe job show` prints them, and `floe task show` those of a task's job.
There can be 40, each as long as a prompt may be. They are told as they are, and floe does not check that
the work keeps to them: that is for the criteria.

## What only you can change

You decide once, before the work, what has to hold. Gates that the agents under them can rewrite are worth
nothing, so three things of a job are yours alone to change once the job is there: its `criteria` or `check`,
what is `frozen`, and its `decisions`.

- **An agent that applies the job's file again**, its leader included, adds and changes tasks as ever. If its
  file has other criteria, frozen paths or decisions than the job, or any where the job has none, floe refuses all
  of the file and says which. A file that leaves them out, or has them as they are, is taken.
- **You change them by applying the file yourself**: `floe job apply FILE` in a window without an agent, or
  outside floe. floe goes by the window that the command is run in.
- **A job that an agent begins** has what that agent wrote, and from then on no agent changes that either. `floe
  job show` says who last set each, as `Set by the user` and `Set by an agent`, and `--json` has it as `set_by`.
  What you apply is yours from then on, also if an agent wrote it and you change nothing. floe goes by the window
  that a command is run from, so `Set by the user` means from a window without an agent or from outside floe,
  and no more than that: see the end of this section.
- **No agent can drop a job** of which you set any of the three, as it could begin the job again with less. Its
  leader can still drop tasks. A job from before floe kept who set what shows no author, and is guarded as yours is.
- **A finding holds the `check` and `review` of its task.** Once a [reviewer's finding](#review) counted, and until a
  reviewer passes the task, no agent can change those two, also not in a task that was given again and has yet to
  begin. floe refuses all of the file, names the task and says to put them back. You can still change them, by
  applying the file yourself. The rest of such a task, such as its `prompt` and `retry`, stays its leader's to change.
  Nor can an agent give such a task again to an agent outside its worktree, where no reviewer would see what becomes
  of the finding: `floe task give` refuses that, and names the task and the worktree. Its own agent can have it, and any
  other of which floe knows that it works there, by the folder that it is in or a task that it has there. You are not
  refused, but in a job that an agent leads, what you give under that name is a task of your own, and the job's stays as it is.
  This does not hold a task up for good: one whose reviewer is [lost](#review) or that floe cannot review is still done as
  `not reviewed`, and the proof has it as failed.
- **The checks of such a job run with your environment**, the one of your last apply, also after an agent
  has applied the file since. Its `PATH` could have another `make`.

Otherwise the tasks are the leader's to plan, and so are a task's own `check`, `review` and `touches`: it can drop a task, also
one that a finding holds, and add it under another name with other ones. The [proof](#the-proof) names what was dropped. What you want to hold whatever the tasks are belongs in `criteria` and `frozen`:
what is frozen in a worktree has to stay as it was when the work there began, under whatever name a task comes to it.

This keeps an agent from weakening a gate in passing. It does not hold against one that sets out to deceive:
agents run as you, so one can run floe as if from outside its window, or type the command into a shell of yours.
floe then takes it for you, and shows what it set as `Set by the user`. Nor does this hold:

- **A branch made from one where something frozen was changed.** floe tells what is frozen against the commit
  that the work in a worktree began from, not against one of the job. A task that is added on a new branch which
  was made from the branch of a task that changed a frozen file begins with that change, and is not charged with
  it. Read what a job's criteria say of the merged work, not of a task: a criterion's check runs in the job's
  folder.
- **After floe was started again**, the window of a job's leader counts as yours until its agent runs again.

## Checks

A check passes if it exits with 0.

- **Of a task:** when the agent says that its task is done, and has changed nothing that [it may not](#what-a-task-may-change), floe runs the check in the task's
  folder, which is its worktree if it has one. If it passes the task is done, and what comes after it starts. If it
  fails, floe types the exit code and the end of the output to the agent, which goes on in the same
  conversation and says again that it is done. If it fails more often than `retry` allows, the task stops, and the
  leader hears why.
- **Of the job:** floe runs it in the job's folder once all tasks are done, and those of its [criteria](#criteria) one after the
  other. If one fails, the leader gets the
  end of the output and decides what to do. floe does not try it again by itself. They all run again
  once tasks were added and are done, or when you apply the file again, changed or not.

Without a leader, the news is yours: the status bar says `1 check failed` for a job, and the Jobs tab of `ctrl+b w`
and `floe job show` have the end of the output. [All of it](#the-receipt) is kept too.

While floe looks at what a task changed and runs its check, the task's agent shows as at work, though its turn is
over: with a `•` in the sidebar like any other, and with `checking` where there is room to say what an agent does,
as in `ctrl+b w`, `ctrl+b o` and `floe agent list`. A check can take minutes, and a window in which nothing moves
meanwhile has not stalled. Nothing calls you until the task is done, unless a leader hears of that, or has stopped.
If the check fails, the agent stays at work until floe has told it and it goes on.

What you send to the agent meanwhile it takes up as ever, and floe tells it of a check that failed once it rests
again. Text that you typed there and did not send floe leaves alone, [as after a turn that failed](#turns-that-fail):
the agent hears of the check once you have sent it, and the task stops if it is still there two minutes after your
last key.

Checks run with `sh -c` and the environment of whoever last applied the job, or [of you](#what-only-you-can-change) if you set what it is held to, but in no window: there is no
terminal, nothing to read on standard input, and no `FLOE_PANE`. floe keeps that environment only in memory, so
once it was restarted they get that of its server. A check is ended after
30 minutes, when its task or job is dropped, and when floe stops. In that last case it runs again once floe is back.
What it started is ended with it, and so is what it leaves running in the background. Only what has detached itself
wholly stays, as a daemon does. So does what floe may not end, such as a command run with `sudo`: floe then
says that it could not end it.

So that checks leave the machine to you, at most three run at once, over all jobs, with the commands of
[reviewers' findings](#review) among them. The others start in the order in which they came to be due, each as
soon as one has ended. Until then the task or job is `check queued` instead of `checking`, in `floe job list`, `floe job show`,
`floe task list`, `floe task show` and the Jobs tab, while its agent shows as `checking` all the same. The 30 minutes
begin when a check starts, not while it waits. [`checks`](configuration.md#settings) in `floe.conf` sets another number.
Checks also run at low priority, as with `nice -n 15`, and so does all that they start, so they give way to your other programs.

Tasks in the same folder can have their checks run there at the same time, just as their agents work there at the
same time. If those get in each other's way, put one task `after` the other or give each a `worktree`.

## Review

```yaml
job: csv-export
goal: People can download any report as CSV
tasks:
  api:
    agent: codex
    prompt: Add GET /export to the API, with tests
    check: go test ./api/...
    worktree: csv-api
    review: claude --model opus
```

A task with `review` is not done when its check has passed. floe then has another agent look for what is wrong
with the work, and the task is `reviewing` meanwhile. A finding of that agent counts only if it comes with a shell
command that shows the problem, and that command fails when floe runs it itself. So a reviewer cannot hold a task
up by its word alone, and one that finds a real problem has it put right before anything is built on the task.
Nor can it hold a task to what the task's agent [may not change](#findings-and-the-limits-of-a-task), and the
reviewer that found a problem is the one that sees whether it is put right.

- **What is reviewed** is what the task's branch has committed when the agent says that the task is done. The
  task's text tells its agent to commit. If work in its worktree is not committed by then, or another branch is
  checked out there, the task goes back to its agent as after a check that failed, and that takes one of its tries.
- **What the task's check leaves is not held against the agent.** floe looks at the worktree before it runs the
  check, and only what is in no commit then goes back to the agent. What is uncommitted only after the check,
  such as a coverage report, a lock file or a file that the check formats, is the check's doing: the review goes on
  with the commit, and neither then nor the next time is the agent sent back for those paths. No reviewer sees
  them, so the receipt and `floe task show` say in a line that the task's `check left 2 paths in its worktree that
  are in no commit`, with how many when floe last looked, and `--json` has the number as `check_left`.
- **Where.** floe makes a checkout of that commit in a folder of its own, below `~/.local/state/floe/reviews`, and
  opens the reviewer there, in a window of its own named after the task, such as `api review`: on the job's page, in the
  session of the task's agent, and a row in the sidebar like any other agent. The checkout is a git repository of
  its own that only reads the objects of yours. It has no branch and no remote of yours, so that what the
  reviewer changes or commits there changes nothing of the work, and `git diff` works in it.
- **What the reviewer is told.** The job's goal, its [criteria](#criteria) and [decisions](#decisions), the task's
  text and check, the paths that differ from the commit that the task began from, and the `git diff` command that
  shows how. Also what is `frozen` for the task and what it `touches`, if anything, and that a finding has to be one
  that the task's agent can put right within that. Not the report of the task's agent, and nothing of its
  conversation: it is to judge the work, not the account of it.
- **How it ends.** The reviewer runs one of two commands in its window:

  ```sh
  floe task pass                                                   # nothing that a command can show
  floe task fail "The export loses the last row" --run 'go test ./api/... -run TestLastRow'
  floe task fail "The export loses the last row" --script show.sh  # for more than a line
  floe task fail "The export loses the last row" --run 'go test ./api/...' --path api/export.go  # with limits
  ```

  floe runs the command of a finding as it runs a [check](#checks), with `sh -c` and without a terminal, in
  another clean checkout of the same commit: not in the folder that the reviewer wrote to. So a command has to bring
  all that it needs, such as the test that it runs, if that is not in the commit.
- **A finding that counts.** If the command exits with other than 0, the task goes back to its agent as after a
  check that failed: floe types the reviewer's line, the command and the end of what it printed, and nothing
  else. That takes one of the task's tries. The reviewer's window stays open, and it waits there.
- **A finding that does not count.** If the command exits with 0, or does not run to its end, as one that takes
  more than 30 minutes, floe tells the reviewer so, once, and it hands in another or passes the task. With the
  third such finding of one review the task is done, and the receipt says that it `passed without its reviewer's
  word`. The task's agent hears nothing of these.
- **The next round.** When the agent has put a finding right and says again that the task is done, its check runs
  again, and then a review of the new commit: by the reviewer that handed in the finding, so that whoever found the
  problem says whether it is put right. floe makes a fresh checkout of the new commit and types into the reviewer's
  window, once its agent rests, where that is, which commit it has, the `git diff` command that shows what changed
  since the commit that it reviewed, and the command of its finding. floe does not run that command again itself.
  The folder that the reviewer was opened in stays as it left it, as its program runs there, and so does the
  checkout in which it found the problem, which floe names. If its finding counts again, the checkout of that
  round is the one that stays, and the one between goes. It ends as before, with `floe task pass` or
  another finding, whose command floe runs in a clean checkout of the new commit. It is one agent, however many
  rounds it takes, and counts once among [what the job has taken](#what-a-job-has-taken).
- **If that reviewer is gone**, as its window was closed or no agent runs in it any more, floe opens a new one
  for the round, in a checkout of the new commit. It is told the command of the last finding that counted, to see
  whether that is put right.
- **A task that is given again** under its name, in the same worktree, keeps the reviewer that waits for it. That
  reviewer is then told that its finding counted and what happened since, as far as floe saw it and without an
  order, which floe does not keep: that the task's agent said that it was stuck, if it did, and that the task was
  given again, how often, and whether by the agent that leads its job or by you. If the
  task is given in other words than the reviewer was told, floe types the words as they are now and says that the
  work is to be held to those, and no longer to what the reviewer read before: its finding was of the task as it
  was then. The reviewer's window closes once the task is done or dropped, and when floe stops.
- **A reviewer that is lost.** If the reviewer's window closes, its turn fails, or it comes to rest twice without
  either command, though floe reminded it after the first time, floe opens one more in its place. If that one is
  lost too, if no agent shows in the window within two minutes, or if a reviewer has not ended within an hour,
  the task is done all the same, so that it cannot wait for good. Opening the window is bounded too. floe can
  open one while no client is attached, in a session that was shown before or made with `floe new -d`. Only a
  session that nobody has ever shown has no room for a window: floe then waits for someone to show it, for two
  minutes from when the review began, which a restart of floe does not begin again, and after that the task is
  done as `not reviewed, as floe could not open a window for its reviewer`. It is then not reviewed, and floe says so
  wherever it says how the task went: the receipt has `not reviewed, as` and the reason, in the color of what
  failed, and the leader is told with the task's report.

While a task is reviewed, its agent shows as at work as it does while it is [checked](#checks), with `reviewing`
in place of `checking`, and nothing calls you. The reviewer rests without calling you either.

The reviewer gets the environment of whoever applied the job, as checks do. Once the task is done, floe closes
the reviewer's window and removes its checkouts. Until then, one whose finding counted keeps its window, the
folder that it was opened in and the checkout of its last finding that counted: the other checkouts of rounds
that are over go. floe also removes them all when the task or
the job is dropped and when floe stops. What a floe that was killed left behind goes when the next one starts. After
a restart, a task that was being reviewed is checked again and then reviewed by a new reviewer: the window of the
one before closes, also of one that waited.

### Findings and the limits of a task

A task whose job has `frozen` paths, or that has `touches`, is [held to them](#what-a-task-may-change). A finding
that can only be put right by changing what the task may not change would leave its agent between the reviewer
and its limits. So such a finding does not count:

- **The reviewer names what would have to change.** For a task with limits, `floe task fail` needs `--path PATH`,
  once for each path that the task's agent would have to change to put the problem right, from the root of the
  checkout. A folder stands for all in it. Without any, the command says so, and nothing was handed in.
- **floe refuses a finding that names a path which the agent may not change**: one that is frozen, or that is not
  among what the task touches, by the same rules as for what the agent itself changed. The command says so at
  once, with the paths and why, which is the one time that the reviewer is told. floe does not run the finding's
  command, the task's agent hears nothing and no try is taken. It is one of the findings of the review that did
  not count, so with the third of those the task passes without its reviewer's word.
- **This goes by the reviewer's word.** floe cannot tell by itself what it takes to put a problem right. It knows
  the commit and can run the command anywhere, but an exit code only says whether the problem shows, not where
  the fix is: in a checkout that has the frozen paths as the commit has them, which is the same checkout, the
  command fails just as well. The grep that shows a case to be missing in a frozen file fails in every checkout
  that the task's agent could make. So a reviewer that names another path than the one that has to change gets
  its finding counted. What floe holds to is that the reviewer has to say it, that what it says is kept, and that
  a finding which by its own word is outside the limits never reaches the agent.
- **What the task's own text asks for** makes no difference: a task that is told to change a frozen file is
  wrongly planned, and its agent is right to leave the file alone. The reviewer is told to pass such a task. The
  receipt then has the finding that was refused, with what it named, so that you see what the plan asked for.
- A task without limits needs no `--path`, and none of its findings is refused.

### What a review does not hold against

A review is for agents that cut corners in the ordinary course of work, not for one that is set on getting past
it. Know what it leaves open:

- **Any agent can run the commands.** floe takes `floe task pass` and `floe task fail` only from the window in
  which it opened the reviewer of a task. But it knows that window by `FLOE_PANE` in the environment, which every
  program on the machine that runs as you can set. An agent that sets it to the reviewer's can pass its own task.
- **The reviewer runs as you.** Its checkout keeps it from changing the work by accident, and floe tells it to
  leave the task's worktree alone. Nothing keeps it from going there, or anywhere else that you can write to.
- **What a finding names is the reviewer's word.** floe refuses a finding only for the paths that its reviewer
  names: see [findings and the limits of a task](#findings-and-the-limits-of-a-task).
- **A command that always fails counts.** floe knows only the exit code, so `--run false` sends the task back.
  The task's agent then gets a line and a command that show nothing, and a try is spent. Each review has one
  finding that counts at most, and `retry` bounds the tries.
- **The reviewer judges, floe does not.** A reviewer that passes work without looking passes it. The receipt
  says that a reviewer passed the task, and with which command the reviewer was started, not how well it looked.
- **The clean checkout has only what is committed.** No ignored files, such as a `.env`, dependencies that were
  installed or what a build made, no submodules, and of files in Git LFS only the pointers. A command that needs
  those has to make them.
- **An agent that asks before it works in a new folder** asks in the reviewer's window, where nobody answers
  until you look. Start the reviewer with whatever has it not ask, as you would for a task's agent.

## The receipt

`floe job show` and the Jobs tab of `ctrl+b w`, with `r`, have a receipt of each job: what floe itself knows came
of it, so that you need not read what its agents did or said. floe alone writes it, from exit codes, from what
changed on disk and from its own records, in the same order and the same words every time. No agent writes or
words any of it, and their reports are not part of it.

```
Receipt:
  by floe alone, from exit codes, what changed on disk and its own records

Criteria:
  "endpoint": passed
    says: The branch has the endpoint
    runs: go test ./api/...
    before the work: failed with exit code 1, in 2.1s, at 2026-01-02 13:58, as it had to
    after the work: passed, in 14.3s, at 2026-01-02 14:41
  "wording": no check, so for its leader or you to judge
    says: An error reads as the one of the print button does

Frozen: e2e/**
  never found changed: "button"
  changed by "api": once, and put back since

Tasks:
  "api": done, 1 try failed
    check: go test ./api/...
    its last run: passed, in 3.4s, at 2026-01-02 14:31
    changed: 4 paths, when floe last looked, at 2026-01-02 14:31
    touches: kept to them
    review: claude --model opus
    its last review: passed, at commit 3f2a9c81d0e4, at 2026-01-02 14:38
    findings: 1 counted, 1 did not, in 2 reviews
    refused 1, at commit 9b1d44c0a7f2, at 2026-01-02 14:16: it names what the task may not change, by its reviewer's word
      problem: The end-to-end test has no case for an empty report
      names: e2e/export_test.go (frozen)
    finding 1, at commit 9b1d44c0a7f2: its command failed with exit code 1, in 2.8s, at 2026-01-02 14:19
      problem: The export loses the last row
      command: go test ./api/... -run TestLastRow
      to change, by its reviewer's word: api/export.go
      since: the same reviewer passed the later commit 3f2a9c81d0e4, at 2026-01-02 14:38
  "button": done
    check: none, so done on its agent's word
    changed: 2 paths, when floe last looked, at 2026-01-02 14:40

Set by the user: criteria, frozen paths, decisions

Decisions:
  - Dates are in UTC

Answered by an agent in place of you:
  2026-01-02 14:04, task "api": "api" asked, "export" answered
    question: Which format should the export have?
    choices: 1. CSV; 2. JSON
    answer: 2. JSON
  2026-01-02 14:26, task "api": "api" was stuck, "export" gave the task again
    stuck since 2026-01-02 14:22, in its agent's words: The reviewer wants the header changed, which the task did not ask for

All that a check printed: floe job output export [CRITERION] [--before], or --task TASK, with --finding N for the command of a finding
```

- **Criteria.** How the check of each went when it last ran after the work, and before the work if it has a
  [`before`](#criteria), each with when that was. One without a check is for the leader or you to judge, and the
  receipt says no more of it. A job with the one `check` and no criteria has it as `the job's one check`.
- **Frozen.** Each task is in one line of how it stands with what is [frozen](#what-a-task-may-change):
  `never found changed`, `not looked at yet` as floe looks when a task's agent says that it is done, `never looked at`
  if it was over before that,
  `not looked at since what is frozen changed` if you froze more after floe last looked, or `not held to it` if
  floe knew no commit that the task began from. A task that floe ever found to have changed some has a line
  with how often, and `put back since` if nothing was amiss when floe last looked. Of a task in a worktree where
  another worked before it, floe says `found changed in the worktree of TASK, by it or a task before it`, as what
  is frozen is then held against the commit that the work there began from, whoever changed it. A frozen path
  that became a link to a folder counts here too.
- **Tasks.** How often each was sent back, how its check last went and when, how many paths it was charged with
  when floe last looked and when that was, and whether it kept to its `touches`. What it merged of the tasks before
  it is not counted, as it is [not charged with that](#what-a-task-may-change). floe looks when the agent says
  that it is done, so what changed after that is not counted. A task without a check is done on its agent's
  word, and the receipt says so. It also says how often a task made a link to a folder, which floe does not look
  behind, and for a task in a worktree where another job froze paths that its own did not, which job froze what there and how often
  the task was found to have changed that. For a task with a [`review`](#review): the command that starts its
  reviewer, how its last review ended, at which commit and when, how many findings counted and how many did not,
  in how many reviews, and for each finding that counted what the reviewer wrote of the problem, the command,
  and how that went when floe ran it and when, with the paths that the reviewer named. A finding that floe
  [refused](#findings-and-the-limits-of-a-task) is among those that did not count, and has lines of its own: what
  the reviewer wrote, and the paths that it named with why the task may not change each. floe keeps the last 20 of
  each and says how many earlier ones it has no more, and how many paths the task's check left that are in no commit. A task that is done and `not reviewed`, or that `passed without its reviewer's word`, is marked
  as what failed is.
- **What became of a finding.** Each finding that counted has a line `since`, from floe's own records and nothing
  that an agent said of it:
  - `the same reviewer passed the later commit C`, or `another reviewer`, if a reviewer passed a later commit,
    after what floe saw happen before that, if anything. The line does not say that the finding is put right,
    which floe cannot know: only that the commit is another one and that a reviewer passed it. The same reviewer
    is the one that handed the finding in, which says so of its own finding.
  - `not acted on:` and what floe saw happen, if the task passed at the commit that the finding was of, such as
    `its agent said that it was stuck and the task was given again by its leader, and passed at the same commit, by
    another reviewer`. What came before is joined by `and`, and not in the order that it happened in, which
    floe does not keep. So it is for a task that was dropped.
  - `not known to be put right:` if the task was done without any reviewer passing it.
  - `no reviewer has passed the task since`, with what happened so far, while the task is not done.

  A job from before floe kept this says the first three from how the task's last review ended, also for a task
  that was dropped after it.
- **What floe found of a task stays.** A task that is given again under its name keeps its counts, the last run
  of its check and what floe last saw, and says `given again once`. One that is dropped stays in the receipt as
  `dropped at`, with the state it was in, its failed tries and what floe had found it to change. floe keeps the
  last 100 dropped tasks of a job. What its reviewers found stays too: a task that is given again keeps the
  counts and the findings, but not how the last review ended, which was said of other work, and a dropped one
  keeps all of it but what the commands of its findings printed.
- **Set by.** Who last set the criteria, what is frozen and the decisions: [only you](#what-only-you-can-change)
  can change those of yours.
- **Answered in place of you.** Each question that an agent answered with `floe agent answer` for an agent with
  a task of this job, which the [leader](#who-leads) does: who asked, what and with which choices, who answered,
  what, and when. Also each time that an agent decided for a task of this job whose agent had said that it was
  stuck, which goes to its leader and not to you: that the task was stuck, since when and why, in the words of its
  agent and marked as those, and what the other agent then did that floe saw itself. That is one of three: it
  `gave the task again`, `dropped the task`, or `applied the job's file again`, with the tasks that this added or
  changed. What it typed to anyone is not kept, and if it only did that, there is no entry. floe keeps the last 200
  of a job and says how many earlier ones it has no more. As for
  [what only you can change](#what-only-you-can-change), floe goes by the window that a command is run from: an
  answer from a window without an agent, or from outside floe, counts as yours and is not listed, also if an
  agent gave it from there. Nor is what a leader tells an agent in any other way, which floe cannot tell from
  other typing.

Names and texts that a file or an agent wrote cannot pass for lines of floe's. Names are in quotes. Of a text
of several lines, such as a check or a decision, each further line begins with `| `, and tabs and characters
that do not show are left out. In the Jobs tab, each further row of a line that is too long for the window
begins with `… `.

floe keeps all that a check printed when it last ran, not only the end: that of each criterion, before the work and
after, and that of each task. `floe job output` prints it:

```sh
floe job output export endpoint            # the criterion's check, when it last ran after the work
floe job output export endpoint --before   # when floe tried it before the work
floe job output export                     # the one check of a job without criteria
floe job output export --task api          # the check of a task
floe job output export --task api --finding 1   # the command of a finding that counted, by its number in the receipt
```

- What the check printed goes to standard output as it was, without colors, and a line about the run to standard
  error: when it ended, how, and how long it took.
- Of a check that printed more than 2 MiB, floe keeps the first and the last MiB, with a line between them that says
  how much is left out. So one that prints without end cannot fill the disk.
- Each run is a file in `~/.local/state/floe/checks`, which only you can read, as a check may print a secret. A
  restart of floe keeps them. A file that no job names any more, as its check ran again or the job was dropped,
  goes once it is a day old, counted from when it was written. One that a job names stays as long as the job.
- For a job on [another machine](machines.md), run the command there: the files are on the machine that runs the
  job. The Jobs tab says on which.

### The proof

`floe job proof` prints the short form of the receipt, to read or to show someone once the job is over: how much of
what the job is held to floe saw itself, and then each criterion and task.

```
Proof of "export": 3 of 4 shown, 1 on someone's word
  by floe alone, from what it ran and saw itself: floe job show export has all of it

shown: "endpoint"
  says: GET /export returns the report as CSV
  runs: go test ./api/... -run Export
  failed before the work, and passes now
shown: "tests"
  runs: make test
  passed before the work, and passes now
on someone's word: "wording"
  says: An error reads as the one of the print button does
  no check, so for its leader or you to judge
shown: task "api" - its check passed when it was done, and its reviewer passed it after 1 finding
```

| | Criterion | Task |
|---|---|---|
| `shown` | Its check passed when it last ran, once all tasks were done | It is done, its check passed then, its reviewer passed it if it has one, and it had changed nothing that it may not when floe last looked |
| `on someone's word` | It has no check, or floe kept no run of it | It is done and has no check, also if a reviewer passed it, or floe kept no run of it or has not looked whether it kept to what it may change |
| `failed` | Its check failed | It is done, but it changed what it may not and floe has not seen that put back, no reviewer passed it that was to, none did since a finding counted, or one passed the same commit in which floe saw the command of a finding fail |
| `not done` | Its check has yet to run on the finished work | It is anything but done, such as `working`, `stuck` or `stopped` |

- A criterion that is shown also says what its check did [before the work](#criteria). Only one that `failed` then
  shows that the work brought it about. Of one without a `before` the proof says that it was not run then: it may
  have passed then too.
- The check of a task ran when the task was done, and floe does not run it again at the end. What a later task may have
  broken only the check of a criterion shows, as those run once all tasks are done.
- A finding that counted stays in the proof until a reviewer passes the task, also if you took its review out of the job's
  file since.
- What a task put back, or put right after a finding, does not count against it, and the proof says that it happened.
- Tasks that were dropped are counted and named, and never as shown.
- The proof has no times, so the same job always gives the same text. Of a job that is not over it says
  `which is not over` in its first line.
- As in the receipt, no agent words any of it, names are in quotes, and what someone wrote comes after `says:` or `runs:`,
  with `| ` before each further line. Of a long text it has the first 3 lines and 200 characters of each, and says that it goes on.

`floe job proof export --markdown` prints the same as a block of code, for a pull request or a leader's report. Nothing in a criterion or a
command can act as Markdown there: no link, mention or heading, and no backticks that end the block early.

## Turns that fail

If a turn of a task's agent fails for a reason that passes, floe waits and then asks the agent to go on where
it left off, in the same conversation:

- **Its API is overloaded, or the network is down:** floe waits 30 seconds, and twice as long after each further
  turn in a row that fails, up to 30 minutes.
- **A usage limit:** floe waits until five minutes after it resets, and leaves an agent alone that has gone on by itself by
  then. If the agent does not say when that is, or it is more than 8 days off, the task stops.
- **Anything else,** such as a login or a payment, stops the task. So does a turn that you interrupt, unless you
  have the agent go on.

Up to a fifth more is added to a wait, or up to a minute for a limit, so that several agents do not all come back at once.

Each failed turn and each failed check takes one of the tries that `retry` allows, and so does each time that a task changed what it may not. Once they are used up the task stops, and only then
the leader hears of it: how often it was tried, and why it failed last.

Until then its agent shows as at work, so nothing calls you for a failure that floe is dealing with. The task is
`retrying in 2m` in `floe job list`, `floe task list` and the Jobs tab. To have the agent go on sooner, or do
something else, type to it: floe then leaves it to that, and no try is used up. If it goes on without anyone having written to it, the
failed turn still counts. To call it off, `floe task drop` the task.

floe types nothing while the agent asks something. Nor does it send what you left unsent there: if there still is such text
two minutes after your last key, the task stops instead of being tried again. floe cannot see that you deleted it.

A task that the job's leader gives with `floe task give` while the job is open is part of the job, and is tried again up to 3 times.

This needs an agent that tells floe why a turn failed: [which ones do](agents.md#turns-that-fail). With any
other the task is reminded of or stops, as [without a job file](scripting.md#jobs-and-tasks). If floe restarts, a task that
waited to be tried again [carries on](#when-floe-restarts) without that wait.

## Names

A job's or task's name has 40 characters at most and does not start with a dash.
Two tasks cannot have the same one.

## Commands

`leader`, `agent` and `review` are a program and its arguments. Quotes and backslashes keep
an argument together, as in a shell:

```
agent: codex -c 'model_reasoning_effort="high"'
```

No shell runs them, so `$HOME`, `~`, `|` and `&&` mean nothing there and are
refused outside single quotes. Put what needs them in a script. Both `check` fields
are run by a shell, so there they work.

## Writing texts

- Put a text that has `: ` or ` #` in it in quotes, or on lines of its own below `|`,
  as in the first example. YAML takes what follows ` #` for a comment, and all of a line that
  starts with `#`. floe refuses `prompt: Fix issue #12` rather than lose the number, also if it
  is wrapped just before the `#`, but it does take `# 12` for a comment. A setting that you take
  out, as in `#check: make test`, is one too, if it is indented no further than the settings around it.
- A field that is there needs a value. Leave out those you do not need.

## What is refused

floe reads all of a file before it starts anything. It names the line of each mistake
and says what to do:

```
line 7: the task "button" comes after "apo", which is no task in this file: correct the name, or add that task
```

Fields it does not know, a `sandbox` that is not `true` or `false`, a field or a task that is there twice, tasks that wait for each
other, `decisions` that are no list of texts, `frozen` or `touches` without a worktree for the task or outside git, a `review` without a worktree for the task or outside git, YAML's anchors and types (`&name`, `*name`, `!type`) in place of a text, more than one document and files over
1 MiB are all mistakes. If the YAML itself cannot be read, only the first is named.
