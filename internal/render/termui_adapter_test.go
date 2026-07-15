package render

import (
	"image"
	"strings"
	"testing"

	ui "github.com/gizak/termui/v3"
	"github.com/gizak/termui/v3/widgets"
)

func TestMapStyle(t *testing.T) {
	cases := []struct {
		name string
		in   ui.Style
		want ANSIStyle
	}{
		{
			name: "clear leaves terminal default",
			in:   ui.Style{Fg: ui.ColorClear, Bg: ui.ColorClear},
			want: ANSIStyle{},
		},
		{
			name: "xterm foreground and background",
			in:   ui.Style{Fg: ui.Color(42), Bg: ui.Color(17)},
			want: ANSIStyle{Foreground: "42", Background: "17"},
		},
		{
			name: "reverse swaps colors instead of SGR reverse",
			in:   ui.Style{Fg: ui.Color(42), Bg: ui.Color(17), Modifier: ui.ModifierReverse},
			want: ANSIStyle{Foreground: "17", Background: "42"},
		},
		{
			name: "bold maps and underline is ignored",
			in: ui.Style{
				Fg:       ui.Color(220),
				Bg:       ui.ColorClear,
				Modifier: ui.ModifierBold | ui.ModifierUnderline,
			},
			want: ANSIStyle{Foreground: "220", Bold: true},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := mapStyle(tc.in); got != tc.want {
				t.Fatalf("mapStyle() = %#v, want %#v", got, tc.want)
			}
		})
	}
}

func TestBufferLinesHandBuiltBuffer(t *testing.T) {
	buf := ui.NewBuffer(image.Rect(2, 3, 7, 5))
	buf.SetCell(ui.Cell{Rune: 'A', Style: ui.Style{Fg: ui.Color(42), Bg: ui.ColorClear}}, image.Pt(2, 3))
	buf.SetCell(ui.Cell{Rune: 'B', Style: ui.Style{Fg: ui.Color(42), Bg: ui.ColorClear}}, image.Pt(3, 3))
	buf.SetCell(ui.Cell{Rune: 'R', Style: ui.Style{
		Fg:       ui.Color(1),
		Bg:       ui.Color(2),
		Modifier: ui.ModifierReverse | ui.ModifierBold,
	}}, image.Pt(6, 3))
	buf.SetCell(ui.Cell{Rune: 'Z', Style: ui.Style{Fg: ui.ColorClear, Bg: ui.ColorClear}}, image.Pt(3, 4))

	lines := BufferLines(buf)
	if len(lines) != 2 {
		t.Fatalf("BufferLines line count = %d, want 2", len(lines))
	}
	if got, want := stripANSI(lines[0]), "AB  R"; got != want {
		t.Fatalf("line 0 = %q, want %q", got, want)
	}
	if got, want := stripANSI(lines[1]), " Z   "; got != want {
		t.Fatalf("line 1 = %q, want %q", got, want)
	}
	if !strings.Contains(lines[0], "\x1b[38;5;42mAB") {
		t.Errorf("line 0 should coalesce same-foreground cells, got %q", lines[0])
	}
	if !strings.Contains(lines[0], "\x1b[1;38;5;2;48;5;1mR") {
		t.Errorf("reversed bold cell should swap fg/bg and set bold, got %q", lines[0])
	}
}

func TestBufferLinesHeadlessTermuiWidgets(t *testing.T) {
	buf := ui.NewBuffer(image.Rect(0, 0, 24, 8))

	gauge := widgets.NewGauge()
	gauge.Border = false
	gauge.SetRect(0, 0, 24, 3)
	gauge.Percent = 50
	gauge.Label = "Quota"
	gauge.BarColor = ui.Color(34)
	gauge.Draw(buf)

	list := widgets.NewList()
	list.Border = false
	list.SetRect(0, 3, 24, 8)
	list.Rows = []string{"alpha", "beta"}
	list.TextStyle = ui.Style{Fg: ui.Color(220), Bg: ui.ColorClear}
	list.Draw(buf)

	plain := stripANSI(strings.Join(BufferLines(buf), "\n"))
	for _, want := range []string{"Quota", "alpha", "beta"} {
		if !strings.Contains(plain, want) {
			t.Fatalf("headless termui output missing %q:\n%s", want, plain)
		}
	}
}
