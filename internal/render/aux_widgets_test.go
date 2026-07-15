package render

import (
	"regexp"
	"strings"
	"testing"
	"time"

	"wingletterminal/internal/domain"
)

var ansiRE = regexp.MustCompile(`\x1b\[[0-9;]*m`)

func TestProjectMixBarRendersAlignedStacks(t *testing.T) {
	mix := projectMixFixture()

	got := ProjectMixBar(mix, 32, 7)
	assertPlainSize(t, got, 32, 7)
	if got != ProjectMixBar(mix, 32, 7) {
		t.Fatal("ProjectMixBar is not deterministic")
	}
	for _, code := range []string{"63", "69", "245"} {
		if !strings.Contains(got, "\x1b[38;5;"+code+"m") {
			t.Fatalf("ProjectMixBar missing hue %s", code)
		}
	}

	lines := plainLines(got)
	alphaRow := renderedLineIndexContaining(t, lines, "Alpha")
	betaRow := renderedLineIndexContaining(t, lines, "Beta")
	otherRow := renderedLineIndexContaining(t, lines, "Other")
	if !(alphaRow < betaRow && betaRow < otherRow) {
		t.Fatalf("legend order = Alpha:%d Beta:%d Other:%d, want stack order", alphaRow, betaRow, otherRow)
	}
	if !strings.Contains(lines[6], "Last") || !strings.Contains(lines[6], "This") {
		t.Fatalf("missing bar labels: %#v", lines)
	}
	if auxRuneAt(lines, 0, 5) != '█' || auxRuneAt(lines, 5, 5) != '█' {
		t.Fatalf("stack should still draw top and bottom segments: %#v", lines)
	}

	rawLines := strings.Split(got, "\n")
	for _, tc := range []struct {
		name string
		hue  string
	}{
		{"Alpha", "63"},
		{"Beta", "69"},
		{"Other", "245"},
	} {
		line := renderedLineContaining(t, rawLines, tc.name)
		if styledRuneCount(line, "38;5;"+tc.hue) < 1 {
			t.Fatalf("legend row for %s missing swatch hue %s: %q", tc.name, tc.hue, line)
		}
	}
}

func TestProjectMixBarTruncatesSideLegendNames(t *testing.T) {
	mix := domain.ProjectMix{
		HasData: true,
		Slots: []domain.ProjectSlot{
			{Name: "ExtremelyLongProjectName", Hue: "63"},
		},
		LastWeek: []int{2},
		ThisWeek: []int{1},
	}

	got := ProjectMixBar(mix, 24, 4)
	assertPlainSize(t, got, 24, 4)
	plain := strings.Join(plainLines(got), "\n")
	if !strings.Contains(plain, "…") {
		t.Fatalf("legend name should truncate with ellipsis:\n%s", plain)
	}
	if strings.Contains(plain, "ExtremelyLongProjectName") {
		t.Fatalf("legend rendered untruncated name:\n%s", plain)
	}
}

func TestProjectMixBarListsAllTopFiveAndOtherSlots(t *testing.T) {
	mix := domain.ProjectMix{
		HasData: true,
		Slots: []domain.ProjectSlot{
			{Name: "Alpha", Hue: "63"},
			{Name: "Beta", Hue: "69"},
			{Name: "Gamma", Hue: "75"},
			{Name: "Delta", Hue: "111"},
			{Name: "Epsilon", Hue: "99"},
			{Name: "Other", Hue: "245", IsOther: true},
		},
		LastWeek: []int{5, 4, 3, 2, 1, 1},
		ThisWeek: []int{1, 2, 3, 4, 5, 1},
	}

	got := ProjectMixBar(mix, 40, 8)
	assertPlainSize(t, got, 40, 8)
	lines := plainLines(got)
	lastRow := -1
	for _, name := range []string{"Alpha", "Beta", "Gamma", "Delta", "Epsilon", "Other"} {
		row := renderedLineIndexContaining(t, lines, name)
		if row <= lastRow {
			t.Fatalf("legend row for %s = %d after %d, want stack order in %#v", name, row, lastRow, lines)
		}
		lastRow = row
	}
}

func TestProjectMixBarMovesNamedLegendBelowWhenNarrow(t *testing.T) {
	mix := projectMixFixture()

	got := ProjectMixBar(mix, 18, 8)
	assertPlainSize(t, got, 18, 8)
	lines := plainLines(got)
	alphaRow := renderedLineIndexContaining(t, lines, "Alpha")
	betaRow := renderedLineIndexContaining(t, lines, "Beta")
	otherRow := renderedLineIndexContaining(t, lines, "Other")
	if alphaRow < 4 || betaRow < 4 || otherRow < 4 {
		t.Fatalf("narrow named legend should render below bars: %#v", lines)
	}
	if !(alphaRow < betaRow && betaRow < otherRow) {
		t.Fatalf("below legend order = Alpha:%d Beta:%d Other:%d, want stack order", alphaRow, betaRow, otherRow)
	}
	if !strings.Contains(strings.Join(lines, "\n"), "Last") || !strings.Contains(strings.Join(lines, "\n"), "This") {
		t.Fatalf("below layout missing bar labels: %#v", lines)
	}
}

