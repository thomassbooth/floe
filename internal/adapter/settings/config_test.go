package settings

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestParseConfig(t *testing.T) {
	cfg, errs := ParseConfig("# Comment\n\n  animations   off  \n")
	if len(errs) > 0 {
		t.Fatal(errs)
	}
	if cfg.Animations == nil || *cfg.Animations {
		t.Fatalf("animations = %v, want off", cfg.Animations)
	}
	if cfg, _ := ParseConfig(""); cfg.Animations != nil || cfg.DimUnfocused != nil {
		t.Fatal("an empty file should leave every setting unset")
	}
	cfg, errs = ParseConfig("dim-unfocused off\n")
	if errs != nil || cfg.DimUnfocused == nil || *cfg.DimUnfocused {
		t.Fatalf("dim-unfocused = %v, %v, want off", cfg.DimUnfocused, errs)
	}
	cfg, errs = ParseConfig("notify off\n")
	if errs != nil || cfg.Notify == nil || *cfg.Notify {
		t.Fatalf("notify = %v, %v, want off", cfg.Notify, errs)
	}
	cfg, errs = ParseConfig("sidebar off\n")
	if errs != nil || cfg.Sidebar == nil || *cfg.Sidebar {
		t.Fatalf("sidebar = %v, %v, want off", cfg.Sidebar, errs)
	}
	cfg, errs = ParseConfig("agents mycoder other-agent\n")
	if errs != nil || !slices.Equal(cfg.Agents, []string{"mycoder", "other-agent"}) {
		t.Fatalf("agents = %v, %v", cfg.Agents, errs)
	}
	cfg, errs = ParseConfig("not-agents copilot pi\n")
	if errs != nil || cfg.Agents != nil || !slices.Equal(cfg.NotAgents, []string{"copilot", "pi"}) {
		t.Fatalf("not-agents = %v, agents = %v, %v", cfg.NotAgents, cfg.Agents, errs)
	}
	cfg, errs = ParseConfig("fps 120\n")
	if errs != nil || cfg.FPS == nil || *cfg.FPS != 120 {
		t.Fatalf("fps = %v, %v, want 120", cfg.FPS, errs)
	}
	cfg, errs = ParseConfig("checks 12\n")
	if errs != nil || cfg.Checks == nil || *cfg.Checks != 12 {
		t.Fatalf("checks = %v, %v, want 12", cfg.Checks, errs)
	}
}

func TestParseConfigReportsEveryLine(t *testing.T) {
	_, errs := ParseConfig("animations maybe\nanimations\nwobble on\ndim-unfocused\nfps 0\nfps 121\nfps fast\nfps\nnotify yes\nsidebar\nagents\nagents /bin/mycoder\nnot-agents\nchecks 0\nchecks 1.5\nchecks\n")
	var got []string
	for _, e := range errs {
		got = append(got, e.Error())
	}
	want := []string{
		"line 1: animations takes on or off",
		"line 2: animations takes on or off",
		`line 3: unknown setting "wobble"`,
		"line 4: dim-unfocused takes on or off",
		"line 5: fps takes a number from 1 to 120",
		"line 6: fps takes a number from 1 to 120",
		"line 7: fps takes a number from 1 to 120",
		"line 8: fps takes a number from 1 to 120",
		"line 9: notify takes on or off",
		"line 10: sidebar takes on or off",
		"line 11: agents takes the names of programs, without their directory",
		"line 12: agents takes the names of programs, without their directory",
		"line 13: not-agents takes the names of programs, without their directory",
		"line 14: checks takes a whole number from 1 on",
		"line 15: checks takes a whole number from 1 on",
		"line 16: checks takes a whole number from 1 on",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("errors:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestReadConfig(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "floe.conf")
	if cfg, errs := ReadConfig(path); cfg.Animations != nil || errs != nil {
		t.Fatalf("a missing file should be an empty config: %v, %v", cfg, errs)
	}

	os.WriteFile(path, []byte("animations off\nnope\n"), 0o644)
	cfg, errs := ReadConfig(path)
	if cfg.Animations != nil {
		t.Error("a broken file should not be used at all")
	}
	if len(errs) != 1 || errs[0].Error() != `floe.conf line 2: unknown setting "nope"` {
		t.Errorf("errs = %v", errs)
	}
}

func TestParseConfigReadsTheSettingsForSandboxes(t *testing.T) {
	cfg, errs := ParseConfig("sandbox agents\nsandbox-gate off\nsandbox-clipboard on\nsandbox-program /opt/my tools/fsb\n")
	if errs != nil || cfg.Sandbox != SandboxAgents || cfg.SandboxGate == nil || *cfg.SandboxGate || cfg.SandboxClipboard == nil || !*cfg.SandboxClipboard || cfg.SandboxProgram != "/opt/my tools/fsb" {
		t.Fatalf("read %+v, %v", cfg, errs)
	}
	if cfg, errs := ParseConfig(""); errs != nil || cfg.Sandbox != "" || cfg.SandboxGate != nil || cfg.SandboxClipboard != nil || cfg.SandboxProgram != "" {
		t.Errorf("a file that says nothing of sandboxes is read as %+v, %v", cfg, errs)
	}
	for _, line := range []string{"sandbox", "sandbox yes", "sandbox all agents", "sandbox-gate maybe", "sandbox-clipboard", "sandbox-program fsb", "sandbox-program"} {
		if cfg, errs := ParseConfig(line + "\n"); len(errs) != 1 || cfg.Sandbox != "" || cfg.SandboxProgram != "" {
			t.Errorf("%q is read as %+v, %v", line, cfg, errs)
		}
	}
}
