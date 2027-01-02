package domain

import (
	"cmp"
	"fmt"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/thomassbooth/floe/internal/heard"
)

const (
	// maxGlobs and maxGlob bound what a job file can say of paths.
	maxGlobs = 100
	maxGlob  = 200
	// maxBreaches bounds how many paths an agent is told of.
	maxBreaches = 40
)

// TreeRequestKind is what floe wants of git about a folder.
type TreeRequestKind int

const (
	// TreeHead asks which commit is checked out, and which paths differ from it.
	TreeHead TreeRequestKind = iota
	// TreeChanges asks which paths differ from a commit.
	TreeChanges
	// TreeScratch asks for a checkout of a commit of the branch that is checked out in a
	// folder, in a new folder of floe's own that shares nothing with it which its owner
	// could change through that. It answers as TreeHead does as well.
	TreeScratch
	// TreeDiscard removes the folder of such a checkout.
	TreeDiscard
	// TreeMake asks for the worktree of a branch of the repository whose root a folder is,
	// made if there is none, for a task whose job is in a sandbox: floe makes those itself,
	// as whoever applies such a job may be in the sandbox.
	TreeMake
	// TreeUnmake removes a worktree that a TreeMake made, and its branch if that was new.
	TreeUnmake
)

// TreeRequest is something for git to do in the checkout that holds a folder. They are
// numbered with the checks, as each is a run that a task waits for.
type TreeRequest struct {
	ID   CheckID
	Kind TreeRequestKind
	Dir  string
	// Commit is the one to compare with, for TreeChanges. For TreeScratch it is the one
	// to check out, or "" for the one that is checked out in Dir.
	Commit string
	// Since is a commit to tell what the one of a TreeScratch changed against, or "".
	Since string
	// First is an earlier commit to compare with as well, or "".
	First string
	// Merged are commits of work that the task may have merged in. Of each, the answer
	// says which paths differ from it.
	Merged []string
	// Repo is the folder of the job, whose repository Dir has to be a checkout of, or "".
	Repo string
	// Uncommitted asks which paths are in no commit as well.
	Uncommitted bool
	// Branch is the one that a TreeMake or TreeUnmake is about. For the latter, Made is the
	// folder of the worktree that was made and NewBranch says that its branch was too.
	Branch    string
	Made      string
	NewBranch bool
	// Sandbox is set for a folder that a sandbox can write, in which git is to run nothing
	// that the folder names. It also has a TreeScratch make a checkout that a program in
	// the sandbox of the repository can work in: a worktree of it at no branch, as one that
	// only reads the repository's objects from elsewhere is of another project there, and
	// cannot read them.
	Sandbox bool
	// Into is the folder of an earlier such checkout to make this one in, in place of a
	// new one: the reviewer that stays sits there, and its sandbox reaches no other folder.
	Into string
}

// treeBranch is the branch that git calls full in short, or "" if that is none.
func treeBranch(full string) string {
	short, ok := strings.CutPrefix(full, "refs/heads/")
	if !ok {
		return ""
	}
	return short
}

// TreeResult is what came of a TreeRequest.
type TreeResult struct {
	ID CheckID
	// Head is the commit that is checked out, for TreeHead.
	Head string
	// Links are those of Paths that are now links to folders, which nobody looked behind.
	Links []string
	// Branch is what git calls that which is checked out, such as "refs/heads/main", or
	// "HEAD" if that is no branch.
	Branch string
	// Paths are those that differ from the commit, from the root of the checkout and
	// with slashes: committed since, uncommitted and untracked alike, but for what git
	// ignores.
	Paths []string
	// FirstPaths are those that differ from the request's First.
	FirstPaths []string
	// Merged has, for each of the request's Merged that git could tell of, the paths that
	// differ from it.
	Merged []TreeMerged
	// Scratch is the folder that a TreeScratch made, and Changed the paths that differ in
	// its commit from the request's Since.
	Scratch string
	Changed []string
	// Uncommitted are the paths that differ from the commit that is checked out, if the
	// request asked for them.
	Uncommitted []string
	// Made is the folder of the worktree that a TreeMake found or made. Created is set if
	// it made it, and NewBranch if it made the branch too.
	Made               string
	Created, NewBranch bool
	// Err is why git could not tell, or "".
	Err string
}

