package domain

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"slices"
	"strings"
	"testing"
)

// An error left out would be an unknown one to every client of another
// process, with nothing to say so.
func TestEveryErrorTheDomainNamesIsANamedError(t *testing.T) {
	pkgs, err := parser.ParseDir(token.NewFileSet(), ".", func(f fs.FileInfo) bool {
		return !strings.HasSuffix(f.Name(), "_test.go")
	}, 0)
	if err != nil {
		t.Fatal(err)
	}
	var declared []string
	for _, pkg := range pkgs {
		for _, f := range pkg.Files {
			for _, d := range f.Decls {
				gen, ok := d.(*ast.GenDecl)
				if !ok || gen.Tok != token.VAR {
					continue
				}
				for _, spec := range gen.Specs {
					for _, name := range spec.(*ast.ValueSpec).Names {
						if strings.HasPrefix(name.Name, "Err") {
							declared = append(declared, name.Name)
						}
					}
				}
			}
		}
	}
	if named := len(NamedErrors()); len(declared) != named {
		slices.Sort(declared)
		t.Errorf("the package declares %d errors, %v, and NamedErrors has %d", len(declared), declared, named)
	}
	words := map[string]bool{}
	for _, err := range NamedErrors() {
		if words[err.Error()] {
			t.Errorf("two named errors read %q, so one would be taken for the other", err)
		}
		words[err.Error()] = true
	}
}
