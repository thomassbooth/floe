package terminal

import (
	"cmp"
	"strings"
	"time"

	"github.com/thomassbooth/floe/internal/domain"
)

// sighting is what the watcher saw of a pane's agent, as it reports it in a
// NoticeAgent.
type sighting struct {
	kind     string
	state    domain.AgentState
	sure     bool
	branch   string
	atPrompt bool
}

// proc is a process the watcher has looked up.
type proc struct {
	name string
	// kind is the agent the process is, or "" for none.
	kind string
}

// paneLook is what the watcher remembers of a pane between looks, so that
// it asks the system about a process and reads the screen again only when
// something changed.
type paneLook struct {
	// procs are the processes looked up last time, by pid. A process is
	// looked up again when its name changes, as it does when it runs
	// another program.
	procs map[int]proc
	// kind, seq and title are what state was last worked out from: the
	// agent, the screen's change count and the title the program set.
	kind  string
	seq   uint64
	title string
	state domain.AgentState
	sure  bool
	// agent is the agent's process, and dir the directory it was last
	// found to be in, at dirAt. Finding it can take a program on macOS,
	// so it is looked up again only every agentDirInterval.
	agent int
	dir   string
	dirAt time.Time
	// headDir is the directory head, the git HEAD file, was found for, so
	// that it is searched for only when the directory changes.
	headDir string
	head    string
	// sent is what was last reported.
	sent sighting
}

// agentDirInterval is how often the directory an agent is in is looked
// up. Agents seldom change directory, while the branch is read from git
// on every look, so a checkout shows at once.
const agentDirInterval = 10 * time.Second

func (h *Host) pokeWatcher() {
	select {
	case h.poke <- struct{}{}:
	default:
	}
}

// watch keeps each pane's title and agent current, reporting changes.
func (h *Host) watch() {
	tick := time.NewTicker(watchInterval)
	defer tick.Stop()
	for {
		select {
		case <-h.stop:
			return
		case <-tick.C:
		case <-h.poke:
		}
		h.refresh()
	}
}

func (h *Host) refresh() {
	h.mu.Lock()
	panes := make(map[domain.PaneID]*pane, len(h.panes))
	for id, p := range h.panes {
		panes[id] = p
	}
	h.mu.Unlock()

	// Look at the panes without the host lock: it involves system calls.
	titles := make(map[domain.PaneID]string, len(panes))
	seen := make(map[domain.PaneID]sighting, len(panes))
	for id, p := range panes {
		l, ok := h.looks[id]
		if !ok {
			l = &paneLook{procs: make(map[int]proc)}
			h.looks[id] = l
		}
		title, s, ok := l.look(p)
		titles[id] = title
		if ok {
			seen[id] = s
		}
	}
	for id := range h.looks {
		if _, ok := panes[id]; !ok {
			delete(h.looks, id)
		}
	}

	h.mu.Lock()
	defer h.mu.Unlock()
	for id, t := range titles {
		if _, alive := h.panes[id]; alive && h.titles[id] != t {
			h.titles[id] = t
			h.notices.Push(domain.PaneNotice{Pane: id, Kind: domain.NoticeTitle, Text: t})
		}
	}
	for id, s := range seen {
		l := h.looks[id]
		if _, alive := h.panes[id]; alive && l.sent != s {
			l.sent = s
			h.notices.Push(domain.PaneNotice{
				Pane:     id,
				Kind:     domain.NoticeAgent,
				Text:     s.kind,
				Agent:    s.state,
				Sure:     s.sure,
				Branch:   s.branch,
				AtPrompt: s.atPrompt,
			})
		}
	}
}

// look works out a pane's title and what it shows of an agent. The title
// is the program in the foreground when it is not the pane's own process,
// named after the agent it is if it is one; else the title the program
// set; else the pane's name. ok is false when there is nothing to report
// about an agent, as before the pane's process has started.
func (l *paneLook) look(p *pane) (title string, s sighting, ok bool) {
	p.mu.Lock()
	osc, cmd, f, seq := p.oscTitle, p.cmd, p.pty, p.seq
	p.mu.Unlock()
	title = p.name
	if osc != "" {
		title = osc
	}
	if cmd == nil {
		return p.name, sighting{}, false
	}

	own := cmd.Process.Pid
	pgid, fgKnown := foreground(f)
	looked := make(map[int]proc, 2)
	var kind string
	agent := 0
	if fgKnown && pgid != own {
		fg, _ := l.process(pgid, looked)
		switch {
		case fg.kind != "":
			title = fg.kind
		case fg.name != "":
			title = fg.name
		}
		kind, agent = fg.kind, pgid
	}
	if !p.shell && kind == "" {
		// A program pane's own process is the agent, when the
		// foreground is not another.
		self, known := l.process(own, looked)
		kind, agent = self.kind, own
		if !known {
			kind = agentKind(procArgs{args: p.args})
		}
	}
	l.procs = looked

	switch {
	case p.shell && !fgKnown:
		return title, sighting{}, false
	case p.shell && pgid == own:
		return title, sighting{atPrompt: true}, true
	case kind == "":
		return title, sighting{}, true
	}
	if kind != l.kind || seq != l.seq || osc != l.title {
		rows, read := p.screen()
		l.kind, l.seq, l.title = kind, read, osc
		l.state, l.sure = agentState(kind, rows, osc)
	}
	return title, sighting{kind: kind, state: l.state, sure: l.sure, branch: l.branch(p, agent)}, true
}

// branch says which git branch the agent, process pid, is working on:
// the one checked out where it runs. It is "" outside a repository.
func (l *paneLook) branch(p *pane, pid int) string {
	now := time.Now()
	if pid != l.agent || now.Sub(l.dirAt) >= agentDirInterval {
		dir, ok := workingDir(pid)
		if !ok {
			// The shell's directory is the next best guess: the agent
			// was most likely started there.
			p.mu.Lock()
			dir = cmp.Or(p.oscDir, p.startDir)
			p.mu.Unlock()
		}
		l.agent, l.dir, l.dirAt = pid, dir, now
	}
	if l.dir != l.headDir || l.head == "" {
		l.head, _ = headFile(l.dir)
		l.headDir = l.dir
	}
	if l.head == "" {
		return ""
	}
	branch, _ := branchIn(l.head)
	return branch
}

// process looks up a process, from what was looked up last time if its
// name is the same, and adds it to looked. known is false when the system
// would not say.
func (l *paneLook) process(pid int, looked map[int]proc) (pr proc, known bool) {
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
	pr.kind = agentKind(args)
	looked[pid] = pr
	return pr, true
}

// screen returns the rows of the live screen as text, without history, and
// the change count they are as of.
func (p *pane) screen() ([]string, uint64) {
	p.mu.Lock()
	defer p.mu.Unlock()
	w, h := p.emu.Width(), p.emu.Height()
	rows := make([]string, h)
	var b strings.Builder
	for y := range h {
		b.Reset()
		for x := range w {
			c := p.emu.CellAt(x, y)
			switch {
			case c == nil || c.Content == "" && c.Width > 0:
				b.WriteByte(' ')
			case c.Width > 0:
				b.WriteString(c.Content)
			}
		}
		rows[y] = b.String()
	}
	return rows, p.seq
}
