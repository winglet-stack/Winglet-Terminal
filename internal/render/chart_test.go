package render

import (
	"regexp"
	"testing"
)

var ansiRe = regexp.MustCompile("\x1b\\[[0-9;]*m")

func stripANSI(s string) string { return ansiRe.ReplaceAllString(s, "") }

func runeAt(line string, col int) rune {
	rs := []rune(stripANSI(line))
	if col < 0 || col >= len(rs) {
		return ' '
	}
	return rs[col]
}

func TestScaleChartCell(t *testing.T) {
	cases := []struct {
		v, max, height, want int
	}{
		{0, 10, 8, 0},
		{1, 100, 8, 1},
		{100, 100, 8, 8},
		{50, 100, 8, 4},
		{200, 100, 8, 8},
	}
	for _, c := range cases {
		if got := scaleChartCell(c.v, c.max, c.height); got != c.want {
			t.Errorf("scaleChartCell(%d,%d,%d) = %d, want %d", c.v, c.max, c.height, got, c.want)
		}
	}
}
