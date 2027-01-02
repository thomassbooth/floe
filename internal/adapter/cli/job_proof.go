package cli

import (
	"fmt"
	"io"
	"os"
	"regexp"
	"strings"

	"github.com/thomassbooth/floe/internal/domain"
)

func (a *App) proveJob(args []string) error {
	flags := newFlags("job proof")
	markdown := flags.Bool("markdown", false, "print it as a Markdown block of code")
	sandboxText := flags.Bool(sandboxTextFlag, false, sandboxTextHelp)
	rest, err := parseArgs(flags, args)
	if err != nil {
		return err
	}
	if err := wantArgs(flags, rest, 1, 1, "a JOB"); err != nil {
		return err
	}
	return a.withServer(func(conn *serverConn) error {
		if g, ok := conn.client.(GateServer); ok {
			text, err := g.Said("proof", rest[0], false)
			if err != nil {
				return err
			}
			if *markdown {
				text = fenced(text)
			}
			_, err = io.WriteString(os.Stdout, text)
			return err
		}
		from, err := conn.own()
		if err != nil {
			return err
		}
		r, _, err := a.told(conn, *sandboxText, Request(conn.client, domain.ShowJob{Name: rest[0], From: from}), nil)
		if err != nil {
			return err
		}
		return printProof(os.Stdout, r, *markdown)
	})
}

// printProof prints the proof of the job in what the server said, which has a task
// instead if the name was of one.
func printProof(w io.Writer, r domain.Result, markdown bool) error {
	if r.Err != nil {
		return r.Err
	}
	if r.Task != nil || len(r.Jobs) != 1 {
		t, err := oneTask(r)
		if err != nil {
			return err
		}
		return fmt.Errorf("job proof: %q is a task, and only a job has a proof: floe job list shows those there are", t.Name)
	}
	text := receiptText(r.Jobs[0].Proof())
	if markdown {
		text = fenced(text)
	}
	_, err := io.WriteString(w, text)
	return err
}

var backticks = regexp.MustCompile("`+")

// fenced is text that ends in a line break as a Markdown block of code, in which nothing
// is markup. Only a line of as many backticks as began the block ends it, so it begins
// with more than the text has in a row anywhere.
func fenced(text string) string {
	fence := "```"
	for _, run := range backticks.FindAllString(text, -1) {
		if len(run) >= len(fence) {
			fence = strings.Repeat("`", len(run)+1)
		}
	}
	return fence + "text\n" + text + fence + "\n"
}
