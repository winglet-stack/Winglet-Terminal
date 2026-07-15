package render

import (
	"math"
	"strings"
)

const (
	glyphPillar   = '█'
	glyphFlatLine = '·'
)

var (
	toneLine  = ANSIStyle{Foreground: FieldTone(FieldTonePoints)}
	toneLabel = ANSIStyle{Foreground: FieldTone(FieldToneCount)}
)

type cell struct {
	r  rune
	st ANSIStyle
}

type grid [][]cell

func newGrid(rows, cols int) grid {
	g := make(grid, rows)
	for r := range g {
		g[r] = make([]cell, cols)
		for c := range g[r] {
			g[r][c] = cell{r: ' '}
		}
	}
	return g
}

func (g grid) set(row, col int, r rune, st ANSIStyle) {
	if row < 0 || row >= len(g) || col < 0 || col >= len(g[0]) {
		return
	}
	g[row][col] = cell{r: r, st: st}
}

func (g grid) placeString(row, col int, s string, st ANSIStyle) {
	for i, r := range []rune(s) {
		g.set(row, col+i, r, st)
	}
}

func renderGrid(g grid) []string {
	lines := make([]string, len(g))
	for r, row := range g {
		lines[r] = renderRow(row)
	}
	return lines
}

func renderRow(row []cell) string {
	var b strings.Builder
	i := 0
	for i < len(row) {
		st := row[i].st
		var run []rune
		for i < len(row) && row[i].st == st {
			run = append(run, row[i].r)
			i++
		}
		b.WriteString(ansiWrap(string(run), st))
	}
	return b.String()
}

func ansiWrap(s string, st ANSIStyle) string {
	if s == "" {
		return s
	}
	var codes []string
	if st.Bold {
		codes = append(codes, "1")
	}
	if st.Faint {
		codes = append(codes, "2")
	}
	if st.Foreground != "" {
		codes = append(codes, "38;5;"+string(st.Foreground))
	}
	if st.Background != "" {
		codes = append(codes, "48;5;"+string(st.Background))
	}
	if len(codes) == 0 {
		return s
	}
	return "\x1b[" + strings.Join(codes, ";") + "m" + s + "\x1b[0m"
}

func scaleChartCell(v, max, height int) int {
	if v <= 0 {
		return 0
	}
	if max < 1 {
		max = 1
	}
	cells := int(math.Round(float64(v) / float64(max) * float64(height)))
	if cells < 1 {
		cells = 1
	}
	if cells > height {
		cells = height
	}
	return cells
}

func clampDim(n int) int {
	if n < 1 {
		return 1
	}
	return n
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func writeRunes(row []rune, col int, s string, limit int) {
	for _, r := range []rune(s) {
		if col < 0 || col >= len(row) || col >= limit {
			return
		}
		row[col] = r
		col++
	}
}

func trailingSpaces(row []rune) int {
	n := 0
	for i := len(row) - 1; i >= 0 && row[i] == ' '; i-- {
		n++
	}
	return n
}

func joinLines(lines []string) string {
	return strings.Join(lines, "\n")
}
