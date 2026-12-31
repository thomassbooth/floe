package theme

import (
	"fmt"
	"image/color"
	"maps"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
)

// A custom theme has each color that its file sets, and of the others those of its
// base, whatever the order of the lines and whatever is between them.
func TestPropertyACustomThemeIsItsBaseWithWhatItSets(t *testing.T) {
	t.Parallel()
	keys := slices.Sorted(maps.Keys(colorSettings))
	for seed := range uint64(2000) {
		r := rand.New(rand.NewPCG(seed, 1))
		var lines []string
		baseName := Default
		if r.IntN(3) > 0 {
			baseName = catalog[r.IntN(len(catalog))].Name
			lines = append(lines, "base "+baseName)
		}
		base := MustLookup(baseName)
		want := map[string]color.Color{}
		for _, k := range keys {
			if r.IntN(3) > 0 {
				continue
			}
			c := color.RGBA{R: uint8(r.IntN(16) * 0x11), G: uint8(r.IntN(16) * 0x11), B: uint8(r.IntN(16) * 0x11), A: 0xFF}
			written := fmt.Sprintf("#%02X%02x%02X", c.R, c.G, c.B)
			if r.IntN(2) == 0 {
				written = fmt.Sprintf("#%x%X%x", c.R&0xF, c.G&0xF, c.B&0xF)
			}
			want[k] = c
			lines = append(lines, "  "+k+strings.Repeat(" ", 1+r.IntN(4))+written+" ")
		}
		dark := base.Dark
		if r.IntN(3) == 0 {
			dark = !dark
			lines = append(lines, map[bool]string{true: "dark on", false: "dark off"}[dark])
		}
		label := "custom"
		if r.IntN(2) == 0 {
			label = "My 日 theme"
			lines = append(lines, "label "+label)
		}
		lines = append(lines, "# accent #000000", "", "   ")
		r.Shuffle(len(lines), func(i, j int) { lines[i], lines[j] = lines[j], lines[i] })
		src := strings.Join(lines, []string{"\n", "\r\n"}[r.IntN(2)])

		got, errs := Parse("custom", src)
		if errs != nil {
			t.Fatalf("seed %d: %v in\n%s", seed, errs, src)
		}
		if got.Name != "custom" || got.Label != label || got.Dark != dark {
			t.Fatalf("seed %d: %q, %q, dark %v from\n%s", seed, got.Name, got.Label, got.Dark, src)
		}
		for _, k := range keys {
			field, set := colorSettings[k], want[k]
			switch {
			case set != nil:
			case k == "panel-bg":
				set = mix(got.BarBg, got.ActiveTabBg, 0.35)
			case k == "sidebar-fg":
				set = got.BarFg
			default:
				set = *field(&base)
			}
			if c := *field(&got); c != set {
				t.Fatalf("seed %d: %s is %v, want %v, from\n%s", seed, k, c, set, src)
			}
		}
	}
}

// Every mistake is reported with its own line, and none that is not one.
func TestPropertyEachMistakeInAThemeNamesItsLine(t *testing.T) {
	t.Parallel()
	bad := []string{"accent", "accent 7AA2F7", "accent #12", "accent #GGGGGG", "accent #1234567", "accent #+12345", "accent #é1", "dark", "dark yes", "label", "label  ", "base", "base nope", "sparkle on", "Accent #FFF"}
	good := []string{"", "# x", "border #FFF", "title #012345", "warn #abc", "error #ABCDEF"}
	for seed := range uint64(2000) {
		r := rand.New(rand.NewPCG(seed, 2))
		lines := slices.Clone(good)
		at := r.IntN(len(lines) + 1)
		lines = slices.Insert(lines, at, bad[r.IntN(len(bad))])
		_, errs := Parse("custom", strings.Join(lines, "\n"))
		if len(errs) != 1 || !strings.HasPrefix(errs[0].Error(), fmt.Sprintf("line %d: ", at+1)) {
			t.Fatalf("seed %d: %v, want one on line %d of\n%s", seed, errs, at+1, strings.Join(lines, "\n"))
		}
	}
}
