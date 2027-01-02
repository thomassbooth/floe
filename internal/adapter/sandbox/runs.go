package sandbox

import (
	"cmp"
	"crypto/rand"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/thomassbooth/floe/internal/domain"
)

// Options connect the sandboxes to the rest of floe.
type Options struct {
	// Program returns the path of fsb that the user named, or "" for the one on PATH.
	Program func() string
	// Self is floe's own binary: a file, with all links followed. A sandbox is let read that
	// one file, and never a folder, which could have a socket of floe's in it.
	Self string
	// Shell is what a window without a program runs.
	Shell string
	// Fit, when set, changes the command of a program to what it needs in a sandbox. It runs
	// outside of one, on what someone inside may have asked for, so it starts nothing.
	Fit func(command []string) []string
	// Home is the user's home folder, where fsb keeps its own files.
	Home string
	// Gate returns the path of the gate of a pane, with links followed, and makes it if there
	// is none, which it says. Drop ends one that Gate made for a run, once that run has no window left.
	Gate func(domain.PaneID) (path string, made bool, err error)
	Drop func(domain.PaneID)
	// Dir returns the folder that the first process of a pane is in, as the system has it.
	Dir func(domain.PaneID) (string, bool)
	// Told hears in which run a pane's program is about to start, before it does: the
	// sandbox that the run is part of, the pane whose gate it has, and its name.
	Told func(pane, sandbox, gate domain.PaneID, run string)
	// GateEnv and BinEnv are the variables that tell a program in a window where the gate is
	// and where floe is. Pass has the others that floe sets for each window.
	GateEnv, BinEnv string
	Pass            []string
	// Unset are variables of floe's that nothing in a sandbox is to have.
	Unset []string
}

// Runs starts programs in sandboxes and knows the runs that are up. A run is one sandbox of
// fsb's, in which it can start more commands, and it has one gate: that of the window that
// began it, as the sockets that a sandbox can reach are fixed when it starts. The runs that
// floe has up for one project, which for a repository are one for each of its worktrees,
// share that project's home and so can reach each other. They are one sandbox to floe.
type Runs struct {
	opts Options

	mu sync.Mutex
	// runs are those with a window, by their group, and homes those that floe began, by the
	// key of their project: a folder of a project whose run is up joins it.
	runs  map[domain.PaneID]*run
	homes map[string]domain.PaneID
	panes map[domain.PaneID]domain.PaneID
	// last is the fsb that was looked at last.
	last found
	// looking is set while Ready has someone look again.
	looking bool
}

// run is one that floe named.
type run struct {
	// group is the pane whose gate the run has, by which it is kept. sandbox is the group of
	// the first run of those that it is one sandbox with, which is what floe tells its
	// windows apart by.
	group, sandbox domain.PaneID
	name           string
	// home and root are of its project, as fsb has them.
	home, root string
	gate       string
	// owns is set if the gate was made for the run, and not for a window that is in none.
	owns bool
	// left is set once the window whose gate the run has without owning it is over. The
	// gate then lasts as long as the run, which has no other way to floe.
	left  bool
	panes map[domain.PaneID]bool
	// first is the pane whose fsb begins the run, which the others wait for. up is set once
	// it was seen to be there, and dead if first ended before that.
	first    domain.PaneID
	up, dead bool
}

// key tells the projects of runs apart. The worktrees of one repository have one home with
// fsb and a root each, and a run is of one root: fsb lets nothing join it from another.
func (p project) key() string { return p.home + "\x00" + p.root }

func (in *run) key() string { return project{home: in.home, root: in.root}.key() }

// Start is how to start a pane's program in a sandbox.
type Start struct {
	// Args is fsb and its arguments, Env what it starts with and Dir the folder it starts in.
	Args, Env []string
	Dir       string
	// Root is the folder of the run's project.
	Root string
}

