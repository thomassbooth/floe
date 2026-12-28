// Command licenses writes THIRD_PARTY_LICENSES: the license texts and notices
// of Go and of every module that is compiled into a released floe. Run it
// from the root of the repository, as "make licenses" does. With -check it
// only reports whether the file is up to date.
package main

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"os"
)

const output = "THIRD_PARTY_LICENSES"

func main() {
	check := flag.Bool("check", false, "fail if "+output+" is out of date, instead of writing it")
	flag.Parse()
	if err := run(*check); err != nil {
		fmt.Fprintln(os.Stderr, "licenses:", err)
		os.Exit(1)
	}
}

func run(check bool) error {
	goVersion, err := releaseGoVersion()
	if err != nil {
		return err
	}
	if err := checkGoText(goVersion); err != nil {
		return err
	}
	platforms, err := releasePlatforms(".goreleaser.yaml")
	if err != nil {
		return err
	}
	modules, err := compiledModules("./cmd/floe", platforms)
	if err != nil {
		return err
	}
	components := []component{{name: "Go", version: goVersion, kinds: []string{"BSD-3-Clause"}, texts: []text{{"LICENSE", clean(goText)}}}}
	var problems []error
	for _, m := range modules {
		c, err := describe(m)
		problems = append(problems, err)
		components = append(components, c)
	}
	if err := errors.Join(append(problems, checkPorted(modules))...); err != nil {
		return err
	}

	want := render(components)
	if !check {
		return os.WriteFile(output, want, 0o644)
	}
	have, err := os.ReadFile(output)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if !bytes.Equal(have, want) {
		return errors.New(output + " does not match what floe is built from; run: make licenses")
	}
	return nil
}
