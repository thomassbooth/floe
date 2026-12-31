# Telling floe what an agent does

**Experimental.** The command, its events and their fields may still change
from one version of floe to the next.

floe follows some agents, such as Claude Code, by hooks of its own. For any other coding
agent, `floe agent observe` lets that agent's own hook or plugin say what
happened: turns, tool calls, questions and subagents. floe then shows the
agent just as it shows those.

```sh
echo '{"event":"turn_started","conversation":"c1"}' |
  floe agent observe --kind myagent --pid $PPID --quiet
```

## Which command to use

Use `observe` only if you can tell floe the agent's **whole life**: that each
turn starts, that it ends however it ends (also when it fails or is
interrupted), and each question with its answer. From the first event on, floe
takes silence to mean that nothing happened.

Many agents run no hook when they are interrupted. If yours is one, say so with
`"end_unsaid":true` on each `turn_started`. floe then also goes by the screen to
see that a turn is over. Without it, a turn whose end you never tell of can show as
working until the next.

If you know only a part, such as when a turn is done, use
`floe agent report idle|working|blocked`. floe then fills in the rest from the
screen as well as it can.

floe refuses these names for `--kind`, whose agents it follows by hooks of its own:
`claude`, `codex`, `antigravity`, `grok`, `kimi`, `mastracode`, `copilot`, `cursor`,
`droid`, `gemini`, `maki`, `qwen` and `qoder`. Two that tell of the same turns would contradict each
other. Use the name that `floe agent list` shows, if
floe already knows the agent by its screen: under another name it is
another agent in the same window.

## Whose events they are

