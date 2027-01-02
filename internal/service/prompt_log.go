package service

import (
	"cmp"
	"maps"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/thomassbooth/floe/internal/agent"
	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/lifecycle"
)

// promptLog is what was typed into one agent and what turns it had of late, from
// which it follows which turn has which prompt. News can come late and in any order, so
// that is worked out anew each time and never patched.
type promptLog struct {
	// typed and turns are in the order that they happened.
	typed []*typedPrompt
	turns []*promptTurn
	// children are the subagents that began or ended of late.
	children map[agent.ID]*promptChild
	// tellsTexts is set if the agent tells what it was asked.
	tellsTexts bool
	// asked are the texts that the agent was asked, by the number of the news.
	asked map[int]*askedText
	// unheard are the subagents that ended and have not woken the agent.
	unheard []agent.ID
}

// comparedText is a text as it is compared, which is done over and over.
type comparedText struct {
	plain string
	// lined has each line that is not empty as plain text, with a line break before and after
	// it, or is empty if there are none.
	lined string
}

func compared(text string) comparedText {
	c := comparedText{plain: plainText(text)}
	if lines := textLines(text); len(lines) > 0 {
		c.lined = "\n" + strings.Join(lines, "\n") + "\n"
	}
	return c
}

// askedText also keeps what came of looking for prompts in it, as it is looked through again
// after each bit of news. One in a sandbox can have that be many long ones.
type askedText struct {
	comparedText
	found map[lookedFor]foundAt
}

type lookedFor struct {
	prompt *typedPrompt
	from   int
}

type foundAt struct {
	after int
	ok    bool
}

func (a *askedText) find(p *typedPrompt, from int) (after int, ok bool) {
	key := lookedFor{prompt: p, from: from}
	at, known := a.found[key]
	if !known {
		at.after, at.ok = p.within(a.comparedText, from)
		a.found[key] = at
	}
	return at.after, at.ok
}

type typedPrompt struct {
	at   time.Time
	text string
	comparedText
	// heard is the number of what floe last heard that the agent took in before.
	heard int
	// drafted is set if text that nobody had sent was there before it, and went along.
	drafted bool
	// byUser is set for what was typed in the window, of which the text is not known, nor
	// whether it was a prompt.
	byUser bool
	// byFloe is set for what floe typed on its own account.
	byFloe bool

	// taken is set once it is known that the agent took it in, and turn is where. That is
	// nil while the turn has yet to begin.
	taken bool
	turn  *promptTurn
	// by is the number of the news that says so.
	by int
	// since is from when on a subagent that starts can be for it.
	since time.Time
	// passed is set for what the agent must have taken in, as it has taken a later one, but
	// that it said nothing of.
	passed bool
	// unsure is set if it may as well have been another turn.
	unsure bool
}

type promptTurn struct {
	id agent.TurnID
	// began is zero for one that went on before the log did.
	began time.Time
	over  bool
	ended time.Time
	// heard is when floe heard of its end.
	heard time.Time
	// completed is set if it ended by itself, and failed if it did not get there.
	completed, failed bool
	failure           agent.Failure
	said              string

	// told is set if it began with something that a person or floe typed, and woken has
	// the subagents whose end it may have begun for otherwise.
	told  bool
	woken []agent.ID
	// repeats is set if it began with the text that the agent told last before, as some
	// tell it again when a subagent wakes them.
	repeats bool
	// vague is set if it did, or began with a text that nobody is known to have typed. A
	// subagent may have woken it all the same.
	vague bool
	// has are the prompts typed by floe that are in it.
	has []*typedPrompt
	// took is when it took in each thing that it was asked.
	took []time.Time
}

type promptChild struct {
	parent       agent.ID
	began, ended time.Time
	// waited is set for one that its parent waited for, so that its end wakes nobody.
	waited bool
}

const (
	// heldGrace is how long an agent has to start on a prompt that waited for the end
	// of a turn, with its hook, before that turn must have taken it in.
	heldGrace = 2 * time.Second
	// tellGrace is how far apart the news of a turn and of what it is about can be.
	tellGrace = 100 * time.Millisecond
	// cutPrompt is less than any harness's hook hands on of a prompt that it cuts.
	cutPrompt = 500
	// promptLogTurns bounds the turns kept for a prompt that the agent never takes.
	promptLogTurns = 256
)

