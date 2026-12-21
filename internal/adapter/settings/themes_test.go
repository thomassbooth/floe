package settings

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// themeNames are the names of the custom themes in c.
func themeNames(c Client) string {
	var names []string
	for _, t := range c.Themes {
		names = append(names, t.Name)
	}
	return strings.Join(names, " ")
}

func TestCustomThemesAreReadFromTheThemesDirectory(t *testing.T) {
	f, dir := openFilesIn(t)
	if c := f.Load(); c.Themes != nil || c.Notice != "" {
		t.Fatalf("no themes directory means no custom themes: %+v", c)
	}

	themes := filepath.Join(dir, ThemesDir)
	if err := os.Mkdir(themes, 0o755); err != nil {
		t.Fatal(err)
	}
	write(t, themes, "midnight.conf", "label Midnight\nbase tokyo-night\nsidebar-bg #0B0C12\n")
	write(t, themes, "dawn.conf", "dark off\n")
	write(t, themes, "notes.txt", "not a theme")
	c := f.Load()
	if c.Notice != "" || themeNames(c) != "dawn midnight" || c.Themes[1].Label != "Midnight" {
		t.Fatalf("themes %q, notice %q", themeNames(c), c.Notice)
	}

	// A mistake keeps the theme as it was, and says where it is.
	write(t, themes, "midnight.conf", "label Midnight\nsidebar-bg blue\n")
	c = f.Load()
	if themeNames(c) != "dawn midnight" || c.Themes[1].SidebarBg == nil ||
		!strings.HasPrefix(c.Notice, `themes/midnight.conf line 2: sidebar-bg takes a color`) {
		t.Fatalf("themes %q, notice %q", themeNames(c), c.Notice)
	}

	// A theme cannot take a built-in theme's name, and one removed goes.
	write(t, themes, "violet.conf", "accent #FFFFFF\n")
	if err := os.Remove(filepath.Join(themes, "midnight.conf")); err != nil {
		t.Fatal(err)
	}
	c = f.Load()
	if themeNames(c) != "dawn" || !strings.HasPrefix(c.Notice, "themes/violet.conf: violet is a built-in theme") {
		t.Fatalf("themes %q, notice %q", themeNames(c), c.Notice)
	}
}

func TestWatcherSeesTheFilesInADirectory(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "themes")
	w := Watch(10*time.Millisecond, dir)
	defer w.Close()

	// The directory appearing, empty, is a change.
	os.Mkdir(dir, 0o755)
	waitChange(t, w)
	// So are a theme added, edited and removed, but not other files.
	os.WriteFile(filepath.Join(dir, "a.conf"), []byte("dark on\n"), 0o644)
	waitChange(t, w)
	os.WriteFile(filepath.Join(dir, "a.conf"), []byte("dark off\n"), 0o644)
	waitChange(t, w)
	os.WriteFile(filepath.Join(dir, "README"), []byte("hi"), 0o644)
	noChange(t, w)
	os.Remove(filepath.Join(dir, "a.conf"))
	waitChange(t, w)
	noChange(t, w)
}
