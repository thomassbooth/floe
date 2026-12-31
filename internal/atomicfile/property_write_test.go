package atomicfile

import (
	"bytes"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
)

// Whatever a file is called, it has what was written last, with the mode asked for, and
// nothing else is left beside it.
func TestPropertyAFileHasWhatWasWrittenLast(t *testing.T) {
	names := []string{"a", ".a", "a*b", "*", "a-*", "-a", "a b", "é界", "a\nb", "%s", "..a", "a.json"}
	contents := [][]byte{nil, []byte("a"), bytes.Repeat([]byte("long\x00"), 3000)}
	for _, name := range names {
		dir := filepath.Join(t.TempDir(), "new", "deep")
		path := filepath.Join(dir, name)
		for i, data := range append(contents, contents[0]) {
			perm := []fs.FileMode{0o644, 0o600, 0o400}[i%3]
			if err := Write(path, data, perm); err != nil {
				t.Fatalf("%q: %v", name, err)
			}
			got, err := os.ReadFile(path)
			if err != nil || !bytes.Equal(got, data) {
				t.Fatalf("%q has %d bytes, %v; want %d", name, len(got), err, len(data))
			}
			if info, err := os.Stat(path); err != nil || info.Mode().Perm() != perm {
				t.Fatalf("%q has mode %v, %v; want %v", name, info.Mode(), err, perm)
			}
			if left, err := os.ReadDir(dir); err != nil || len(left) != 1 {
				t.Fatalf("%q left %v, %v", name, left, err)
			}
		}
	}
}
