package machines

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/netip"
	"os"
	"os/user"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"unicode"

	"github.com/thomassbooth/floe/internal/adapter/settings"
	"github.com/thomassbooth/floe/internal/adapter/ssh"
	"github.com/thomassbooth/floe/internal/atomicfile"
)

// Entry is a machine the user has saved.
type Entry struct {
	// ID stays when the name or the address changes.
	ID   string `json:"id"`
	Name string `json:"name"`
	// Address is anything ssh takes.
	Address string `json:"address"`
}

// File is machines.json, which has the saved machines in the order they were
// added. It is read anew each time, as other floes change it too.
type File struct{ path string }

// fileVersion goes up when an older floe would lose something by rewriting the
// file.
const fileVersion = 1

type contents struct {
	Version  int     `json:"version"`
	Machines []Entry `json:"machines"`
}

// OpenFile returns the user's file, which may not exist yet.
func OpenFile() (*File, error) {
	dir, err := settings.Dir()
	if err != nil {
		return nil, err
	}
	return &File{path: filepath.Join(dir, "machines.json")}, nil
}

// Load returns the saved machines. A file that this floe cannot make sense of
// is an error, and nothing is saved over it.
func (f *File) Load() ([]Entry, error) {
	raw, err := os.ReadFile(f.path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read machines: %w", err)
	}
	name := filepath.Base(f.path)
	// The version comes first: a newer floe's file can have fields that this one does
	// not know.
	var is struct {
		Version int `json:"version"`
	}
	if err := json.Unmarshal(raw, &is); err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	if is.Version != fileVersion {
		if is.Version > fileVersion {
			return nil, fmt.Errorf("%s is from a newer floe; upgrade this one to use it", name)
		}
		return nil, fmt.Errorf("%s: it has no version that floe knows", name)
	}
	// Whatever is left unread would be lost when the file is saved.
	if key := repeated(json.NewDecoder(bytes.NewReader(raw))); key != "" {
		return nil, fmt.Errorf("%s: it has %q twice in one place", name, key)
	}
	var c contents
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&c); err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	for i, e := range c.Machines {
		if err := check(e, c.Machines[:i]); err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
		if e.ID == "" || slices.ContainsFunc(c.Machines[:i], func(o Entry) bool { return o.ID == e.ID }) {
			return nil, fmt.Errorf("%s: %s needs an id of its own", name, e.Name)
		}
	}
	return c.Machines, nil
}

// repeated returns a key that the next value of d, which is valid JSON, has twice in one
// object, or "". Decoding would keep only the last of the two.
func repeated(d *json.Decoder) string {
	open, _ := d.Token()
	if _, nested := open.(json.Delim); !nested {
		return ""
	}
	seen := map[string]bool{}
	for d.More() {
		if open == json.Delim('{') {
			token, _ := d.Token()
			key, _ := token.(string)
			// Decoding does not mind the case either.
			if seen[strings.ToLower(key)] {
				return key
			}
			seen[strings.ToLower(key)] = true
		}
		if key := repeated(d); key != "" {
			return key
		}
	}
	_, _ = d.Token() // the end of it
	return ""
}

// Add saves a machine after the others.
func (f *File) Add(address, name string) (Entry, error) {
	id := make([]byte, 8)
	_, _ = rand.Read(id) // never fails
	e := Entry{ID: hex.EncodeToString(id), Name: strings.TrimSpace(name), Address: strings.TrimSpace(address)}
	return e, f.change(func(list []Entry) ([]Entry, error) {
		return append(list, e), check(e, list)
	})
}

// Rename changes what a machine is called.
func (f *File) Rename(id, name string) error {
	return f.edit(id, func(e *Entry) { e.Name = strings.TrimSpace(name) })
}

// SetAddress changes where a machine is.
func (f *File) SetAddress(id, address string) error {
	return f.edit(id, func(e *Entry) { e.Address = strings.TrimSpace(address) })
}

// Remove forgets a machine.
func (f *File) Remove(id string) error {
	return f.change(func(list []Entry) ([]Entry, error) {
		i := indexOf(list, id)
		if i < 0 {
			return nil, errGone
		}
		return slices.Delete(list, i, i+1), nil
	})
}

var errGone = errors.New("that machine is no longer on the list")

func (f *File) edit(id string, change func(*Entry)) error {
	return f.change(func(list []Entry) ([]Entry, error) {
		i := indexOf(list, id)
		if i < 0 {
			return nil, errGone
		}
		change(&list[i])
		others := slices.Delete(slices.Clone(list), i, i+1)
		return list, check(list[i], others)
	})
}

func indexOf(list []Entry, id string) int {
	return slices.IndexFunc(list, func(e Entry) bool { return e.ID == id })
}

// change holds a lock from reading the file to writing it, or one of two floes
// that change it at once would undo the other's change.
func (f *File) change(to func([]Entry) ([]Entry, error)) error {
	dir := filepath.Dir(f.path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("save machines: %w", err)
	}
	if d, err := os.Open(dir); err == nil {
		defer d.Close() // which unlocks it
		// Some network file systems have no locks, and do without.
		_ = syscall.Flock(int(d.Fd()), syscall.LOCK_EX)
	}
	list, err := f.Load()
	if err != nil {
		return fmt.Errorf("not saving machines until this is fixed: %w", err)
	}
	if list, err = to(list); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(contents{Version: fileVersion, Machines: list}, "", "  ")
	if err != nil {
		return fmt.Errorf("save machines: %w", err)
	}
	if err := atomicfile.Write(f.path, append(raw, '\n'), 0o600); err != nil {
		return fmt.Errorf("save machines: %w", err)
	}
	return nil
}

// maxName keeps names short enough for lists, as those of sessions are.
const maxName = 32

// check refuses an entry that would not work, or not beside others.
func check(e Entry, others []Entry) error {
	if err := ssh.CheckHost(e.Address); err != nil {
		return err
	}
	switch {
	case e.Name == "":
		return errors.New("a machine needs a name")
	case len([]rune(e.Name)) > maxName:
		return fmt.Errorf("a name has at most %d characters", maxName)
	case strings.ContainsFunc(e.Name, func(r rune) bool { return !unicode.IsPrint(r) }):
		return fmt.Errorf("%q has characters in it that do not print", e.Name)
	case slices.ContainsFunc(others, func(o Entry) bool { return strings.EqualFold(o.Name, e.Name) }):
		return fmt.Errorf("there is a machine called %s already", e.Name)
	}
	return nil
}

// NameFor suggests what to call the machine at address: its host's own name,
// without the user, port and domain.
func NameFor(address string) (string, error) {
	address = strings.TrimSpace(address)
	if err := ssh.CheckHost(address); err != nil {
		return "", err
	}
	_, name, _ := ssh.Split(address)
	if _, err := netip.ParseAddr(name); err != nil {
		name, _, _ = strings.Cut(name, ".")
	}
	if r := []rune(name); len(r) > maxName {
		name = string(r[:maxName])
	}
	return name, nil
}

// UserFor suggests whom to log in as at address, or returns "" if the address or
// the user's configuration of ssh leaves nothing to ask. ssh itself never asks: it
// takes the name of the user here.
func UserFor(address string) string {
	name, host, _ := ssh.Split(address)
	if name != "" {
		return ""
	}
	if file, err := ssh.ConfigFile(); err == nil && slices.ContainsFunc(ssh.Hosts(file), func(h ssh.Host) bool { return h.Alias == host }) {
		return ""
	}
	here, err := user.Current()
	if err != nil {
		return ""
	}
	return here.Username
}