// TreeMerged is how a checkout differs from a commit of work that may be merged into it.
type TreeMerged struct {
	// Commits is the one commit, or those that git merged by itself, in that order.
	Commits []string
	// Paths are those that differ from it, among them what git could not merge.
	Paths []string
}

// asMerged returns which of the paths that changed are, in what is committed, staged
// and on disk alike, exactly as in one of the commits of tasks that came before. Those
// are that task's work, come by a merge, and not the changes of the task that has them.
func (r TreeResult) asMerged() func(p string) bool {
	return func(p string) bool {
		return slices.ContainsFunc(r.Merged, func(m TreeMerged) bool { return !slices.Contains(m.Paths, p) })
	}
}

// Scope is what a task may change in its worktree.
type Scope struct {
	// Frozen are globs for what no task of the job may change.
	Frozen []string
	// Touches are globs for all that the task may change, or none if it may change
	// anything that is not frozen.
	Touches []string
	// Others are the globs of Frozen that not the task's own job froze, by the job that
	// did: one that has or had a task in its worktree.
	Others []Freeze
}

// Freeze is what a job has frozen in a worktree.
type Freeze struct {
	// Job is what the job is called.
	Job   string
	Globs []string
}

// frozenBy says in words who froze a path, if the task's own job did not.
func (s Scope) frozenBy(p string) string {
	for _, glob := range s.Frozen {
		others := slices.ContainsFunc(s.Others, func(o Freeze) bool { return slices.Contains(o.Globs, glob) })
		if !others && GlobMatches(glob, p) {
			return ""
		}
	}
	for _, o := range s.Others {
		if matchesAny(o.Globs, p) {
			return fmt.Sprintf(" by the job %q", o.Job)
		}
	}
	return ""
}

// FrozenText lists what is frozen, and says of each glob of another job whose it is.
func (s Scope) FrozenText() string {
	var out []string
	for _, glob := range s.Frozen {
		by := ""
		for _, o := range s.Others {
			if slices.Contains(o.Globs, glob) {
				by = fmt.Sprintf(" (by the job %q, which has a task in this worktree or had)", o.Job)
			}
		}
		out = append(out, glob+by)
	}
	return strings.Join(out, ", ")
}

// Limits reports whether there is anything that the task may not change.
func (s Scope) Limits() bool { return len(s.Frozen)+len(s.Touches) > 0 }

// Breach says which of the paths that changed may not have, each on a line with why, or
// is "" if all may. Of those, links are now links to folders: none may be, as nobody can
// say what is behind one. What merged says is another task's work is not charged, unless
// it is frozen, which holds whoever changed it.
func (s Scope) Breach(changed, links []string, merged func(string) bool) string {
	lines, _ := s.breach(changed, links, merged)
	return breaches(lines)
}

// breach is Breach as lines, with the kinds of breach that those are, each as 1 or 0.
func (s Scope) breach(changed, links []string, merged func(string) bool) (lines []string, found Breaches) {
	for _, p := range changed {
		frozen := matchesAny(s.Frozen, p)
		if frozen {
			found = found.or(s.frozen(p))
		}
		switch {
		case !frozen && merged != nil && merged(p):
		case slices.Contains(links, p):
			lines, found.Links = append(lines, p+" (a link to a folder, which floe does not look behind)"), 1
		case frozen:
			lines = append(lines, p+" (frozen"+s.frozenBy(p)+")")
		case len(s.Touches) > 0 && !matchesAny(s.Touches, p):
			lines, found.Touches = append(lines, p+" (not in its touches)"), 1
		}
	}
	return lines, found
}

// frozen is the breach that a change to a frozen path is: of what the task's own job
// froze, or another.
func (s Scope) frozen(p string) Breaches {
	if s.frozenBy(p) != "" {
		return Breaches{Others: 1}
	}
	return Breaches{Frozen: 1}
}

