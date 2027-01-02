package terminal

import (
	"cmp"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"

	"github.com/thomassbooth/floe/internal/adapter/process"
	"github.com/thomassbooth/floe/internal/agentscreen"
	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/observed"
)

// watchInterval is how often panes are polled for a new foreground program,
// which the terminal gives no notice of, and for agents' states.
const watchInterval = 500 * time.Millisecond

// watcher looks at every pane now and then for its title and for what an agent
// in it is doing. It makes system calls, so it does so without holding a lock.
type watcher struct {
	// using is the host's.
	using *sync.RWMutex
	panes func() map[domain.PaneID]*pane
	// publish drops the notices of panes that have ended.
	publish func([]domain.PaneNotice)
	// looks is touched only by the watcher's goroutine.
	looks map[domain.PaneID]*paneLook
	// named is what the user says of programs, or nil before anything is read.
	named atomic.Pointer[agentscreen.Naming]
	// poke wakes the watcher early, when there is something new to see that it
	// need not wait for: a title, a report of how to resume, other names for
	// agents, or a directory that was looked up.
	poke chan struct{}
	stop chan struct{}
	once sync.Once
}

func newWatcher(using *sync.RWMutex, panes func() map[domain.PaneID]*pane, publish func([]domain.PaneNotice)) *watcher {
	return &watcher{
		using:   using,
		panes:   panes,
		publish: publish,
		looks:   make(map[domain.PaneID]*paneLook),
		poke:    make(chan struct{}, 1),
		stop:    make(chan struct{}),
	}
}

// sighting is what the watcher reports of a pane's agent in a NoticeAgent.
type sighting struct {
	kind     string
	state    domain.AgentState
	sure     bool
	branch   string
	dir      string
	path     string
	atPrompt bool
	// guest is set if the agent runs in a sandbox that was started by hand in the pane.
	guest bool
	// conversation is the one the agent's window shows, if it says.
	conversation string
	process      observed.Process
	// dialog is the same pointer for as long as the dialog looks the same, so
	// sightings compare with ==.
	dialog *domain.Dialog
}

type proc struct {
	name string
	kind string
}

// paneLook is what the watcher remembers of a pane between looks, so it
// asks the system and rereads the screen only when something changed.
type paneLook struct {
	// wrapped says whether the process wrappedFor runs in a sandbox that was started by hand.
	wrapped    bool
	wrappedFor int
	// wake has the watcher look again.
	wake func()
	// named is what the kinds in procs were worked out with.
	named *agentscreen.Naming
	// procs is keyed by pid. A process is looked up again when its name
	// changes, as it does on exec.
	procs map[int]proc
	// kind, seq and title are what state was last worked out from. It is
	// AgentNone if the screen did not say.
	kind  string
	seq   uint64
	title string
	state domain.AgentState
	sure  bool
	// dialog is what the screen asks, as of seq too.
	dialog *domain.Dialog
	// agent's procDir is refreshed only every agentDirInterval, by findDir. That
	// can take a program to run on macOS, which may hang, so it never holds up
	// the watcher: finding gets the answer.
	agent   int
	process observed.Process
	procDir string
	dirAt   time.Time
	findDir func(pid int) (string, bool)
	finding chan string
	// dir is where the agent works: where it says, or else procDir.
	dir string
	// headDir is the dir head (the git HEAD file) was found for.
	headDir string
	head    string
	// held is the HEAD file for a pane in a sandbox, asked for heldDir at heldAt, and
	// holding gets the answer.
	held    string
	holding chan heldFor
	heldDir string
	heldAt  time.Time
	// shown and sent are the title and sighting last told.
	shown string
	sent  sighting
	// left is as in PaneNotice, for the title of the last look, and toldLeft for shown.
	left, toldLeft bool
	// unsent is set until whoever adopted a pane has been told what is in it, be that
	// nothing: they go by what they were told by others. adopted is when it was first looked at.
	unsent  bool
	adopted time.Time
	// panicked is set once a look at the pane has, so only the first is logged.
	panicked bool
}

