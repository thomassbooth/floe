package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

type platform struct{ os, arch string }

type module struct {
	path, version string
	// dirs are the module's root and each directory between it and a compiled
	// package, as code copied from elsewhere can have a license of its own.
	root string
	dirs []string
}

// releasePlatforms reads the platforms from GoReleaser's settings, so that a
// new one there cannot be forgotten here.
func releasePlatforms(file string) ([]platform, error) {
	raw, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	list := func(key string) ([]string, error) {
		found := regexp.MustCompile(`(?m)^ +`+key+`: \[([a-z0-9, ]+)\]$`).FindAllSubmatch(raw, -1)
		if len(found) != 1 {
			return nil, fmt.Errorf("%s has to have one line such as \"%s: [a, b]\", but has %d", file, key, len(found))
		}
		return strings.Split(strings.ReplaceAll(string(found[0][1]), " ", ""), ","), nil
	}
	systems, err := list("goos")
	if err != nil {
		return nil, err
	}
	archs, err := list("goarch")
	if err != nil {
		return nil, err
	}
	var platforms []platform
	for _, system := range systems {
		for _, arch := range archs {
			platforms = append(platforms, platform{system, arch})
		}
	}
	return platforms, nil
}

// compiledModules returns the modules that pkg is built from on any of the
// platforms, sorted by path. Modules that only tests need are not among them.
func compiledModules(pkg string, platforms []platform) ([]module, error) {
	found := map[string]*module{}
	for _, p := range platforms {
		out, err := goTool([]string{"CGO_ENABLED=0", "GOOS=" + p.os, "GOARCH=" + p.arch, "GOFLAGS=", "GOWORK=off"},
			"list", "-deps", "-json=Dir,Module", pkg)
		if err != nil {
			return nil, err
		}
		if err := addModules(found, out); err != nil {
			return nil, err
		}
	}
	var modules []module
	for _, m := range found {
		slices.Sort(m.dirs)
		modules = append(modules, *m)
	}
	slices.SortFunc(modules, func(a, b module) int { return strings.Compare(a.path, b.path) })
	return modules, nil
}

func addModules(found map[string]*module, list []byte) error {
	dec := json.NewDecoder(strings.NewReader(string(list)))
	for {
		var p struct {
			Dir    string
			Module *struct {
				Path, Version, Dir string
				Main               bool
				Replace            *struct{ Path, Version string }
			}
		}
		if err := dec.Decode(&p); errors.Is(err, io.EOF) {
			return nil
		} else if err != nil {
			return err
		}
		if p.Module == nil || p.Module.Main {
			continue
		}
		path, version := p.Module.Path, p.Module.Version
		if r := p.Module.Replace; r != nil {
			path, version = path+" => "+r.Path, r.Version
		}
		m := found[path]
		if m == nil {
			m = &module{path: path, version: version, root: p.Module.Dir}
			found[path] = m
		}
		for dir := p.Dir; ; dir = filepath.Dir(dir) {
			if !slices.Contains(m.dirs, dir) {
				m.dirs = append(m.dirs, dir)
			}
			if dir == m.root || dir == filepath.Dir(dir) {
				break
			}
		}
	}
}

// releaseGoVersion returns the Go that releases are built with, which is the
// one that go.mod names and not always the one that runs here.
func releaseGoVersion() (string, error) {
	out, err := goTool(nil, "mod", "edit", "-json")
	if err != nil {
		return "", err
	}
	var mod struct{ Go, Toolchain string }
	if err := json.Unmarshal(out, &mod); err != nil {
		return "", err
	}
	if mod.Toolchain != "" {
		return mod.Toolchain, nil
	}
	return "go" + mod.Go, nil
}

// checkGoText fails if the Go that releases are built with has another
// license text than texts/Go.txt. That text is kept here because a machine
// can have a newer Go, whose text may differ, or a packaged one without it.
// On those there is nothing to compare with.
func checkGoText(version string) error {
	out, err := goTool(nil, "env", "GOVERSION", "GOROOT")
	if err != nil {
		return err
	}
	running, root, _ := strings.Cut(strings.TrimSpace(string(out)), "\n")
	if running != version {
		return nil
	}
	file := filepath.Join(root, "LICENSE")
	raw, err := os.ReadFile(file)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	}
	if clean(string(raw)) != clean(goText) {
		return fmt.Errorf("the license of %s has changed; read it, then copy %s to internal/licenses/texts/Go.txt", version, file)
	}
	return nil
}

func goTool(env []string, args ...string) ([]byte, error) {
	cmd := exec.Command("go", args...)
	cmd.Env = append(os.Environ(), env...)
	cmd.Stderr = os.Stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("go %s: %w", strings.Join(args, " "), err)
	}
	return out, nil
}
