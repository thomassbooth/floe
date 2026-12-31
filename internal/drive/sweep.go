package drive

import (
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
)

// sweeper kills whatever runs a floe of the folder once its input ends, as it does
// however the program that started it ends: ctrl+c and a -timeout skip every
// cleanup. It looks more than once, as a client may be starting a server just then.
const sweeper = `cat >/dev/null
for i in 1 2 3; do
	pkill -KILL -f "$SWEEP"
	sleep 0.2
done
rm -rf "$SWEEP_DIR"
# What was started until now, after which there is no floe left to start.
sleep 0.2
pkill -KILL -f "$SWEEP"`

// StartSweeper has every floe that runs from dir killed, and dir removed, once this
// program ends in whatever way. sweep does it now.
func StartSweeper(dir string) (sweep func(), err error) {
	cmd := exec.Command("/bin/sh", "-c", sweeper)
	cmd.Env = append(os.Environ(), "SWEEP="+Runs(dir), "SWEEP_DIR="+dir)
	// Out of reach of the ctrl+c that ends this program.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	in, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	return func() {
		_ = in.Close()
		_ = cmd.Wait()
	}, nil
}

// Runs matches the command line of every floe in dir or in a folder there, such as
// one that a test installs, and of no other.
func Runs(dir string) string { return filepath.Base(dir) + "/([^ ]*/)?floe" }
