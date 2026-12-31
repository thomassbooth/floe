// Package archtest holds floe's packages to their layers: imports only go down, and each
// package imports no more than its rule lists. It reads the source itself, so that one run
// covers the files of every platform and build tag, and the tests.
package archtest

import (
	"fmt"
	"go/parser"
	"go/token"
	"io/fs"
	"maps"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

const (
	module = "github.com/thomassbooth/floe"
	top    = "../.."
)

// uses are the import paths of a package, those of the project without the module's.
type uses struct {
	code, tests map[string]bool
}

func TestImportsKeepToTheLayers(t *testing.T) {
	pkgs, err := readImports(top)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range problems(rules, pkgs) {
		t.Error(p)
	}
}

// readImports reads what each package below dir imports. Like the go tool, it leaves out
// directories such as .claude, which can hold copies of the project.
func readImports(dir string) (map[string]uses, error) {
	pkgs := map[string]uses{}
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		switch {
		case err != nil:
			return err
		case d.IsDir() && path != dir && (strings.HasPrefix(d.Name(), ".") || strings.HasPrefix(d.Name(), "_") || d.Name() == "testdata"):
			return filepath.SkipDir
		case d.IsDir() || filepath.Ext(path) != ".go":
			return nil
		}
		file, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.ImportsOnly)
		if err != nil {
			return err
		}
		name, err := filepath.Rel(dir, filepath.Dir(path))
		if err != nil {
			return err
		}
		name = filepath.ToSlash(name)
		if _, ok := pkgs[name]; !ok {
			pkgs[name] = uses{code: map[string]bool{}, tests: map[string]bool{}}
		}
		into := pkgs[name].code
		if strings.HasSuffix(path, "_test.go") {
			into = pkgs[name].tests
		}
		for _, imp := range file.Imports {
			dep, err := strconv.Unquote(imp.Path.Value)
			if err != nil {
				return err
			}
			into[strings.TrimPrefix(dep, module+"/")] = true
		}
		return nil
	})
	return pkgs, err
}

// problems says what breaks the rules, and which rules are wrong or out of date.
func problems(rules map[string]rule, pkgs map[string]uses) []string {
	var out []string
	say := func(format string, args ...any) { out = append(out, fmt.Sprintf(format, args...)) }
	is := func(pkg string) string { return fmt.Sprintf("%s (%s)", pkg, layers[rules[pkg].layer].name) }
	for _, name := range slices.Sorted(maps.Keys(rules)) {
		r, used := rules[name], pkgs[name]
		if used.code == nil {
			say("%s has a rule but no Go files", name)
			continue
		}
		listed := func(dep string) bool {
			if _, ok := rules[dep]; !ok {
				say("the rule of %s lists %s, which has none itself", name, dep)
				return false
			}
			if !used.code[dep] {
				say("the rule of %s lists %s, which it does not import: remove it", name, dep)
			}
			return true
		}
		for _, dep := range r.imports {
			if listed(dep) && rules[dep].layer == r.layer {
				say("the rule of %s lists %s as a lower layer, but both are in %s: it goes in sideways, with a reason", name, dep, layers[r.layer].name)
			}
		}
		for _, dep := range slices.Sorted(maps.Keys(r.sideways)) {
			if listed(dep) && rules[dep].layer < r.layer {
				say("the rule of %s lists %s as sideways, but that is a lower layer: it goes in imports", name, dep)
			}
			if strings.TrimSpace(r.sideways[dep]) == "" {
				say("the rule of %s gives no reason to import %s", name, dep)
			}
		}
		for _, lib := range r.libraries {
			// A package of tests alone has its libraries for those.
			if !used.code[lib] && (len(used.code) > 0 || !used.tests[lib]) {
				say("the rule of %s lists %s, which it does not import: remove it", name, lib)
			}
		}
	}
	for _, name := range slices.Sorted(maps.Keys(pkgs)) {
		r, ok := rules[name]
		if !ok {
			say("%s has no rule: give it a layer in internal/archtest/rules_test.go", name)
			continue
		}
		check := func(imports map[string]bool, tests bool) {
			who := is(name)
			if tests {
				who = "a test of " + who
			}
			for _, dep := range slices.Sorted(maps.Keys(imports)) {
				to, ours := rules[dep]
				_, beside := r.sideways[dep]
				switch {
				case dep == name:
				case ours && to.layer > r.layer:
					say("%s must not import %s: imports only go down", who, is(dep))
				case ours && !tests && !beside && !slices.Contains(r.imports, dep):
					say("%s imports %s, which its rule does not list", who, is(dep))
				case !ours && strings.Contains(strings.Split(dep, "/")[0], ".") && !slices.Contains(r.libraries, dep):
					say("%s imports the library %s, which its rule does not list", who, dep)
				case !ours && !tests && r.layer < system && reachesSystem(dep):
					say("%s must not import %s: files, processes and the network are for the layers above the service", who, dep)
				}
			}
		}
		check(pkgs[name].code, false)
		check(pkgs[name].tests, true)
	}
	return out
}

