package worktree

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"strings"
)

// merger is the name that the commits have which floe makes to merge more than two.
// They are never kept.
var merger = []string{
	"GIT_AUTHOR_NAME=floe", "GIT_AUTHOR_EMAIL=floe@localhost", "GIT_AUTHOR_DATE=@0 +0000",
	"GIT_COMMITTER_NAME=floe", "GIT_COMMITTER_EMAIL=floe@localhost", "GIT_COMMITTER_DATE=@0 +0000",
}

// MergeOf says which paths in the checkout whose root is dir are not as git itself
// merges some commits, one after the other, where that needs no hand: a path that git
// could not merge counts as one that differs. ok is false if git cannot merge them at
// all, as they have no history in common or git is too old.
//
// Git writes what it merges into a store of its own, which is gone afterwards, and
// nothing into the repository. What it merged from is read again as objects reads it:
// the files that it put together line by line, in every commit that it went by.
func MergeOf(ctx context.Context, dir, repo string, commits []string) (paths []string, ok bool, err error) {
	c, err := at(ctx, dir, repo)
	if err != nil || len(commits) < 2 {
		return nil, false, err
	}
	real, err := c.git(ctx, "", nil, "rev-parse", "--path-format=absolute", "--git-path", "objects")
	if err != nil {
		return nil, false, err
	}
	scratch, err := os.MkdirTemp("", "floe-merge-")
	if err != nil {
		return nil, false, err
	}
	defer os.RemoveAll(scratch)
	c.store = []string{"GIT_OBJECT_DIRECTORY=" + scratch, "GIT_ALTERNATE_OBJECT_DIRECTORIES=" + strings.TrimSpace(real)}
	if sandboxed(ctx) {
		format, err := c.git(ctx, "", nil, "rev-parse", "--show-object-format")
		if err != nil {
			return nil, false, err
		}
		o, err := newOwn(ctx, strings.TrimSpace(format), "")
		if err != nil {
			return nil, false, err
		}
		defer o.close()
		c.apart = &o
	}

	ours, tree := commits[0], ""
	unmerged := make(map[string]bool)
	for _, theirs := range commits[1:] {
		var conflicts []string
		if tree, conflicts, err = c.mergeTree(ctx, ours, theirs); err != nil {
			return nil, false, ctx.Err()
		}
		for _, p := range conflicts {
			unmerged[p] = true
		}
		if err := c.readAgain(ctx, tree, ours, theirs); err != nil {
			return nil, false, ctx.Err()
		}
		out, err := c.git(ctx, "", merger, "commit-tree", tree, "-p", ours, "-p", theirs, "-m", "merge")
		if err != nil {
			return nil, false, ctx.Err()
		}
		ours = strings.TrimSpace(out)
	}
	l, err := c.list(ctx, tree)
	if err != nil {
		return nil, false, err
	}
	for _, p := range l.Paths {
		delete(unmerged, p)
	}
	for p := range unmerged {
		l.Paths = append(l.Paths, p)
	}
	return l.Paths, true, nil
}

// mergeTree has git merge two commits without a checkout, and returns the folder that
// comes of it and the paths that it could not merge.
func (c checkout) mergeTree(ctx context.Context, ours, theirs string) (tree string, conflicts []string, err error) {
	args := []string{"merge-tree", "--write-tree", "-z", "--name-only", "--no-messages", ours, theirs}
	var out string
	if c.apart != nil {
		out, err = c.apart.git(ctx, c.store, args...)
	} else {
		out, err = c.git(ctx, "", nil, args...)
	}
	var failed *conflicted
	if errors.As(err, &failed) {
		out, err = failed.out, nil
	}
	if err != nil {
		return "", nil, err
	}
	parts := strings.Split(strings.TrimSuffix(out, "\x00"), "\x00")
	return parts[0], parts[1:], nil
}

// conflicted is git ending with 1, which is how merge-tree says that it could not merge
// all, with what it printed.
type conflicted struct {
	out string
	err error
}

func (c *conflicted) Error() string { return c.err.Error() }

func exitedWith(err error, code int) bool {
	var exit *exec.ExitError
	return errors.As(err, &exit) && exit.ExitCode() == code
}

// readAgain checks the files that a merge put together from more than one side: git
// does not check all that it reads from the store, and what it made of a file that is
// not what its name says would be spared as the merge of two tasks' work.
func (c checkout) readAgain(ctx context.Context, tree, ours, theirs string) error {
	merged, err := c.tree(ctx, tree)
	if err != nil {
		return err
	}
	sides := []string{ours, theirs}
	out, err := c.git(ctx, "", nil, "merge-base", "--all", ours, theirs)
	if err != nil {
		return err
	}
	sides = append(sides, strings.Fields(out)...)
	var trees []map[string]entry
	for _, side := range sides {
		t, err := c.tree(ctx, side)
		if err != nil {
			return err
		}
		trees = append(trees, t)
	}
	var ids []string
	for p, m := range merged {
		if m.mode == modeSubmodule || trees[0][p].id == m.id || trees[1][p].id == m.id {
			continue
		}
		for _, t := range trees {
			if e, ok := t[p]; ok && e.mode != modeSubmodule {
				ids = append(ids, e.id)
			}
		}
	}
	_, err = c.objects(ctx, ids)
	return err
}
