package check

import (
	"fmt"
	"os"
	"time"
)

// kept is the file that has what one run of a check printed: all of it, or of more
// than twice keptEnds its start and its end, with a line between them that says so. It is
// not safe for concurrent use.
type kept struct {
	// file is nil if there is nowhere to keep it, or once writing has failed.
	file *os.File
	// head is how much of the start is written, end what may be the end, lost how much of
	// what came between is gone, and printed all that was written here.
	head, lost, printed int64
	end                 []byte
}

// keep begins the file of a run that began at a time, in dir. Without a folder, or if the
// file cannot be made, nothing is kept: a check has to run all the same.
func keep(dir string, began time.Time) *kept {
	if dir == "" || os.MkdirAll(dir, 0o700) != nil {
		return &kept{}
	}
	// What a check prints can hold secrets, so only the user may read it, which
	// CreateTemp sees to. The time is for whoever looks into the folder.
	f, err := os.CreateTemp(dir, began.Format("20060102-150405")+"-*.log")
	if err != nil {
		return &kept{}
	}
	return &kept{file: f}
}

// Write never fails, so that a full disk does not end the check.
func (k *kept) Write(p []byte) (int, error) {
	n := len(p)
	k.printed += int64(n)
	if k.file == nil {
		return n, nil
	}
	if first := min(int64(len(p)), keptEnds-k.head); first > 0 {
		if _, err := k.file.Write(p[:first]); err != nil {
			k.drop()
			return n, nil
		}
		k.head += first
		p = p[first:]
	}
	k.end = append(k.end, p...)
	// Only now and then, so that little is copied.
	if over := len(k.end) - keptEnds; over > keptEnds {
		k.end = append(k.end[:0], k.end[over:]...)
		k.lost += int64(over)
	}
	return n, nil
}

// close ends the file, and says where it is, how much the check printed and whether
// the middle of that is missing. where is "" if nothing was kept.
func (k *kept) close() (where string, printed int64, cut bool) {
	if k.file == nil {
		return "", k.printed, false
	}
	if over := len(k.end) - keptEnds; over > 0 {
		k.end = k.end[over:]
		k.lost += int64(over)
	}
	var err error
	if k.lost > 0 {
		_, err = fmt.Fprintf(k.file, "\n[floe: the %d bytes that it printed here are not kept]\n", k.lost)
	}
	if err == nil {
		_, err = k.file.Write(k.end)
	}
	where = k.file.Name()
	if closed := k.file.Close(); err != nil || closed != nil {
		k.file = nil
		_ = os.Remove(where)
		return "", k.printed, false
	}
	k.file = nil
	return where, k.printed, k.lost > 0
}

// drop gives up on a file that cannot be written.
func (k *kept) drop() {
	name := k.file.Name()
	_ = k.file.Close()
	_ = os.Remove(name)
	k.file, k.end = nil, nil
}