// reachesSystem reports whether a package of the standard library is for files, processes
// or the network. Others under net, such as net/url, only work with text.
func reachesSystem(dep string) bool {
	first, _, _ := strings.Cut(dep, "/")
	return first == "os" || first == "syscall" || first == "plugin" || first == "unsafe" ||
		dep == "net" || slices.ContainsFunc([]string{"net/http", "net/rpc", "net/smtp"}, func(p string) bool {
		return dep == p || strings.HasPrefix(dep, p+"/")
	})
}

// It tries every pair of layers and every way to list an import, so that no later way to
// make an exception lets one through.
func TestNoRuleAllowsAnImportThatGoesUp(t *testing.T) {
	for own := range layers {
		for to := range layers {
			for listed, r := range map[string]rule{
				"unlisted": {layer: own},
				"imports":  {layer: own, imports: []string{"to"}},
				"sideways": {layer: own, sideways: map[string]string{"to": "it has to"}},
			} {
				for _, tests := range []bool{false, true} {
					from := uses{code: map[string]bool{}, tests: map[string]bool{}}
					if tests {
						from.tests["to"] = true
					} else {
						from.code["to"] = true
					}
					got := problems(map[string]rule{"from": r, "to": {layer: to}}, map[string]uses{"from": from, "to": {code: map[string]bool{}}})
					told := slices.ContainsFunc(got, func(p string) bool { return strings.HasSuffix(p, "imports only go down") })
					if told != (to > own) {
						t.Errorf("%s imports %s, %s, tests %v: %q", layers[own].name, layers[to].name, listed, tests, got)
					}
				}
			}
		}
	}
}

