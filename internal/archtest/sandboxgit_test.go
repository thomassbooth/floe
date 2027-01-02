package archtest

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// For a sandbox, floe runs and writes git only in the repository that whoever makes
// sandboxes vouches for: worktree.held is the one way there. These are all the places
// where git is started, each with why it cannot be reached for a sandbox without that
// check. A new one fails TestGitIsStartedOnlyWhereASandboxIsMinded until it is listed
// here, which is the moment to see that it minds the sandbox too.
var startsGit = map[string]string{
	"trees.git":        "asks held for a sandbox",
	"checkout.gitWith": "asks held for a sandbox",
	"plainGit":         "refuses for a sandbox",
	"own.git":          "runs in an empty repository of floe's own",
	"tryGit":           "runs in a folder that it made, to try git itself",
}

// mindsSandbox are those of startsGit that find the repository by the folder, with what
// each has to call before it may do so.
var mindsSandbox = map[string]string{"trees.git": "held", "checkout.gitWith": "held", "plainGit": "sandboxed"}

// ownGit are the calls from outside the adapter of what runs git as the user's own does,
// by the .git that it finds and with the repository's hooks and filters, and the calls by
// which the commands reach that through their port, cli.Worktrees. A sandbox can
// write all of that, so each is one that cannot be for a sandbox, and says why.
var ownGit = map[string]string{
	"cmd/floe/server.go newTrees NewGit":                        "the adapter itself, with the one check",
	"cmd/floe/commandline.go repositoryOf Held":                 "the answer of the one check",
	"cmd/floe/commandline.go gitWorktrees.Ensure Ensure":        "the port by which the commands reach git: each of their calls is below",
	"cmd/floe/commandline.go gitWorktrees.Undo Undo":            "the same port",
	"cmd/floe/commandline.go gitWorktrees.Root Root":            "the same port",
	"cmd/floe/commandline.go gitWorktrees.Inside Inside":        "the same port",
	"internal/adapter/cli/agent_start.go App.startAgent Ensure": "only once the server has said that the window is in no sandbox, or inside one with its git",
	"internal/adapter/cli/job_apply.go worktrees.make Ensure":   "only for a job outside a sandbox: the server makes those of one inside",
	"internal/adapter/cli/job_apply.go worktrees.undo Undo":     "removes what make made",
	"internal/adapter/cli/job_apply.go applyInside Inside":      "inside a sandbox, with its git",
	"internal/adapter/cli/job_apply.go applyInside Root":        "inside a sandbox, with its git",
	"internal/adapter/cli/job_save.go placeOf Root":             "only where no sandbox has a part",
	"internal/adapter/cli/job_save.go placeOf Inside":           "only where no sandbox has a part",
}