// take has background say whether the subagent that h is about, if any, ran in the
// background.
func (l *promptLog) take(h lifecycle.Happening, background bool, now time.Time) {
	if h.Child != "" {
		l.takeChild(h, background)
		return
	}
	switch ev := h.Event.(type) {
	case agent.TurnStarted:
		t := l.turn(ev.Turn)
		t.began = h.At
		slices.SortStableFunc(l.turns, func(a, b *promptTurn) int { return a.began.Compare(b.began) })
		if len(l.turns) > promptLogTurns {
			l.turns = slices.Delete(l.turns, 0, 1)
		}
	case agent.TurnCompleted:
		t := l.ended(ev.Turn, h, now)
		t.completed, t.said = true, domain.CleanAnswer(h.Said)
	// What was said before a turn was cut short is no answer.
	case agent.TurnFailed:
		t := l.ended(ev.Turn, h, now)
		t.failed, t.failure = true, ev.Failure
	case agent.TurnInterrupted:
		l.ended(ev.Turn, h, now)
	case agent.TurnOver:
		l.ended(ev.Turn, h, now)
	}
}

func (l *promptLog) turn(id agent.TurnID) *promptTurn {
	for _, t := range l.turns {
		if t.id == id {
			return t
		}
	}
	t := &promptTurn{id: id}
	l.turns = append(l.turns, t)
	return t
}

func (l *promptLog) ended(id agent.TurnID, h lifecycle.Happening, now time.Time) *promptTurn {
	t := l.turn(id)
	if !t.over { // or this only tells more of how it ended
		t.over, t.ended, t.heard = true, h.At, now
	}
	return t
}

func (l *promptLog) takeChild(h lifecycle.Happening, background bool) {
	c := l.children[h.Agent]
	if c == nil {
		c = &promptChild{}
		l.children[h.Agent] = c
	}
	c.parent = h.Parent
	switch h.Event.(type) {
	case agent.AgentStarted, agent.ExecutionStarted:
		if !h.Moved {
			c.began, c.ended = h.At, time.Time{}
		}
	case agent.ExecutionExited:
		if !h.Moved {
			c.ended = h.At
			c.waited = !background && slices.ContainsFunc(l.turns, func(t *promptTurn) bool { return t.during(h.At) })
		}
	}
}

// match finds the turn of each prompt, by what the agent says that it took in. If it
// tells the texts, only those count: it can also begin a turn by itself, or with what
// the user typed. Any other agent is taken to have the prompts in order.
func (l *promptLog) match(taken []lifecycle.Taken, tellsTexts bool) {
	l.tellsTexts = tellsTexts
	for _, p := range l.typed {
		p.taken, p.turn, p.since, p.passed, p.unsure = false, nil, p.at, false, false
		if p.plain == "" && p.text != "" {
			p.comparedText = compared(p.text)
		}
	}
	for _, t := range l.turns {
		t.has, t.told, t.repeats, t.vague, t.took = nil, false, false, false, nil
	}
	before := l.asked
	l.asked = make(map[int]*askedText, len(taken))
	for _, k := range taken {
		text, known := before[k.Number]
		if !known {
			text = &askedText{comparedText: compared(k.Text), found: make(map[lookedFor]foundAt)}
		}
		l.asked[k.Number] = text
	}
	last := lifecycle.Taken{}
	var lastIn *promptTurn
	for _, k := range taken {
		if tellsTexts != (k.Text != "") {
			continue
		}
		if k.At.Before(l.typed[0].at) {
			last = k // only to know it if it is told again
			continue
		}
		in := l.turnAt(k)
		if tellsTexts {
			if in != nil && in == lastIn && k.Text == last.Text {
				continue // said again, as some do for each step of a turn
			}
			took := l.takeText(k, in)
			if in != nil && !k.At.After(in.began.Add(tellGrace)) {
				in.repeats = k.Text == last.Text
				in.told = took || !in.repeats
				in.vague = !took || in.repeats
			}
		} else {
			l.takeNext(k, in)
		}
		if in != nil {
			in.took = append(in.took, k.At)
		}
		last, lastIn = k, in
	}
	l.findWoken()
}

