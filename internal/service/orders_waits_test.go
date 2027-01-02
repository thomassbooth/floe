package service

import (
	"cmp"
	"fmt"
	"math/rand/v2"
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
// is about. It keeps what comes during a turn, and takes that in or begins
// another turn with it.
type waitsAgent struct {
	// texts is whether it tells what it was asked, and repeats whether it tells the last of
	// that again when a subagent wakes it.
	texts, repeats bool
}

var waitsAgents = map[string]waitsAgent{
	"tells texts":   {texts: true},
	"repeats texts": {texts: true, repeats: true},
	"tells none":    {},
}

type waitsWorld struct {
	p *prompted
	waitsAgent
	// lastText is what it told last that it was asked.
	lastText string
	asks     map[string]*waitsAsk
	queue    []waitsItem
	// about is whom the running turn is for, and turns counts them.
	about string
	// newest is whom what it took in last is for, which is all that it answers.
	newest  string
	running bool
	turns   int
	// children has whom each subagent that runs was started for.
	children map[string]string
	started  int
	typed    int
	// mostStarted and mostTyped are few in some orders, as there is always telling then.
	mostStarted, mostTyped int
	// answers has the last thing said for each script, and overtaken those that had a
	// turn answer something newer instead.
	answers   map[string]string
	overtaken map[string]bool
	// silent is set once a prompt joined a turn without a word.
	silent bool
	// late is the turn, counted from 1, whose start is heard of only after so many more
	// steps. The end of one waits for no news, as agents run their hooks in turn.
	late, by, told int
	held           []observed.Observation
	due            int
	broken         []string
}

// waitsItem is a prompt, or that a subagent ended if it has no text.
type waitsItem struct{ about, text string }

type waitsAsk struct {
	script *prompted
	over   bool
}

func newWaitsWorld(t *testing.T, kind waitsAgent) *waitsWorld {
	return &waitsWorld{p: promptable(t), waitsAgent: kind, asks: map[string]*waitsAsk{}, children: map[string]string{}, answers: map[string]string{}, overtaken: map[string]bool{}}
}

// The steps are: A, B and C prompt it, u is the user who does, s starts a turn with what
// has waited longest, t takes that into the running turn and j does so without a word, e
// ends the turn, c starts a subagent in the background and x ends the oldest.
func (w *waitsWorld) can(do byte) bool {
	switch do {
	case 's':
		return !w.running && len(w.queue) > 0
	case 'j':
		return w.texts && !w.repeats && w.can('t')
	case 't':
		return w.running && len(w.queue) > 0 && w.queue[0].text != ""
	case 'e':
		return w.running
	case 'c':
		return w.running && w.started < w.mostStarted
	case 'x':
		return len(w.children) > 0
	case 'u':
		return w.typed < w.mostTyped
	}
	return w.asks[string(do)] == nil
}

func (w *waitsWorld) do(do byte) {
	w.p.h.clock.advance(120 * time.Millisecond)
	switch do {
	case 's':
		w.turns++
		w.running, w.about = true, ""
		fallthrough
	case 't', 'j':
		next := w.queue[0]
		w.about, w.newest, w.queue = w.about+next.about, next.about, w.queue[1:]
		if do == 'j' {
			w.silent = true
		} else if text := next.text; w.texts && (text != "" || w.repeats && w.lastText != "") {
			w.lastText = cmp.Or(text, w.lastText)
			w.says(observed.PromptTaken{}, observed.Prompted{Text: w.lastText})
		} else {
			w.says(observed.PromptTaken{})
		}
	case 'e':
		said := fmt.Sprintf("turn %d", w.turns)
		for _, name := range w.about {
			w.answers[string(name)] = said
			if !strings.ContainsRune(w.newest, name) {
				w.answers[string(name)], w.overtaken[string(name)] = "none", true
			}
		}
		w.says(observed.TurnEnded{How: agent.Completed, Said: said})
		w.running = false
	case 'c':
		w.started++
		id := fmt.Sprint("k", w.started)
		w.children[id] = w.about
		w.p.says(observed.ChildDescribed{Child: id, Details: observed.Details{Background: true}})
		w.p.child(id).says(observed.Began{})
	case 'x':
		id := slices.Min(slices.Collect(func(yield func(string) bool) {
			for id := range w.children {
				if !yield(id) {
					return
				}
			}
		}))
		w.p.child(id).says(observed.Ended{Reason: agent.Finished})
		w.queue = append(w.queue, waitsItem{about: w.children[id]})
		delete(w.children, id)
	case 'u':
		w.typed++
		text := fmt.Sprint("mine ", w.typed)
		keys := domain.SendKeys{Keys: []domain.Key{{Text: text}, {Code: domain.KeyEnter}}}
		if r := result(w.p.h.t, w.p.c.c.Request(domain.Scripted{Pane: w.p.pane, Command: keys})); r.Err != nil {
			w.p.h.t.Fatal(r.Err)
		}
		w.queue = append(w.queue, waitsItem{about: "u", text: text})
	default:
		s := &prompted{paneAgent: w.p.paneAgent, script: w.p.h.connect(), markers: 1000 * int(do), text: "which " + string(do) + "?"}
		s.prompt()
		w.asks[string(do)] = &waitsAsk{script: s}
		w.queue = append(w.queue, waitsItem{about: string(do), text: s.text})
	}
	if w.due--; w.due == 0 {
		w.hear()
	}
	w.look()
}

// says has one hook tell of all that it knows.
func (w *waitsWorld) says(what ...observed.Claim) {
	var news []observed.Observation
	for _, c := range what {
		news = append(news, observed.Observation{Who: w.p.who, At: w.p.h.clock.Now(), Turn: strconv.Itoa(w.turns), What: c})
	}
	if _, begins := what[0].(observed.PromptTaken); begins {
		if w.told++; w.told == w.late {
			w.held, w.due = news, w.by+1
			return
		}
	}
	w.tell(news)
}

func (w *waitsWorld) tell(news []observed.Observation) {
	if len(news) == 0 {
		return
	}
	if r := result(w.p.h.t, w.p.c.c.Request(domain.ObserveAgent{Pane: w.p.pane, Observations: news})); r.Err != nil {
		w.p.h.t.Fatal(r.Err)
	}
}

func (w *waitsWorld) hear() {
	w.tell(w.held)
	w.held = nil
}

// busyWith reports whether something for a script is still to come.
func (w *waitsWorld) busyWith(name string) bool {
	is := func(about string) bool { return strings.Contains(about, name) }
	for _, about := range w.children {
		if is(about) {
			return true
		}
	}
	return w.running && is(w.about) || slices.ContainsFunc(w.queue, func(i waitsItem) bool { return is(i.about) })
}

// mayBeUnsure reports whether there may be no telling which turn is about what: subagents
// of several wake the agent at once, it does not say whether it woke or what it was asked,
// a prompt joins a turn without a word, or a turn is over before floe hears that it began.
func (w *waitsWorld) mayBeUnsure() bool {
	return w.silent || w.started > 1 || !w.texts && w.started+w.typed > 0 || w.repeats && w.started > 0 && w.typed > 0 || w.by > 1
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
		switch {
		case w.busyWith(name):
			w.broken = append(w.broken, "a wait ended before the work on its prompt did")
		case got.Unsure && got.Said.ForUser() != "":
			w.broken = append(w.broken, "an answer is unsure and given all the same")
		case got.Unsure && !w.overtaken[name] && !w.mayBeUnsure():
			w.broken = append(w.broken, "no answer is given though there is telling which it is")
		case !got.Unsure && got.Said.ForUser() != w.answers[name]:
			w.broken = append(w.broken, fmt.Sprintf("whoever prompted was told the answer to another (none: %v)", got.Said.ForUser() == ""))
		}
	}
}