func TestProjectMixBarUsesSwatchesOnlyWhenShort(t *testing.T) {
	mix := projectMixFixture()

	got := ProjectMixBar(mix, 18, 4)
	assertPlainSize(t, got, 18, 4)
	plain := strings.Join(plainLines(got), "\n")
	for _, name := range []string{"Alpha", "Beta", "Other"} {
		if strings.Contains(plain, name) {
			t.Fatalf("short layout should omit names, found %q in:\n%s", name, plain)
		}
	}
	if !strings.Contains(plain, "Last") || !strings.Contains(plain, "This") {
		t.Fatalf("short layout should keep bar labels:\n%s", plain)
	}
	for _, code := range []string{"63", "69", "245"} {
		if styledRuneCount(got, "38;5;"+code) < 1 {
			t.Fatalf("short layout missing swatch hue %s in %q", code, got)
		}
	}
}

func TestProjectMixBarFallbackIsOneLineWithinFrame(t *testing.T) {
	got := ProjectMixBar(domain.ProjectMix{}, 28, 4)
	assertPlainSize(t, got, 28, 4)
	lines := plainLines(got)
	if !strings.HasPrefix(lines[0], "No completions in range") {
		t.Fatalf("fallback line = %q", lines[0])
	}
	if strings.TrimSpace(strings.Join(lines[1:], "")) != "" {
		t.Fatalf("fallback should only write the first line: %#v", lines)
	}
}

func projectMixFixture() domain.ProjectMix {
	return domain.ProjectMix{
		HasData: true,
		Slots: []domain.ProjectSlot{
			{Name: "Alpha", Hue: "63"},
			{Name: "Beta", Hue: "69"},
			{Name: "Other", Hue: "245", IsOther: true},
		},
		LastWeek: []int{3, 1, 2},
		ThisWeek: []int{0, 2, 4},
	}
}

func TestGoalGaugesStacksFourTermuiGauges(t *testing.T) {
	gp := domain.GoalProgress{
		HasData: true,
		Goals: []domain.GoalGauge{
			{Title: "Alpha", Percent: 25, Hue: "63"},
			{Title: "Beta", Percent: 50, Hue: "99"},
			{Title: "Gamma", Percent: 75, Hue: "39"},
			{Title: "Delta", Percent: 100, Hue: "135"},
			{Title: "Ignored", Percent: 100, Hue: "27"},
		},
	}

	got := GoalGauges(gp, 20, 4)
	assertPlainSize(t, got, 20, 4)
	if got != GoalGauges(gp, 20, 4) {
		t.Fatal("GoalGauges is not deterministic")
	}

	lines := strings.Split(got, "\n")
	plain := plainLines(got)
	for _, want := range []string{"Alpha", "Beta", "Gamma", "Delta"} {
		if !strings.Contains(strings.Join(plain, "\n"), want) {
			t.Fatalf("GoalGauges missing label %q:\n%v", want, plain)
		}
	}
	if strings.Contains(strings.Join(plain, "\n"), "Ignored") {
		t.Fatalf("GoalGauges rendered more than four goals:\n%v", plain)
	}

	for i, tc := range []struct {
		bg   string
		want int
	}{
		{bg: "63", want: 5},
		{bg: "99", want: 10},
		{bg: "39", want: 15},
		{bg: "135", want: 20},
	} {
		if got := styledRuneCount(lines[i], "48;5;"+tc.bg); got != tc.want {
			t.Fatalf("gauge row %d colored cells = %d, want %d; row=%q", i, got, tc.want, lines[i])
		}
	}
}

func TestGoalGaugesFallbackIsOneLineWithinFrame(t *testing.T) {
	got := GoalGauges(domain.GoalProgress{}, 24, 2)
	assertPlainSize(t, got, 24, 2)
	lines := plainLines(got)
	if !strings.HasPrefix(lines[0], "No goal progress yet") {
		t.Fatalf("fallback line = %q", lines[0])
	}
	if strings.TrimSpace(lines[1]) != "" {
		t.Fatalf("fallback should only write the first line: %#v", lines)
	}
}

