package terminal

import (
	"errors"
	"os"
	"runtime"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/thomassbooth/floe/internal/domain"
)

// growStack leaves a goroutine with a stack that the garbage collector then moves
// to a smaller one, which is what an address on it has to outlast.
//
//go:noinline
func growStack(n int) byte {
	var pad [1024]byte
	if n > 0 {
		pad[n] = growStack(n - 1)
	}
	return pad[n]
}

// A window that got the end of another terminal would not open, or would take over
// that one, such as the terminal that floe itself is in.
func TestBothEndsAreOfTheSameTerminalWhateverGoDoesMeanwhile(t *testing.T) {
	t.Parallel()
	end := time.Now().Add(300 * time.Millisecond)
	var opening sync.WaitGroup
	for range 4 {
		opening.Go(func() {
			for width := 1; time.Now().Before(end); width = width%200 + 1 {
				growStack(16)
				ours, theirs, err := openTerminal()
				if errors.Is(err, errRedriveOpen) {
					continue
				}
				if err != nil {
					t.Errorf("the terminal did not open: %v", err)
					return
				}
				setSize(ours, domain.Size{W: width, H: 5})
				got := terminalWidth(theirs)
				_, _ = ours.Close(), theirs.Close()
				if got != width {
					t.Errorf("a terminal made %d wide is %d wide at the program's end, %s", width, got, theirs.Name())
					return
				}
			}
		})
	}
	for time.Now().Before(end) {
		runtime.GC()
	}
	opening.Wait()
}

// About one in 5000 opens fails so while 18 go on at once, too few to wait for.
func TestATerminalThatMacOSShouldHaveOpenedAgainIsOpenedAgain(t *testing.T) {
	t.Parallel()
	if got := errRedriveOpen.Error(); got != "errno -6" {
		t.Fatalf("the error is %q", got)
	}
	opened := new(os.File)
	for name, tc := range map[string]struct {
		fails []error
		want  error
		tries int
	}{
		"at once":           {nil, nil, 1},
		"after two races":   {[]error{errRedriveOpen, &os.PathError{Err: errRedriveOpen}}, nil, 3},
		"any other failure": {[]error{errRedriveOpen, syscall.ENXIO}, syscall.ENXIO, 2},
	} {
		tries := 0
		f, err := redriven(func() (*os.File, error) {
			tries++
			if tries <= len(tc.fails) {
				return nil, tc.fails[tries-1]
			}
			return opened, nil
		})
		if !errors.Is(err, tc.want) || (f == opened) != (tc.want == nil) || tries != tc.tries {
			t.Errorf("%s: got %v, %v after %d tries, want %v after %d", name, f, err, tries, tc.want, tc.tries)
		}
	}
}
