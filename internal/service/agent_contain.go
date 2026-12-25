package service

import (
	"errors"
	"log"
	"runtime/debug"

	"github.com/thomassbooth/floe/internal/domain"
)

var errAgentsFailed = errors.New("floe failed to take that in: a bug, which its log has more of")

// agentWork does work that only follows what agents do or types to them, and
// reports whether it failed. A bug there must not end the actor, which would end the server
// and every program in every window for the sake of what a sidebar shows.
// What floe knows of the agents may be wrong afterwards, and it carries on
// from what it is next told. The layout and what is saved are not touched by
// such work, so they stay sound.
//
// The log gets the first failure, then every time their number doubles, as
// work that fails once is likely to fail at each event.
func (s *Service) agentWork(doing string, work func()) (failed bool) {
	defer func() {
		v := recover()
		if v == nil {
			return
		}
		failed = true
		s.agentFailures++
		if n := s.agentFailures; n&(n-1) == 0 {
			log.Printf("following the agents, %s, failed %d times now: %v\n%s", doing, n, v, debug.Stack())
		}
	}()
	work()
	return false
}

// agentRequest is agentWork for work that answers a request, now or later,
// with reply. Whoever asked is told if it fails first, and is answered once
// only, as what failed may have kept reply and call it yet.
func (s *Service) agentRequest(doing string, req request, work func(reply func(domain.Result))) {
	answered := false
	reply := func(r domain.Result) {
		if !answered {
			answered = true
			req.answer(r)
		}
	}
	if s.agentWork(doing, func() { work(reply) }) {
		reply(domain.Result{Err: errAgentsFailed})
	}
}
