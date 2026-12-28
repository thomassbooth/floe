package domain

import (
	"fmt"
	"path"
	"slices"
	"strings"
	"time"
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
)

// TreeRequest is something for git to do in the checkout that holds a folder. They are
// numbered with the checks, as each is a run that a task waits for.
type TreeRequest struct {
	ID   CheckID
	Kind TreeRequestKind
	Dir  string
	// Commit is the one to compare with, for TreeChanges.
	Commit string
	// Repo is the folder of the job, whose repository Dir has to be a checkout of, or "".
	Repo string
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
	// Err is why git could not tell, or "".
	Err string
}

// Scope is what a task may change in its worktree.
type Scope struct {
	// Frozen are globs for what no task of the job may change.
	Frozen []string
	// Touches are globs for all that the task may change, or none if it may change
	// anything that is not frozen.
	Touches []string
}

// Limits reports whether there is anything that the task may not change.
func (s Scope) Limits() bool { return len(s.Frozen)+len(s.Touches) > 0 }

// Breach says which of the paths that changed may not have, each on a line with why, or
// is "" if all may. Of those, links are now links to folders: none may be, as nobody can
// say what is behind one.
func (s Scope) Breach(changed, links []string) string {
	var lines []string
	for _, p := range changed {
		switch {
		case slices.Contains(links, p):
			lines = append(lines, p+" (a link to a folder, which floe does not look behind)")
		case matchesAny(s.Frozen, p):
			lines = append(lines, p+" (frozen)")
		case len(s.Touches) > 0 && !matchesAny(s.Touches, p):
			lines = append(lines, p+" (not in its touches)")
		}
	}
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

// Scope returns what a task may change.
func (js *Jobs) Scope(t Task) Scope {
	i := slices.IndexFunc(js.jobs, func(j Job) bool { return j.ID == t.Job })
	if i < 0 {
		return Scope{Touches: t.Touches}
	}
	return Scope{Frozen: js.jobs[i].Frozen, Touches: t.Touches}
}

// scoped reports whether floe can and has to look at what a task changed before it is done.
func (js *Jobs) scoped(t Task) bool { return t.Base != "" && js.Scope(t).Limits() }

// Unbased reports whether floe has yet to note the commit that the task begins from,
// which it does for each that has a worktree.
func (t Task) Unbased() bool { return t.Worktree != "" && t.Dir != "" && t.Base == "" }

// BaseRequest asks for the commit that a task is about to begin from.
func (js *Jobs) BaseRequest(t Task) TreeRequest {
	return TreeRequest{ID: js.newCheck(), Kind: TreeHead, Dir: t.Dir, Repo: js.repo(t)}
}

// repo is the folder of the job of a task.
func (js *Jobs) repo(t Task) string {
	j, _ := js.Job(t.Job)
	return j.Dir
}

// Ground takes what git says of the worktree of a task that is about to be handed to its
// agent, and reports whether it can be. One that is held to a scope stops if nobody could
// tell later what it changed: its worktree has changes already, or git cannot say. One
// that is held to nothing begins all the same, but then without a Base: see Unheld.
func (js *Jobs) Ground(id TaskID, r TreeResult, now time.Time) bool {
	t := js.at(id)
	if t == nil || t.State != TaskWaiting {
		return false
	}
	limits := js.Scope(*t).Limits()
	switch {
	case r.Err != "" && limits:
		js.Stop(id, "floe could not tell which commit its worktree is at, so it could not tell later what the task changed: "+r.Err, now)
		return false
	case r.Err == "" && treeBranch(r.Branch) != t.Worktree && limits:
		js.Stop(id, fmt.Sprintf("its worktree has not its branch %s checked out, which is what floe goes by, but %s: check it out there, and give the task again", t.Worktree, checkedOut(r.Branch)), now)
		return false
	case len(r.Paths) > 0 && limits:
		js.Stop(id, "its worktree has changes that are not committed, so floe could not tell later what the task changed: commit them or take them out, and give the task again. They are "+someOf(r.Paths), now)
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

// ToScope returns the requests for what tasks changed that have to be running now: one
// for each task whose agent says it is done and that floe has yet to look at.
func (js *Jobs) ToScope() []TreeRequest {
	var out []TreeRequest
	for _, t := range js.tasks {
		if t.State == TaskChecking && t.Scoping {
			out = append(out, TreeRequest{ID: t.CheckID, Kind: TreeChanges, Dir: t.Dir, Commit: t.Base, Repo: js.repo(t)})
		}
	}
	return out
}

// Scoped takes what a task changed, and reports false if that does not count any more, as
// Checked does. A task that changed what it may not is not done, as if its check had failed.
func (js *Jobs) Scoped(r TreeResult, now time.Time) bool {
	i := slices.IndexFunc(js.tasks, func(t Task) bool { return t.State == TaskChecking && t.Scoping && t.CheckID == r.ID })
	if r.ID == 0 || i < 0 {
		return false
	}
	t := &js.tasks[i]
	failure := CheckFailure{Scope: true}
	if r.Err != "" {
		failure.How, failure.Output = "as floe could not tell what the task changed", r.Err
	} else if treeBranch(r.Branch) != t.Worktree {
		// What is merged is the branch, whatever is checked out and so on disk.
		failure.How, failure.Output = offBranch, fmt.Sprintf("the branch %s is not checked out there, but %s", t.Worktree, checkedOut(r.Branch))
	} else if breach := js.Scope(*t).Breach(r.Paths, r.Links); breach != "" {
		failure.How, failure.Output = "as it changed what it may not", breach
	} else {
		t.Scoping = false
		if t.Check == "" || t.Checked {
			t.to(TaskDone, t.Report, now)
			t.Failure = CheckFailure{}
		} else {
			t.CheckID = js.newCheck()
		}
		return true
	}
	js.failed(t, failure.clean(), now)
	return true
}

// failed has a task that is not done after all be tried again, or stop.
func (js *Jobs) failed(t *Task, failure CheckFailure, now time.Time) {
	t.Failure = failure
	switch again := t.tryAgain(); {
	case !again:
		t.to(TaskStopped, t.tried(failure.said()), now)
	case t.Agent.Pane == 0:
		t.to(TaskStopped, t.tried(failure.said())+", and the window of its agent is closed", now)
	default:
		t.to(TaskWorking, "", now)
		t.Untold = true
	}
}

const offBranch = "as its worktree is not on its branch"

// scopeSetback is Setback for a task that changed what it may not.
func (js *Jobs) scopeSetback(t Task, left string) string {
	if t.Failure.How == offBranch {
		return fmt.Sprintf(`[floe] Your task %q is not done yet: its check failed, %s. floe goes by what its branch has, which is what gets merged:
> %s
Check %s out again in your worktree, with all of your work on it, then say again that the task is finished, and floe looks again. %s
%s`, t.Name, t.Failure.How, strings.ReplaceAll(t.Failure.Output, "\n", "\n> "), shellQuote(t.Worktree), left, endings)
	}
	if !strings.HasPrefix(t.Failure.How, "as it changed") {
		return fmt.Sprintf(`[floe] Your task %q is not done yet: its check failed, %s. Before a task is done floe looks at what changed in its worktree, and git said:
> %s
Put that right and say again that the task is finished, and floe looks again. %s
%s`, t.Name, t.Failure.How, strings.ReplaceAll(t.Failure.Output, "\n", "\n> "), left, endings)
	}
	var may strings.Builder
	scope := js.Scope(t)
	if len(scope.Frozen) > 0 {
		fmt.Fprintf(&may, "Frozen for all of the job: %s\n", strings.Join(scope.Frozen, ", "))
	}
	if len(scope.Touches) > 0 {
		fmt.Fprintf(&may, "This task touches only: %s\n", strings.Join(scope.Touches, ", "))
	}
	return fmt.Sprintf(`[floe] Your task %q is not done yet: its check failed, %s. Before a task is done floe looks at what changed in its worktree since the commit %s that it began from, committed or not:
> %s
%sPut these back as they were in that commit, and remove those that are new: on disk, and in a new commit if you committed them. Then say again that the task is finished, and floe looks again. %s
%s`, t.Name, t.Failure.How, shortCommit(t.Base), strings.ReplaceAll(t.Failure.Output, "\n", "\n> "), may.String(), left, endings)
}

func shortCommit(commit string) string {
	if len(commit) > 12 {
		return commit[:12]
	}
	return commit
}