// New returns what starts sandboxes, with no run up.
func New(opts Options) *Runs {
	r := &Runs{opts: opts, runs: make(map[domain.PaneID]*run), homes: make(map[string]domain.PaneID), panes: make(map[domain.PaneID]domain.PaneID)}
	if opts.Program == nil {
		r.opts.Program = func() string { return "" }
	}
	// So that the first window that is asked for is refused already, if there is no fsb.
	_ = r.Ready()
	return r
}

// upLimit is how long a window waits for the run that it joins to be up. The window that
// begins a run starts at the same moment as those that join it when a layout is restored.
const upLimit = 20 * time.Second

// errOutside is all that whoever asks from inside a sandbox is told of a folder that is not
// in its project: the same whether it is there or not, and whatever it leads to.
var errOutside = errors.New("that folder is not in the project that this sandbox works in")

// Ready implements service.Sandbox. It never waits: it says what was found last, and has
// someone look again. Start looks for itself, so a window that is let through here still does
// not start without an fsb that will do.
func (r *Runs) Ready() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.looking {
		r.looking = true
		go func() {
			_, _ = r.find()
			r.mu.Lock()
			r.looking = false
			r.mu.Unlock()
		}()
	}
	return r.last.err
}

// find returns the fsb to run, or why there is none that will do. It asks fsb again only if
// the file is another than when it last asked.
func (r *Runs) find() (string, error) {
	path, err := locate(r.opts.Program())
	if err != nil {
		r.mu.Lock()
		r.last = found{err: err}
		r.mu.Unlock()
		return "", err
	}
	info, err := os.Stat(path)
	if err != nil {
		return "", ErrMissing
	}
	r.mu.Lock()
	last := r.last
	r.mu.Unlock()
	if last.path != path || last.size != info.Size() || !last.mod.Equal(info.ModTime()) {
		last = found{path: path, size: info.Size(), mod: info.ModTime(), err: check(path)}
		r.mu.Lock()
		r.last = last
		r.mu.Unlock()
	}
	return path, last.err
}

// Inside implements service.Sandbox.
func (r *Runs) Inside(key domain.PaneID, dir string, prog domain.Program) (domain.Program, error) {
	fsb, err := r.find()
	if err != nil {
		return domain.Program{}, err
	}
	if prog.Own {
		if _, _, err := r.beside(fsb, key, dir, nil); err != nil {
			return domain.Program{}, err
		}
	} else if _, err := r.within(fsb, key, dir, nil); err != nil {
		return domain.Program{}, err
	}
	prog.Sandbox, prog.Join = true, key
	return prog, nil
}

