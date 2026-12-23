package cli

import (
	"bytes"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/thomassbooth/floe/internal/script"
)

func TestEveryCommandIsDescribedOnce(t *testing.T) {
	app := New(Options{})
	seen := map[string]bool{}
	for _, c := range app.commands {
		if seen[c.name] {
			t.Errorf("%s is listed twice", c.name)
		}
		seen[c.name] = true
		if c.summary == "" || c.run == nil {
			t.Errorf("%s needs a summary and something to run", c.name)
		}
		if !slices.Contains(groups, c.group) {
			t.Errorf("%s is in no group floe help lists", c.name)
		}
		var help bytes.Buffer
		c.printHelp(&help)
		if !strings.HasPrefix(help.String(), "usage: floe "+c.name) {
			t.Errorf("%s --help starts %q", c.name, help.String())
		}
	}
}

func TestEveryOldMessageIsStillACommandForMsg(t *testing.T) {
	app := New(Options{})
	for _, m := range script.Messages() {
		c, ok := app.findCommand(m.Name)
		if !ok || !c.script {
			t.Errorf("floe msg %s no longer works", m.Name)
		}
	}
}

func TestHelpAboutHelpIsHelp(t *testing.T) {
	app := New(Options{})
	null, err := os.Create(os.DevNull)
	if err != nil {
		t.Fatal(err)
	}
	defer null.Close()
	stdout := os.Stdout
	os.Stdout = null
	defer func() { os.Stdout = stdout }()
	for _, args := range [][]string{{"help", "help"}, {"--help", "-h"}, {"help", "run"}, {"run", "--help"}} {
		if err := app.Run(args); err != nil {
			t.Errorf("%q: %v", args, err)
		}
	}
	if err := app.Run([]string{"help", "nope"}); ExitCode(err) != exitUsage {
		t.Errorf("help for no command: %v", err)
	}
}

func TestHelpFitsAnEightyColumnTerminal(t *testing.T) {
	app := New(Options{})
	var out bytes.Buffer
	app.printUsage(&out)
	for _, c := range app.commands {
		c.printHelp(&out)
	}
	for line := range strings.Lines(out.String()) {
		line = strings.TrimRight(line, "\n")
		// A usage line may run long; it would only wrap.
		if len([]rune(line)) > 80 && !strings.HasPrefix(line, "usage: ") {
			t.Errorf("too wide: %q", line)
		}
	}
}