// newPaneLook starts from the pane's name, the title it opens with. Whoever adopted a
// pane has not been told any.
func newPaneLook(p *pane, wake func()) *paneLook {
	l := &paneLook{wake: wake, procs: make(map[int]proc), shown: p.name, findDir: workingDir}
	if p.adopted {
		l.shown, l.unsent, l.adopted = "", true, time.Now()
	}
	return l
}

// tells reports whether a sighting is news. Of an adopted pane it is not told at first
// while the agent's directory is looked up, as what is taken for it until then may be wrong.
func (l *paneLook) tells(s sighting) bool {
	if l.unsent && l.finding != nil && time.Since(l.adopted) < agentDirInterval {
		return false
	}
	return l.unsent || l.sent != s
}

// agentDirInterval is how often an agent's directory is looked up. The
// branch is still read from git on every look, so a checkout shows at once.
const agentDirInterval = 10 * time.Second

func (w *watcher) close() {
	w.once.Do(func() { close(w.stop) })
}

// wake never blocks, as it is called with a pane's lock held.
func (w *watcher) wake() {
	select {
	case w.poke <- struct{}{}:
	default:
	}
}

func (w *watcher) run() {
	tick := time.NewTicker(watchInterval)
	defer tick.Stop()
	for {
		select {
		case <-w.stop:
			return
		case <-tick.C:
		case <-w.poke:
		}
		w.refresh()
	}
}

func (w *watcher) refresh() {
	w.using.RLock()
	defer w.using.RUnlock()
	panes, named := w.panes(), w.named.Load()
	var notices []domain.PaneNotice
	for id, p := range panes {
		l, ok := w.looks[id]
		if !ok {
			l = newPaneLook(p, w.wake)
			w.looks[id] = l
		}
		if l.named != named {
			l.named = named
			clear(l.procs)
		}
		title, s, ok := l.tryLook(p)
		if ok && l.tells(s) {
			l.sent, l.unsent = s, false
			notices = append(notices, domain.PaneNotice{
				Pane:     id,
				Kind:     domain.NoticeAgent,
				Text:     s.kind,
				Agent:    s.state,
				Sure:     s.sure,
				Branch:   s.branch,
				Dir:      s.dir,
				Path:     s.path,
				AtPrompt: s.atPrompt,
				Guest:    s.guest,
				Dialog:   s.dialog,

				Conversation: s.conversation,
				Process:      s.process,
			})
		}
		// After who is there, as it is theirs.
		if l.shown != title || l.toldLeft != l.left {
			l.shown, l.toldLeft = title, l.left
			notices = append(notices, domain.PaneNotice{Pane: id, Kind: domain.NoticeTitle, Text: title, Left: l.left})
		}
	}
	for id := range w.looks {
		if _, ok := panes[id]; !ok {
			delete(w.looks, id)
		}
	}
	w.publish(notices)
}

// tryLook is look, but for a panic in it, as from a bug in a rule for some
// agent's screen. The pane and its program are sound then, so it only stays
// as it was last told, and the watcher goes on to the others.
func (l *paneLook) tryLook(p *pane) (title string, s sighting, ok bool) {
	defer func() {
		if v := recover(); v != nil {
			if !l.panicked {
				l.panicked = true
				logPanic("looking at "+p.name, v)
			}
			title, s, ok = l.shown, sighting{}, false
		}
	}()
	return l.look(p)
}

