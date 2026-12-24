package store

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/thomassbooth/floe/internal/atomicfile"
	"github.com/thomassbooth/floe/internal/domain"
)

// osMachineID is there on most Linux systems, and nowhere else.
const osMachineID = "/etc/machine-id"

// Machine returns which machine this is, made up when first asked. It is the
// hash of a random value that floe keeps and of the system's own ID, if it has
// one. The first tells apart containers and copies that share the second; the
// second, machines that share a home directory. Neither is given away.
func Machine() (domain.MachineID, error) {
	sessions, err := DefaultPath()
	if err != nil {
		return "", err
	}
	return machineAt(filepath.Join(filepath.Dir(sessions), "machine"), osMachineID)
}

func machineAt(path, osPath string) (domain.MachineID, error) {
	own, err := readSecret(path)
	if errors.Is(err, fs.ErrNotExist) {
		if err = makeSecret(path); err == nil {
			own, err = readSecret(path)
		}
	}
	if err != nil {
		return "", fmt.Errorf("tell which machine this is: %w", err)
	}
	system, _ := os.ReadFile(osPath)
	sum := sha256.Sum256([]byte("floe machine\n" + own + "\n" + strings.TrimSpace(string(system))))
	return domain.MachineID(hex.EncodeToString(sum[:16])), nil
}

const secretBytes = 16

func readSecret(path string) (string, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	own := strings.TrimSpace(string(raw))
	if b, err := hex.DecodeString(own); err != nil || len(b) != secretBytes {
		return "", fmt.Errorf("%s does not hold what floe wrote there; delete it to have a new one made", path)
	}
	return own, nil
}

// makeSecret keeps one that is there already: a client and the server it starts
// can both get here at once, and have to agree.
func makeSecret(path string) error {
	secret := make([]byte, secretBytes)
	_, _ = rand.Read(secret) // never fails
	mine := path + "-" + hex.EncodeToString(secret[:4])
	if err := atomicfile.Write(mine, []byte(hex.EncodeToString(secret)+"\n"), 0o600); err != nil {
		return err
	}
	defer os.Remove(mine)
	if err := os.Link(mine, path); err != nil && !errors.Is(err, fs.ErrExist) {
		return err
	}
	return nil
}
