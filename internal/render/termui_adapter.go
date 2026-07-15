package render

import (
	"image"
	"strconv"

	ui "github.com/gizak/termui/v3"
)

func init() {
	for i := 0; i <= 255; i++ {
		ui.StyleParserColorMap[strconv.Itoa(i)] = ui.Color(i)
	}
}

func mapStyle(s ui.Style) ANSIStyle {
	fg, bg := s.Fg, s.Bg
	if s.Modifier&ui.ModifierReverse != 0 {
		fg, bg = bg, fg
	}

	out := ANSIStyle{}
	if fg != ui.ColorClear {
		out.Foreground = ANSI256(strconv.Itoa(int(fg)))
	}
	if bg != ui.ColorClear {
		out.Background = ANSI256(strconv.Itoa(int(bg)))
	}
	if s.Modifier&ui.ModifierBold != 0 {
		out.Bold = true
	}
	return out
}

// BufferLines converts a headless termui Buffer into ANSI-rendered rows.
// termui is used only through Draw(*Buffer); ui.Init/ui.Render must never be
// needed for this adapter.
func BufferLines(buf *ui.Buffer) []string {
	return bufferLinesWithStyles(buf, nil)
}

func bufferLinesWithStyles(buf *ui.Buffer, styles map[image.Point]ANSIStyle) []string {
	if buf == nil || buf.Dx() <= 0 || buf.Dy() <= 0 {
		return nil
	}

	g := newGrid(buf.Dy(), buf.Dx())
	for y := buf.Min.Y; y < buf.Max.Y; y++ {
		for x := buf.Min.X; x < buf.Max.X; x++ {
			c := buf.GetCell(image.Pt(x, y))
			r := c.Rune
			if r == 0 {
				r = ' '
			}
			st := mapStyle(c.Style)
			if override, ok := styles[image.Pt(x, y)]; ok {
				st = override
			}
			g.set(y-buf.Min.Y, x-buf.Min.X, r, st)
		}
	}
	return renderGrid(g)
}
