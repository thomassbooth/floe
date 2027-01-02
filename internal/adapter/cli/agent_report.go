package cli

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"time"

	"github.com/thomassbooth/floe/internal/adapter/hooks"
	"github.com/thomassbooth/floe/internal/adapter/process"
	"github.com/thomassbooth/floe/internal/agent"
	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/observed"
)

// hookTimeout bounds how much a stuck server can slow an agent down.
const hookTimeout = 2 * time.Second

// maxHookInput is far more than any prompt, but a bound all the same.
const maxHookInput = 64 << 20

func (a *App) reportAgent(args []string) error {
	flags := newFlags("agent report")
	kind := flags.String("kind", "", "the agent's name, such as claude")
	message := flags.String("message", "", "what a blocked agent is asking")
	hook := flags.Bool("hook", false, "run as an agent's hook")
	rest, err := parseArgs(flags, args)
	if *hook {
		// A hook must never fail loudly: whatever goes wrong, the agent
		// carries on as if floe were not there.
		_ = a.reportFromHook(rest, err, *kind)
		return nil
	}
	if err != nil {
		return err
	}
	if err := wantArgs(flags, rest, 1, 1, "a STATE: idle, working, blocked or none"); err != nil {
		return err
	}
	state, err := domain.ParseAgentState(rest[0])
	if err != nil {
		return usageErr(fmt.Errorf("agent report: %w", err))
	}
	now := time.Now()
	conn, err := a.connectServer()
	if err != nil {
		return err
	}
	defer conn.Close()
	pane, err := conn.own()
	if err != nil {
		return err
	}
	if pane == 0 {
		return fmt.Errorf("agent report only works inside a floe window (%s is not set)", PaneEnv)
	}
	above := process.Ancestors(os.Getpid())
	if _, _, shared := a.sharedAgent(); shared {
		above = nil // none of them is the window's own
	}
	said := []observed.Observation{saidOf(stateClaim(state, *message), *kind, pane, now, above)}
	return requestWithin(conn.client, domain.ObserveAgent{Pane: pane, Observations: said}, msgTimeout).Err
}

// saidOf puts a state that an agent reports in the words of its lifecycle. Any
// of the processes above may be the agent, as it can run the command itself, by
// a shell or by a script of its own, and so can someone at the window's prompt.
func saidOf(claim observed.Claim, kind string, pane domain.PaneID, at time.Time, above []observed.Process) observed.Observation {
	return observed.Observation{
		Who:  observed.Origin{Harness: kind, Window: strconv.Itoa(int(pane)), Outer: above},
		At:   at,
		What: claim,
	}
}

func stateClaim(state domain.AgentState, message string) observed.Claim {
	switch state {
	case domain.AgentWorking:
		return observed.NowIs{Status: agent.StatusWorking}
	case domain.AgentBlocked:
		return observed.NowIs{Status: agent.StatusNeedsSomeone, Text: message}
	case domain.AgentIdle:
		return observed.NowIs{Status: agent.StatusIdle}
	}
	return observed.Ended{Reason: agent.Finished}
}

func (a *App) describeAgent(args []string) error {
	flags := newFlags("agent describe")
	rest, err := parseArgs(flags, args)
	if err != nil {
		return err
	}
	if err := wantArgs(flags, rest, 1, 1, "a TEXT: one sentence on what the agent is doing"); err != nil {
		return err
	}
	conn, err := a.connectServer()
	if err != nil {
		return err
	}
	defer conn.Close()
	from, err := conn.own()
	if err != nil {
		return err
	}
	if from == 0 {
		return fmt.Errorf("agent describe only works inside a floe window (%s is not set)", PaneEnv)
	}
	return requestWithin(conn.client, domain.DescribeAgent{Pane: from, Text: rest[0]}, msgTimeout).Err
}

var (
	errNotInside  = errors.New("not inside floe")
	errNotItsHook = errors.New("another agent ran the hook as its own")
)

// reportFromHook returns its error only for tests; the hook ignores it.
func (a *App) reportFromHook(args []string, parseErr error, kind string) error {
	// Hooks may run side by side, so what they say counts as of their start.
	before, taken := takeCarried()
	now := before.At
	if now.IsZero() {
		now = time.Now()
	}
	harness, known := hooks.HarnessNamed(cmp.Or(kind, hooks.DefaultHarness))
	pane, err := a.window()
	if err != nil || pane == 0 && harness.Shared == nil {
		return errNotInside
	}
	if parseErr != nil {
		return parseErr
	}
	// First, as the agent may be about to exit.
	above := process.Ancestors(os.Getpid())
	from := harness.AgentOf(above, process.Args)
	if known && hooks.RunByAnother(harness.Name, argsOf(from), os.Getenv(agentEnv)) {
		return errNotItsHook
	}
	data := before.Unread
	if !taken {
		if data, err = readHookInput(os.Stdin); err != nil {
			return err
		}
	}
	if !known || harness.Read == nil {
		err = a.observe(unknownHook(data, args, kind, pane, now, above), nil)
	} else {
		err = a.observeHook(harness, data, args, pane, now, from)
	}
	if a.otherBuild(err) && !taken {
		return cmp.Or(a.carryOn(carried{At: now, Unread: data}), err)
	}
	return err
}