// BreachSince is Breach for a task in a worktree where another worked before it. changed
// is what differs from the commit that the task began from, and before what differs from
// first, the commit that the work there began from. What is frozen may not differ from
// first, whoever changed it. Of the rest only that counts which the task changed itself,
// and not what it put back as it first was.
func (s Scope) BreachSince(changed, links, before []string, first string, merged func(string) bool) string {
	lines, _ := s.breachSince(changed, links, before, first, merged)
	return breaches(lines)
}

func (s Scope) breachSince(changed, links, before []string, first string, merged func(string) bool) (lines []string, found Breaches) {
	for _, p := range before {
		own := slices.Contains(changed, p) && (merged == nil || !merged(p))
		switch {
		case matchesAny(s.Frozen, p):
			lines = append(lines, fmt.Sprintf("%s (frozen%s: it has to be as in the commit %s, which the work in this worktree began from)", p, s.frozenBy(p), shortCommit(first)))
			found = found.or(s.frozen(p))
		case own && slices.Contains(links, p):
			lines, found.Links = append(lines, p+" (a link to a folder, which floe does not look behind)"), 1
		case own && len(s.Touches) > 0 && !matchesAny(s.Touches, p):
			lines, found.Touches = append(lines, p+" (not in its touches)"), 1
		}
	}
	return lines, found
}

func breaches(lines []string) string {
	if more := len(lines) - maxBreaches; more > 0 {
		lines = append(lines[:maxBreaches], fmt.Sprintf("and %d more", more))
	}
	return strings.Join(lines, "\n")
}

func matchesAny(globs []string, p string) bool {
	return slices.ContainsFunc(globs, func(g string) bool { return GlobMatches(g, p) })
}

// GlobMatches reports whether a glob of a job file is for a path, which is from the root
// of a checkout and has slashes. Each part between slashes is matched as path.Match
// does, ** stands for any number of folders, and a glob for a folder is for all in it.
func GlobMatches(glob, p string) bool {
	return partsMatch(strings.Split(strings.Trim(glob, "/"), "/"), strings.Split(p, "/"))
}

func partsMatch(glob, parts []string) bool {
	switch {
	case len(glob) == 0:
		return true
	case glob[0] == "**":
		for i := range len(parts) + 1 {
			if partsMatch(glob[1:], parts[i:]) {
				return true
			}
		}
		return false
	case len(parts) == 0:
		return false
	}
	ok, _ := path.Match(glob[0], parts[0])
	return ok && partsMatch(glob[1:], parts[1:])
}