// look works out a pane's title and agent. The title is what an agent says it
// works on, else a foreground program other than the pane's own (by agent kind
// if it is one), else the title the program set, else the pane's name. ok is false when there is
// nothing to report, as before the process has started.
func (l *paneLook) look(p *pane) (title string, s sighting, ok bool) {
	now := p.snapshot()
	osc, own := now.oscTitle, now.own
	title, l.left = p.name, false
	if osc != "" {
		title = osc
	}
	if own == 0 {
		return p.name, sighting{}, false
	}

	pgid, fgKnown := foreground(now.pty)
	l.left = osc != "" && now.titledBy != pgid
	looked := make(map[int]proc, 2)
	var kind string
	agent := 0
	if fgKnown && pgid != own {
		fg, _ := l.program(pgid, looked)
		switch {
		case fg.kind != "":
			title, l.left = fg.kind, false
		case fg.name != "":
			title, l.left = fg.name, false
		}
		kind, agent = fg.kind, pgid
		if shell, ok := processName(own); ok && kind == "" && fg.name == shell {
			// The shell may be about to become a script, which its name would not
			// tell, so it is asked again next time.
			delete(looked, pgid)
		}
	}
	if !p.shell && kind == "" {
		// A program pane's own process is the agent.
		self, known := l.program(own, looked)
		kind, agent = self.kind, own
		if !known {
			kind = l.kindOf(agentscreen.Program{Args: p.args})
		}
	}
	l.procs = looked
	if fgKnown || !p.shell {
		p.sees(kind)
	}

	switch {
	case p.shell && !fgKnown:
		return title, sighting{}, false
	case p.shell && pgid == own:
		l.forgetAgent(p)
		p.works(0)
		return title, sighting{atPrompt: true}, true
	case kind == "":
		p.works(0)
		return title, sighting{}, true
	}
	title, l.left = kind, false
	agentTitle := ""
	if now.titledBy == agent {
		agentTitle = osc
		title = cmp.Or(agentscreen.Task(kind, osc), kind)
	}
	if kind != l.kind || now.seq != l.seq || osc != l.title {
		rows, read := p.screen()
		l.kind, l.seq, l.title = kind, read, osc
		sight := agentscreen.Look(kind, rows, osc)
		l.state, l.sure = sight.State, sight.Sure
		if !sight.Dialog.Equal(l.dialog) {
			l.dialog = sight.Dialog
		}
	}
	s = sighting{kind: kind, state: l.state, sure: l.sure, dialog: l.dialog}
	if agentscreen.AlwaysTells(kind) {
		p.works(0) // the rules always say something
	} else if works := p.works(agent); s.state == domain.AgentNone {
		// Asked each time, so that how it moved is known once no rule matches.
		s.state = domain.AgentQuiet
		if works {
			s.state = domain.AgentWorking
		}
	}
	if agent != l.wrappedFor {
		l.wrappedFor, l.wrapped = agent, p.wrapped(agent, now.pid)
	}
	s.guest = l.wrapped
	s.branch, s.dir = l.place(p, now, agent)
	if filepath.IsAbs(l.dir) {
		s.path = l.dir
	}
	// Not what an earlier program said, which may have been killed.
	var resume []string
	if len(now.resume.argv) > 0 && inGroup(now.resume.pid, agent) {
		resume = now.resume.argv
	}
	s.process, s.conversation = l.process, agentscreen.Conversation(kind, resume, agentTitle)
	return title, s, true
}

// place is the git branch checked out where the agent, process pid, works
// or, without one, the name of its directory.
func (l *paneLook) place(p *pane, seen paneSnapshot, pid int) (branch, dir string) {
	now := time.Now()
	if l.agent != 0 && pid != l.agent {
		l.forgetAgent(p)
	}
	if pid != l.agent || now.Sub(l.dirAt) >= agentDirInterval {
		if pid != l.agent {
			l.procDir, l.finding = "", nil
		}
		l.agent, l.dirAt = pid, now
		l.process, _ = process.Of(pid)
		l.lookUpDir(pid)
	}
	select {
	case l.procDir = <-l.finding:
		l.finding = nil
	default:
	}
	// Until it is found, the agent was most likely started in the shell's
	// directory.
	l.dir = cmp.Or(p.agentSays(), l.procDir, seen.oscDir, seen.startDir)
	if seen.boxed || l.wrapped {
		// What is in a sandbox can write a .git that leads to any repository of the
		// user's, so the branch is that of the repository held for the folder or none.
		if head := l.heldHead(p, now); head != "" {
			if branch, ok := branchIn(head, true); ok {
				return branch, ""
			}
		}
		return "", dirName(l.dir)
	}
	if l.dir != l.headDir || l.head == "" {
		l.head, _ = headFile(l.dir)
		l.headDir = l.dir
	}
	if l.head != "" {
		if branch, ok := branchIn(l.head, false); ok {
			return branch, ""
		}
	}
	return "", dirName(l.dir)
}

