package cli

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"strings"
	"text/tabwriter"
)

// Machines is the list of other machines that the user saved. Nothing here
// connects to one.
type Machines interface {
	List() ([]Machine, error)
	// Add makes up a name from the address if there is none.
	Add(address, name string) (Machine, error)
	Rename(id, name string) error
	Remove(id string) error
}

// Machine is one of them.
type Machine struct {
	ID, Name, Address string
}

const machineHelp = `The machines whose floe you can open from floe, with ctrl+b r. These commands
only change the list, without connecting to anything. A floe that is running
follows at once.

  add ADDRESS [--name NAME]
        put a machine on the list. ADDRESS is anything ssh takes, such as a
        host from your ssh config or me@example.com, also with a port, as
        in me@example.com:2222. It is named after its host unless you name
        it, and its name is printed
  list [--json]
        list them: their names and addresses. --json prints a JSON array
  rename NAME NEW
        change what one is called
  remove NAME
        take one off the list. Nothing on the machine is touched`

func (a *App) machineCommand() command {
	return command{
		name: "machine", group: groupSessions,
		args:    "add ADDRESS [--name NAME] | list [--json] | rename NAME NEW | remove NAME",
		summary: "change the list of other machines that floe can open",
		help:    machineHelp,
		run:     a.runMachine,
	}
}

func (a *App) runMachine(args []string) error {
	if len(args) == 0 || isHelp(args[0]) {
		return flag.ErrHelp
	}
	commands := map[string]func(*flag.FlagSet, Machines, []string) error{
		"add": addMachine, "list": listMachines, "rename": renameMachine, "remove": removeMachine,
	}
	run, ok := commands[args[0]]
	if !ok {
		return usageErr(fmt.Errorf("unknown machine command %q; floe machine --help lists them", args[0]))
	}
	list, err := a.opts.Machines()
	if err != nil {
		return err
	}
	return run(newFlags("machine "+args[0]), list, args[1:])
}

func addMachine(flags *flag.FlagSet, machines Machines, args []string) error {
	name := flags.String("name", "", "what to call it")
	rest, err := parseArgs(flags, args)
	if err != nil {
		return err
	}
	if err := wantArgs(flags, rest, 1, 1, "one ADDRESS"); err != nil {
		return err
	}
	m, err := machines.Add(rest[0], strings.TrimSpace(*name))
	if err != nil {
		return err
	}
	_, err = fmt.Println(m.Name)
	return err
}

type machineJSON struct {
	Name    string `json:"name"`
	Address string `json:"address"`
}

func listMachines(flags *flag.FlagSet, machines Machines, args []string) error {
	asJSON := flags.Bool("json", false, "print JSON")
	rest, err := parseArgs(flags, args)
	if err != nil {
		return err
	}
	if err := wantArgs(flags, rest, 0, 0, "no arguments"); err != nil {
		return err
	}
	list, err := machines.List()
	if err != nil {
		return err
	}
	if *asJSON {
		out := make([]machineJSON, len(list))
		for i, m := range list {
			out[i] = machineJSON{Name: m.Name, Address: m.Address}
		}
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(out)
	}
	tw := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "NAME\tADDRESS")
	for _, m := range list {
		fmt.Fprintf(tw, "%s\t%s\n", m.Name, m.Address)
	}
	return tw.Flush()
}

func renameMachine(flags *flag.FlagSet, machines Machines, args []string) error {
	rest, err := parseArgs(flags, args)
	if err != nil {
		return err
	}
	if err := wantArgs(flags, rest, 2, 2, "the machine's NAME and a NEW one"); err != nil {
		return err
	}
	m, err := findMachine(machines, rest[0])
	if err != nil {
		return err
	}
	return machines.Rename(m.ID, rest[1])
}

func removeMachine(flags *flag.FlagSet, machines Machines, args []string) error {
	rest, err := parseArgs(flags, args)
	if err != nil {
		return err
	}
	if err := wantArgs(flags, rest, 1, 1, "the machine's NAME"); err != nil {
		return err
	}
	m, err := findMachine(machines, rest[0])
	if err != nil {
		return err
	}
	return machines.Remove(m.ID)
}

func findMachine(machines Machines, name string) (Machine, error) {
	list, err := machines.List()
	if err != nil {
		return Machine{}, err
	}
	for _, m := range list {
		if strings.EqualFold(m.Name, name) {
			return m, nil
		}
	}
	return Machine{}, errors.New("no machine called " + name + "; floe machine list shows them")
}
