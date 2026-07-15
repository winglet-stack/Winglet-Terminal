package tui

import (
	"fmt"
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"
)

func TestRenderGoalLogoGlyphEmitsANSI(t *testing.T) {
	profiles := []termenv.Profile{termenv.TrueColor, termenv.ANSI256}
	for _, profile := range profiles {
		t.Run(fmt.Sprint(profile), func(t *testing.T) {
			previous := lipgloss.ColorProfile()
			lipgloss.SetColorProfile(profile)
			t.Cleanup(func() { lipgloss.SetColorProfile(previous) })

			raw := renderGoalLogoGlyph('#', "415BAF")
			if raw == "#" || !strings.Contains(raw, "\x1b[") {
				t.Fatalf("profile %v: expected ANSI-wrapped glyph, got %q", profile, raw)
			}
		})
	}
}