// heldHead is the HEAD file of the repository that is held for where an agent in a sandbox
// works, or "" while that is not known or there is none. Asking takes programs to run, so
// it never holds up the watcher, and is asked again only for another folder or after
// heldInterval.
func (l *paneLook) heldHead(p *pane, now time.Time) string {
	select {
	case found := <-l.holding:
		l.holding = nil
		if found.dir == l.heldDir {
			l.held = found.head
		}
	default:
	}
	if l.dir != l.heldDir {
		l.held = ""
	}
	if p.held == nil || l.dir == "" || l.holding != nil || l.dir == l.heldDir && (l.held != "" || now.Sub(l.heldAt) < heldInterval) {
		return l.held
	}
	found, dir, held, wake := make(chan heldFor, 1), l.dir, p.held, l.wake
	l.holding, l.heldDir, l.heldAt = found, dir, now
	go func() {
		head := ""
		defer func() {
			if v := recover(); v != nil {
				logPanic("asking which repository is held for a sandbox", v)
			}
			found <- heldFor{dir: dir, head: head}
			wake()
		}()
		head, _ = held(dir)
	}()
	return l.held
}

// heldFor is the answer to which HEAD file is held for a folder.
type heldFor struct{ dir, head string }

// heldInterval is how long the watcher leaves it at the answer that no repository is held
// for a folder.
const heldInterval = 30 * time.Second

// lookUpDir keeps the last answer if there is no new one, and never has two
// lookups run at once.
func (l *paneLook) lookUpDir(pid int) {
	if l.finding != nil {
		return
	}
	first := l.unsent
	found, last, find, wake := make(chan string, 1), l.procDir, l.findDir, l.wake
	l.finding = found
	go func() {
		dir := last
		defer func() {
			if v := recover(); v != nil {
				logPanic("finding the directory of an agent", v)
				dir = last
			}
			found <- dir
			if dir != last || first {
				wake()
			}
		}()
		if d, ok := find(pid); ok {
			dir = d
		}
	}()
}

// forgetAgent keeps the next agent from being placed where the last one was.
// An agent whose first report beat this look is only misplaced until its next.
func (l *paneLook) forgetAgent(p *pane) {
	if l.agent == 0 {
		return
	}
	l.agent, l.process, l.procDir, l.finding = 0, observed.Process{}, "", nil
	p.setAgentDir("")
}

// dirName is a directory's name for people: its last element, or "~" for
// the home directory.
func dirName(dir string) string {
	if dir == "" {
		return ""
	}
	// Compared as files, since the system resolves the symlinks in a
	// process's directory but not those in $HOME.
	if home, err := os.UserHomeDir(); err == nil {
		h, herr := os.Stat(home)
		d, derr := os.Stat(dir)
		if herr == nil && derr == nil && os.SameFile(h, d) {
			return "~"
		}
	}
	return filepath.Base(dir)
}

func (l *paneLook) kindOf(p agentscreen.Program) string {
	if l.named == nil {
		return agentscreen.Kind(p, agentscreen.Naming{})
	}
	return agentscreen.Kind(p, *l.named)
}

// program looks up a process, reusing last time's answer if its name is
// unchanged, and adds it to looked.
func (l *paneLook) program(pid int, looked map[int]proc) (pr proc, known bool) {
	name, ok := processName(pid)
	if !ok {
		return proc{}, false
	}
	if pr, ok := l.procs[pid]; ok && pr.name == name {
		looked[pid] = pr
		return pr, true
	}
	pr = proc{name: name}
	args, ok := processArgs(pid)
	if !ok {
		// Not remembered, so it is asked again next time.
		return pr, false
	}
	pr.kind = l.kindOf(args)
	looked[pid] = pr
	return pr, true
}
