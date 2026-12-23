// Package store keeps sessions on disk between runs.
package store

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/thomassbooth/floe/internal/atomicfile"
	"github.com/thomassbooth/floe/internal/domain"
)

// version is bumped when older code could not read the format.
const version = 1

// File is the sessions file. It is not safe for concurrent use.
type File struct {
	path string
	// refused is why the file must not be saved over: it holds sessions that
	// were neither loaded nor kept elsewhere.
	refused error
}

// DefaultPath returns the sessions file's path. It follows XDG on every
// platform, macOS included.
func DefaultPath() (string, error) {
	if dir := os.Getenv("XDG_STATE_HOME"); dir != "" {
		return filepath.Join(dir, "floe", "sessions.json"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("find sessions file: %w", err)
	}
	return filepath.Join(home, ".local", "state", "floe", "sessions.json"), nil
}

// New returns the sessions file at path without reading it.
func New(path string) *File {
	return &File{path: path}
}

// The file format is kept apart from the domain types so they can change
// without breaking saved files.
type (
	fileData struct {
		Version  int           `json:"version"`
		Sessions []fileSession `json:"sessions"`
	}
	fileSession struct {
		Name    string       `json:"name"`
		Area    fileRect     `json:"area"`
		Windows []fileWindow `json:"windows"`
	}
	fileWindow struct {
		ID      int       `json:"id"`
		Frame   fileRect  `json:"frame"`
		Restore *fileRect `json:"restore,omitempty"`
		// The spots are missing from files written before they were saved.
		Spot        fileSpot `json:"spot,omitzero"`
		RestoreSpot fileSpot `json:"restoreSpot,omitzero"`

		Focused   bool   `json:"focused,omitempty"`
		Minimized bool   `json:"minimized,omitempty"`
		Pinned    bool   `json:"pinned,omitempty"`
		Name      string `json:"name,omitempty"`
		Dir       string `json:"dir,omitempty"`

		Conversation fileConversation `json:"conversation,omitzero"`
	}
	fileConversation struct {
		Kind string `json:"kind"`
		ID   string `json:"id"`
	}
	fileRect struct {
		X, Y, W, H int
	}
	fileSpot struct {
		Left, Top, Right, Bottom fileEdge
	}
	fileEdge struct {
		At, Of int
	}
)

// Load reads the saved sessions. A missing file means none were saved. One
// it cannot make sense of is moved aside, so that saving does not replace it,
// and the error says where to. One it cannot read may be fine, so it stays
// and Save refuses to replace it.
func (f *File) Load() ([]domain.SavedSession, error) {
	raw, err := os.ReadFile(f.path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		f.refused = err
		return nil, fmt.Errorf("sessions not restored, and none will be saved: %w", err)
	}
	d, err := parse(raw)
	if err != nil {
		kept, keepErr := f.Backup()
		if keepErr != nil {
			return nil, fmt.Errorf("sessions not restored: %w; %w", err, keepErr)
		}
		// The copy is safe, so a file that cannot be removed may be replaced.
		_ = os.Remove(f.path)
		return nil, fmt.Errorf("sessions not restored, kept in %s: %w", kept, err)
	}
	out := make([]domain.SavedSession, len(d.Sessions))
	for i, s := range d.Sessions {
		out[i] = domain.SavedSession{Name: s.Name, Area: s.Area.domain()}
		for _, w := range s.Windows {
			sw := domain.SavedWindow{
				ID:          domain.WindowID(w.ID),
				Frame:       w.Frame.domain(),
				Spot:        w.Spot.domain(),
				RestoreSpot: w.RestoreSpot.domain(),
				Focused:     w.Focused,
				Minimized:   w.Minimized,
				Pinned:      w.Pinned,
				Name:        w.Name,
				Dir:         w.Dir,

				Conversation: domain.Conversation(w.Conversation),
			}
			if w.Restore != nil {
				sw.Restore = w.Restore.domain()
			}
			out[i].Windows = append(out[i].Windows, sw)
		}
	}
	return out, nil
}

func parse(raw []byte) (fileData, error) {
	var d fileData
	if err := json.Unmarshal(raw, &d); err != nil {
		return fileData{}, err
	}
	if d.Version != version {
		return fileData{}, fmt.Errorf("unknown version %d", d.Version)
	}
	return d, nil
}

// Backup copies the file beside itself, under a name not yet taken, and
// returns the copy's path. If it fails, Save refuses to replace the file.
func (f *File) Backup() (string, error) {
	kept, err := f.backup()
	if err != nil {
		f.refused = err
		return "", fmt.Errorf("none will be saved, as %s could not be kept: %w", f.path, err)
	}
	return kept, nil
}

func (f *File) backup() (string, error) {
	raw, err := os.ReadFile(f.path)
	if err != nil {
		return "", err
	}
	for n := 1; ; n++ {
		path := fmt.Sprintf("%s.backup-%d", f.path, n)
		c, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if errors.Is(err, fs.ErrExist) {
			continue
		}
		if err != nil {
			return "", err
		}
		_, err = c.Write(raw)
		// The original goes next, so the copy has to be on disk.
		if err := cmp.Or(err, c.Sync(), c.Close()); err != nil {
			_ = os.Remove(path)
			return "", err
		}
		return path, nil
	}
}

// refusal is nil again once someone has moved the file out of the way.
func (f *File) refusal() error {
	if f.refused == nil {
		return nil
	}
	if _, err := os.Lstat(f.path); errors.Is(err, fs.ErrNotExist) {
		f.refused = nil
		return nil
	}
	return fmt.Errorf("sessions not saved, to keep those in %s: %w", f.path, f.refused)
}

// Save replaces the saved sessions.
func (f *File) Save(sessions []domain.SavedSession) error {
	if err := f.refusal(); err != nil {
		return err
	}
	d := fileData{Version: version, Sessions: make([]fileSession, len(sessions))}
	for i, s := range sessions {
		d.Sessions[i] = fileSession{Name: s.Name, Area: toFileRect(s.Area), Windows: []fileWindow{}}
		for _, w := range s.Windows {
			fw := fileWindow{
				ID:          int(w.ID),
				Frame:       toFileRect(w.Frame),
				Spot:        toFileSpot(w.Spot),
				RestoreSpot: toFileSpot(w.RestoreSpot),
				Focused:     w.Focused,
				Minimized:   w.Minimized,
				Pinned:      w.Pinned,
				Name:        w.Name,
				Dir:         w.Dir,

				Conversation: fileConversation(w.Conversation),
			}
			if w.Restore != (domain.Rect{}) {
				r := toFileRect(w.Restore)
				fw.Restore = &r
			}
			d.Sessions[i].Windows = append(d.Sessions[i].Windows, fw)
		}
	}
	raw, err := json.MarshalIndent(d, "", "  ")
	if err != nil {
		return fmt.Errorf("sessions not saved: %w", err)
	}
	if err := atomicfile.Write(f.path, append(raw, '\n'), 0o600); err != nil {
		return fmt.Errorf("sessions not saved: %w", err)
	}
	return nil
}

func (r fileRect) domain() domain.Rect {
	return domain.Rect{X: r.X, Y: r.Y, W: r.W, H: r.H}
}

func toFileRect(r domain.Rect) fileRect {
	return fileRect{X: r.X, Y: r.Y, W: r.W, H: r.H}
}

func (s fileSpot) domain() domain.Spot {
	return domain.Spot{
		Left:   domain.Edge(s.Left),
		Top:    domain.Edge(s.Top),
		Right:  domain.Edge(s.Right),
		Bottom: domain.Edge(s.Bottom),
	}
}

func toFileSpot(s domain.Spot) fileSpot {
	return fileSpot{
		Left:   fileEdge(s.Left),
		Top:    fileEdge(s.Top),
		Right:  fileEdge(s.Right),
		Bottom: fileEdge(s.Bottom),
	}
}
