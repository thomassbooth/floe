package cli

import (
	"cmp"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/thomassbooth/floe/internal/domain"
)

func (a *App) askAgent(args []string) error {
	flags := newFlags("agent ask")
	timeout := flags.Duration("timeout", 0, "how long to wait for the answer at most")
	startTimeout := flags.Duration("start-timeout", defaultStartTimeout, "how long to wait for the agent to start working")
	rest, err := parseArgs(flags, args)
	if err != nil {
		return err
	}
	if err := wantArgs(flags, rest, 2, 2, "a TARGET and the QUESTION"); err != nil {
		return err
	}
	if strings.TrimSpace(rest[1]) == "" {
		return usageErr(errors.New("agent ask: the question is empty"))
	}
	conn, err := a.connectServer()
	if err != nil {
		return err
	}
	defer conn.Close()
	win, windows, err := conn.resolve(rest[0])
	if err != nil {
		return err
	}
	from, err := conn.own()
	if err != nil {
		return err
	}
	said, err := conn.prompt(win, domain.PromptAgent{
		Text: question(rest[1], from, windows), Follow: true, Ask: true, Asker: from,
	}, *startTimeout, *timeout)
	if err != nil {
		return err
	}
	if said != "" {
		fmt.Println(said)
		return nil
	}
	lines, ok := screenText(conn.client, win.Pane, false)
	if !ok {
		return describe(&exitError{code: exitGone, err: errors.New("the window closed")}, win, "")
	}
	fmt.Fprintf(os.Stderr, "floe: %s did not hand over its answer, so this is the text on its screen; for what scrolled off it, run: floe agent read %s --scrollback\n",
		cmp.Or(win.Agent.Kind, "the agent"), win.Target())
	fmt.Println(strings.Join(lines, "\n"))
	return nil
}

// question tells the agent who asks, as it would else take the question for its
// user's, whose word counts for more. One asked from no agent's window is the
// user's own.
func question(text string, asker domain.PaneID, windows []domain.WindowInfo) string {
	for _, w := range windows {
		if asker != 0 && w.Pane == asker && w.Agent.Active() {
			return fmt.Sprintf("[A question from another agent, %s in floe window %s, and not from the user. "+
				"Answer it in your last message, which is all it gets to see. Change nothing for it, and do not ask other agents.]\n\n%s",
				w.Agent.Kind, w.Target(), text)
		}
	}
	return text
}
