# Job files

**Not there yet.** This is the format that `floe job apply` will read. floe has no
such command so far, so a job file does nothing for now. Until then, give agents
work [with commands](scripting.md#jobs).

A job is a goal that several agents work towards. A job file says what the goal is
and splits the work into tasks, each for an agent of its own. It is YAML.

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

## The job

| Field | | If left out |
|---|---|---|
| `job` | The job's name | Required |
| `goal` | What is to be true in the end. Every agent of the job is told | Required |
| `leader` | The [command](#commands) that starts an agent to lead the job: it decides on tasks, helps those that are stuck and judges whether the goal is met | No agent is started to lead, and news goes to you |
| `check` | A shell command that floe runs once all tasks are done | Nothing is run |
| `tasks` | The tasks, each below its name | Allowed only with a `leader`, who then plans them |

## A task

| Field | | If left out |
|---|---|---|
| `agent` | The [command](#commands) that starts the agent | Required |
| `prompt` | What the agent is to do | Required |
| `after` | A list of the tasks that have to be done first, such as `[api, button]` | The task waits for none |
| `check` | A shell command that has to pass before the task counts as done | The agent's word is enough |
| `retry` | How often to try again if the task fails, or `0` for never | `3` |
| `worktree` | A branch, to work in a git worktree of its own | The task is done in the job's folder |

## Names

A job's or task's name has 40 characters at most and does not start with a dash.
Two tasks cannot have the same one.

## Commands

`leader` and `agent` are a program and its arguments. Quotes and backslashes keep
an argument together, as in a shell:

```
agent: codex -c 'model_reasoning_effort="high"'
```

No shell runs them, so `$HOME`, `~`, `|` and `&&` mean nothing there and are
refused outside single quotes. Put what needs them in a script. Both `check` fields
are run by a shell, so there they work.

## Writing texts

- Put a text that has `: ` or ` #` in it in quotes, or on lines of its own below `|`,
  as in the first example. YAML takes what follows ` #` for a comment. floe refuses
  `prompt: Fix issue #12` rather than lose the number, but it does take `# 12` for a comment.
- A field that is there needs a value. Leave out those you do not need.

## What is refused

floe reads all of a file before it starts anything. It names the line of each mistake
and says what to do:

```
line 7: the task "button" comes after "apo", which is no task of this job: correct the name, or add that task
```

Fields it does not know, a field or a task that is there twice, tasks that wait for each
other, YAML's anchors and types (`*name`, `!type`), more than one document and files over
1 MiB are all mistakes. If the YAML itself cannot be read, only the first is named.
