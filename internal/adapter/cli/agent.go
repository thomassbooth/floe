package cli

import (
	"errors"
	"flag"
	"fmt"
	"strings"

	"github.com/thomassbooth/floe/internal/observe"
	"github.com/thomassbooth/floe/internal/script"
)

var agentUsage = `usage: floe agent <command> [arguments]

Works with the coding agents, such as Claude Code, in floe's windows: see
what they are doing, start them, prompt them and wait for them, from a
script or from another agent.

Commands:
  list [--all] [--json] [--sandbox-text]
        list the agents: their window, its name, the kind of agent, its
        status, for how long, and what a blocked one is asking or why a
        failed one failed. One that rests while floe checks its task is
        working, and that says checking. --all lists every window, with an
        agent or not.
        --json adds, where known, the agent's directory (dir), its git
        branch (branch), what it says it is doing (description) and its
        subagents (subagents), running or just finished. An agent whose
        last turn failed has the status failed until its next turn, and in
        --json the state idle, as it can take a prompt, with failed true.
        One is quiet when its screen has stopped changing and floe cannot
        tell from it whether it is done or waiting for an answer.
        With any window in a sandbox, or that should be, SANDBOX says which:
        sandboxed by floe, guest for a sandbox started by hand, or bare. An
        agent outside is not told what those in a sandbox say, such as
        their names, messages and directories, as hostile code can have
        written it. --sandbox-text shows that too
  start [--session S] [--dir D] [--name N] [--worktree BRANCH]
        [--no-focus] [--helper] [--prompt TEXT [--wait]] [--timeout D]
        [--] COMMAND [ARGS...]
        open a window running COMMAND, found on your PATH and run with
        your environment, and print its TARGET. It runs in D, or else in
        the current directory, and the window closes when it exits.
        --worktree runs it in a git worktree of BRANCH instead, made if
        needed beside the repository, in <repo>-worktrees/<branch>.
        --no-focus opens it behind the focused window, leaving focus
        where it is. --helper has it work for the agent in this window, its
        leader, below which the sidebar shows it, and opens it
        minimized. Without that it works for no other until one gives it
        a task. --helper is refused two levels below the top. --prompt
        waits for the agent to be idle, up to --timeout (1m), then
        prompts it as prompt does. If the agent asks
        something first, such as whether to trust its folder, floe keeps
        the prompt and types it once that is answered. It says so and
        exits with 0, or with 4 if --wait was to wait for the agent
  prompt TARGET TEXT [--wait] [--timeout D] [--start-timeout D]
        type TEXT into the agent and press enter. Refused while it is
        blocked, so a prompt never answers its question by mistake, or
        quiet (exit code 6), as it may be asking one, and
        when the window's shell is at its prompt, which would run TEXT.
        --wait then waits for it to start working (--start-timeout, 30s)
        and to stop again, and exits with 5 if its turn failed. With
        Claude Code's or Codex's hooks, or "observe", it follows the very
        turn that TEXT starts, or the one that takes it in. It ends once
        the agent's subagents rest too
  ask TARGET QUESTION [--timeout D] [--start-timeout D]
        ask the agent something, wait as prompt --wait does, and print its
        answer: the last thing it said. It is told which agent asks, and
        cannot ask one itself until it is done. Where an agent does not
        hand over its answer, this prints the text on its screen and says
        so on stderr. If the agent worked on more than the question and
        floe cannot tell which answer is to it, this exits with 1
  answer TARGET --id ID ANSWER...
        answer the question a blocked agent asks, as list --json gives it
        under "question", with its id. One ANSWER for each of its items,
        in order: 2 picks the second option, 1,3 picks several where that
        is allowed, and text:SOME WORDS types an answer where that is.
        floe types only while the window shows that very question, and
        exits 0 once the answer is in. It exits 1 if the question has
        changed or gone, or the window shows something else, and 2 if an
        ANSWER does not fit. docs/coding-agents.md in floe's repository
        says which agents can be answered, and what is left to the window.
        Permission is for the user to give: from an agent's window this
        and send-keys are refused, with 1
  wait TARGET [--until STATE] [--timeout D] [--sandbox-text]
        wait until the agent is idle, working, blocked or quiet; done,
        which is not working (the default); or exit, which is its window
        closed or the agent gone. A wait for done exits with 4 if the
        agent is blocked, and 6 if it is quiet, so may not be done. If it exits first, a wait for anything else
        exits with 3. A wait for idle or done exits with 5 if the
        agent's last turn failed. What a blocked agent in a sandbox asks is
        left out for an agent outside, unless with --sandbox-text
  read [TARGET] [--lines N] [--scrollback]
        print the text on the window's screen, with its history too with
        --scrollback; --lines prints only the last N lines. For a window
        of a sandbox it warns an agent outside of it on stderr
  events [--steps] [--json] [--sandbox-text]
        print every agent's status, then each change to it, until
        interrupted. --json prints a JSON object per line, as list does,
        and also when an agent's directory, branch, description or
        subagents change. --steps also prints what each agent and
        subagent does, with the time it happened:
          agent_started, agent_ended     (finished, crashed, stopped)
          child_started, child_ended     the same, of one another runs
          turn_started, turn_ended       (completed, failed, interrupted)
          tool_started, tool_ended
          asked                          (input, permission)
          settled                        (answered, withdrawn)
          steps_lost                     some are missing, as whatever
                                         reads this was too slow
        Any of these in brackets can be unknown, and a turn_ended can
        come again to say how. In --json the word is the "event", which
        the other lines do not have. Only hooks and "observe" tell of all
        this: a screen shows little more than turns. An agent outside of a
        sandbox is not told the steps of those in one, and of the rest what
        list leaves out, unless with --sandbox-text
  describe TEXT
        say in a sentence what the agent in this window is doing. It
        shows in the list of agents, zoomed out and in list --json, where
        other agents see it. "" clears it
  report STATE [--kind NAME] [--message TEXT]
        say what the agent in this window is doing: idle, working,
        blocked, or none once it has exited. An agent's word wins over
        what floe sees on its screen until it reports none
  report --hook [STATE] [--kind NAME]
        the same, from an agent's hook: reads the hook's JSON on stdin and
        goes by its event, for the agents below that floe installs such
        hooks for (claude is the default). A hook of any other NAME has to
        give the STATE, and a blocked agent's message is taken from the
        "message" in the JSON.
        It never fails, so it cannot get in the agent's way, and outside
        floe it does nothing. It prints only at a prompt, to tell the
        agent its window's name and the other agents in its repository
  observe --kind NAME [--pid PID [--shared]] [--conversation ID] [--quiet]
        EXPERIMENTAL, and may still change: say what happens to an agent
        that floe has no hooks for, from its own hook or plugin. It reads
        a JSON object per line on stdin and acts on each as it comes, such
        as {"event":"turn_started","conversation":"c1"}. The events are
        ` + wrapped(observe.Names()) + `.
        --pid is the agent's process: $PPID in a hook's shell command, the
        plugin's own process in a plugin. Without it every event needs a
        conversation. --shared says that process runs the agents of several
        windows, so each event also names its "pane". A line that makes no
        sense is reported with its number and passed over, and the exit
        code is then 2. With --quiet, for real use, it never fails and
        prints nothing. All of it is in
        https://github.com/thomassbooth/floe/blob/main/docs/observe.md
  install claude [--settings FILE]
        make Claude Code report to floe, with hooks in its settings:
        $CLAUDE_CONFIG_DIR/settings.json, or else ~/.claude/settings.json.
        It also puts floe's skill beside them, in skills/floe/SKILL.md,
        which teaches an agent in a floe window to drive floe. It asks
        claude --version which hooks that version knows, and leaves out
        the others. Run it again after upgrading floe or Claude Code to
        bring both up to date
  install codex [--settings FILE]
        make Codex report to floe, with hooks in $CODEX_HOME/hooks.json, or
        else ~/.codex/hooks.json. Codex asks you once to trust them. They
        show on its window once a conversation's first turn is over: the
        install says how to have them from the start
  install NAME [--settings PATH]
        the same for another agent, with hooks or a plugin of floe's in the
        file or directory where that one looks for them, and floe's skill in
        ~/.agents/skills/floe, which most of them share. The names are
        ` + wrapped(harnessNames()) + `.
        What each of them tells, and which version it takes, is in
        https://github.com/thomassbooth/floe/blob/main/docs/agents.md
  install NAME --sandbox
        the same for agents that run in the sandbox fsb: in ~/.fsb/setup,
        which fsb copies to the home of each project before a run. No link
        in there is followed out of it
  uninstall NAME [--settings PATH | --sandbox]
        take what floe installed for one of these agents out again, and
        floe's skill unless another of them uses it, leaving all else alone
  status [--settings FILE]
        say whether this runs inside floe, whether the server is up, and
        for which agents floe's hooks, plugins and skill are installed and
        up to date, those for Claude Code in FILE, and the same for
        sandboxes
  help  show this help

` + script.TargetHelp + `

A duration D is like 90s, 5m or 1h; 0 means no limit, the default unless
given above.

` + exitCodesHelp + `

Agents that floe has no hooks for can report what they do by running
"floe agent report STATE --kind NAME" from their own hooks: FLOE_PANE in
their environment says which window they are in. One whose hooks or plugin
can tell all that happens can use "floe agent observe" instead.
`