// rest has the agent do all that is left, and hear of all.
func (w *waitsWorld) rest() {
	for w.running || len(w.queue) > 0 || len(w.children) > 0 {
		switch {
		case w.running:
			w.do('e')
		case len(w.queue) > 0:
			w.do('s')
		default:
			w.do('x')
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

// waitsOrders plays orders of steps, and gathers what goes wrong in them.
type waitsOrders struct {
	t     *testing.T
	runs  int
	count map[string]int
	first map[string]string
}

func (o *waitsOrders) play(did string, kind waitsAgent, late, by int) *waitsWorld {
	w := newWaitsWorld(o.t, kind)
	w.late, w.by = late, by
	for i := range did {
		w.do(did[i])
	}
	return w
}

func (o *waitsOrders) check(w *waitsWorld, did string) {
	o.runs++
	w.rest()
	w.p.h.cancel()
	slices.Sort(w.broken)
	for _, b := range slices.Compact(w.broken) {
		if o.count[b]++; o.count[b] == 1 {
			o.first[b] = fmt.Sprintf("%s with the start of turn %d late by %d", did, w.late, w.by)
		}
	}
}

func (o *waitsOrders) report() {
	for what, n := range o.count {
		o.t.Errorf("%s in %d of %d orders, such as %s", what, n, o.runs, o.first[what])
	}
	o.t.Logf("%d orders", o.runs)
}

func newWaitsOrders(t *testing.T) *waitsOrders {
	return &waitsOrders{t: t, count: map[string]int{}, first: map[string]string{}}
}

// It plays every history of two scripts, and each again with the start of one turn heard
// of up to two steps late.
func TestEveryScriptHearsOfTheTurnWithItsPrompt(t *testing.T) {
	t.Parallel()
	for name, kind := range waitsAgents {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			o := newWaitsOrders(t)
			for level := []string{""}; len(level) > 0; {
				var next []string
				for _, did := range level {
					w := o.play(did, kind, 0, 0)
					for _, do := range "ABste" {
						if w.can(byte(do)) {
							next = append(next, did+string(do))
						}
					}
					o.check(w, did)
					for late := 1; late <= w.told; late++ {
						for by := 1; by <= 2; by++ {
							o.check(o.play(did, kind, late, by), did)
						}
					}
				}
				level = next
			}
			o.report()
		})
	}
}

// Here the user types too, and subagents that were started for one or the other wake the
// agent. That makes too many orders to play them all.
func TestAScriptIsNeverToldAnAnswerToAnother(t *testing.T) {
	t.Parallel()
	for name, kind := range waitsAgents {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			o := newWaitsOrders(t)
			for seed := range uint64(waitsWalks) {
				rng := rand.New(rand.NewPCG(seed, 1))
				w, did := newWaitsWorld(t, kind), ""
				w.mostStarted, w.mostTyped = rng.IntN(4), rng.IntN(3)
				for range 14 {
					var can []byte
					for _, do := range []byte("ABCussteecxj") {
						if w.can(do) {
							can = append(can, do)
						}
					}
					if len(can) == 0 {
						break
					}
					do := can[rng.IntN(len(can))]
					did += string(do)
					w.do(do)
				}
				o.check(w, did)
			}
			o.report()
		})
	}
}

// waitsWalks is raised for a longer look, as after a change to promptLog.
const waitsWalks = 200
