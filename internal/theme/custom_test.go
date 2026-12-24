package theme

import (
	"image/color"
	"slices"
	"strings"
	"testing"
)

func rgb(r, g, b uint8) color.Color { return color.RGBA{R: r, G: g, B: b, A: 0xFF} }

func TestACustomThemeStartsFromItsBase(t *testing.T) {
	got, errs := Parse("midnight", `
# Tokyo Night, darker.
label       Midnight
base        tokyo-night
accent      #7AA2F7
bar-bg      #0B0C12
sidebar-fg  #ABC
sidebar-session #DEF
`)
	if errs != nil {
		t.Fatal(errs)
	}
	base := MustLookup("tokyo-night")
	if got.Name != "midnight" || got.Label != "Midnight" || !got.Dark {
		t.Errorf("theme = %q %q dark %v", got.Name, got.Label, got.Dark)
	}
	if got.Accent != rgb(0x7A, 0xA2, 0xF7) || got.BarBg != rgb(0x0B, 0x0C, 0x12) {
		t.Errorf("set colors: accent %v, bar %v", got.Accent, got.BarBg)
	}
	if got.SidebarSession != rgb(0xDD, 0xEE, 0xFF) {
		t.Errorf("session names: %v", got.SidebarSession)
	}
	if got.Border != base.Border || got.Warn != base.Warn {
		t.Error("colors it does not set should be its base's")
	}
	// The sidebar follows the theme's own bar, not its base's, unless set.
	if got.SidebarBg != nil || got.SidebarActiveBg != nil || got.PanelBg == nil || got.PanelBg == base.PanelBg || got.SidebarFg != rgb(0xAA, 0xBB, 0xCC) {
		t.Errorf("sidebar: bg %v, active %v, fg %v", got.SidebarBg, got.SidebarActiveBg, got.SidebarFg)
	}
}

func TestACustomThemeWithoutABaseStartsFromTheDefault(t *testing.T) {
	got, errs := Parse("plain", "dark off\nsidebar-bg #FFFFFF\n")
	if errs != nil {
		t.Fatal(errs)
	}
	if got.Label != "plain" || got.Dark || got.Accent != MustLookup(Default).Accent || got.SidebarBg != rgb(0xFF, 0xFF, 0xFF) {
		t.Errorf("theme = %+v", got)
	}
}

func TestACustomThemeWithMistakesSaysWhereEachIs(t *testing.T) {
	_, errs := Parse("broken", `base nope
accent 7AA2F7
accent #123456
sparkle on
dark maybe
warn #12345
label
`)
	var got []string
	for _, e := range errs {
		got = append(got, e.Error())
	}
	want := []string{
		`line 3: accent is set twice`,
		`line 1: no built-in theme is called "nope"`,
		`line 2: accent takes a color written #RGB or #RRGGBB, not "7AA2F7"`,
		`line 4: unknown setting "sparkle"`,
		`line 5: dark takes on or off`,
		`line 6: warn takes a color written #RGB or #RRGGBB, not "#12345"`,
		`line 7: label takes the name to show`,
	}
	if !slices.Equal(got, want) {
		t.Fatalf("errors:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}

	if _, errs := Parse("Not A Name", ""); len(errs) != 1 {
		t.Fatalf("a bad name: %v", errs)
	}
}

// The sidebar and the status bar are on the terminal's own background.
func TestBuiltInSidebarsHaveNoBackground(t *testing.T) {
	for _, th := range All() {
		if th.SidebarBg != nil || th.SidebarActiveBg != nil || th.SidebarFg != th.BarFg {
			t.Errorf("%s: the sidebar should look like the status bar", th.Name)
		}
	}
}