// wrapped lists names over as many lines of the help as they take.
func wrapped(names []string) string {
	var b strings.Builder
	width := 0
	for i, name := range names {
		switch {
		case i == 0:
		case width+len(name) > 60:
			b.WriteString(",\n        ")
			width = 0
		default:
			b.WriteString(", ")
		}
		b.WriteString(name)
		width += len(name) + 2
	}
	return b.String()
}

func (a *App) runAgent(args []string) error {
	if len(args) == 0 || isHelp(args[0]) {
		fmt.Print(agentUsage)
		return nil
	}
	agentCommands := map[string]func([]string) error{
		"list":      a.listAgents,
		"start":     a.startAgent,
		"prompt":    a.promptAgent,
		"ask":       a.askAgent,
		"answer":    a.answerAgent,
		"wait":      a.waitAgent,
		"read":      a.readAgent,
		"events":    a.agentEvents,
		"describe":  a.describeAgent,
		"report":    a.reportAgent,
		"observe":   a.observeAgent,
		"install":   a.installAgent,
		"uninstall": a.uninstallAgent,
		"status":    a.agentStatus,
	}
	run, ok := agentCommands[args[0]]
	if !ok {
		return usageErr(fmt.Errorf("unknown agent command %q; floe agent help lists them", args[0]))
	}
	err := run(args[1:])
	if errors.Is(err, flag.ErrHelp) {
		fmt.Print(agentUsage)
		return nil
	}
	return err
}
