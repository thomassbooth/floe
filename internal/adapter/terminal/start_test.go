package terminal

import (
	"errors"
	"os"
	"syscall"
	"testing"
)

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