func TestEachBreachOfTheLayersIsTold(t *testing.T) {
	set := func(deps ...string) map[string]bool {
		m := map[string]bool{}
		for _, d := range deps {
			m[d] = true
		}
		return m
	}
	for name, tc := range map[string]struct {
		change func(rules map[string]rule, pkgs map[string]uses)
		want   string // "" if nothing is wrong
	}{
		"nothing": {func(map[string]rule, map[string]uses) {}, ""},
		"up": {func(_ map[string]rule, pkgs map[string]uses) { pkgs["m"].code["a"] = true },
			"m (Model) must not import a (Adapters): imports only go down"},
		"a test up": {func(_ map[string]rule, pkgs map[string]uses) { pkgs["m"].tests["a"] = true },
			"a test of m (Model) must not import a (Adapters): imports only go down"},
		"a test down or sideways": {func(_ map[string]rule, pkgs map[string]uses) {
			pkgs["a"].tests["b"], pkgs["a"].tests["q"], pkgs["a"].tests["a"] = true, true, true
		}, ""},
		"down unlisted": {func(_ map[string]rule, pkgs map[string]uses) { pkgs["a"].code["q"] = true },
			"a (Adapters) imports q (Base), which its rule does not list"},
		"sideways unlisted": {func(_ map[string]rule, pkgs map[string]uses) { pkgs["b"].code["a"] = true },
			"b (Adapters) imports a (Adapters), which its rule does not list"},
		"sideways as if down": {func(rules map[string]rule, pkgs map[string]uses) {
			pkgs["b"].code["a"] = true
			rules["b"] = rule{layer: adapters, imports: []string{"a"}}
		}, "the rule of b lists a as a lower layer, but both are in Adapters: it goes in sideways, with a reason"},
		"down as if sideways": {func(rules map[string]rule, pkgs map[string]uses) {
			pkgs["b"].code["m"] = true
			rules["b"] = rule{layer: adapters, sideways: map[string]string{"m": "it has to"}}
		}, "the rule of b lists m as sideways, but that is a lower layer: it goes in imports"},
		"sideways without a reason": {func(rules map[string]rule, pkgs map[string]uses) {
			pkgs["b"].code["a"] = true
			rules["b"] = rule{layer: adapters, sideways: map[string]string{"a": " "}}
		}, "the rule of b gives no reason to import a"},
		"a library unlisted": {func(_ map[string]rule, pkgs map[string]uses) { pkgs["b"].code["x.org/lib"] = true },
			"b (Adapters) imports the library x.org/lib, which its rule does not list"},
		"a library of tests unlisted": {func(_ map[string]rule, pkgs map[string]uses) { pkgs["b"].tests["x.org/lib"] = true },
			"a test of b (Adapters) imports the library x.org/lib, which its rule does not list"},
		"the system": {func(_ map[string]rule, pkgs map[string]uses) { pkgs["m"].code["os/exec"] = true },
			"m (Model) must not import os/exec: files, processes and the network are for the layers above the service"},
		"the network": {func(_ map[string]rule, pkgs map[string]uses) { pkgs["m"].code["net/http/httptest"] = true },
			"m (Model) must not import net/http/httptest: files, processes and the network are for the layers above the service"},
		"addresses as text":    {func(_ map[string]rule, pkgs map[string]uses) { pkgs["m"].code["net/url"] = true }, ""},
		"the system in a test": {func(_ map[string]rule, pkgs map[string]uses) { pkgs["m"].tests["os"] = true }, ""},
		"an import that is gone": {func(_ map[string]rule, pkgs map[string]uses) { delete(pkgs["a"].code, "m") },
			"the rule of a lists m, which it does not import: remove it"},
		"an import only of its tests": {func(_ map[string]rule, pkgs map[string]uses) {
			delete(pkgs["a"].code, "m")
			pkgs["a"].tests["m"] = true
		}, "the rule of a lists m, which it does not import: remove it"},
		"a library that is gone": {func(_ map[string]rule, pkgs map[string]uses) { delete(pkgs["a"].code, "x.org/lib") },
			"the rule of a lists x.org/lib, which it does not import: remove it"},
		"a package without a rule": {func(_ map[string]rule, pkgs map[string]uses) { pkgs["n"] = uses{code: set()} },
			"n has no rule: give it a layer in internal/archtest/rules_test.go"},
		"a rule without a package": {func(rules map[string]rule, _ map[string]uses) { rules["n"] = rule{} },
			"n has a rule but no Go files"},
	} {
		rules := map[string]rule{
			"q": {layer: base},
			"m": {layer: model},
			"a": {layer: adapters, imports: []string{"m"}, libraries: []string{"x.org/lib"}},
			"b": {layer: adapters},
			"t": {layer: tools, libraries: []string{"x.org/lib"}},
		}
		pkgs := map[string]uses{
			"q": {code: set("sync"), tests: set()},
			"m": {code: set("strings"), tests: set()},
			"a": {code: set("m", "os", "x.org/lib"), tests: set()},
			"b": {code: set("net"), tests: set()},
			"t": {code: set(), tests: set("b", "x.org/lib")},
		}
		tc.change(rules, pkgs)
		var want []string
		if tc.want != "" {
			want = []string{tc.want}
		}
		if got := problems(rules, pkgs); !slices.Equal(got, want) {
			t.Errorf("%s:\n got %q\nwant %q", name, got, want)
		}
	}
}
