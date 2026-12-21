package terminal

import (
	"os"
	"strconv"
	"strings"
)

// processName returns the short command name of a process.
func processName(pid int) (string, bool) {
	raw, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/comm")
	if err != nil {
		return "", false
	}
	name := strings.TrimSpace(string(raw))
	return name, name != ""
}

// workingDir returns a process's current directory.
func workingDir(pid int) (string, bool) {
	dir, err := os.Readlink("/proc/" + strconv.Itoa(pid) + "/cwd")
	return dir, err == nil
}

// processArgs returns what a process was started as, from /proc. The
// environment is readable only for processes of the same user.
func processArgs(pid int) (procArgs, bool) {
	dir := "/proc/" + strconv.Itoa(pid)
	cmdline, err := os.ReadFile(dir + "/cmdline")
	if err != nil || len(cmdline) == 0 {
		return procArgs{}, false
	}
	p := procArgs{args: strings.Split(strings.TrimSuffix(string(cmdline), "\x00"), "\x00")}
	p.exe, _ = os.Readlink(dir + "/exe")
	if environ, err := os.ReadFile(dir + "/environ"); err == nil {
		p.agent = envValue(strings.Split(string(environ), "\x00"), agentEnv)
	}
	return p, true
}