// agentEnv is how a wrapper says which agent it runs.
const agentEnv = "FLOE_AGENT"

// argsOf returns what the first of some processes was started with, if any.
func argsOf(from []observed.Process) []string {
	if len(from) == 0 {
		return nil
	}
	return process.Args(from[0].PID)
}

// observeHook passes on what a hook says that was run by the first of from, whose
// others are above that.
func (a *App) observeHook(h hooks.Harness, data []byte, args []string, pane domain.PaneID, at time.Time, from []observed.Process) error {
	in, err := h.Read(data)
	if err != nil {
		return err
	}
	out := hookObservations(in, args)
	// In a sandbox the gate says which window it is.
	if !a.opts.Gate && h.Shared != nil && len(from) > 0 && h.Shared(argsOf(from)) {
		return a.observe(domain.ObserveAgent{Observations: seenFrom(out, 0, at, nil), Call: in.Call}, func(client Server) error {
			// Its windows need not all be of floe, and the commands that the note
			// names act on the wrong one if the conversation does not lead to it.
			if in.Context == nil || h.ConversationEnv == "" {
				return nil
			}
			which := domain.Conversation{Kind: h.Name, ID: in.Who.Conversation}
			r := requestWithin(client, domain.FindConversation{Conversation: which}, hookTimeout)
			if r.Err != nil || len(r.Windows) != 1 {
				return r.Err
			}
			return tellAgent(in)
		})
	}
	if pane == 0 {
		return errNotInside
	}
	seen := domain.ObserveAgent{Pane: pane, Observations: seenFrom(out, pane, at, from), Dir: in.Dir, Call: in.Call}
	return a.observe(seen, func(Server) error { return tellAgent(in) })
}

// tellAgent prints what the hook has for the agent to read, if anything.
func tellAgent(in hooks.Report) error {
	if in.Context == nil {
		return nil
	}
	_, err := fmt.Printf("%s\n", in.Context)
	return err
}

// hookObservations goes by the event. Where a hook installed by an older floe
// names the state and the event says nothing, that state counts.
func hookObservations(in hooks.Report, args []string) []observed.Observation {
	if len(in.Observations) > 0 {
		return in.Observations
	}
	if named, ok := namedState(args, in.Message); ok {
		return []observed.Observation{{Who: in.Who, What: named}}
	}
	return nil
}

// unknownHook goes by the state that the hook's command names, if any. The
// events of a harness that floe does not know could mean anything, so of the
// input it takes only what floe agent help asks for, and the directory.
func unknownHook(data []byte, args []string, kind string, pane domain.PaneID, at time.Time, above []observed.Process) domain.ObserveAgent {
	var in struct {
		Message string `json:"message"`
		Dir     string `json:"cwd"`
	}
	_ = json.Unmarshal(data, &in) // the state counts whatever the input is
	named, ok := namedState(args, in.Message)
	if !ok {
		return domain.ObserveAgent{}
	}
	return domain.ObserveAgent{Pane: pane, Observations: []observed.Observation{saidOf(named, kind, pane, at, above)}, Dir: in.Dir}
}

func namedState(args []string, message string) (observed.Claim, bool) {
	if len(args) == 0 {
		return nil, false
	}
	state, err := domain.ParseAgentState(args[0])
	return stateClaim(state, message), err == nil
}

// observe sends what a hook says happened, if anything, and then does what is
// only for the agent that the window belongs to.
func (a *App) observe(seen domain.ObserveAgent, then func(Server) error) error {
	if len(seen.Observations) == 0 {
		return nil
	}
	err := a.observeOnce(seen, then)
	if a.went(err) {
		// Another server takes its place, which knows by the time what it has heard of.
		err = a.observeOnce(seen, then)
	}
	return err
}

func (a *App) observeOnce(seen domain.ObserveAgent, then func(Server) error) error {
	client, err := a.opts.Dial()
	if err != nil {
		return err
	}
	defer client.Close()
	r := requestWithin(client, seen, hookTimeout)
	if r.Err != nil || r.RunByAnother || then == nil {
		return r.Err
	}
	return then(client)
}

// seenFrom adds where and when to what a hook says happened that was run by the
// first of from, whose others are above that. From is empty if the agent is gone,
// and pane is 0 if the hook does not know its window.
func seenFrom(out []observed.Observation, pane domain.PaneID, at time.Time, from []observed.Process) []observed.Observation {
	for i := range out {
		out[i].At = at
		if pane != 0 {
			out[i].Who.Window = strconv.Itoa(int(pane))
		}
		if len(from) > 0 {
			out[i].Who.Process, out[i].Who.Outer = from[0], from[1:]
		}
	}
	return out
}

// readHookInput finds no input when stdin is a terminal, as when someone
// tries the hook by hand.
func readHookInput(stdin *os.File) ([]byte, error) {
	if info, err := stdin.Stat(); err != nil || info.Mode()&os.ModeCharDevice != 0 {
		return []byte("{}"), nil
	}
	return io.ReadAll(io.LimitReader(stdin, maxHookInput))
}