func TestRollingLogBottomAnchorsTemplatesAndTokenHues(t *testing.T) {
	loc := time.FixedZone("UTC+2", 2*3600)
	events := []domain.EarningEvent{
		{
			At:      time.Date(2026, 7, 5, 9, 5, 0, 0, loc),
			Kind:    domain.EventCompletion,
			Title:   "Ship chart",
			Points:  34,
			Project: "Alpha",
			Hue:     "63",
		},
		{At: time.Date(2026, 7, 5, 10, 15, 0, 0, loc), Kind: domain.EventQuotaMet},
		{At: time.Date(2026, 7, 5, 23, 59, 0, 0, loc), Kind: domain.EventPenalty, Points: 12},
	}

	got := RollingLog(events, 48, 5)
	assertPlainSize(t, got, 48, 5)
	if got != RollingLog(events, 48, 5) {
		t.Fatal("RollingLog is not deterministic")
	}

	lines := plainLines(got)
	if strings.TrimSpace(lines[0]) != "" || strings.TrimSpace(lines[1]) != "" {
		t.Fatalf("RollingLog should bottom-anchor sparse events: %#v", lines)
	}
	if !strings.Contains(lines[2], "09:05 ✓ Ship chart +34 pts · Alpha") {
		t.Fatalf("completion row = %q", lines[2])
	}
	if !strings.Contains(lines[3], "10:15 ★ Daily quota met") {
		t.Fatalf("quota row = %q", lines[3])
	}
	if !strings.Contains(lines[4], "23:59 ✗ Quota missed −12") {
		t.Fatalf("penalty row = %q", lines[4])
	}
	for _, want := range []string{
		"\x1b[38;5;220m+34 pts",
		"\x1b[38;5;63mAlpha",
		"\x1b[38;5;34m★ Daily quota met",
		"\x1b[38;5;196m✗ Quota missed −12",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("RollingLog missing styled token %q in %q", want, got)
		}
	}
}

func TestRollingLogUsesNewestEventsAtBottom(t *testing.T) {
	loc := time.UTC
	events := []domain.EarningEvent{
		{At: time.Date(2026, 7, 5, 8, 0, 0, 0, loc), Kind: domain.EventQuotaMet},
		{At: time.Date(2026, 7, 5, 9, 0, 0, 0, loc), Kind: domain.EventQuotaMet},
		{At: time.Date(2026, 7, 5, 10, 0, 0, 0, loc), Kind: domain.EventQuotaMet},
	}

	got := RollingLog(events, 28, 2)
	assertPlainSize(t, got, 28, 2)
	lines := plainLines(got)
	if strings.Contains(strings.Join(lines, "\n"), "08:00") {
		t.Fatalf("RollingLog should trim older events first: %#v", lines)
	}
	if !strings.Contains(lines[0], "09:00") || !strings.Contains(lines[1], "10:00") {
		t.Fatalf("RollingLog did not keep newest rows in oldest-to-newest order: %#v", lines)
	}
}

func TestRollingLogFallbackIsOneLineWithinFrame(t *testing.T) {
	got := RollingLog(nil, 20, 3)
	assertPlainSize(t, got, 20, 3)
	lines := plainLines(got)
	if !strings.HasPrefix(lines[0], "No activity yet") {
		t.Fatalf("fallback line = %q", lines[0])
	}
	if strings.TrimSpace(strings.Join(lines[1:], "")) != "" {
		t.Fatalf("fallback should only write the first line: %#v", lines)
	}
}

func assertPlainSize(t *testing.T, rendered string, w, h int) {
	t.Helper()
	lines := plainLines(rendered)
	if len(lines) != h {
		t.Fatalf("line count = %d, want %d; lines=%#v", len(lines), h, lines)
	}
	for i, line := range lines {
		if got := len([]rune(line)); got != w {
			t.Fatalf("line %d width = %d, want %d; line=%q", i, got, w, line)
		}
	}
}

func plainLines(rendered string) []string {
	return strings.Split(ansiRE.ReplaceAllString(rendered, ""), "\n")
}

func auxRuneAt(lines []string, row, col int) rune {
	return []rune(lines[row])[col]
}

func renderedLineContaining(t *testing.T, lines []string, needle string) string {
	t.Helper()
	for _, line := range lines {
		if strings.Contains(line, needle) {
			return line
		}
	}
	t.Fatalf("missing line containing %q in %#v", needle, lines)
	return ""
}

func renderedLineIndexContaining(t *testing.T, lines []string, needle string) int {
	t.Helper()
	for i, line := range lines {
		if strings.Contains(line, needle) {
			return i
		}
	}
	t.Fatalf("missing line containing %q in %#v", needle, lines)
	return -1
}

func styledRuneCount(line, sgrToken string) int {
	active := false
	count := 0
	for i := 0; i < len(line); {
		if line[i] == '\x1b' && i+1 < len(line) && line[i+1] == '[' {
			end := strings.IndexByte(line[i:], 'm')
			if end < 0 {
				break
			}
			codes := line[i+2 : i+end]
			active = codes != "0" && strings.Contains(codes, sgrToken)
			i += end + 1
			continue
		}
		r, size := rune(line[i]), 1
		if r >= 0x80 {
			r = []rune(line[i:])[0]
			size = len(string(r))
		}
		if active {
			count++
		}
		i += size
	}
	return count
}
