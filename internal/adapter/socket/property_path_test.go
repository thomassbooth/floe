package socket

import (
	"path/filepath"
	"strings"
	"testing"
)

// A path of any length either works, from the lock to a connection, or is refused with
// what to do about it, up to the very limit of the system.
func TestPropertyAPathWorksOrIsRefusedWithAdvice(t *testing.T) {
	base := filepath.Dir(filepath.Dir(socketPath(t)))
	for length := maxPath - 6; length <= maxPath+6; length++ {
		pad := length - len(base) - len("//s.sock")
		if pad < 1 {
			t.Skipf("the temporary directory %s is too long", base)
		}
		path := filepath.Join(base, strings.Repeat("d", pad), "s.sock")
		if len(path) != length {
			t.Fatalf("%s is %d bytes, want %d", path, len(path), length)
		}
		lock, err := Acquire(path)
		if length > maxPath {
			if err == nil || !strings.Contains(err.Error(), "FLOE_RUNTIME_DIR") {
				t.Errorf("%d bytes: %v", length, err)
			}
			continue
		}
		if err != nil {
			t.Errorf("%d bytes: %v", length, err)
			continue
		}
		l, err := Listen(path, lock)
		if err != nil {
			t.Errorf("%d bytes: %v", length, err)
		} else {
			if c, err := Dial(path); err != nil {
				t.Errorf("%d bytes: %v", length, err)
			} else {
				_ = c.Close()
			}
			_ = l.Close()
		}
		lock.Release()
	}
}
