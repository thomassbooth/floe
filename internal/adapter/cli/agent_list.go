package cli

import (
	"cmp"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/signal"
	"slices"
	"strings"
	"syscall"
	"text/tabwriter"
	"time"

	"github.com/thomassbooth/floe/internal/domain"
)

type agentJSON struct {
	Target  string `json:"target"`
	Session string `json:"session"`
	Window  int    `json:"window"`
	Pane    int    `json:"pane"`
	Page    int    `json:"page"`
	Label   string `json:"label"`
	Kind    string `json:"kind"`
	// State is idle, working, blocked, quiet or none; Status adds done, for an
	// agent that finished while no one was looking, and failed.
	State  string `json:"state"`
	Status string `json:"status"`
	// Failed is there for an idle agent whose last turn failed.
	Failed bool `json:"failed,omitempty"`
	// Failure is the kind of that failure and Resets when its limit is lifted,
	// each left out when unknown.
	Failure string     `json:"failure,omitempty"`
	Resets  *time.Time `json:"resets,omitempty"`
	Since   *time.Time `json:"since,omitempty"`
	Message string     `json:"message"`
	// Dir is an absolute path. Like Branch and Subagents, it is left out
	// when unknown.
	Dir    string `json:"dir,omitempty"`
	Branch string `json:"branch,omitempty"`
	// Description is what the agent says it is doing.
	Description string         `json:"description,omitempty"`
	Subagents   []subagentJSON `json:"subagents,omitempty"`
	// Question is there only while floe can answer it.
	Question *questionJSON `json:"question,omitempty"`
	// Sandbox is sandboxed for a window that floe started in a sandbox, guest for one with a
	// sandbox that was started by hand, and bare for an agent that is in none though the
	// setting sandbox asks for one. It is left out of any other.
	Sandbox string `json:"sandbox,omitempty"`
}

var sandboxWords = map[domain.SandboxMark]string{
	domain.MarkSandboxed: "sandboxed", domain.MarkGuest: "guest", domain.MarkBare: "bare",
}

type subagentJSON struct {
	// ID is missing until the agent has named the subagent.
	ID          string    `json:"id,omitempty"`
	Kind        string    `json:"kind,omitempty"`
	Description string    `json:"description,omitempty"`
	State       string    `json:"state"`
	Failed      bool      `json:"failed,omitempty"`
	Since       time.Time `json:"since"`
	Message     string    `json:"message,omitempty"`
}

type eventJSON struct {
	Time time.Time `json:"time"`
	agentJSON
}

func toJSON(w domain.WindowInfo) agentJSON {
	out := agentJSON{
		Target:      w.Target(),
		Session:     w.SessionName,
		Window:      int(w.Window),
		Pane:        int(w.Pane),
		Page:        int(w.Page),
		Label:       w.Label.ForUser(),
		Kind:        w.Agent.Kind,
		State:       w.Agent.State.String(),
		Status:      statusOf(w.Agent),
		Failed:      w.Agent.Failed,
		Message:     w.Agent.Message.ForUser(),
		Dir:         w.Agent.Path.ForUser(),
		Branch:      w.Agent.Branch.ForUser(),
		Description: w.Agent.About.ForUser(),
		Sandbox:     sandboxWords[w.Mark],

		Question: toQuestionJSON(w.Agent.Question.ForUser()),
	}
	for _, t := range w.Agent.Subagents {
		out.Subagents = append(out.Subagents, subagentJSON{
			ID:          t.ID,
			Kind:        t.Kind,
			Description: t.Description.ForUser(),
			State:       t.State.String(),
			Failed:      t.Failed,
			Since:       t.Since,
			Message:     t.Message.ForUser(),
		})
	}
	if w.Agent.Failure != domain.FailureUnknown {
		out.Failure = w.Agent.Failure.String()
	}
	if resets := w.Agent.Resets; !resets.IsZero() {
		out.Resets = &resets
	}
	if w.Agent.Active() {
		since := w.Agent.Since
		out.Since = &since
	}
	return out
}

func statusOf(a domain.Agent) string {
	if s := a.Status(); s != "" {
		return s
	}
	return "none"
}

func (a *App) listAgents(args []string) error {
	flags := newFlags("agent list")
	all := flags.Bool("all", false, "list every window")
	asJSON := flags.Bool("json", false, "print JSON")
	rest, err := parseArgs(flags, args)
	if err != nil {
		return err
	}
	if err := wantArgs(flags, rest, 0, 0, "no arguments"); err != nil {
		return err
	}
	conn, err := a.connectServer()
	if err != nil {
		return err
	}
	defer conn.Close()
	windows, _, err := conn.windows()
	if err != nil {
		return err
	}
	var shown []domain.WindowInfo
	for _, w := range windows {
		if *all || w.Agent.Active() {
			shown = append(shown, w)
		}
	}
	if *asJSON {
		out := make([]agentJSON, len(shown))
		for i, w := range shown {
			out[i] = toJSON(w)
		}
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(out)
	}
	return printAgents(os.Stdout, shown, time.Now())
}

