package cli

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"text/tabwriter"

	"github.com/thomassbooth/floe/internal/domain"
)

func (a *App) sessionCommands() []command {
	return []command{
		{
			name: "ls", group: groupSessions,
			args:    "[--json]",
			summary: "list the sessions: names, windows and attached terminals",
			help:    "  --json   print a JSON array instead",
			run:     a.listSessions,
		},
		{
			name: "attach", group: groupSessions,
			args:    "[-t] [NAME]",
			summary: "show a session here, starting the server if needed",
			help: `With no NAME, attach to the most recently used session, making one if
there is none, as floe with no command does. It does not work inside floe,
where a session is already showing: switch with ctrl+b s.`,
			remote: true,
			run:    a.attach,
		},
		{
			name: "new", group: groupSessions,
			args:    "[-s NAME] [-c DIR] [-d] [--json]",
			summary: "make a session and show it here, or with -d leave it running",
			help: `  -s NAME   name it; else it gets a number
  -c DIR    start its first window in DIR; else in the current directory
  -d        do not attach: print the session's name and leave it running
            in the background, sized like the terminal used last
  --json    with -d, print the session as a JSON object instead

It starts the server if needed. Inside floe it works only with -d.`,
			remote: true,
			run:    a.newSession,
		},
		{
			name: "rename-session", group: groupSessions, script: true,
			args:    "[-t SESSION] NAME",
			summary: "rename a session",
			help:    "  -t SESSION   the session to rename; else this one, or the most\n               recently used",
			run:     a.renameSession,
		},
		{
			name: "kill-session", group: groupSessions, script: true,
			args:    "[-t] [NAME]",
			summary: "end a session and every program in it",
			help: `With no NAME, end this session, inside floe, or else the most recently
used one.`,
			run: a.killSession,
		},
		a.machineCommand(),
		{
			name: "kill-server", group: groupSessions,
			summary: "stop the server and its programs; layouts and jobs are kept",
			run: func(args []string) error {
				flags := newFlags("kill-server")
				rest, err := parseArgs(flags, args)
				if err != nil {
					return err
				}
				if err := wantArgs(flags, rest, 0, 0, "no arguments"); err != nil {
					return err
				}
				return a.opts.KillServer()
			},
		},
	}
}

type sessionJSON struct {
	Name    string `json:"name"`
	Windows int    `json:"windows"`
	Clients int    `json:"clients"`
}

func toSessionJSON(s domain.SessionInfo) sessionJSON {
	return sessionJSON{Name: s.Name, Windows: s.Windows, Clients: s.Clients}
}

func (a *App) listSessions(args []string) error {
	flags := newFlags("ls")
	asJSON := flags.Bool("json", false, "print JSON")
	rest, err := parseArgs(flags, args)
	if err != nil {
		return err
	}
	if err := wantArgs(flags, rest, 0, 0, "no arguments"); err != nil {
		return err
	}
	return a.withServer(func(c *serverConn) error {
		sessions, err := c.sessions()
		if err != nil {
			return err
		}
		if *asJSON {
			out := make([]sessionJSON, len(sessions))
			for i, s := range sessions {
				out[i] = toSessionJSON(s)
			}
			enc := json.NewEncoder(os.Stdout)
			enc.SetIndent("", "  ")
			return enc.Encode(out)
		}
		tw := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
		fmt.Fprintln(tw, "NAME\tWINDOWS\tCLIENTS")
		for _, s := range sessions {
			fmt.Fprintf(tw, "%s\t%d\t%d\n", s.Name, s.Windows, s.Clients)
		}
		return tw.Flush()
	})
}

// sessionName takes -t or the one argument, which mean the same, as in
// tmux.
func sessionName(flags interface{ Name() string }, flagged string, rest []string) (string, error) {
	switch {
	case len(rest) > 1 || (len(rest) == 1 && flagged != ""):
		return "", usageErr(fmt.Errorf("%s takes one session NAME, with -t or without", flags.Name()))
	case len(rest) == 1 && rest[0] == "":
		return "", usageErr(fmt.Errorf("%s: the session's name is empty", flags.Name()))
	case len(rest) == 1:
		return rest[0], nil
	}
	return flagged, nil
}

