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
  list [--all] [--json]
        list the agents: their window, its name, the kind of agent, its
        status, for how long, and what a blocked one is asking or why a
        failed one failed. --all lists every window, with an agent or not.
        --json adds, where known, the agent's directory (dir), its git
        branch (branch), what it says it is doing (description) and its
        subagents (subagents), running or just finished. An agent whose
        last turn failed has the status failed until its next turn, and in
        --json the state idle, as it can take a prompt, with failed true.
        One is quiet when its screen has stopped changing and floe cannot
        tell from it whether it is done or waiting for an answer
  start [--session S] [--dir D] [--name N] [--worktree BRANCH]
        [--no-focus] [--prompt TEXT [--wait]] [--timeout D]
        [--] COMMAND [ARGS...]
        open a window running COMMAND, found on your PATH and run with
        your environment, and print its TARGET. It runs in D, or else in
        the current directory, and the window closes when it exits.
        --worktree runs it in a git worktree of BRANCH instead, made if
        needed beside the repository, in <repo>-worktrees/<branch>.
        --no-focus opens it behind the focused window, leaving focus
        where it is. --prompt waits for the agent to be idle, up to
        --timeout (1m), then prompts it as prompt does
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
  answer TARGET --id ID ANSWER...
        answer the question a blocked agent asks, as list --json gives it
        under "question", with its id. One ANSWER for each of its items,
        in order: 2 picks the second option, 1,3 picks several where that
        is allowed, and text:SOME WORDS types an answer where that is.
        floe types only while the window shows that very question, and
        exits 0 once the answer is in. It exits 1 if the question has
        changed or gone, or the window shows something else, and 2 if an
        ANSWER does not fit. Only Claude Code's questions, and its
        requests to run a command or write or edit a file, can be answered
  wait TARGET [--until STATE] [--timeout D]
        wait until the agent is idle, working, blocked or quiet; done,
        which is not working (the default); or exit, which is its window
        closed or the agent gone. A wait for done exits with 4 if the
        agent is blocked, and 6 if it is quiet, so may not be done. If it exits first, a wait for anything else
        exits with 3. A wait for idle or done exits with 5 if the
        agent's last turn failed
  read [TARGET] [--lines N] [--scrollback]
        print the text on the window's screen, with its history too with
        --scrollback; --lines prints only the last N lines
  events [--steps] [--json]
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
        this: a screen shows little more than turns
  describe TEXT
        say in a sentence what the agent in this window is doing, for the
        other agents: floe tells Claude Code about those working in the
        same repository, and list --json shows it. "" clears it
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
        ` + observedEvents() + `.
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
        which teaches Claude Code in a floe window to drive floe. It asks
        claude --version which hooks that version knows, and leaves out
        the others. Run it again after upgrading floe or Claude Code to
        bring both up to date
  install codex [--settings FILE]
        make Codex report to floe, with hooks in $CODEX_HOME/hooks.json, or
        else ~/.codex/hooks.json. Codex asks you once to trust them. They
        show on its window once a conversation's first turn is over: the
        install says how to have them from the start
  install opencode [--settings DIR]
        make OpenCode report to floe, with a plugin in the plugins
        directory of $OPENCODE_CONFIG_DIR, or else of ~/.config/opencode.
        OpenCode 2 loads it at once, OpenCode 1 at its next start
  install kilo [--settings DIR]
        make Kilo Code report to floe from its next start on, with a plugin
        in the plugins directory of $KILO_CONFIG_DIR, or else of
        ~/.config/kilo
  install antigravity [--settings FILE]
        make Antigravity CLI (agy) report to floe, with hooks in
        ~/.gemini/config/hooks.json. Permission prompts it does not report:
        floe sees those on its screen
  install grok [--settings DIR]
        make Grok CLI report to floe, with a file of hooks in
        $GROK_HOME/hooks, or else ~/.grok/hooks. floe learns that you
        allowed something only once Grok goes on to its next tool, or
        from its screen
  install letta [--settings DIR]
        make Letta Code report to floe, with a mod in ~/.letta/mods (or
        where $LETTA_MODS_DIR or $LETTA_CONFIG_DIR says). It tells of turns
        that finish and of tools. Approvals, and turns that are
        interrupted or fail, floe sees on its screen
  install pi [--settings DIR]
        make Pi report to floe, by an extension of floe's in the directory
        that Pi loads them from: $PI_CODING_AGENT_DIR/extensions, or else
        ~/.pi/agent/extensions. It takes Pi 0.80.5 or later
  install omp [--settings DIR]
        the same for OMP, in $PI_CODING_AGENT_DIR/extensions, or else
        ~/.omp/agent/extensions, or in that of the profile $OMP_PROFILE
  install kimi [--settings FILE]
        make Kimi Code report to floe, with hooks at the end of its settings:
        $KIMI_CODE_HOME/config.toml, or else ~/.kimi-code/config.toml. It
        takes Kimi Code 2.11.0 or later, and asks kimi --version for that
  install mastracode [--settings FILE]
        make MastraCode report to floe, with hooks in
        ~/.mastracode/hooks.json. It takes MastraCode 0.28.0 or later
  uninstall NAME [--settings FILE]
        take what floe installed for one of these agents out again, and
        floe's skill for Claude Code with its hooks, leaving all else alone
  status [--settings FILE]
        say whether this runs inside floe, whether the server is up, and
        whether floe's skill and its hooks for each of these agents are
        installed, those for Claude Code in FILE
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

// observedEvents lists them over lines of the usage.
func observedEvents() string {
	var b strings.Builder
	width := 0
	for i, name := range observe.Names() {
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
		"answer":    a.answerAgent,
		"wait":      a.waitAgent,
		"read":      a.readAgent,
		"events":    a.agentEvents,
		"describe":  a.describeAgent,
		"report":    a.reportAgent,
		"observe":   a.observeAgent,
		"install":   installAgent,
		"uninstall": uninstallAgent,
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