| Flag | |
|---|---|
| `--kind NAME` | What the agent is called: one word of at most 32 bytes. Required |
| `--pid PID` | The agent's own process, which must be running |
| `--shared` | That process runs the agents of several windows, as a server does |
| `--conversation ID` | The conversation for events that do not name one |
| `--quiet` | Never fail and print nothing but [answers](#letting-floe-answer) |

`FLOE_PANE`, which floe sets in each window, says which window it is. Pass it on
if the agent cleans its hooks' environment, and `FLOE` too.

**Say which process the agent is with `--pid` whenever you can.** floe cannot
work it out: a hook may be run by a shell or by the agent itself, and a plugin
is inside the agent.

- In a hook that is a shell command, use `--pid $PPID`. The agent started
  the shell, so the shell's parent is the agent.
- In a plugin, use the ID of the process it runs in, such as `process.pid`.

It must be the process that lives as long as the agent: floe watches it, and the
agent is gone once it is. It is also how floe tells an agent that you use from
one that this agent runs, as a script might.

Without `--pid`, floe goes by the conversation and the window, so each event
needs a conversation. Such an agent is gone when it says `ended` or the window's
shell is back at its prompt. When it goes on to another conversation, say
`ended` for the old one first.

With `--shared`, every event needs its `conversation` and its `pane`, the
`FLOE_PANE` of the window that shows the conversation. The server's own
`FLOE_PANE` is that of whichever window started it, so floe ignores it.

## The format

One JSON object per line, in UTF-8. Send one line or many. Each takes effect as
soon as it is read, so a plugin can start `floe agent observe` once and keep
writing to it. Close its stdin to end it.

When a newer floe takes the server's place, `floe agent observe` goes on with
that by itself, in the same process. No line is lost, and what you asked can still be
answered. If the server is not there for longer, the lines that come meanwhile are
lost, and it connects again with the next one. Use the `state` event to say how
things are after a gap.

A whole turn, with a question:

```json
{"event":"started","conversation":"c1"}
{"event":"prompted","conversation":"c1","text":"Build it"}
{"event":"turn_started","conversation":"c1","turn":"t1"}
{"event":"tool_started","conversation":"c1","turn":"t1","call":"x1","tool":"shell"}
{"event":"asked","conversation":"c1","turn":"t1","request":"r1","kind":"permission","text":"Run make?","call":"x1"}
{"event":"settled","conversation":"c1","request":"r1"}
{"event":"tool_ended","conversation":"c1","turn":"t1","call":"x1"}
{"event":"turn_ended","conversation":"c1","turn":"t1","how":"completed","said":"It builds now."}
```

A subagent that starts another, which asks something:

```json
{"event":"child_started","conversation":"c1","child":"k1","kind":"explore","about":"Survey the tests","background":true}
{"event":"child_started","conversation":"c1","child":"k2","parent":"k1","about":"Read the docs"}
{"event":"asked","conversation":"c1","child":"k2","kind":"input","text":"Which docs?"}
{"event":"settled","conversation":"c1","child":"k2"}
{"event":"child_ended","conversation":"c1","child":"k2","how":"completed"}
```

### Events

Leave out what you do not know. It is never guessed for you.

| Event | Says that | Fields |
|---|---|---|
| `started` | the agent runs, or took up another conversation. Optional: whatever else begins shows that too | |
| `ended` | the agent is gone. With `--pid`, floe also sees that for itself, and more news brings the agent back | |
| `prompted` | a person asked this of it last. It starts no turn, so say `turn_started` too. It shows in lists of agents until the agent describes its work itself. floe also tells by it which turn a prompt from `floe agent ask` is in, so say it for each, also during a turn | `text` |
| `turn_started` | it was given something to do. During a turn that joins it | `turn`, `end_unsaid`: whether the end of the turn can go without a word, as when nothing tells of an interrupt |
| `turn_ended` | it came to rest | `turn`, `how`: `completed`, `failed` or `interrupted`, `why` it failed, [`failure`](#kinds-of-failure) and `resets`, `said`: the last message of a completed turn, which `floe agent ask` prints, `waits`: whether it left something running that is no subagent, such as a command in the background, and goes on once that ends. It counts for nothing in a turn that failed |
| `tool_started` | a tool call began. It belongs to a turn, so say that one started first | `call`, `tool`, `turn` |
| `tool_ended` | the call is over, however it went. That settles what was asked about it | `call`, `tool`, `turn` |
| `asked` | the agent waits for a person | `request`, `kind`: `permission` or `input`, `text`, `call` it is about, `turn`; `answerable` and `items` to [let floe answer](#letting-floe-answer) |
| `settled` | that was answered, or went away | `request`, else `call`, else it is the oldest open one; `how`: `answered` or `withdrawn` |
| `answer_result` | what came of an [answer that floe gave](#letting-floe-answer) | `answer`, `how`: `accepted`, `refused` or `gone`, `why` it was refused |
| `child_announced` | the agent is about to start a subagent whose ID is not known yet | `call`, `kind`, `about`, `background`, `parent` |
| `child_started` | a subagent runs | `child`, `parent`, `call`, `kind`, `about`, `background` |
| `child_described` | the details of a subagent, all of them, if they come later | as for `child_started` |
| `child_ended` | a subagent is done | `child`; `how`, `why`, `failure` and `resets` as for `turn_ended` |
| `children_left` | only these of the agent's subagents still run, and the others are gone | `running`, a list of IDs that may be empty |
| `state` | what the agent does right now, where you missed how it came to that | `state`: `idle`, `working` or `blocked`; for the last `kind` and `text` |

### Fields

Every event can also have these:

| Field | |
|---|---|
| `conversation` | Your ID for the conversation, session or thread. For a subagent's events it is that of the agent you see in the window |
| `child` | The subagent that the event is about. Without it, it is about the agent itself |
| `parent` | The subagent that started `child`. Leave it out, or give the conversation, for the agent's own. It is never `child` itself, and one that is below `child` is not believed |
| `at` | When it happened, as in `2026-01-31T09:30:00.123Z`. Without it, when floe read the line. Give it if your hooks run side by side, since floe goes by time and not by which came first. Of two at the same instant, a turn that starts comes after the end that floe heard before it |
| `dir` | The directory the agent now works in, as an absolute path |
| `pane` | The `FLOE_PANE` of the window, for `--shared` |

And of those in the table above:

- An ID (`conversation`, `child`, `parent`, `turn`, `call`, `request`) is any string
  of up to 256 bytes that is the same each time.
- `turn` is that of the agent the event is about, never of its parent.
- `call`: if your calls have no IDs, give only the `tool`, by the same name
  each time. Each `tool_started` is then another call, and a question about that
  `tool` is settled once as many have ended as had begun, since nothing tells which of
  them asked. So report the end of every call, and say `settled` when the
  question is answered if you can. If a question does not name its call, make up
  a `call` out of what both have, such as a hash of the tool's input.
- `about` says in a few words what a subagent is to do.
- `background` subagents go on when the turn that started them ends. Others end
  with it, or with the next one if none was known to go on when they started.

### Kinds of failure

A `turn_ended` that is `failed` can say in `failure` what it takes for the same work
to go well:

| `failure` | |
|---|---|
| `passing` | Only time: the model is overloaded, its server failed or the network is down |
| `limited` | A usage limit is used up until it resets. `resets` says when, as a time like that of `at`, if you know |
| `needs_person` | Someone has to see to the account: sign in, pay, or be given access |

Leave it out for anything else, such as a prompt that is too long, and **whenever you
are not sure**. Work can be tried again because a failure is `passing`, so go by the
codes of your agent and not by the words of a message. A rate limit is only `passing`
if you can tell it from a plan that is used up.

### Letting floe answer

A plugin that keeps `floe agent observe` running can have floe answer what the agent
asks, by the ID of the request: the user then does so from
wherever they are, or a script with `floe agent answer`. Say `answerable`, and all
that is asked:

```json
{"event":"asked","conversation":"c1","request":"r1","kind":"permission","text":"Run make?","call":"x1","answerable":true,"items":[{"header":"Shell command","text":"make -j8 all","options":[{"label":"Allow once"},{"label":"Always allow","description":"From now on: make *"},{"label":"Reject"}]}]}
```

Each of the `items` is one question. Its `text` keeps its lines, and it needs `options`,
each with a `label`, or `free_text`, which allows an answer in words. `header`,
an option's `description` and `multi`, for one that takes several options, are
optional.

**Only say `answerable` if `items` has everything that the user has to know**: the
whole command, every file of an edit with what changes in it, what an option
allows from now on. Leave out an option that allows more than you can show. For
anything else send `asked` without it. floe then says that the agent waits, and
it is answered in the window.

Once the user answers, floe writes a line to its stdout:

```
{"event":"answer","answer":"a1","conversation":"c1","request":"r1","answers":[{"picks":[2]}]}
```

`answers` has one for each of the items, in their order. `picks` are the numbers
of the options, counted from 1, and `text` is an answer in words. `child` is there for a
subagent's request. Give the answer to that very `request`, never to
whichever is open now, and then say what came of it with the same `answer`:

```
{"event":"answer_result","answer":"a1","how":"accepted"}
```

- `accepted`: the agent took it. That settles the request.
- `gone`: the request was settled before, as in the window itself. An ID you
  do not know is `gone` too.
- `refused`: it did not take it, and `why`. The question stays, to be answered again.

The user waits for that, so say it within ten seconds. floe then tells them that it does
not know, and to look in the window.

Besides:

- Say `settled` as ever when a request is answered elsewhere or goes away. floe then
  takes the question back.
- If you learn only later what is asked in full, say `asked` again with the same
  `request`, now with `items`. In the same way tell a new `floe agent observe` of all
  that is still open: when one ends, so do its questions.
- More than 16 KiB of `items` is not `answerable`. floe never cuts them.
- A hook that runs once for each event cannot be answered, as floe has nobody
  to write to once it has ended.
- floe writes nothing else to stdout, and nothing at all unless you said
  `answerable`. Read it, or answers get lost.

### Limits and mistakes

A line can be up to 256 KiB. `text`, `why` and `about` are shown on one line,
without control characters, and are cut at 1000 characters. What a window shows is
shorter still.

A line that makes no sense is reported on stderr with its number, and the others
still count:

```
floe: agent observe: line 2: unknown event "turn_finished" (want started, ended, ...)
floe: agent observe: 1 of 3 lines made no sense
```

| Exit code | |
|---|---|
| 0 | Every line was passed on |
| 1 | Some did not reach floe, as with no server or no such window |
| 2 | A mistake in the command or in a line |

An event can make sense and still change nothing, as news of a turn that
is over does. Outside floe, events are only checked, so you can try a hook there.

Once it works, add `--quiet`. It then always exits with 0, prints nothing but answers, and
reads its input to the end even if it can do nothing with it, so that whatever
writes to it does not fail either.

### How the format grows

There is no version number. floe ignores a field it does not know, so new
ones can be added. An event or a value that it does not know is an error that
lists those it does, and the lines around it still count. So a hook written for a
newer floe tells an older one as much as that understands.

## What cannot be said

- That nobody waits for an answer, without saying whose request that was: floe
  concludes that from the screen. Say `settled` for the request.
- That a question is still open: say `asked` once. The same `request`, or the
  same `kind` and `text`, said again adds nothing but its `items`.
- Whether the work is done. That a turn is `completed` says only that the agent
  came to rest.
- What a tool was given, other than as part of what is asked.