// findWoken finds the subagents whose end each turn may have begun for. That is one that
// ended before, only just or while the agent was busy, and has not woken it yet. Each
// wakes it once, in the order that they ended.
func (l *promptLog) findWoken() {
	var ended []agent.ID
	for id, c := range l.children {
		if !c.ended.IsZero() && !c.waited {
			ended = append(ended, id)
		}
	}
	slices.SortFunc(ended, func(a, b agent.ID) int {
		return cmp.Or(l.children[a].ended.Compare(l.children[b].ended), cmp.Compare(a, b))
	})
	free := time.Time{}
	for _, t := range l.turns {
		t.woken = nil
		for _, id := range ended {
			could := l.children[id].ended
			if could.After(t.began) {
				break
			}
			if free.After(could) {
				could = free
			}
			if !t.began.After(could.Add(wakeGrace)) {
				t.woken = append(t.woken, id)
			}
		}
		if !t.told && len(t.woken) > 0 {
			ended = slices.DeleteFunc(ended, func(id agent.ID) bool { return id == t.woken[0] })
		}
		free = t.ended
	}
	l.unheard = ended
}

// turnAt is the turn that went on when something was taken in, or else the next, as some
// agents tell what a turn is about before it begins. It is nil if that has not begun.
func (l *promptLog) turnAt(k lifecycle.Taken) *promptTurn {
	at := k.At
	for _, t := range slices.Backward(l.turns) {
		if !t.began.After(at) && (!t.over || at.Before(t.ended) || t.began.Equal(at)) {
			return t
		}
	}
	if k.Late {
		return nil
	}
	for _, t := range l.turns {
		if t.over && t.ended.Equal(at) || !t.began.Before(at) {
			return t
		}
	}
	return nil
}

func (p *typedPrompt) takenIn(t *promptTurn, k lifecycle.Taken) {
	p.taken, p.turn, p.by, p.since = true, t, k.Number, k.At
	if t == nil && k.Late {
		p.unsure = true // what that turn said is lost
	}
	if t != nil && !p.byUser {
		t.has = append(t.has, p)
	}
}

func (l *promptLog) waiting(k lifecycle.Taken) []*typedPrompt {
	var out []*typedPrompt
	for _, p := range l.typed {
		if !p.taken && !p.passed && !p.at.After(k.At) && k.Number > p.heard {
			out = append(out, p)
		}
	}
	return out
}

// takeText has a turn take the prompt with a text, or all that the agent put together
// in that text, or else something that the user typed. It reports whether there was any.
func (l *promptLog) takeText(k lifecycle.Taken, in *promptTurn) bool {
	waiting := l.waiting(k)
	asked := strings.TrimSuffix(l.asked[k.Number].plain, "…")
	took := slices.IndexFunc(waiting, func(p *typedPrompt) bool { return !p.byUser && sameText(asked, p.plain) })
	if took >= 0 {
		waiting[took].takenIn(in, k)
	} else {
		rest := 0
		for i, p := range waiting {
			if after, ok := l.asked[k.Number].find(p, rest); ok {
				took, rest = i, after
				p.takenIn(in, k)
			}
		}
	}
	if took < 0 {
		return takeUsers(waiting, k, in)
	}
	for _, p := range waiting[:took] {
		p.passed = p.passed || p.byUser
	}
	return true
}

// takeUsers is for a text that floe did not type. Of several that the user typed there is
// no telling which it is. The last is taken, so that one that joined a turn without a word
// is still missed.
func takeUsers(waiting []*typedPrompt, k lifecycle.Taken, in *promptTurn) bool {
	var last *typedPrompt
	for _, p := range waiting {
		if p.byUser {
			last = p
		} else if last != nil {
			break // as they are taken in order
		}
	}
	if last != nil {
		last.takenIn(in, k)
	}
	return last != nil
}

// takeNext has a turn take the oldest prompt. If the user typed as well, or a subagent
// just ended, there is no telling what the turn is about, nor what the next one is.
func (l *promptLog) takeNext(k lifecycle.Taken, in *promptTurn) {
	waiting := l.waiting(k)
	if len(waiting) == 0 {
		return
	}
	woken := false
	if in != nil && in.began.Equal(k.At) {
		l.findWoken()
		in.told, woken = true, len(in.woken) > 0
	}
	if woken || slices.ContainsFunc(waiting, func(p *typedPrompt) bool { return p.byUser || p.unsure }) {
		for _, p := range waiting {
			p.unsure = true
		}
	}
	if !woken { // or it may still wait
		waiting[0].takenIn(in, k)
	}
}

func plainText(text string) string {
	return strings.Join(strings.FieldsFunc(text, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }), " ")
}

