package main

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"text/tabwriter"

	"github.com/thomassbooth/floe/internal/domain"
)

func sessionCommands() []command {
	return []command{
		{
			name: "ls", group: groupSessions,
			args:    "[--json]",
			summary: "list the sessions: names, windows and attached terminals",
			help:    "  --json   print a JSON array instead",
			run:     listSessions,
		},
		{
			name: "attach", group: groupSessions,
			args:    "[-t] [NAME]",
			summary: "show a session here, starting the server if needed",
			help: `With no NAME, attach to the most recently used session, making one if
there is none, as floe with no command does. It does not work inside floe,
where a session is already showing: switch with ctrl+b s.`,
			run: attach,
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
			run: newSession,
		},
		{
			name: "rename-session", group: groupSessions, script: true,
			args:    "[-t SESSION] NAME",
			summary: "rename a session",
			help:    "  -t SESSION   the session to rename; else this one, or the most\n               recently used",
			run:     renameSession,
		},
		{
			name: "kill-session", group: groupSessions, script: true,
			args:    "[-t] [NAME]",
			summary: "end a session and every program in it",
			help: `With no NAME, end this session, inside floe, or else the most recently
used one.`,
			run: killSession,
		},
		{
			name: "kill-server", group: groupSessions,
			summary: "stop the server and every program in it; layouts are kept",
			run: func(args []string) error {
				flags := newFlags("kill-server")
				rest, err := parseArgs(flags, args)
				if err != nil {
					return err
				}
				if err := wantArgs(flags, rest, 0, 0, "no arguments"); err != nil {
					return err
				}
				return killServer()
			},
		},
	}
}

// sessionJSON is how --json describes a session.
type sessionJSON struct {
	Name    string `json:"name"`
	Windows int    `json:"windows"`
	// Clients counts the terminals attached to it.
	Clients int `json:"clients"`
}

func toSessionJSON(s domain.SessionInfo) sessionJSON {
	return sessionJSON{Name: s.Name, Windows: s.Windows, Clients: s.Clients}
}

// listSessions prints every session.
func listSessions(args []string) error {
	flags := newFlags("ls")
	asJSON := flags.Bool("json", false, "print JSON")
	rest, err := parseArgs(flags, args)
	if err != nil {
		return err
	}
	if err := wantArgs(flags, rest, 0, 0, "no arguments"); err != nil {
		return err
	}
	return withServer(func(c *serverConn) error {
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

// sessionName reads a session's name from -t or the one argument, which
// mean the same, as in tmux and as people tend to type it.
func sessionName(flags interface{ Name() string }, flagged string, rest []string) (string, error) {
	switch {
	case len(rest) > 1 || (len(rest) == 1 && flagged != ""):
		return "", usageErr(fmt.Errorf("%s takes one session NAME, with -t or without", flags.Name()))
	case len(rest) == 1:
		return rest[0], nil
	}
	return flagged, nil
}

// attach shows a session in this terminal.
func attach(args []string) error {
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
	return runClient(domain.AttachSession{Name: name})
}

// newSession makes a session, and shows it here unless -d.
func newSession(args []string) error {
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
	where, err := absDir(*dir)
	if err != nil {
		return err
	}
	create := domain.CreateSession{Name: strings.TrimSpace(*name), Dir: where}
	if !*detached {
		return runClient(create)
	}
	create.Detached = true
	client, err := dialServer(serverPath(), startOne)
	if err != nil {
		return err
	}
	defer client.Close()
	r := request(client, create)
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

// renameSession renames a session.
func renameSession(args []string) error {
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
	return withServer(func(c *serverConn) error {
		return c.onSession(*target, domain.RenameSession{Name: name}).Err
	})
}

// killSession ends a session.
func killSession(args []string) error {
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
	return withServer(func(c *serverConn) error {
		return c.onSession(name, domain.KillSession{}).Err
	})
}

// onSession sends a script's command to the session called name, or
// with no name to the session the command runs in, or the most recently
// used.
func (c *serverConn) onSession(name string, cmd domain.Command) domain.Result {
	if name == "" {
		return request(c.client, domain.Scripted{Pane: c.here, Command: cmd})
	}
	s, err := c.session(name)
	if err != nil {
		return domain.Result{Err: err}
	}
	return request(c.client, domain.Scripted{Session: s.ID, Command: cmd})
}
