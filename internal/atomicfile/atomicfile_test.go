package atomicfile

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"syscall"
	"testing"
)

func TestWriteCreatesAndReplaces(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a", "b", "file.json")
	if err := Write(path, []byte("one"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := Write(path, []byte("two"), 0o600); err != nil {
		t.Fatal(err)
	}
	if raw, _ := os.ReadFile(path); string(raw) != "two" {
		t.Fatalf("got %q", raw)
	}
	info, _ := os.Stat(path)
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("mode = %v", info.Mode())
	}
	if entries, _ := os.ReadDir(filepath.Dir(path)); len(entries) != 1 {
		t.Fatalf("temporary files left behind: %v", entries)
	}
}

// TestWriteFailsWhenTheDirectoryCannotBeMade checks that a file standing
// where a parent directory should be is reported rather than ignored.
func TestWriteFailsWhenTheDirectoryCannotBeMade(t *testing.T) {
	root := t.TempDir()
	blocker := filepath.Join(root, "blocker")
	writeFile(t, blocker, "in the way")

	if err := Write(filepath.Join(blocker, "file.json"), []byte("new"), 0o600); err == nil {
		t.Fatal("Write succeeded beneath a regular file")
	}
	assertContents(t, blocker, "in the way")
	assertOnly(t, root, "blocker")
}

// TestWriteFailsWhenTheDirectoryIsReadOnly checks that when the temporary
// file cannot be created, the existing file is left as it was.
func TestWriteFailsWhenTheDirectoryIsReadOnly(t *testing.T) {
	skipIfRoot(t)
	dir := t.TempDir()
	path := filepath.Join(dir, "file.json")
	writeFile(t, path, "old")
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	// Restore write access so t.TempDir can clean up after the test.
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })

	if err := Write(path, []byte("new"), 0o600); err == nil {
		t.Fatal("Write succeeded in a read-only directory")
	}
	assertContents(t, path, "old")
	assertOnly(t, dir, "file.json")
}

// TestWriteFailsWhenTheContentCannotBeWritten checks the path where the
// temporary file exists but writing to it fails. Lowering the file size
// limit makes the kernel refuse the write with EFBIG, even for root; Go
// ignores the SIGXFSZ that comes with it, so the test process survives.
func TestWriteFailsWhenTheContentCannotBeWritten(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "file.json")
	writeFile(t, path, "old")

	var limit syscall.Rlimit
	if err := syscall.Getrlimit(syscall.RLIMIT_FSIZE, &limit); err != nil {
		t.Fatal(err)
	}
	lowered := limit
	lowered.Cur = 16
	if err := syscall.Setrlimit(syscall.RLIMIT_FSIZE, &lowered); err != nil {
		t.Skipf("cannot lower the file size limit: %v", err)
	}
	err := Write(path, bytes.Repeat([]byte("x"), 4096), 0o600)
	// Restore the limit before anything else, since it applies to the
	// whole test process.
	if rerr := syscall.Setrlimit(syscall.RLIMIT_FSIZE, &limit); rerr != nil {
		t.Fatal(rerr)
	}

	if err == nil {
		t.Fatal("Write succeeded past the file size limit")
	}
	assertContents(t, path, "old")
	assertOnly(t, dir, "file.json")
}

// TestWriteFailsWhenADirectoryIsInTheWay checks that a failed rename, here
// because the destination is a non-empty directory, cleans up the temporary
// file and leaves the directory untouched.
func TestWriteFailsWhenADirectoryIsInTheWay(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "file.json")
	if err := os.Mkdir(path, 0o755); err != nil {
		t.Fatal(err)
	}
	inside := filepath.Join(path, "keep")
	writeFile(t, inside, "kept")

	if err := Write(path, []byte("new"), 0o600); err == nil {
		t.Fatal("Write replaced a non-empty directory")
	}
	if info, err := os.Stat(path); err != nil || !info.IsDir() {
		t.Fatalf("destination is no longer a directory: %v, %v", info, err)
	}
	assertContents(t, inside, "kept")
	assertOnly(t, dir, "file.json")
}

// skipIfRoot skips tests that rely on permissions, which root ignores, as
// it may in CI containers on Linux.
func skipIfRoot(t *testing.T) {
	t.Helper()
	if os.Geteuid() == 0 {
		t.Skip("root ignores file permissions")
	}
}

// writeFile sets up a file the test expects Write to leave alone.
func writeFile(t *testing.T, path, contents string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(contents), 0o600); err != nil {
		t.Fatal(err)
	}
}

// assertContents fails the test unless the file at path holds want.
func assertContents(t *testing.T, path, want string) {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(raw) != want {
		t.Fatalf("%s = %q, want %q", path, raw, want)
	}
}

// assertOnly fails the test unless dir holds exactly the named entries, so
// a temporary file left behind by a failed write shows up.
func assertOnly(t *testing.T, dir string, names ...string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, e := range entries {
		got = append(got, e.Name())
	}
	if !slices.Equal(got, names) {
		t.Fatalf("%s holds %v, want %v", dir, got, names)
	}
}