// beside returns the run that a key stands for and the project of dir, if that is a folder
// of the same project as the run's but need not be its root: a worktree of its repository.
// Only floe's own runs have such folders beside them.
func (r *Runs) beside(fsb string, key domain.PaneID, dir string, env []string) (*run, project, error) {
	asked, err := projectOf(fsb, dir, env)
	if err != nil {
		return nil, project{}, errOutside
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	known := r.runs[key]
	switch {
	case known == nil || known.dead:
		return nil, project{}, errNotUp
	case !known.owns || known.home == "" || asked.home != known.home:
		return nil, project{}, errOutside
	}
	return known, asked, nil
}

// within returns the project of the run that a group stands for, if dir is a folder of it.
// A group without a run is a window in which a sandbox was started by hand, and its project
// is that of the folder that its own shell is in.
func (r *Runs) within(fsb string, group domain.PaneID, dir string, env []string) (project, error) {
	asked, err := projectOf(fsb, dir, env)
	if err != nil {
		return project{}, errOutside
	}
	r.mu.Lock()
	known, ok := r.runs[group]
	var in project
	if ok {
		in = project{home: known.home, root: known.root}
	}
	r.mu.Unlock()
	if !ok {
		where, found := r.opts.Dir(group)
		if !found {
			return project{}, errOutside
		}
		if in, err = projectOf(fsb, where, env); err != nil {
			return project{}, errOutside
		}
	}
	if asked != in {
		return project{}, errOutside
	}
	return in, nil
}

// Start returns how to start the program of a pane in a sandbox, for a folder and the
// environment that the pane would have had outside. It joins the run that prog names, or
// else the one that floe has up for the folder's project, or begins one. Over has to be
// called once the pane is over, also if this fails.
func (r *Runs) Start(pane domain.PaneID, dir string, prog domain.Program, env []string) (Start, error) {
	if !prog.Sandbox {
		return Start{}, errors.New("the program was not to be in a sandbox")
	}
	fsb, err := r.find()
	if err != nil {
		return Start{}, err
	}
	if r.opts.Self == "" {
		return Start{}, errors.New("floe cannot find its own binary, which a sandbox has to be let read")
	}
	env = withoutEnv(env, append([]string{OptionsEnv}, r.opts.Unset...)...)

	var in *run
	start := Start{Dir: dir}
	if prog.Join != 0 && prog.Own {
		known, of, err := r.beside(fsb, prog.Join, dir, env)
		if err != nil {
			return Start{}, err
		}
		if in, err = r.enterBeside(pane, known, of); err != nil {
			return Start{}, err
		}
		if r.begins(in, pane) {
			start.Dir = of.root
		}
	} else if prog.Join != 0 {
		of, err := r.within(fsb, prog.Join, dir, env)
		if err != nil {
			return Start{}, err
		}
		in, err = r.enter(pane, prog.Join, of, false)
		if err != nil {
			return Start{}, err
		}
		if r.begins(in, pane) {
			// The folder was named by someone in a sandbox, who could swap it for a link
			// before fsb starts. The root is not theirs to change, so the run begins there.
			// A run that is up refuses by itself a command from a folder that is not its own.
			start.Dir = of.root
		}
	} else {
		of, err := projectOf(fsb, dir, env)
		if err != nil {
			return Start{}, fmt.Errorf("%s cannot start a sandbox in %s: %w", Name, dir, err)
		}
		if in, err = r.enter(pane, 0, of, true); err != nil {
			return Start{}, err
		}
	}
	r.opts.Told(pane, in.sandbox, in.group, in.name)

	command := prog.Args
	if len(command) == 0 {
		command = []string{r.opts.Shell, "-l"}
	} else if r.opts.Fit != nil {
		command = r.opts.Fit(command)
	}
	begins := r.begins(in, pane)
	r.mu.Lock()
	start.Root = in.root
	r.mu.Unlock()
	if start.Dir != dir {
		command = append([]string{"/bin/sh", "-c", `cd -- "$1" && shift && exec "$@"`, "sh", dir}, command...)
	} else if begins && prog.Join != 0 && len(prog.Args) > 0 {
		command = notNamed(command, env, start.Root)
	}
	start.Args = []string{fsb, "--own-terminal"}
	if begins {
		start.Args = append(start.Args, "--name", in.name, "--socket", in.gate)
		for _, name := range r.passed() {
			start.Args = append(start.Args, "--env", name)
		}
		start.Args = append(start.Args, "--read", r.opts.Self)
	} else {
		if err := r.awaitUp(in); err != nil {
			return Start{}, err
		}
		start.Args = append(start.Args, "--join", in.name)
	}
	start.Args = append(append(start.Args, "--"), command...)
	start.Env = append(env, r.opts.GateEnv+"="+in.gate, r.opts.BinEnv+"="+r.opts.Self)
	return start, nil
}

// passed are the variables that a run lets in.
func (r *Runs) passed() []string {
	return append([]string{r.opts.GateEnv, r.opts.BinEnv}, r.opts.Pass...)
}

// notNamed returns the command of a program that someone in a sandbox named, for an fsb that
// begins a run with it. fsb lets the run read the program that it is given and the folder
// that is in, so it is given one only by the place that floe found its name at on the PATH,
// outside the project. All else a shell starts inside, where it runs if the sandbox can read it.
func notNamed(command, env []string, root string) []string {
	if name := command[0]; !strings.ContainsRune(name, filepath.Separator) {
		if path, ok := onPath(name, env); ok && apart(path, root) {
			return append([]string{path}, command[1:]...)
		}
	}
	return append([]string{"/bin/sh", "-c", `exec "$@"`, "sh"}, command...)
}

// apart reports whether a path leads to a file without going through root, also by a link,
// so that nobody who can write in root decides where it leads.
func apart(path, root string) bool {
	for range 40 {
		dir, err := filepath.EvalSymlinks(filepath.Dir(path))
		if err != nil {
			return false
		}
		path = filepath.Join(dir, filepath.Base(path))
		info, err := os.Lstat(path)
		if err != nil || inFolder(root, path) {
			return false
		}
		if info.Mode()&os.ModeSymlink == 0 {
			return true
		}
		to, err := os.Readlink(path)
		if err != nil {
			return false
		}
		if !filepath.IsAbs(to) {
			to = filepath.Join(dir, to)
		}
		path = to
	}
	return false
}

// onPath finds a program by its name in the folders of an environment's PATH that are
// named in full.
func onPath(name string, env []string) (string, bool) {
	path := ""
	for _, kv := range env {
		if v, ok := strings.CutPrefix(kv, "PATH="); ok {
			path = v
		}
	}
	for _, dir := range filepath.SplitList(path) {
		if !filepath.IsAbs(dir) {
			continue
		}
		at := filepath.Join(dir, name)
		if info, err := os.Stat(at); err == nil && info.Mode().IsRegular() && info.Mode()&0o111 != 0 {
			return at, true
		}
	}
	return "", false
}

// enter puts a pane in the run of a group, or with 0 in the one that floe has up for the
// project, and begins that if there is none.
func (r *Runs) enter(pane, group domain.PaneID, of project, mayBegin bool) (*run, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if group == 0 {
		group = r.homes[of.key()]
		if known := r.runs[group]; known == nil || known.dead {
			group = 0
		}
	}
	in := r.runs[group]
	if in != nil && in.dead {
		return nil, errNotUp
	}
	if in == nil {
		var err error
		in = &run{group: group, sandbox: group, name: newName(), home: of.home, root: of.root, first: pane, panes: make(map[domain.PaneID]bool)}
		if group == 0 {
			if !mayBegin {
				return nil, errOutside
			}
			in.group, in.owns = pane, true
			in.sandbox = r.sandboxOf(of.home, pane)
		}
		// Its gate is that of the window that stands for it, which for one that a sandbox
		// started by hand opens is there already.
		made := false
		if in.gate, made, err = r.opts.Gate(in.group); err != nil {
			return nil, fmt.Errorf("floe cannot be reached from the sandbox: %w", err)
		}
		if in.gate == "" {
			return nil, errors.New("floe cannot be reached from the sandbox: it has no folder for gates")
		}
		// That window can have closed since it was asked for this one. Nothing else would end
		// a gate that was made for it then.
		in.left = made && !in.owns
		r.runs[in.group] = in
		if in.owns {
			r.homes[in.key()] = in.group
		}
	}
	in.panes[pane] = true
	r.panes[pane] = in.group
	return in, nil
}

// sandboxOf is the sandbox that floe's own runs for a project's home are part of, or else
// is none yet.
func (r *Runs) sandboxOf(home string, none domain.PaneID) domain.PaneID {
	found := domain.PaneID(0)
	for _, in := range r.runs {
		if in.owns && !in.dead && in.home == home && (found == 0 || in.sandbox < found) {
			found = in.sandbox
		}
	}
	if found == 0 {
		return none
	}
	return found
}

// enterBeside puts a pane in a run of its own for a folder that floe made beside a run, in
// the same sandbox, or in the run that this sandbox already has for that folder.
func (r *Runs) enterBeside(pane domain.PaneID, known *run, of project) (*run, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	var in *run
	for _, other := range r.runs {
		if other.sandbox == known.sandbox && !other.dead && other.owns && other.key() == of.key() && (in == nil || other.group < in.group) {
			in = other
		}
	}
	if in == nil {
		gate, _, err := r.opts.Gate(pane)
		if err != nil || gate == "" {
			return nil, errors.New("floe cannot be reached from the sandbox: it has no gate for it")
		}
		in = &run{group: pane, sandbox: known.sandbox, name: newName(), home: of.home, root: of.root, gate: gate, owns: true, first: pane, panes: make(map[domain.PaneID]bool)}
		r.runs[pane] = in
		if _, taken := r.homes[in.key()]; !taken {
			r.homes[in.key()] = pane
		}
	}
	in.panes[pane] = true
	r.panes[pane] = in.group
	return in, nil
}

// begins reports whether a pane's fsb is the one that begins the run.
func (r *Runs) begins(in *run, pane domain.PaneID) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return in.first == pane
}

