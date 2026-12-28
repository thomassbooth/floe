package worktree

import (
	"bytes"
	"context"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"hash"
	"io"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// killGrace is how long git has to end once it was told to, with what it started.
const killGrace = time.Second

// pinned keeps what the owner of a checkout can set from changing what git says of it:
// objects that stand in for others or are fetched when asked for, caches of what is on
// disk, and how names are compared.
var pinned = []string{
	"GIT_NO_REPLACE_OBJECTS=1", "GIT_NO_LAZY_FETCH=1", "GIT_OPTIONAL_LOCKS=0", "GIT_TERMINAL_PROMPT=0",
	"GIT_CONFIG_COUNT=4", "GIT_CONFIG_KEY_0=core.fsmonitor", "GIT_CONFIG_VALUE_0=false",
	"GIT_CONFIG_KEY_1=core.untrackedCache", "GIT_CONFIG_VALUE_1=false",
	"GIT_CONFIG_KEY_2=core.ignorecase", "GIT_CONFIG_VALUE_2=false",
	"GIT_CONFIG_KEY_3=core.precomposeUnicode", "GIT_CONFIG_VALUE_3=false",
}

// checkout is a folder that floe reads as the root of a git checkout. Git is never asked
// where the files are, as whoever works there can have it name another folder.
type checkout struct {
	root string
	// head is the commit that is checked out, once list has asked.
	head string
	// store are variables for git that add a store of objects to the checkout's own.
	store []string
}

// at returns the checkout whose root is dir. If repo is given, it has to be of the same
// repository as that folder, so that its branches are those that get merged.
func at(ctx context.Context, dir, repo string) (checkout, error) {
	root, err := filepath.EvalSymlinks(dir)
	if err == nil {
		root, err = filepath.Abs(root)
	}
	if err != nil {
		return checkout{}, err
	}
	c := checkout{root: root}
	if _, err := os.Lstat(filepath.Join(root, ".git")); err != nil {
		return c, fmt.Errorf("%s is not the root of a git checkout: it holds no .git", dir)
	}
	if repo == "" {
		return c, nil
	}
	mine, err := c.git(ctx, "", nil, "rev-parse", "--path-format=absolute", "--git-common-dir")
	if err != nil {
		return c, err
	}
	theirs, err := checkout{root: repo}.git(ctx, "", nil, "rev-parse", "--path-format=absolute", "--git-common-dir")
	if err != nil {
		return c, err
	}
	if !sameFolder(strings.TrimSuffix(mine, "\n"), strings.TrimSuffix(theirs, "\n")) {
		return c, fmt.Errorf("%s is no longer a worktree of the repository in %s, which is the one that floe goes by", dir, repo)
	}
	return c, nil
}

func sameFolder(a, b string) bool {
	ra, errA := filepath.EvalSymlinks(a)
	rb, errB := filepath.EvalSymlinks(b)
	return errA == nil && errB == nil && ra == rb
}

// git runs git for the server in the checkout, which has no terminal: with input to
// read and more variables, in a process group of its own, so that it ends with ctx
// whatever it started. It gets nothing of git's from the server's environment, and the
// root as the folder of the files, which goes before what the checkout is set to.
func (c checkout) git(ctx context.Context, input string, env []string, args ...string) (string, error) {
	return c.gitWith(ctx, strings.NewReader(input), nil, env, args...)
}

// gitWith is git with input from a reader, and with a file open as /dev/fd/3 if one is
// given. A file is handed over as it is.
func (c checkout) gitWith(ctx context.Context, input io.Reader, third *os.File, env []string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = c.root
	cmd.Stdin = input
	if third != nil {
		cmd.ExtraFiles = []*os.File{third}
	}
	cmd.Env = slices.DeleteFunc(os.Environ(), func(v string) bool { return strings.HasPrefix(v, "GIT_") })
	cmd.Env = append(cmd.Env, pinned...)
	cmd.Env = append(cmd.Env, "GIT_WORK_TREE="+c.root, "GIT_CEILING_DIRECTORIES="+filepath.Dir(c.root))
	cmd.Env = append(cmd.Env, c.store...)
	cmd.Env = append(cmd.Env, env...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	// What it started can have left the group and hold its output open.
	cmd.WaitDelay = killGrace
	return output(cmd, args[0])
}

// entry is a path in a commit.
type entry struct {
	mode, id string
}

const (
	modeFolder    = "40000"
	modeLink      = "120000"
	modeSubmodule = "160000"
)

// object is what git's store holds under a name.
type object struct {
	kind string
	data []byte
}

// objects reads from git's store what it holds under some names, in their order, and
// takes none on trust: whoever works in a checkout can write a file into the store under
// any name, and git does not check all that it reads. The name of an object is the hash
// of what it is, so each is hashed again here.
func (c checkout) objects(ctx context.Context, ids []string) ([]object, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	out, err := c.git(ctx, strings.Join(ids, "\n")+"\n", nil, "cat-file", "--batch")
	if err != nil {
		return nil, err
	}
	rest := []byte(out)
	objects := make([]object, 0, len(ids))
	for _, id := range ids {
		header, after, ok := bytes.Cut(rest, []byte("\n"))
		f := strings.Fields(string(header))
		if !ok || len(f) != 3 || f[0] != id {
			return nil, fmt.Errorf("git's store does not have %s", id)
		}
		size, err := strconv.Atoi(f[2])
		if err != nil || size < 0 || size+1 > len(after) {
			return nil, fmt.Errorf("git's store does not have all of %s", id)
		}
		o := object{kind: f[1], data: after[:size]}
		if objectID(o.kind, bytes.NewReader(o.data), int64(size), len(id)) != id {
			return nil, fmt.Errorf("git's store holds something else under %s than what has that name, so it cannot be trusted", id)
		}
		objects = append(objects, o)
		rest = after[size+1:]
	}
	return objects, nil
}

// objectID is the name git gives an object of a kind and content, in a repository
// whose names are that long, or "" if the content is not of that size.
func objectID(kind string, content io.Reader, size int64, length int) string {
	var h hash.Hash
	switch length {
	case 2 * sha1.Size:
		h = sha1.New()
	case 2 * sha256.Size:
		h = sha256.New()
	default:
		return ""
	}
	fmt.Fprintf(h, "%s %d\x00", kind, size)
	if n, err := io.Copy(h, content); err != nil || n != size {
		return ""
	}
	return hex.EncodeToString(h.Sum(nil))
}

// tree returns the files of a commit by their paths from its root. It goes from the
// commit's own text to its folders and theirs, each read as objects reads them, so
// that what it returns is what the name of the commit stands for.
func (c checkout) tree(ctx context.Context, commit string) (map[string]entry, error) {
	type folder struct{ prefix, id string }
	read, err := c.objects(ctx, []string{commit})
	if err != nil {
		return nil, err
	}
	root, _, _ := strings.Cut(string(read[0].data), "\n")
	id, ok := strings.CutPrefix(root, "tree ")
	switch {
	// The folder of a commit itself will do too.
	case read[0].kind == "tree":
		id = commit
	case read[0].kind != "commit" || !ok:
		return nil, fmt.Errorf("%s is not a commit", commit)
	}
	entries := make(map[string]entry)
	for level := []folder{{id: id}}; len(level) > 0; {
		ids := make([]string, len(level))
		for i, f := range level {
			ids[i] = f.id
		}
		read, err := c.objects(ctx, ids)
		if err != nil {
			return nil, err
		}
		var next []folder
		for i, o := range read {
			if o.kind != "tree" {
				return nil, fmt.Errorf("%s is not a folder of a commit", ids[i])
			}
			for rest := o.data; len(rest) > 0; {
				mode, after, ok := bytes.Cut(rest, []byte(" "))
				name, after, ok2 := bytes.Cut(after, []byte{0})
				raw := len(commit) / 2
				if !ok || !ok2 || len(after) < raw {
					return nil, fmt.Errorf("%s is not a folder of a commit", ids[i])
				}
				p, id := level[i].prefix+string(name), hex.EncodeToString(after[:raw])
				if string(mode) == modeFolder {
					next = append(next, folder{prefix: p + "/", id: id})
				} else {
					entries[p] = entry{mode: string(mode), id: id}
				}
				rest = after[raw:]
			}
		}
		level = next
	}
	return entries, nil
}

// index returns what is staged in the checkout, which the next commit there would have.
// A path in a merge that is not settled has no one file, and so no id.
func (c checkout) index(ctx context.Context) (map[string]entry, error) {
	out, err := c.git(ctx, "", nil, "ls-files", "--stage", "--full-name", "-z")
	if err != nil {
		return nil, err
	}
	entries := make(map[string]entry)
	for line := range strings.SplitSeq(out, "\x00") {
		meta, p, ok := strings.Cut(line, "\t")
		f := strings.Fields(meta)
		if !ok || len(f) != 3 {
			continue
		}
		if f[2] != "0" {
			entries[p] = entry{}
			continue
		}
		entries[p] = entry{mode: f[0], id: f[1]}
	}
	return entries, nil
}

// Listing is what git and the files say of a checkout.
type Listing struct {
	// Head is the commit that is checked out, and Branch what git calls that:
	// "refs/heads/" and its name for a branch, and "HEAD" for a commit by itself.
	Head, Branch string
	// Paths are those that are not as in the commit that was asked about, from the root.
	Paths []string
	// Links are those of Paths that are now links to folders. What is behind one is
	// not looked at.
	Links []string
}

// List says what is checked out in the checkout whose root is dir, and which paths are
// not as they were in a commit, or in the one checked out if that is "": those that the
// commit checked out has otherwise, those that are staged otherwise, and those that are
// otherwise on disk, new files included. Of new files, those do not count that the
// commit's own .gitignore files ignore. With repo, dir has to be a checkout of the
// repository in that folder.
//
// It does not go by the index or the settings of the checkout for what is on disk or
// where, as whoever works there can change both: it reads the commits, and itself the
// files below dir, following no link.
func List(ctx context.Context, dir, repo, commit string) (Listing, error) {
	c, err := at(ctx, dir, repo)
	if err != nil {
		return Listing{}, err
	}
	return c.list(ctx, commit)
}

func (c checkout) list(ctx context.Context, commit string) (Listing, error) {
	var l Listing
	out, err := c.git(ctx, "", nil, "rev-parse", "--verify", "HEAD^{commit}")
	if err != nil {
		return l, err
	}
	l.Head = strings.TrimSpace(out)
	c.head = l.Head
	if out, err = c.git(ctx, "", nil, "rev-parse", "--symbolic-full-name", "HEAD"); err != nil {
		return l, err
	}
	l.Branch = strings.TrimSpace(out)
	if commit == "" {
		commit = l.Head
	}
	base, err := c.tree(ctx, commit)
	if err != nil {
		return l, err
	}
	head, err := c.tree(ctx, l.Head)
	if err != nil {
		return l, err
	}
	staged, err := c.index(ctx)
	if err != nil {
		return l, err
	}
	changed := make(map[string]bool)
	for _, now := range []map[string]entry{head, staged} {
		for p, e := range base {
			if n, ok := now[p]; !ok || n.mode != e.mode || n.id != e.id {
				changed[p] = true
			}
		}
		for p := range now {
			if _, ok := base[p]; !ok {
				changed[p] = true
			}
		}
	}
	ignores, err := c.ignores(ctx, base)
	if err != nil {
		return l, err
	}
	// A path of the commit that the walk does not come by is gone, or behind a link.
	seen := make(map[string]bool)
	err = filepath.WalkDir(c.root, func(file string, d fs.DirEntry, err error) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		rel, relErr := filepath.Rel(c.root, file)
		if relErr != nil || rel == "." {
			return errors.Join(err, relErr)
		}
		p := filepath.ToSlash(rel)
		if err != nil {
			// What a database or a container keeps to itself, where the commit ignores it.
			if ignores.folder(ctx, p) {
				return fs.SkipDir
			}
			return err
		}
		e, tracked := base[p]
		switch {
		// Git's own folder, but only here: one further down is files like any other.
		case p == ".git":
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		case d.IsDir() && tracked && e.mode == modeSubmodule:
			seen[p] = true
			differs, inside, links, err := c.submodule(ctx, file, e.id)
			if err != nil {
				return err
			}
			if differs {
				changed[p] = true
			}
			for _, in := range inside {
				changed[p+"/"+in] = true
			}
			for _, in := range links {
				l.Links = append(l.Links, p+"/"+in)
			}
			return fs.SkipDir
		case d.IsDir():
			return nil
		}
		seen[p] = true
		link := d.Type()&fs.ModeSymlink != 0
		if tracked && !same(file, link, e) || !tracked && !ignores.file(p) {
			changed[p] = true
		}
		if changed[p] && link {
			if to, err := os.Stat(file); err == nil && to.IsDir() {
				l.Links = append(l.Links, p)
			}
		}
		return nil
	})
	if err != nil {
		return l, err
	}
	for p := range base {
		if !seen[p] {
			changed[p] = true
		}
	}
	l.Paths = slices.Sorted(maps.Keys(changed))
	slices.Sort(l.Links)
	return l, nil
}

// Head returns the commit that is checked out in the checkout whose root is dir, and
// the paths there that are not as in it.
func Head(ctx context.Context, dir string) (commit string, changed []string, err error) {
	l, err := List(ctx, dir, "", "")
	return l.Head, l.Paths, err
}

// Changes returns the paths in the checkout whose root is dir that are not as they were
// in a commit, as List has them.
func Changes(ctx context.Context, dir, commit string) ([]string, error) {
	if commit == "" {
		return nil, errors.New("the commit that the task began from is not known")
	}
	l, err := List(ctx, dir, "", commit)
	return l.Paths, err
}

// submodule reports whether the folder of a submodule differs from the commit of it
// that a commit names, with the paths in it that do, from that folder, and which of
// those are links to folders. The folder is as it should be if it is empty, as before
// the submodule is fetched, or a checkout of that commit in which nothing differs.
func (c checkout) submodule(ctx context.Context, folder, commit string) (differs bool, paths, links []string, err error) {
	in, err := os.ReadDir(folder)
	if err != nil || len(in) == 0 {
		return false, nil, nil, err
	}
	sub, err := at(ctx, folder, "")
	var l Listing
	if err == nil {
		l, err = sub.list(ctx, commit)
	}
	switch {
	case ctx.Err() != nil:
		return false, nil, nil, ctx.Err()
	// It is no checkout, or one that cannot say of that commit: then all in it is new.
	case err != nil:
		err = filepath.WalkDir(folder, func(file string, d fs.DirEntry, err error) error {
			if err != nil || ctx.Err() != nil {
				return errors.Join(err, ctx.Err())
			}
			if rel, _ := filepath.Rel(folder, file); !d.IsDir() {
				paths = append(paths, filepath.ToSlash(rel))
			}
			return nil
		})
		return true, paths, nil, err
	}
	return l.Head != commit || len(l.Paths) > 0, l.Paths, l.Links, nil
}

// same reports whether what is at a path on disk, which is a link or not, is the file
// that a commit has there.
func same(file string, link bool, e entry) bool {
	if link {
		target, err := os.Readlink(file)
		return err == nil && e.mode == modeLink && objectID("blob", strings.NewReader(target), int64(len(target)), len(e.id)) == e.id
	}
	if e.mode == modeLink || e.mode == modeSubmodule {
		return false
	}
	// What is there may have become a link or a pipe since it was seen: neither is
	// followed or waited for, and what counts is the file that was opened.
	f, err := os.OpenFile(file, os.O_RDONLY|syscall.O_NONBLOCK|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return false
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || (info.Mode()&0o100 != 0) != (e.mode == "100755") {
		return false
	}
	return objectID("blob", f, info.Size(), len(e.id)) == e.id
}

// unnamed returns a file of that content, to read from its start, that has no name.
func unnamed(content []byte) (*os.File, error) {
	f, err := os.CreateTemp("", "floe-git-")
	if err != nil {
		return nil, err
	}
	err = os.Remove(f.Name())
	if err == nil {
		_, err = f.Write(content)
	}
	if err == nil {
		_, err = f.Seek(0, io.SeekStart)
	}
	if err != nil {
		f.Close()
		return nil, err
	}
	return f, nil
}

// emptyIndex is an index with nothing staged, so that git takes no file for tracked,
// for a repository whose names are that long.
func emptyIndex(length int) []byte {
	var h hash.Hash = sha1.New()
	if length == 2*sha256.Size {
		h = sha256.New()
	}
	header := []byte{'D', 'I', 'R', 'C', 0, 0, 0, 2, 0, 0, 0, 0}
	h.Write(header)
	return h.Sum(header)
}

// ignores says which paths on disk a commit ignores.
type ignores struct {
	files, folders map[string]bool
	// named returns the folders that git names as ignored without what is in them.
	named func(ctx context.Context) map[string]bool
}

func (i *ignores) file(p string) bool {
	if i.files[p] {
		return true
	}
	return under(i.folders, p)
}

// folder reports whether a folder is in one that a rule of the commit ignores as a
// whole, or is one.
func (i *ignores) folder(ctx context.Context, p string) bool {
	return under(i.named(ctx), p)
}

func under(folders map[string]bool, p string) bool {
	for len(folders) > 0 && p != "." && p != "/" {
		if folders[p] {
			return true
		}
		p = path.Dir(p)
	}
	return false
}

// ignores returns which paths on disk a commit ignores. Git says so, but with no
// index and with the .gitignore files of the commit alone, so that no rule that was
// added since, there or in git's own folder, hides a file.
func (c checkout) ignores(ctx context.Context, base map[string]entry) (*ignores, error) {
	rules, err := c.ignored(ctx, base)
	if err != nil {
		return nil, err
	}
	list := func(ctx context.Context, more ...string) (string, error) {
		// Git reads the rules and an index from files. It gets ones that have no name any
		// more, so that nobody can write to them who did not open them in that instant.
		rules, err := unnamed([]byte(rules))
		if err != nil {
			return "", err
		}
		defer rules.Close()
		index, err := unnamed(emptyIndex(len(c.head)))
		if err != nil {
			return "", err
		}
		defer index.Close()
		args := append([]string{"ls-files", "--others", "--ignored", "--exclude-from=/dev/stdin", "--full-name", "-z"}, more...)
		return c.gitWith(ctx, rules, index, []string{"GIT_INDEX_FILE=/dev/fd/3"}, args...)
	}
	out, err := list(ctx)
	if err != nil {
		return nil, err
	}
	// Git names a folder that it does not look into, such as a repository of its own.
	i := &ignores{files: make(map[string]bool), folders: make(map[string]bool)}
	for p := range strings.SplitSeq(out, "\x00") {
		if folder, ok := strings.CutSuffix(p, "/"); ok {
			i.folders[folder] = true
		} else {
			i.files[p] = true
		}
	}
	var named map[string]bool
	i.named = func(ctx context.Context) map[string]bool {
		if named != nil {
			return named
		}
		named = make(map[string]bool)
		out, err := list(ctx, "--directory")
		if err != nil {
			return named
		}
		// Asked for folders, git names one that a rule ignores and nothing in it. One
		// in which all happens to be ignored it names with what is in it.
		all := strings.Split(out, "\x00")
		slices.Sort(all)
		for n, p := range all {
			folder, ok := strings.CutSuffix(p, "/")
			if ok && (n+1 == len(all) || !strings.HasPrefix(all[n+1], p)) {
				named[folder] = true
			}
		}
		return named
	}
	return i, nil
}

// ignored returns the rules of all .gitignore files of a commit as one file of rules
// for its root, those of folders further down last, as they count for more.
func (c checkout) ignored(ctx context.Context, base map[string]entry) (string, error) {
	var files []string
	for p, e := range base {
		if path.Base(p) == ".gitignore" && e.mode != modeLink && e.mode != modeSubmodule {
			files = append(files, p)
		}
	}
	if len(files) == 0 {
		return "", nil
	}
	slices.SortFunc(files, func(a, b string) int {
		if d := strings.Count(a, "/") - strings.Count(b, "/"); d != 0 {
			return d
		}
		return strings.Compare(a, b)
	})
	ids := make([]string, len(files))
	for i, p := range files {
		ids[i] = base[p].id
	}
	read, err := c.objects(ctx, ids)
	if err != nil {
		return "", err
	}
	var rules strings.Builder
	for i, o := range read {
		if o.kind != "blob" {
			return "", fmt.Errorf("%s is not a file of a commit", ids[i])
		}
		rules.WriteString(rooted(path.Dir(files[i]), string(o.data)))
	}
	return rules.String(), nil
}

// rooted rewrites the rules of a .gitignore file in a folder so that they mean the
// same in one at the root.
func rooted(folder, rules string) string {
	if folder == "." {
		return rules + "\n"
	}
	prefix := "/" + strings.NewReplacer(`\`, `\\`, "*", `\*`, "?", `\?`, "[", `\[`).Replace(folder) + "/"
	var out strings.Builder
	for line := range strings.SplitSeq(rules, "\n") {
		line = strings.TrimSuffix(line, "\r")
		if strings.TrimSpace(line) == "" || strings.HasPrefix(line, "#") {
			continue
		}
		rule, not := strings.CutPrefix(line, "!")
		if not {
			out.WriteString("!")
		}
		// One with a slash before its end is from its folder, and any other for all below it.
		if strings.Contains(strings.TrimSuffix(strings.TrimRight(rule, " "), "/"), "/") {
			out.WriteString(prefix + strings.TrimPrefix(rule, "/") + "\n")
		} else {
			out.WriteString(prefix + "**/" + rule + "\n")
		}
	}
	return out.String()
}