func printAgents(w io.Writer, windows []domain.WindowInfo, now time.Time) error {
	var table strings.Builder
	tw := tabwriter.NewWriter(&table, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "TARGET\tNAME\tKIND\tSTATUS\tFOR\tMESSAGE")
	for _, win := range windows {
		a := win.Agent
		kind, status, since := "-", "-", "-"
		if a.Active() {
			kind, status, since = a.Kind, a.Status(), ago(now.Sub(a.Since))
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\n", win.Target(), orDash(win.Label.ForUser()), kind, status, since, a.Message.ForUser())
	}
	if err := tw.Flush(); err != nil {
		return err
	}
	// Rows without a message would end in the padding of the column
	// before.
	for line := range strings.Lines(table.String()) {
		if _, err := fmt.Fprintln(w, strings.TrimRight(line, " \n")); err != nil {
			return err
		}
	}
	return nil
}

func orDash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

// ago rounds a duration roughly: 12s, 4m, 2h5m or 3d.
func ago(d time.Duration) string {
	d = max(d, 0)
	switch {
	case d < time.Minute:
		return fmt.Sprintf("%ds", int(d.Seconds()))
	case d < time.Hour:
		return fmt.Sprintf("%dm", int(d.Minutes()))
	case d < 24*time.Hour:
		h := int(d.Hours())
		if m := int(d.Minutes()) - 60*h; m > 0 {
			return fmt.Sprintf("%dh%dm", h, m)
		}
		return fmt.Sprintf("%dh", h)
	}
	return fmt.Sprintf("%dd", int(d.Hours()/24))
}

func (a *App) agentEvents(args []string) error {
	flags := newFlags("agent events")
	asJSON := flags.Bool("json", false, "print JSON lines")
	steps := flags.Bool("steps", false, "print what each agent does too")
	rest, err := parseArgs(flags, args)
	if err != nil {
		return err
	}
	if err := wantArgs(flags, rest, 0, 0, "no arguments"); err != nil {
		return err
	}
	conn, err := a.connectServer()
	if err != nil {
		return err
	}
	defer conn.Close()
	if *steps {
		if err := requestWithin(conn.client, domain.FollowSteps{}, msgTimeout).Err; err != nil {
			return err
		}
	}
	windows, _, err := conn.windows()
	if err != nil {
		return err
	}

	interrupted := make(chan os.Signal, 1)
	signal.Notify(interrupted, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	defer signal.Stop(interrupted)

	emit := func(w domain.WindowInfo) error {
		if *asJSON {
			return json.NewEncoder(os.Stdout).Encode(eventJSON{Time: time.Now(), agentJSON: toJSON(w)})
		}
		_, err := fmt.Println(eventLine(w, time.Now()))
		return err
	}
	t := agentTracker{details: *asJSON}
	for _, w := range t.update(activeOnly(windows)) {
		if err := emit(w); err != nil {
			return err
		}
	}
	for {
		select {
		case <-interrupted:
			return nil
		case ev, ok := <-conn.events():
			if !ok {
				return errLostServer
			}
			switch ev := ev.(type) {
			case domain.AgentsChanged:
				for _, w := range t.update(ev.Agents) {
					if err := emit(w); err != nil {
						return err
					}
				}
			case domain.AgentStep:
				if err := printStep(os.Stdout, ev, *asJSON, time.Now()); err != nil {
					return err
				}
			case domain.Detached:
				return errLostServer
			}
		}
	}
}

var errLostServer = &exitError{code: 1, err: fmt.Errorf("lost the connection to the floe server")}

func eventLine(w domain.WindowInfo, now time.Time) string {
	line := fmt.Sprintf("%s %s %s %s", now.Format("15:04:05"), w.Target(), orDash(w.Agent.Kind), statusOf(w.Agent))
	if w.Agent.Message.Any() {
		line += " " + w.Agent.Message.ForUser()
	}
	return line
}

func activeOnly(windows []domain.WindowInfo) []domain.WindowInfo {
	var out []domain.WindowInfo
	for _, w := range windows {
		if w.Agent.Active() {
			out = append(out, w)
		}
	}
	return out
}

type agentTracker struct {
	// details makes a change of directory, branch, description, subagents or
	// question count too, which only the JSON shows.
	details bool
	last    map[domain.PaneID]domain.WindowInfo
}

// update returns the agents that changed, then those that are gone, as
// windows without an agent.
func (t *agentTracker) update(agents []domain.WindowInfo) []domain.WindowInfo {
	if t.last == nil {
		t.last = make(map[domain.PaneID]domain.WindowInfo)
	}
	var changed []domain.WindowInfo
	now := make(map[domain.PaneID]bool, len(agents))
	for _, w := range agents {
		now[w.Pane] = true
		old, ok := t.last[w.Pane]
		if !ok || t.differ(old.Agent, w.Agent) {
			changed = append(changed, w)
		}
		t.last[w.Pane] = w
	}
	var gone []domain.WindowInfo
	for _, old := range t.last {
		if !now[old.Pane] {
			delete(t.last, old.Pane)
			old.Agent = domain.Agent{Kind: old.Agent.Kind}
			gone = append(gone, old)
		}
	}
	slices.SortFunc(gone, func(a, b domain.WindowInfo) int { return cmp.Compare(a.Pane, b.Pane) })
	return append(changed, gone...)
}

func (t *agentTracker) differ(a, b domain.Agent) bool {
	if a.Kind != b.Kind || a.Status() != b.Status() || a.Message != b.Message {
		return true
	}
	return t.details && (a.Path != b.Path || a.Branch != b.Branch || a.About != b.About ||
		!domain.SameQuestion(a.Question, b.Question) || !slices.EqualFunc(a.Subagents, b.Subagents, domain.Subagent.Equal))
}