// globMistake says what is wrong with a glob of whose list, such as "frozen".
func globMistake(whose, glob string) string {
	parts := strings.Split(strings.TrimSuffix(glob, "/"), "/")
	switch {
	case strings.TrimSpace(glob) == "":
		return whose + " has an empty path: write one, or take it out"
	case len(glob) > maxGlob:
		return fmt.Sprintf("a path of %s is too long: use %d characters at most", whose, maxGlob)
	case strings.ContainsFunc(glob, hidden) || strings.ContainsAny(glob, "\n\t"):
		return whose + " has a path with control characters, which do not show: take them out"
	case strings.HasPrefix(glob, "/"):
		return fmt.Sprintf("%s has %q, which starts with a slash: paths are from the root of the task's worktree, so leave it out", whose, glob)
	case strings.HasPrefix(glob, "!"):
		return fmt.Sprintf("%s has %q, which starts with a !: there are no exceptions, so name what is meant instead", whose, glob)
	case strings.Contains(glob, `\`):
		return fmt.Sprintf("%s has %q, which has a backslash: write paths with slashes", whose, glob)
	case strings.Count(glob, "**") > 3:
		return fmt.Sprintf("%s has %q, which has ** more than 3 times: one is most often enough", whose, glob)
	}
	for _, part := range parts {
		switch {
		case part == "" || part == "." || part == "..":
			return fmt.Sprintf("%s has %q, which is no path from the root of the task's worktree: write it without //, . and ..", whose, glob)
		case part != "**" && strings.Contains(part, "**"):
			return fmt.Sprintf("%s has %q, in which ** is part of a name: it stands for folders, so put it between slashes, as in src/**/*.go", whose, glob)
		}
		if _, err := path.Match(part, ""); err != nil {
			return fmt.Sprintf("%s has %q, in which a [ is not closed: close it, or write [[] for the character itself", whose, glob)
		}
	}
	return ""
}

func globsMistake(whose string, globs []string) string {
	if len(globs) > maxGlobs {
		return fmt.Sprintf("%s has %d paths: use %d at most, with * and ** for many at once", whose, len(globs), maxGlobs)
	}
	for _, g := range globs {
		if text := globMistake(whose, g); text != "" {
			return text
		}
	}
	return ""
}

// TreeBase is the commit that the work in a worktree began from.
type TreeBase struct {
	// Worktree is the branch, and Dir the folder that it is checked out in.
	Worktree, Dir string
	Base          string
}

// ScopeIn is what a task may change, among all jobs. What a job has frozen holds for its
// tasks, and for every task of another job that works in a worktree which a task of it
// has or had: what is frozen follows the worktree. What its own job froze is its own, also
// if another did before.
func ScopeIn(t Task, jobs []Job) Scope {
	scope := Scope{Touches: t.Touches}
	add := func(j Job) (added []string) {
		for _, glob := range j.Frozen {
			if !slices.Contains(scope.Frozen, glob) {
				scope.Frozen, added = append(scope.Frozen, glob), append(added, glob)
			}
		}
		return added
	}
	for _, j := range jobs {
		if j.ID == t.Job {
			add(j)
		}
	}
	for _, j := range jobs {
		if j.ID == t.Job || !j.worksIn(t.Worktree, t.Dir) {
			continue
		}
		if added := add(j); len(added) > 0 {
			scope.Others = append(scope.Others, Freeze{Job: j.Title(), Globs: added})
		}
	}
	return scope
}

// worksIn reports whether a task of the job works in a worktree, or one that was dropped did.
func (j Job) worksIn(worktree, dir string) bool {
	if worktree == "" || dir == "" {
		return false
	}
	return slices.ContainsFunc(j.Tasks, func(o Task) bool { return o.Worktree == worktree && o.Dir == dir }) ||
		slices.ContainsFunc(j.Bases, func(b TreeBase) bool { return b.Worktree == worktree && b.Dir == dir })
}

// first is the commit that the work in the task's worktree began from, as far as floe knows.
func (t Task) first() string { return cmp.Or(t.First, t.Base) }

// footing is the commit that the work began from in a worktree of the job to which a
// task comes, if another task of the job works there or did: what is frozen is told
// against that, or a change to it would be gone with a task under a new name. by is the
// task that works there if floe has no commit of it, and so cannot tell.
func (j *Job) footing(name, worktree string) (first string, by *Task) {
	for _, o := range slices.Backward(j.Tasks) {
		if o.Name == name || o.Worktree != worktree {
			continue
		}
		if o.first() != "" {
			return o.first(), nil
		}
		by = &o
	}
	for _, b := range slices.Backward(j.Bases) {
		if b.Worktree == worktree {
			return b.Base, nil
		}
	}
	return "", by
}

// scoped reports whether floe can and has to look at the worktree of a task before it
// is done: for what it changed, or for the commit that a task after it may merge.
func (t Task) scoped(out outside) bool {
	return t.reviewed() || t.Base != "" && (out.Scope(t).Limits() || out.awaited(t))
}

// before returns the tasks that have to be done before one is handed out, and those
// before them.
func (t Task) before(all outside) []Task {
	var out []Task
	seen := map[TaskID]bool{t.ID: true}
	for todo := t.After; len(todo) > 0; todo = todo[1:] {
		o, ok := all.Task(todo[0])
		if !ok || seen[o.ID] {
			continue
		}
		seen[o.ID] = true
		out = append(out, o)
		todo = append(slices.Clone(todo), o.After...)
	}
	return out
}

// merged returns the commits of the work that a task may merge without it being charged
// to it: where the branches of the tasks before it were when floe found them done.
func (t Task) merged(all outside) []string {
	var out []string
	for _, o := range t.before(all) {
		if o.Tip != "" && o.Tip != t.Base && !slices.Contains(out, o.Tip) {
			out = append(out, o.Tip)
		}
	}
	return out
}

// mergeable names the tasks before one with the commits of theirs that it may merge, in
// words for its agent, or is "".
func (t Task) mergeable(all outside) string {
	var out []string
	for _, o := range t.before(all) {
		if o.Tip != "" && o.Tip != t.Base {
			out = append(out, fmt.Sprintf("%s at %s", o.Name, shortCommit(o.Tip)))
		}
	}
	return strings.Join(out, ", ")
}

// Unbased reports whether floe has yet to note the commit that the task begins from,
// which it does for each that has a worktree.
func (t Task) Unbased() bool { return t.Worktree != "" && t.Dir != "" && t.Base == "" }

// ground takes what git says of the worktree of a task that is about to be handed to its
// agent, and reports whether it can be. One that is held to a scope stops if nobody could
// tell later what it changed: its worktree has changes already, or git cannot say. One
// that is held to nothing begins all the same, but then without a Base: see Unheld.
func (t *Task) ground(r TreeResult, limits bool, now time.Time) bool {
	if t.State != TaskWaiting {
		return false
	}
	switch {
	case r.Err != "" && limits:
		t.stop("floe could not tell which commit its worktree is at, so it could not tell later what the task changed: "+r.Err, now)
		return false
	case r.Err == "" && treeBranch(r.Branch) != t.Worktree && limits:
		t.stop(fmt.Sprintf("its worktree has not its branch %s checked out, which is what floe goes by, but %s: check it out there, and give the task again", t.Worktree, checkedOut(r.Branch)), now)
		return false
	case len(r.Paths) > 0 && limits:
		t.stop("its worktree has changes that are not committed, so floe could not tell later what the task changed: commit them or take them out, and give the task again. They are "+someOf(r.Paths), now)
		return false
	// Without a commit that all in its worktree is as in, it is held to nothing later either.
	case r.Err == "" && len(r.Paths) == 0 && treeBranch(r.Branch) == t.Worktree:
		t.Base = r.Head
	}
	return true
}

// Unheld names the tasks that have begun and are not done, and that floe cannot hold to
// what the job has frozen, as it does not know a commit that their worktree was as in
// when they began.
func (j Job) Unheld() []string {
	var out []string
	for _, t := range j.Tasks {
		if len(j.Frozen) > 0 && !t.Begun.IsZero() && t.State != TaskDone && t.Base == "" {
			out = append(out, t.Name)
		}
	}
	return out
}

// checkedOut says what a worktree is on.
func checkedOut(full string) string {
	if b := treeBranch(full); b != "" {
		return "the branch " + b
	}
	return "a commit that is the tip of no branch"
}

// someOf names the first few of some paths.
func someOf(paths []string) string {
	const few = 5
	if len(paths) > few {
		return fmt.Sprintf("%s and %d more", strings.Join(paths[:few], ", "), len(paths)-few)
	}
	return strings.Join(paths, ", ")
}

// scopeRequest asks git what the task changed, if its agent says that it is done and floe
// has yet to look at it.
func (t Task) scopeRequest(out outside) (TreeRequest, bool) {
	if t.State != TaskChecking || !t.Scoping {
		return TreeRequest{}, false
	}
	r := TreeRequest{ID: t.CheckID, Kind: TreeChanges, Dir: t.Dir, Commit: t.Base, Repo: out.repo(t), Uncommitted: t.reviewed(), Sandbox: t.Sandbox}
	// Only a task with a reviewer is looked at without a commit that it began from.
	if t.Base == "" {
		r.Kind = TreeHead
	}
	if t.First != t.Base {
		r.First = t.First
	}
	if out.Scope(t).Limits() {
		r.Merged = t.merged(out)
	}
	return r, true
}

// scopeEnded takes what one of the job's tasks changed, and reports false if none waits
// for that.
func (j *Job) scopeEnded(r TreeResult, out outside, now time.Time) bool {
	i := slices.IndexFunc(j.Tasks, func(t Task) bool { return t.State == TaskChecking && t.Scoping && t.CheckID == r.ID })
	if i < 0 {
		return false
	}
	j.Tasks[i].scopeEnded(r, out, now)
	return true
}

// scopeEnded takes what the task changed. One that changed what it may not is not done, as
// if its check had failed.
func (t *Task) scopeEnded(r TreeResult, out outside, now time.Time) {
	loose := t.looked(r)
	if t.Failing {
		t.failed(t.Pending, now)
		return
	}
	failure := CheckFailure{Scope: true}
	scope := out.Scope(*t)
	if !scope.Limits() || t.Base == "" {
		// It is held to nothing, and floe only looked for where its branch is, for a
		// task after it, or for what a reviewer would not see. Without the first, the
		// other is charged with what it merges.
		tip := ""
		if r.Err == "" && treeBranch(r.Branch) == t.Worktree {
			tip = r.Head
		}
		if len(loose) > 0 {
			t.failed(CheckFailure{Scope: true, How: uncommitted, Output: heard.Outside(breaches(loose))}.clean(), now)
			return
		}
		t.unbreached(tip, out, now)
		return
	}
	lines, found := t.breach(scope, r)
	if r.Err == "" && treeBranch(r.Branch) == t.Worktree {
		t.Looked = Looked{At: now, Changed: scope.changed(r), Clean: len(lines) == 0, Frozen: scope.Frozen, Others: scope.Others}
		t.Breaches = t.Breaches.plus(found)
	}
	if r.Err != "" {
		failure.How, failure.Output = "as floe could not tell what the task changed", heard.Outside(r.Err)
	} else if treeBranch(r.Branch) != t.Worktree {
		// What is merged is the branch, whatever is checked out and so on disk.
		failure.How, failure.Output = offBranch, heard.Outside(fmt.Sprintf("the branch %s is not checked out there, but %s", t.Worktree, checkedOut(r.Branch)))
	} else if len(lines) > 0 {
		failure.How, failure.Output = "as it changed what it may not", heard.Outside(breaches(lines))
	} else if len(loose) > 0 {
		failure.How, failure.Output = uncommitted, heard.Outside(breaches(loose))
	} else {
		t.unbreached(r.Head, out, now)
		return
	}
	t.failed(failure.clean(), now)
}

// unbreached has a task whose worktree floe looked at go on: to its check, or to being
// done or reviewed, with the commit that its branch is at then, if floe knows it. One
// that is reviewed gets the commit that was reviewed once it is done.
func (t *Task) unbreached(tip string, out outside, now time.Time) {
	t.Scoping = false
	if t.Check == "" || t.Checked {
		t.passed(out, now)
		if t.State == TaskDone {
			t.Tip = tip
		}
	} else {
		t.CheckID = out.newCheck()
	}
}

// breach says what a task changed that it may not, each path on a line, and of which
// kinds those breaches are.
func (t Task) breach(scope Scope, r TreeResult) ([]string, Breaches) {
	if !t.since() {
		return scope.breach(r.Paths, r.Links, r.asMerged())
	}
	return scope.breachSince(r.Paths, r.Links, r.FirstPaths, t.First, r.asMerged())
}

// since reports whether another task worked in the task's worktree before it, so that
// what is frozen is held against the commit that the work there began from.
func (t Task) since() bool { return t.First != "" && t.First != t.Base }

// changed counts the paths that a task is charged with: those that differ from the commit
// it began from, but for what it merged of the tasks before it, as Breach spares that.
func (s Scope) changed(r TreeResult) int {
	merged, n := r.asMerged(), 0
	for _, p := range r.Paths {
		if matchesAny(s.Frozen, p) || !merged(p) {
			n++
		}
	}
	return n
}

// failed has a task that is not done after all be tried again, or stop.
func (t *Task) failed(failure CheckFailure, now time.Time) {
	// What the work of an agent in a sandbox prints is as much its word as its report.
	failure.Output = failure.Output.AlsoFrom(t.Report.From())
	t.Failure = failure
	switch again := t.tryAgain(); {
	case !again:
		t.to(TaskStopped, heard.Outside(t.tried(failure.said())), now)
	case t.Agent.Pane == 0:
		t.to(TaskStopped, heard.Outside(t.tried(failure.said())+", and the window of its agent is closed"), now)
	default:
		t.to(TaskWorking, heard.Text{}, now)
		t.Untold = true
	}
}

const offBranch = "as its worktree is not on its branch"

// scopeSetback is setback for a task that changed what it may not.
func (t Task) scopeSetback(left string, out outside) string {
	said := strings.ReplaceAll(t.Failure.Output.Or(out.place(t.Agent.Pane), withheld), "\n", "\n> ")
	if t.Failure.How == offBranch {
		return fmt.Sprintf(`[floe] Your task %q is not done yet: its check failed, %s. floe goes by what its branch has, which is what gets merged:
> %s
Check %s out again in your worktree, with all of your work on it, then say again that the task is finished, and floe looks again. %s
%s`, t.Name, t.Failure.How, said, shellQuote(t.Worktree), left, endings(t.ref()))
	}
	if t.Failure.How == uncommitted {
		return fmt.Sprintf(`[floe] Your task %q is not done yet: its check failed, %s. Another agent reviews what the branch %s has, which is what gets merged, and these are in no commit:
> %s
Commit them, or take out what is no part of the work, then say again that the task is finished. %s
%s`, t.Name, t.Failure.How, shellQuote(t.Worktree), said, left, endings(t.ref()))
	}
	if !strings.HasPrefix(t.Failure.How, "as it changed") {
		return fmt.Sprintf(`[floe] Your task %q is not done yet: its check failed, %s. Before a task is done floe looks at what changed in its worktree, and git said:
> %s
Put that right and say again that the task is finished, and floe looks again. %s
%s`, t.Name, t.Failure.How, said, left, endings(t.ref()))
	}
	var may strings.Builder
	scope := out.Scope(t)
	if len(scope.Frozen) > 0 {
		fmt.Fprintf(&may, "Frozen for all of the job: %s\n", scope.FrozenText())
	}
	if len(scope.Touches) > 0 {
		fmt.Fprintf(&may, "This task touches only: %s\n", strings.Join(scope.Touches, ", "))
	}
	back := "Put these back as they were in that commit"
	if t.First != "" && t.First != t.Base {
		// Another task worked here before, and what it did is not this one's to undo.
		back = fmt.Sprintf("Put what is frozen back as it was in the commit %s, whoever changed it, and the rest as it was in the commit that your task began from", shortCommit(t.First))
	}
	if merged := t.mergeable(out); merged != "" {
		// What came with a merge is not the task's to take out again.
		fmt.Fprintf(&may, "Not counted is what you have exactly as a task before yours left it, or as git itself merges those: %s. If a path above came with the branch of one of them, that branch has more by now than the commit floe noted: do not put the path back, but merge that commit in place of the branch, as with git merge and its name.\n", merged)
		back = strings.Replace(back, "Put these back", "Put the rest back", 1)
		back = strings.Replace(back, "and the rest as it was", "and what else is yours as it was", 1)
	}
	return fmt.Sprintf(`[floe] Your task %q is not done yet: its check failed, %s. Before a task is done floe looks at what changed in its worktree since the commit %s that it began from, committed or not:
> %s
%s%s, and remove those that are new: on disk, and in a new commit if you committed them. Then say again that the task is finished, and floe looks again. %s
%s`, t.Name, t.Failure.How, shortCommit(t.Base), said, may.String(), back, left, endings(t.ref()))
}

func shortCommit(commit string) string {
	if len(commit) > 12 {
		return commit[:12]
	}
	return commit
}
