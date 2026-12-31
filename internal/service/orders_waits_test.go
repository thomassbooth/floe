package service

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/thomassbooth/floe/internal/agent"
	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/observed"
)

// waitsWorld is an agent that scripts prompt, and that knows what each of its turns
// is about. It keeps what is typed during a turn, and takes that in or begins
// another turn with it.
type waitsWorld struct {
	p     *prompted
	asks  map[string]*waitsAsk
	queue []string
	// turn is what the running one is about, or "", and turns counts them.
	turn  string
	turns int
	// late is the turn, counted from 1, whose start is heard of only after so many more
	// steps. The end of one waits for no news, as agents run their hooks in turn.
	late, by, told int
	held           []observed.Observation
	due            int
	broken         []string
}

type waitsAsk struct {
	script *prompted
	over   bool
}

// The steps are: A and B prompt it, s starts a turn with the oldest prompt, t takes
// that into the running turn, and e ends the turn.
func (w *waitsWorld) can(do byte) bool {
	switch do {
	case 's':
		return w.turn == "" && len(w.queue) > 0
	case 't':
		return w.turn != "" && len(w.queue) > 0
	case 'e':
		return w.turn != ""
	}
	// TestFoundTwoWhoAskAtOnceAreToldOneAnswer has two that wait for a turn to begin.
	return w.asks[string(do)] == nil && len(w.queue) == 0
}

func (w *waitsWorld) do(do byte) {
	w.p.h.clock.advance(10 * time.Millisecond)
	switch do {
	case 's':
		w.turns++
		fallthrough
	case 't':
		w.turn, w.queue = w.turn+w.queue[0], w.queue[1:]
		w.says(observed.PromptTaken{})
	case 'e':
		w.says(observed.TurnEnded{How: agent.Completed, Said: "about " + w.turn})
		w.turn = ""
	default:
		s := &prompted{paneAgent: w.p.paneAgent, script: w.p.h.connect(), markers: 1000 * int(do)}
		s.prompt()
		w.asks[string(do)] = &waitsAsk{script: s}
		w.queue = append(w.queue, string(do))
	}
	if w.due--; w.due == 0 {
		w.hear()
	}
	w.look()
}

func (w *waitsWorld) says(what observed.Claim) {
	o := observed.Observation{Who: w.p.who, At: w.p.h.clock.Now(), Turn: strconv.Itoa(w.turns), What: what}
	w.held = append(w.held, o)
	_, begins := what.(observed.PromptTaken)
	if begins {
		w.told++
	}
	if begins && w.told == w.late {
		w.due = w.by + 1
	} else {
		late := w.held[:len(w.held)-1]
		w.held = []observed.Observation{o}
		w.hear()
		w.held = late
	}
}

func (w *waitsWorld) hear() {
	for _, o := range w.held {
		if r := result(w.p.h.t, w.p.c.c.Request(domain.ObserveAgent{Pane: w.p.pane, Observations: []observed.Observation{o}})); r.Err != nil {
			w.p.h.t.Fatal(r.Err)
		}
	}
	w.held = nil
}

func (w *waitsWorld) look() {
	for name, a := range w.asks {
		if a.over {
			continue
		}
		got := a.script.followed()
		if a.over = got.Over; !a.over {
			continue
		}
		if strings.Contains(w.turn+strings.Join(w.queue, ""), name) {
			w.broken = append(w.broken, "a wait ended before the turn with its prompt did")
		} else if !strings.Contains(got.Said, name) {
			w.broken = append(w.broken, fmt.Sprintf("whoever prompted was told the answer to another (none: %v)", got.Said == ""))
		}
	}
}

// rest has the agent do all that is left, and hear of all.
func (w *waitsWorld) rest() {
	for w.turn != "" || len(w.queue) > 0 {
		if w.turn != "" {
			w.do('e')
		} else {
			w.do('s')
		}
	}
	w.hear()
	w.p.h.clock.advance(time.Minute)
	w.look()
	for _, a := range w.asks {
		if !a.over {
			w.broken = append(w.broken, "a wait goes on though the agent rests")
		}
	}
}

// It plays every history of two scripts, and each again with the start of one turn heard
// of up to two steps late.
func TestEveryScriptHearsOfTheTurnWithItsPrompt(t *testing.T) {
	t.Parallel()
	runs, count, first := 0, map[string]int{}, map[string]string{}
	play := func(did string, late, by int) *waitsWorld {
		w := &waitsWorld{p: promptable(t), asks: map[string]*waitsAsk{}, late: late, by: by}
		for i := range did {
			w.do(did[i])
		}
		runs++
		return w
	}
	check := func(w *waitsWorld, did string) {
		w.rest()
		w.p.h.cancel()
		slices.Sort(w.broken)
		for _, b := range slices.Compact(w.broken) {
			if count[b]++; count[b] == 1 {
				first[b] = fmt.Sprintf("%s with the start of turn %d late by %d", did, w.late, w.by)
			}
		}
	}
	for level := []string{""}; len(level) > 0; {
		var next []string
		for _, did := range level {
			w := play(did, 0, 0)
			for _, do := range "ABste" {
				if w.can(byte(do)) {
					next = append(next, did+string(do))
				}
			}
			check(w, did)
			for late := 1; late <= w.told; late++ {
				for by := 1; by <= 2; by++ {
					check(play(did, late, by), did)
				}
			}
		}
		level = next
	}
	for what, n := range count {
		t.Errorf("%s in %d of %d orders, such as %s", what, n, runs, first[what])
	}
	t.Logf("%d orders", runs)
}