var errNotUp = errors.New("the sandbox that this window was to join is not up: open the window again")

// awaitUp waits until others can join a run, which is once fsb listens for them.
func (r *Runs) awaitUp(in *run) error {
	socket := filepath.Join(r.opts.Home, ".fsb", "runs", in.name, "socket")
	for deadline := time.Now().Add(upLimit); ; {
		_, err := os.Stat(socket)
		r.mu.Lock()
		if err == nil {
			in.up = true
		}
		up, dead := in.up, in.dead
		r.mu.Unlock()
		switch {
		case err == nil:
			return nil
		case dead, up, time.Now().After(deadline):
			return errNotUp
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// Over takes a pane out of its run, and reports whether the pane's gate is a run's to end:
// that of a pane in a run, and that of a window in which a sandbox was started by hand while
// a run that was opened from it is up. A run that no pane is left in is over, and so is its gate.
func (r *Runs) Over(pane domain.PaneID) bool {
	r.mu.Lock()
	group, ok := r.panes[pane]
	if !ok {
		on := r.runs[pane]
		if on != nil {
			on.left = true
		}
		r.mu.Unlock()
		return on != nil
	}
	delete(r.panes, pane)
	in := r.runs[group]
	if in == nil {
		// Never so, but the end of one window is not to end them all.
		r.mu.Unlock()
		return false
	}
	delete(in.panes, pane)
	if in.first == pane && !in.up {
		// Nobody saw it up, so whoever waits for it need not.
		if _, err := os.Stat(filepath.Join(r.opts.Home, ".fsb", "runs", in.name, "socket")); err != nil {
			in.dead = true
		}
	}
	over := len(in.panes) == 0
	if over {
		delete(r.runs, group)
		if r.homes[in.key()] == group {
			delete(r.homes, in.key())
		}
	}
	r.mu.Unlock()
	if over && (in.owns || in.left) {
		r.opts.Drop(group)
	}
	return true
}

// Held is a pane of a run as another server left it.
type Held struct {
	// Group is the sandbox that the pane's run is part of, and Gate the pane whose gate the
	// run has, or 0 if that is Group.
	Pane, Group, Gate domain.PaneID
	Run               string
}

// Adopt goes on with the runs of the server before this one, whose programs run on. gateOf
// returns the path of a pane's gate, and plain reports whether a pane is a window that is in
// no run. Learn has to be called once the panes can be asked where they are.
func (r *Runs) Adopt(held []Held, gateOf func(domain.PaneID) string, plain func(domain.PaneID) bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, h := range held {
		if h.Group == 0 || h.Run == "" {
			continue
		}
		key := cmp.Or(h.Gate, h.Group)
		in := r.runs[key]
		if in == nil {
			// A run that stands for a window which is in none itself was opened from a
			// sandbox that the user started by hand there, and has that window's gate.
			in = &run{group: key, sandbox: h.Group, name: h.Run, gate: gateOf(key), owns: !plain(key), panes: make(map[domain.PaneID]bool), up: true}
			r.runs[key] = in
		}
		in.panes[h.Pane] = true
		// By the pane that the run is kept under, which is not that of its sandbox for a
		// run beside the first.
		r.panes[h.Pane] = key
	}
}

// Learn asks for the project of each run that Adopt took over, by where the first process
// of one of its panes is. Until then no folder is known to be of such a run.
func (r *Runs) Learn() {
	fsb, err := r.find()
	if err != nil {
		return
	}
	r.mu.Lock()
	var unknown []*run
	for _, in := range r.runs {
		if in.home == "" {
			unknown = append(unknown, in)
		}
	}
	r.mu.Unlock()
	for _, in := range unknown {
		r.mu.Lock()
		panes := slices.Collect(maps.Keys(in.panes))
		r.mu.Unlock()
		for _, pane := range panes {
			dir, ok := r.opts.Dir(pane)
			if !ok {
				continue
			}
			of, err := projectOf(fsb, dir, nil)
			if err != nil {
				continue
			}
			r.mu.Lock()
			in.home, in.root = of.home, of.root
			if _, taken := r.homes[in.key()]; in.owns && !taken && r.runs[in.group] == in {
				r.homes[in.key()] = in.group
			}
			r.mu.Unlock()
			break
		}
	}
}

// newName is a name for a run that no other has had: fsb takes up to 64 letters, digits and
// a few more.
func newName() string { return "floe-" + strings.ToLower(rand.Text()[:20]) }

// Check implements service.Sandbox: a shell command as fsb runs it for a folder, in a run
// of its own that can reach nothing of floe's. It is to be started in the folder that is
// returned, which is the root of the project and not for anything in a sandbox to replace,
// and goes to dir once inside. A dir that is not in the project that fsb finds for it is
// refused: it was replaced by a link, which would have the command run in the sandbox of
// whatever that leads to.
func (r *Runs) Check(command, dir string) (args []string, start string, err error) {
	fsb, err := r.find()
	if err != nil {
		return nil, "", err
	}
	of, err := projectOf(fsb, dir, nil)
	if err != nil {
		return nil, "", fmt.Errorf("%s cannot start a sandbox in %s: %w", Name, dir, err)
	}
	if !inFolder(of.root, dir) {
		return nil, "", fmt.Errorf("%s is not a folder of the project that it was in, which a link in its place would explain", dir)
	}
	return []string{fsb, "--", "/bin/sh", "-c", `cd -- "$1" && exec /bin/sh -c "$2"`, "sh", dir, command}, of.root, nil
}

// inFolder reports whether dir is root or below it, going by the names alone.
func inFolder(root, dir string) bool {
	root, dir = filepath.Clean(root), filepath.Clean(dir)
	return dir == root || strings.HasPrefix(dir, strings.TrimSuffix(root, string(filepath.Separator))+string(filepath.Separator))
}

// Folder implements service.Sandbox.
func (r *Runs) Folder(run domain.PaneID, dir string) (real, root string, err error) {
	fsb, err := r.find()
	if err != nil {
		return "", "", err
	}
	outside := func(err error) error {
		if run != 0 {
			return errOutside
		}
		return fmt.Errorf("%s cannot start a sandbox in %s: %w", Name, dir, err)
	}
	if real, err = filepath.EvalSymlinks(dir); err != nil {
		return "", "", outside(err)
	}
	var of project
	if run != 0 {
		of, err = r.within(fsb, run, real, nil)
	} else {
		of, err = projectOf(fsb, real, nil)
	}
	if err != nil {
		return "", "", outside(err)
	}
	if !inFolder(of.root, real) {
		return "", "", outside(errors.New("it is not in the project that fsb finds for it"))
	}
	return real, of.root, nil
}

// Home returns the home that fsb keeps for the project of a folder, if the fsb that program
// names, or else the one on PATH, says which that is and the home is there: something has
// run in a sandbox in that project then.
func Home(program, dir string) (string, bool) {
	fsb, err := locate(program)
	if err != nil {
		return "", false
	}
	of, err := projectOf(fsb, dir, nil)
	if err != nil {
		return "", false
	}
	if info, err := os.Stat(of.home); err != nil || !info.IsDir() {
		return "", false
	}
	return of.home, true
}