func (a *App) attach(args []string) error {
	flags := newFlags("attach")
	flagged := flags.String("t", "", "the session to attach to")
	rest, err := parseArgs(flags, args)
	if err != nil {
		return err
	}
	name, err := sessionName(flags, *flagged, rest)
	if err != nil {
		return err
	}
	return a.opts.Attach(a.host, domain.AttachSession{Name: name})
}

func (a *App) newSession(args []string) error {
	flags := newFlags("new")
	name := flags.String("s", "", "the session's name")
	dir := flags.String("c", "", "where its first window starts")
	detached := flags.Bool("d", false, "do not attach")
	asJSON := flags.Bool("json", false, "print JSON")
	rest, err := parseArgs(flags, args)
	if err != nil {
		return err
	}
	if err := wantArgs(flags, rest, 0, 0, "no arguments but its flags"); err != nil {
		return err
	}
	if *asJSON && !*detached {
		return usageErr(fmt.Errorf("new: --json describes a session made with -d (%s)", helpHint(flags)))
	}
	if a.host != "" {
		if *dir != "" || *detached {
			return usageErr(fmt.Errorf("new: with --remote it takes only -s; run floe new on %s itself for the rest", a.host))
		}
		// This directory means nothing there: it starts in the home directory.
		return a.opts.Attach(a.host, domain.CreateSession{Name: strings.TrimSpace(*name)})
	}
	where, err := absDir(*dir)
	if err != nil {
		return err
	}
	create := domain.CreateSession{Name: strings.TrimSpace(*name), Dir: where}
	if !*detached {
		return a.opts.Attach("", create)
	}
	create.Detached = true
	client, err := a.opts.DialOrStart()
	if err != nil {
		return err
	}
	defer client.Close()
	r := Request(client, create)
	if r.Err != nil {
		return r.Err
	}
	if len(r.Sessions) != 1 {
		return fmt.Errorf("the floe server did not say which session it made")
	}
	if *asJSON {
		return json.NewEncoder(os.Stdout).Encode(toSessionJSON(r.Sessions[0]))
	}
	_, err = fmt.Println(r.Sessions[0].Name)
	return err
}

func (a *App) renameSession(args []string) error {
	flags := newFlags("rename-session")
	target := flags.String("t", "", "the session to rename")
	rest, err := parseArgs(flags, args)
	if err != nil {
		return err
	}
	name := strings.Join(rest, " ")
	if strings.TrimSpace(name) == "" {
		return usageErr(fmt.Errorf("rename-session takes the session's new NAME (%s)", helpHint(flags)))
	}
	return a.withServer(func(c *serverConn) error {
		return c.onSession(*target, domain.RenameSession{Name: name}).Err
	})
}

func (a *App) killSession(args []string) error {
	flags := newFlags("kill-session")
	flagged := flags.String("t", "", "the session to end")
	rest, err := parseArgs(flags, args)
	if err != nil {
		return err
	}
	name, err := sessionName(flags, *flagged, rest)
	if err != nil {
		return err
	}
	return a.withServer(func(c *serverConn) error {
		return c.onSession(name, domain.KillSession{}).Err
	})
}

// onSession aims cmd at the session called name, else this session, else
// the most recently used.
func (c *serverConn) onSession(name string, cmd domain.Command) domain.Result {
	if name == "" {
		here, err := c.own()
		if err != nil {
			return domain.Result{Err: err}
		}
		return Request(c.client, domain.Scripted{Pane: here, Command: cmd})
	}
	s, err := c.session(name)
	if err != nil {
		return domain.Result{Err: err}
	}
	return Request(c.client, domain.Scripted{Session: s.ID, Command: cmd})
}