// sources calls do for each file of floe that is no test, with its path from the root.
func sources(t *testing.T, do func(rel string, file *ast.File)) {
	t.Helper()
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	files := token.NewFileSet()
	for _, top := range []string{"cmd", "internal"} {
		err := filepath.WalkDir(filepath.Join(root, top), func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return err
			}
			rel, _ := filepath.Rel(root, path)
			// These try floe out and are no part of it.
			if strings.HasPrefix(rel, "internal/drive/") || strings.HasPrefix(rel, "internal/licenses/") {
				return nil
			}
			file, err := parser.ParseFile(files, path, nil, 0)
			if err != nil {
				return err
			}
			do(filepath.ToSlash(rel), file)
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
}

// funcs calls do for each function of a file, by its name with that of its receiver.
func funcs(file *ast.File, do func(name string, body *ast.BlockStmt)) {
	for _, d := range file.Decls {
		f, ok := d.(*ast.FuncDecl)
		if !ok || f.Body == nil {
			continue
		}
		name := f.Name.Name
		if f.Recv != nil && len(f.Recv.List) == 1 {
			of := f.Recv.List[0].Type
			if star, ok := of.(*ast.StarExpr); ok {
				of = star.X
			}
			if id, ok := of.(*ast.Ident); ok {
				name = id.Name + "." + name
			}
		}
		do(name, f.Body)
	}
}

// calls returns the calls in a body of a function of a package, as the file names it.
func calls(body ast.Node, pkg string) (names []string, args [][]ast.Expr) {
	ast.Inspect(body, func(n ast.Node) bool {
		var sel *ast.SelectorExpr
		var with []ast.Expr
		switch n := n.(type) {
		case *ast.CallExpr:
			sel, _ = n.Fun.(*ast.SelectorExpr)
			with = n.Args
		case *ast.CompositeLit:
			sel, _ = n.Type.(*ast.SelectorExpr)
		}
		if sel != nil {
			if id, ok := sel.X.(*ast.Ident); ok && id.Name == pkg {
				names, args = append(names, sel.Sel.Name), append(args, with)
			}
		}
		return true
	})
	return names, args
}

// imported is the name that a file has for a package, or "".
func imported(file *ast.File, path string) string {
	for _, i := range file.Imports {
		if p, _ := strconv.Unquote(i.Path.Value); p == path {
			if i.Name != nil {
				return i.Name.Name
			}
			return filepath.Base(path)
		}
	}
	return ""
}

func TestGitIsStartedOnlyWhereASandboxIsMinded(t *testing.T) {
	const adapter = "internal/adapter/worktree/"
	found := map[string]bool{}
	sources(t, func(rel string, file *ast.File) {
		exec := imported(file, "os/exec")
		if exec == "" {
			return
		}
		inAdapter := strings.HasPrefix(rel, adapter)
		funcs(file, func(name string, body *ast.BlockStmt) {
			names, args := calls(body, exec)
			for i, call := range names {
				if call != "Command" && call != "CommandContext" {
					continue
				}
				program := args[i][0]
				if call == "CommandContext" {
					program = args[i][1]
				}
				lit, ok := program.(*ast.BasicLit)
				switch {
				case !inAdapter && ok && lit.Value == `"git"`:
					t.Errorf("%s: %s starts git. Only %s does, so that no git for a sandbox gets past its one check", rel, name, adapter)
				case inAdapter && (!ok || lit.Value != `"git"`):
					t.Errorf("%s: %s starts a program that is not plainly git", rel, name)
				case inAdapter && startsGit[name] == "":
					t.Errorf("%s: %s starts git and is not in startsGit. Have it go through trees.git or checkout.gitWith, which ask held for a sandbox, or list it there with why no sandbox reaches it", rel, name)
				case inAdapter:
					found[name] = true
				}
			}
			if must := mindsSandbox[name]; inAdapter && must != "" {
				minds := false
				ast.Inspect(body, func(n ast.Node) bool {
					if c, ok := n.(*ast.CallExpr); ok {
						if id, ok := c.Fun.(*ast.Ident); ok && id.Name == must {
							minds = true
						}
					}
					return true
				})
				if !minds {
					t.Errorf("%s: %s no longer calls %s, by which it minds a sandbox", rel, name, must)
				}
			}
		})
	})
	for name := range startsGit {
		if !found[name] {
			t.Errorf("%s is in startsGit and starts no git: take it out", name)
		}
	}
}

func TestTheUsersOwnGitIsCalledOnlyWhereNoSandboxIs(t *testing.T) {
	// These run no git and are free to all.
	pure := []string{"Dir", "Slug", "Result"}
	found := map[string]bool{}
	sources(t, func(rel string, file *ast.File) {
		pkg := imported(file, module+"/internal/adapter/worktree")
		if pkg == "" && !strings.HasPrefix(rel, "internal/adapter/cli/") {
			return
		}
		funcs(file, func(name string, body *ast.BlockStmt) {
			names, _ := calls(body, pkg)
			names = append(names, byPort(body)...)
			for _, call := range names {
				if slices.Contains(pure, call) {
					continue
				}
				site := rel + " " + name + " " + call
				if ownGit[site] == "" {
					t.Errorf("%s calls worktree.%s and is not in ownGit. For a window or a job in a sandbox the server makes and asks all of git, by TreeRequest or PlantTree: list this call only if no sandbox can reach it, with why", rel+" "+name, call)
				}
				found[site] = true
			}
		})
	})
	for site := range ownGit {
		if !found[site] {
			t.Errorf("%q is in ownGit and is no call any more: take it out", site)
		}
	}
}

// byPort returns the calls in a body of the port by which the commands reach git: those of
// a field called Worktrees, or of git, as the worktrees of a job have it.
func byPort(body ast.Node) (names []string) {
	ast.Inspect(body, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		method, ok := call.Fun.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		if port, ok := method.X.(*ast.SelectorExpr); ok && (port.Sel.Name == "Worktrees" || port.Sel.Name == "git") {
			names = append(names, method.Sel.Name)
		}
		return true
	})
	return names
}