func textLines(text string) []string {
	var out []string
	for line := range strings.Lines(strings.ReplaceAll(text, "\r", "\n")) {
		if line = plainText(line); line != "" {
			out = append(out, line)
		}
	}
	return out
}

// sameText reports whether what an agent was asked is what was typed, both as plain text. Hooks can hand it
// on without its line breaks and without its end.
func sameText(asked, typed string) bool {
	return asked == strings.TrimSuffix(typed, "…") || strings.HasPrefix(typed, asked) && utf8.RuneCountInString(asked) >= cutPrompt
}

// within looks for p as lines of its own from a place in an asked text on, and returns where
// those after it begin.
func (p *typedPrompt) within(asked comparedText, from int) (after int, ok bool) {
	if p.lined == "" {
		return 0, false
	}
	rest, own := asked.lined[from:], p.lined
	if p.drafted {
		own = own[1:] // the first can be the end of a line
	}
	if i := strings.Index(rest, own); i >= 0 {
		return from + i + len(own) - 1, true
	}
	one := strings.Count(rest, "\n") == 2
	return len(asked.lined), p.drafted && one && strings.HasSuffix(rest[:len(rest)-1], p.plain)
}

// promptOutcome is how far the work on a prompt is.
type promptOutcome struct {
	// started is set while a turn is known that has the prompt, or may.
	started bool
	// over is set once that turn and all it led to are. last is the last of these, or nil
	// if none is known, and said what the agent last said in them.
	over bool
	last *promptTurn
	said string
	// unsure is set if any of them may be about something else.
	unsure bool
	// later is set if the agent began on something else since.
	later bool
	// at is when to look again if nothing happens until then, or zero.
	at time.Time
}

// outcome goes by what match found.
func (l *promptLog) outcome(p *typedPrompt, now time.Time) promptOutcome {
	if p.taken && !p.unsure {
		if p.turn == nil {
			return promptOutcome{}
		}
		return l.follow(p, p.turn, now)
	}
	// It can have been taken in without a word, by a turn that went on since.
	may := slices.DeleteFunc(slices.Clone(l.turns), func(t *promptTurn) bool { return t.over && t.ended.Before(p.at) })
	if len(may) == 0 {
		return promptOutcome{}
	}
	lastEnd := time.Time{}
	for _, t := range may {
		if !t.over {
			return promptOutcome{started: true}
		}
		if t.heard.After(lastEnd) {
			lastEnd = t.heard
		}
	}
	// Texts that floe did not type leave the order open, so of several turns none is sure.
	several := l.tellsTexts && len(may) > 1
	may = slices.DeleteFunc(may, func(t *promptTurn) bool { return p.unsure || several || !l.mayHave(t, p) })
	grace := heldGrace
	if len(may) != 1 {
		// Its own may be late, and any answer until then is another's.
		grace = startGrace
	}
	switch at := lastEnd.Add(grace); {
	case now.Before(at):
		return promptOutcome{started: true, at: at}
	case len(may) != 1:
		return promptOutcome{started: true, over: true, unsure: true}
	}
	return l.follow(p, may[0], now)
}

// mayHave reports whether t can have taken in p, of which nothing was said. Prompts are
// taken in the order that they were typed.
func (l *promptLog) mayHave(t *promptTurn, p *typedPrompt) bool {
	if len(t.has) > 0 || !t.began.Before(p.at) && (t.told || t.repeats || len(t.woken) > 0) {
		return false // it is about something else
	}
	earlier := true
	for _, other := range l.typed {
		switch {
		case other == p:
			earlier = false
		case other.byUser || other.turn == nil:
		case earlier && t.began.Before(other.turn.began), !earlier && t.began.After(other.turn.began):
			return false
		}
	}
	return true
}

