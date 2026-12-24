// Package profile records what this process spends its time on.
package profile

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime/pprof"
	"runtime/trace"
	"sync"
	"syscall"
	"time"

	"github.com/thomassbooth/floe/internal/stage"
)

var busy sync.Mutex

// Record profiles this process for d, or until ctx is done, into files in dir
// named after process.
func Record(ctx context.Context, dir, process string, d time.Duration) stage.Recording {
	r := stage.Recording{Process: process}
	if !busy.TryLock() {
		r.Err = "already recording a profile"
		return r
	}
	defer busy.Unlock()
	if err := record(ctx, dir, d, &r); err != nil {
		r.Err = err.Error()
	}
	return r
}

func record(ctx context.Context, dir string, d time.Duration, r *stage.Recording) (err error) {
	create := func(suffix string) (*os.File, error) {
		f, err := os.OpenFile(filepath.Join(dir, r.Process+suffix), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if err != nil {
			return nil, fmt.Errorf("record a profile: %w", err)
		}
		r.Files = append(r.Files, f.Name())
		return f, nil
	}
	cpu, err := create(".cpu.pprof")
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, cpu.Close()) }()
	events, err := create(".trace")
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, events.Close()) }()

	if err := pprof.StartCPUProfile(cpu); err != nil {
		return fmt.Errorf("record a profile: %w", err)
	}
	defer pprof.StopCPUProfile()
	if err := trace.Start(events); err != nil {
		return fmt.Errorf("record a trace: %w", err)
	}
	defer trace.Stop()

	stage.Start()
	start, used := time.Now(), cpuTime()
	select {
	case <-time.After(d):
	case <-ctx.Done():
	}
	r.Took, r.CPU = time.Since(start), cpuTime()-used
	r.Timings = stage.Stop()
	return nil
}

func cpuTime() time.Duration {
	var u syscall.Rusage
	if syscall.Getrusage(syscall.RUSAGE_SELF, &u) != nil {
		return 0
	}
	return time.Duration(u.Utime.Nano() + u.Stime.Nano())
}
