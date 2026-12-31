package machines

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func newFile(t *testing.T) *File {
	return &File{path: filepath.Join(t.TempDir(), "floe", "machines.json")}
}

func names(t *testing.T, f *File) string {
	t.Helper()
	list, err := f.Load()
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range list {
		out = append(out, e.Name+"="+e.Address)
	}
	return strings.Join(out, " ")
}

func TestMachinesAreSavedInTheOrderAdded(t *testing.T) {
	f := newFile(t)
	if got := names(t, f); got != "" {
		t.Fatalf("a missing file has %q", got)
	}
	work, err := f.Add(" me@workbox ", " work ")
	if err != nil {
		t.Fatal(err)
	}
	build, err := f.Add("buildbox", "build")
	if err != nil {
		t.Fatal(err)
	}
	if got := names(t, f); got != "work=me@workbox build=buildbox" {
		t.Errorf("saved %q", got)
	}
	if err := f.Rename(work.ID, "Work"); err != nil {
		t.Errorf("its own name in capitals: %v", err)
	}
	if err := f.SetAddress(build.ID, "10.0.0.7"); err != nil {
		t.Error(err)
	}
	if got := names(t, f); got != "Work=me@workbox build=10.0.0.7" {
		t.Errorf("saved %q", got)
	}
	if err := f.Remove(work.ID); err != nil {
		t.Error(err)
	}
	if got := names(t, f); got != "build=10.0.0.7" {
		t.Errorf("saved %q", got)
	}
	if err := f.Rename(work.ID, "x"); err == nil {
		t.Error("renamed one that is gone")
	}
}

func TestMachinesThatWouldNotWorkAreRefused(t *testing.T) {
	f := newFile(t)
	if _, err := f.Add("workbox", "workbox"); err != nil {
		t.Fatal(err)
	}
	for _, tt := range [][3]string{
		{"other", "WORKBOX", "already"},
		{"other", " ", "needs a name"},
		{"other", strings.Repeat("a", maxName+1), "at most"},
		{"other", "a\x1bb", "do not print"},
		{"-oProxyCommand=x", "x", "starts with a dash"},
		{"a b", "x", "spaces"},
		{"", "x", "name a machine"},
	} {
		if _, err := f.Add(tt[0], tt[1]); err == nil || !strings.Contains(err.Error(), tt[2]) {
			t.Errorf("%q called %q: %v, want %q", tt[0], tt[1], err, tt[2])
		}
	}
	if got := names(t, f); got != "workbox=workbox" {
		t.Errorf("saved %q", got)
	}
}

func TestAFileFloeCannotReadIsLeftAlone(t *testing.T) {
	for name, text := range map[string]string{
		"broken":        `{"version": 1, "machines": [`,
		"ends early":    `{"version": 1, "machines": [{"id":"1","name":"a","address":"x"}]}, {"id":"2","name":"b","address":"y"}]}`,
		"misspelled":    `{"version": 1, "machine": [{"id":"1","name":"a","address":"x"}]}`,
		"unknown field": `{"version": 1, "machines": [{"id":"1","name":"a","address":"x","port":22}]}`,
		"two lists":     `{"version": 1, "machines": [{"id":"1","name":"a","address":"x"}], "machines": [{"id":"2","name":"b","address":"y"}]}`,
		"two in one":    `{"version": 1, "machines": [{"id":"1","name":"a","address":"x", "id":"2","name":"b","address":"y"}]}`,
		"newer":         `{"version": 2, "machines": [], "groups": ["a"]}`,
		"no version":    `{"machines": []}`,
		"same name":     `{"version": 1, "machines": [{"id":"1","name":"a","address":"x"},{"id":"2","name":"a","address":"y"}]}`,
		"same id":       `{"version": 1, "machines": [{"id":"1","name":"a","address":"x"},{"id":"1","name":"b","address":"y"}]}`,
		"an ssh option": `{"version": 1, "machines": [{"id":"1","name":"a","address":"-oProxyCommand=x"}]}`,
	} {
		f := newFile(t)
		if err := os.MkdirAll(filepath.Dir(f.path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(f.path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := f.Load(); err == nil || !strings.Contains(err.Error(), "machines.json") {
			t.Errorf("%s: loaded with %v", name, err)
		}
		if _, err := f.Add("workbox", "workbox"); err == nil {
			t.Errorf("%s: saved over", name)
		}
		if got, _ := os.ReadFile(f.path); string(got) != text {
			t.Errorf("%s: now holds %s", name, got)
		}
	}
}

func TestFloesThatSaveAtOnceKeepEachOthersMachines(t *testing.T) {
	f := newFile(t)
	const n = 20
	var wg sync.WaitGroup
	for i := range n {
		wg.Go(func() {
			if _, err := (&File{path: f.path}).Add("box", fmt.Sprint("box", i)); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if list, _ := f.Load(); len(list) != n {
		t.Errorf("%d machines, want %d", len(list), n)
	}
}

func TestAMachineIsNamedAfterItsHost(t *testing.T) {
	for address, want := range map[string]string{
		"workbox":                        "workbox",
		" me@build.example.com ":         "build",
		"ssh://me@build.example.com:22/": "build",
		"ssh://workbox":                  "workbox",
		"me@10.0.0.7":                    "10.0.0.7",
		"build.example.com:2222":         "build",
		"ssh://me@[fe80::1]:2222":        "fe80::1",
		"fe80::1":                        "fe80::1",
	} {
		if got, err := NameFor(address); err != nil || got != want {
			t.Errorf("%s: %q, %v, want %q", address, got, err, want)
		}
	}
	if _, err := NameFor("-V"); err == nil {
		t.Error("an option was taken for a machine")
	}
}