// follow goes from the turn that has a prompt through those that the agent began by
// itself for what came of it: when a subagent that it started for the prompt ended.
func (l *promptLog) follow(p *typedPrompt, first *promptTurn, now time.Time) promptOutcome {
	out := promptOutcome{started: true, last: first, said: first.said}
	// The last thing that an agent says in a turn answers what it was asked last.
	begun := !p.since.After(first.began.Add(tellGrace))
	out.unsure = first.tookAfter(p.since) || begun && first.vague && len(first.woken) > 0
	own := []*promptTurn{first}
	mineIs := func(id agent.ID) bool { return l.startedIn(id, own, p.since) }
	for _, t := range l.turns[slices.Index(l.turns, first)+1:] {
		last := own[len(own)-1]
		mine, others := 0, 0
		for _, id := range t.woken {
			if mineIs(id) {
				mine++
			} else {
				others++
			}
		}
		// Floe has an agent whose turn failed go on, before that failure shows.
		again := last.failed && t.told && len(t.has) > 0 && t.has[0].byFloe
		switch {
		case again:
		case t.told, mine == 0:
			if t.told && (!l.tellsTexts || t.vague) && mine > 0 {
				out.unsure = true // it may have begun for either
			}
			out.later = true
			continue
		case others > 0, !p.taken: // or it was started before the turn took p in
			out.unsure = true
		}
		if t.tookAfter(t.began.Add(tellGrace)) {
			out.unsure = true
		}
		own, out.later = append(own, t), false
		out.last = t
		if t.said != "" {
			out.said = t.said
		}
	}
	out.over = out.last.over
	free := l.turns[len(l.turns)-1]
	for id, c := range l.children {
		if !mineIs(id) {
			continue
		}
		if c.ended.IsZero() {
			out.over = false
			continue
		}
		if !slices.Contains(l.unheard, id) {
			continue
		}
		if !free.over {
			out.over = false
			continue
		}
		at := c.ended
		if free.ended.After(at) {
			at = free.ended
		}
		if at = at.Add(wakeGrace); now.Before(at) {
			out.over = false
			if out.at.IsZero() || at.Before(out.at) {
				out.at = at
			}
		}
	}
	if !out.unsure && l.mayHaveJoined(p, out.last) {
		if at := free.heard.Add(startGrace); !free.over {
			out.over = false
		} else if now.Before(at) {
			out.over, out.at = false, at
		} else {
			out.unsure = true
		}
	}
	if out.unsure {
		// What is left of it may be in any turn that is yet to come.
		out.said = ""
		if at := free.heard.Add(heldGrace); !free.over {
			out.over = false
		} else if now.Before(at) {
			out.over, out.at = false, at
		}
	}
	return out
}

// mayHaveJoined reports whether something typed after p, and before a turn ended, has not
// been heard of. It may have joined that turn without a word, or begin the next.
func (l *promptLog) mayHaveJoined(p *typedPrompt, t *promptTurn) bool {
	after := l.typed[slices.Index(l.typed, p)+1:]
	return t.over && slices.ContainsFunc(after, func(o *typedPrompt) bool { return !o.taken && !o.at.After(t.ended) })
}

func (t *promptTurn) tookAfter(from time.Time) bool {
	return slices.ContainsFunc(t.took, func(at time.Time) bool { return at.After(from) })
}

func (t *promptTurn) during(at time.Time) bool {
	return !at.Before(t.began) && (!t.over || !at.After(t.ended))
}

// startedIn reports whether a subagent, or the one that it is below, began in one of
// the turns, and from a time on.
func (l *promptLog) startedIn(id agent.ID, turns []*promptTurn, from time.Time) bool {
	c := l.children[id]
	for range len(l.children) {
		above := l.children[c.parent]
		if above == nil {
			break
		}
		c = above
	}
	return !c.began.IsZero() && !c.began.Before(from) && slices.ContainsFunc(turns, func(t *promptTurn) bool { return t.during(c.began) })
}

// tidy forgets what says nothing any more of the prompts that are followed, nor of any
// that is yet to be typed.
func (l *promptLog) tidy(followed func(*typedPrompt) bool, now time.Time) {
	if slices.ContainsFunc(l.typed, followed) {
		return
	}
	resting, free := true, time.Time{}
	if n := len(l.turns); n > 0 {
		resting, free = l.turns[n-1].over, l.turns[n-1].heard
	}
	heard := 0
	l.typed = slices.DeleteFunc(l.typed, func(p *typedPrompt) bool {
		over := p.taken && p.turn != nil && p.turn.over
		if over {
			heard = max(heard, p.by)
		}
		return over || resting && now.Sub(p.at) >= startGrace
	})
	for _, p := range l.typed {
		p.heard = max(p.heard, heard) // which was word of one that is forgotten
	}
	if len(l.typed) > 0 || !resting || now.Sub(free) <= wakeGrace {
		return
	}
	l.turns = nil
	maps.DeleteFunc(l.children, func(_ agent.ID, c *promptChild) bool {
		return !c.ended.IsZero() && now.Sub(c.ended) > wakeGrace
	})
}
