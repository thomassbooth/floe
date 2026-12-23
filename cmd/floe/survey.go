package main

import (
	"cmp"
	"fmt"
	"log"
	"time"

	"github.com/thomassbooth/floe/internal/adapter/terminal"
	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/service"
)

// surveyTimeout is less than a client of another build may wait.
const surveyTimeout = 3 * time.Second

// survey lists what would end with the server, for people to read: programs by
// their window, and terminals that show a session. known is false if it cannot
// be found out.
func survey(svc *service.Service, host *terminal.Host) (running []string, known bool) {
	programs, err := host.Running()
	if err != nil {
		log.Print(err)
		return nil, false
	}
	client := svc.Connect()
	defer client.Close()
	timeout := time.After(surveyTimeout)
	ask := func(cmd domain.Command) (domain.Result, bool) {
		select {
		case r := <-client.Request(cmd):
			return r, r.Err == nil
		case <-timeout:
			return domain.Result{}, false
		}
	}
	windows, ok := ask(domain.ListWindows{})
	if !ok {
		return nil, false
	}
	for _, w := range windows.Windows {
		if what := cmp.Or(w.Agent.Kind, programs[w.Pane]); what != "" {
			running = append(running, fmt.Sprintf("%s  %s", w.Target(), what))
		}
	}
	sessions, ok := ask(domain.ListSessions{})
	if !ok {
		return nil, false
	}
	for _, s := range sessions.Sessions {
		if s.Clients > 0 {
			running = append(running, fmt.Sprintf("%s  open in a terminal", s.Name))
		}
	}
	return running, true
}
