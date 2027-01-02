// Package store keeps sessions on disk between runs.
package store

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/heard"
)

// version is bumped when older code could not read the format.
const version = 1

// File is the sessions file. It is not safe for concurrent use.
type File struct {
	kept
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
	return &File{kept{path: path, what: "sessions"}}
}

// The file format is kept apart from the domain types so they can change
// without breaking saved files.
type (
	fileData struct {
		Version  int           `json:"version"`
		Sessions []fileSession `json:"sessions"`
	}
	fileSession struct {
		Name string   `json:"name"`
		Area fileRect `json:"area"`
		// The pages are missing from files written before there were any.
		Page int `json:"page,omitempty"`
		// JobPages has the page of each job that has one, by the job's number.
		JobPages map[domain.JobID]domain.PageID `json:"jobPages,omitempty"`
		Windows  []fileWindow                   `json:"windows"`
	}
	fileWindow struct {
		ID      int       `json:"id"`
		Page    int       `json:"page,omitempty"`
		Frame   fileRect  `json:"frame"`
		Restore *fileRect `json:"restore,omitempty"`
		// The spots are missing from files written before they were saved.
		Spot        fileSpot `json:"spot,omitzero"`
		RestoreSpot fileSpot `json:"restoreSpot,omitzero"`

		Focused   bool   `json:"focused,omitempty"`
		Minimized bool   `json:"minimized,omitempty"`
		Pinned    bool   `json:"pinned,omitempty"`
		Name      string `json:"name,omitempty"`
		// Sandbox is the one that gave the name, or 0, and TitleSandbox the one that gave
		// the title. Files written before titles were marked have none.
		Sandbox      int    `json:"name_sandbox,omitempty"`
		TitleSandbox int    `json:"title_sandbox,omitempty"`
		Dir          string `json:"dir,omitempty"`

		Conversation fileConversation `json:"conversation,omitzero"`
		Leader       filePlace        `json:"leader,omitzero"`
		// Sandboxed is set for a window to start in a sandbox again, and OpenedBy is the
		// window it was opened from there.
		Sandboxed bool      `json:"sandboxed,omitempty"`
		OpenedBy  filePlace `json:"opened_by,omitzero"`
	}
	filePlace struct {
		Session string `json:"session"`
		Window  int    `json:"window"`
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

// Load reads the saved sessions. A missing file means none were saved.
func (f *File) Load() ([]domain.SavedSession, error) {
	var out []domain.SavedSession
	_, err := f.load(func(raw []byte) (err error) {
		out, err = DecodeSessions(raw)
		return err
	})
	return out, err
}

// DecodeSessions reads what EncodeSessions, or Save, wrote.
func DecodeSessions(raw []byte) ([]domain.SavedSession, error) {
	d, err := parse(raw)
	if err != nil {
		return nil, err
	}
	out := make([]domain.SavedSession, len(d.Sessions))
	for i, s := range d.Sessions {
		out[i] = domain.SavedSession{Name: s.Name, Area: s.Area.domain(), Page: domain.PageID(s.Page), JobPages: s.JobPages}
		for _, w := range s.Windows {
			sw := domain.SavedWindow{
				ID:          domain.WindowID(w.ID),
				Page:        domain.PageID(w.Page),
				Frame:       w.Frame.domain(),
				Spot:        w.Spot.domain(),
				RestoreSpot: w.RestoreSpot.domain(),
				Focused:     w.Focused,
				Minimized:   w.Minimized,
				Pinned:      w.Pinned,
				Name:        w.Name,
				NameFrom:    heard.Sandbox(w.Sandbox),
				TitleFrom:   heard.Sandbox(w.TitleSandbox),
				Dir:         w.Dir,

				Conversation: domain.Conversation(w.Conversation),
				Leader:       domain.SavedPlace{Session: w.Leader.Session, Window: domain.WindowID(w.Leader.Window)},
				Sandboxed:    w.Sandboxed,
				OpenedBy:     domain.SavedPlace{Session: w.OpenedBy.Session, Window: domain.WindowID(w.OpenedBy.Window)},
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

// Save replaces the saved sessions.
func (f *File) Save(sessions []domain.SavedSession) error {
	return f.save(toFileData(sessions))
}

// EncodeSessions returns what Save would write.
func EncodeSessions(sessions []domain.SavedSession) ([]byte, error) {
	return json.Marshal(toFileData(sessions))
}

func toFileData(sessions []domain.SavedSession) fileData {
	d := fileData{Version: version, Sessions: make([]fileSession, len(sessions))}
	for i, s := range sessions {
		d.Sessions[i] = fileSession{Name: s.Name, Area: toFileRect(s.Area), Page: int(s.Page), JobPages: s.JobPages, Windows: []fileWindow{}}
		for _, w := range s.Windows {
			fw := fileWindow{
				ID:           int(w.ID),
				Page:         int(w.Page),
				Frame:        toFileRect(w.Frame),
				Spot:         toFileSpot(w.Spot),
				RestoreSpot:  toFileSpot(w.RestoreSpot),
				Focused:      w.Focused,
				Minimized:    w.Minimized,
				Pinned:       w.Pinned,
				Name:         w.Name,
				Sandbox:      int(w.NameFrom),
				TitleSandbox: int(w.TitleFrom),
				Dir:          w.Dir,

				Conversation: fileConversation(w.Conversation),
				Leader:       filePlace{Session: w.Leader.Session, Window: int(w.Leader.Window)},
				Sandboxed:    w.Sandboxed,
				OpenedBy:     filePlace{Session: w.OpenedBy.Session, Window: int(w.OpenedBy.Window)},
			}
			if w.Restore != (domain.Rect{}) {
				r := toFileRect(w.Restore)
				fw.Restore = &r
			}
			d.Sessions[i].Windows = append(d.Sessions[i].Windows, fw)
		}
	}
	return d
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
