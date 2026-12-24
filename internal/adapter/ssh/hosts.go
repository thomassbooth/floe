package ssh

import (
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// Host is a machine that the user may want to connect to.
type Host struct {
	// Alias is what the user's configuration calls it, or "".
	Alias string
	// Name is the host itself, and Port "" for the usual one.
	Name, Port string
}

// Address is what to give ssh.
func (h Host) Address() string {
	switch {
	case h.Alias != "":
		return h.Alias
	case h.Port != "":
		return "ssh://" + net.JoinHostPort(h.Name, h.Port)
	}
	return h.Name
}

// ConfigFile is the user's own configuration of ssh.
func ConfigFile() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".ssh", "config"), nil
}

// Hosts returns the machines that a configuration of ssh names. Patterns are
// not machines, and nor is what is only for git.
func Hosts(file string) []Host {
	c := config{dir: filepath.Dir(file)}
	c.read(file, 0)
	return slices.DeleteFunc(c.hosts, func(h Host) bool { return c.git[h.Alias] })
}

// config is what is read so far. As for ssh, the first value counts.
type config struct {
	dir   string
	hosts []Host
	git   map[string]bool
}

const (
	// maxInclude is as deep as ssh follows files that include others.
	maxInclude = 16
	maxConfig  = 1 << 20
)

func (c *config) read(file string, depth int) {
	// Anything else, such as a pipe, may never end.
	if info, err := os.Stat(file); err != nil || !info.Mode().IsRegular() || info.Size() > maxConfig {
		return
	}
	raw, err := os.ReadFile(file)
	if err != nil {
		return
	}
	// about are the hosts that the settings are for, and top is set before the
	// first of them.
	var about []string
	top := true
	for line := range strings.Lines(string(raw)) {
		words := split(line)
		if len(words) < 2 {
			continue
		}
		switch args := words[1:]; strings.ToLower(words[0]) {
		case "host":
			top, about = false, nil
			for _, name := range args {
				if CheckHost(name) != nil || strings.ContainsAny(name, "*?!") {
					continue
				}
				about = append(about, name)
				if c.find(name) == nil {
					c.hosts = append(c.hosts, Host{Alias: name})
				}
			}
		case "match":
			top, about = false, nil
		case "hostname":
			c.set(about, func(h *Host) *string { return &h.Name }, args[0])
		case "port":
			c.set(about, func(h *Host) *string { return &h.Port }, args[0])
		case "user":
			for _, name := range about {
				if c.git == nil {
					c.git = map[string]bool{}
				}
				if _, known := c.git[name]; !known {
					c.git[name] = args[0] == "git"
				}
			}
		case "include":
			// Below a Host, ssh reads it only for that one.
			if !top || depth == maxInclude {
				continue
			}
			for _, pattern := range args {
				files, _ := filepath.Glob(c.path(pattern))
				for _, f := range files {
					c.read(f, depth+1)
				}
			}
		}
	}
}

func (c *config) find(alias string) *Host {
	i := slices.IndexFunc(c.hosts, func(h Host) bool { return h.Alias == alias })
	if i < 0 {
		return nil
	}
	return &c.hosts[i]
}

func (c *config) set(about []string, field func(*Host) *string, value string) {
	for _, name := range about {
		if f := field(c.find(name)); *f == "" {
			*f = strings.ReplaceAll(value, "%h", name)
		}
	}
}

func (c *config) path(p string) string {
	if rest, ok := strings.CutPrefix(p, "~/"); ok {
		return filepath.Join(filepath.Dir(c.dir), rest)
	}
	if !filepath.IsAbs(p) {
		return filepath.Join(c.dir, p)
	}
	return p
}

// split returns the words of a line of the configuration: the keyword, which may
// have a "=" after it, and what follows, of which some may be in quotes.
func split(line string) []string {
	var words []string
	var word strings.Builder
	quoted, begun := false, false
	end := func() {
		if begun {
			words = append(words, word.String())
		}
		word.Reset()
		begun = false
	}
	for _, r := range line {
		switch {
		case r == '"':
			quoted, begun = !quoted, true
		case quoted:
			word.WriteRune(r)
		case r == '#' && !begun:
			end()
			return words
		case r == ' ' || r == '\t' || r == '\r' || r == '\n' || r == '=' && len(words) == 0 || r == '=' && len(words) == 1 && !begun:
			end()
		default:
			begun = true
			word.WriteRune(r)
		}
	}
	end()
	return words
}
