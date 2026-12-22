// Package opener hands a link to the program the desktop opens links with.
package opener

import (
	"fmt"
	"os/exec"
)

// Open opens a URL with the desktop's program and waits for it to finish.
// The URL is one argument, so no shell ever sees it.
func Open(url string) error {
	if err := exec.Command(program, url).Run(); err != nil {
		return fmt.Errorf("open link: %w", err)
	}
	return nil
}
