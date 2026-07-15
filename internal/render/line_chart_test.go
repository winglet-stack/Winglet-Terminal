package render

import (
	"math"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"wingletterminal/internal/domain"
)

func TestDailyChartDimensionsLabelsGridLineAndDeterminism(t *testing.T) {
	start := time.Date(2026, 7, 6, 0, 0, 0, 0, time.UTC)
	read := domain.EarnedIntraday{
		HasData:  true,
		DayStart: start,
		Now:      start.Add(18 * time.Hour),
		Anchors: []domain.EarnedAnchor{
			{At: start, Cumulative: 0},
			{At: start.Add(6 * time.Hour), Cumulative: 10},
			{At: start.Add(12 * time.Hour), Cumulative: 25},
			{At: start.Add(18 * time.Hour), Cumulative: 25},
		},
	}
	read.SlotCounts[12] = 1
	read.SlotCounts[24] = 2

	const w, h = 32, 8
	out := DailyChart(read, domain.DefaultTrendsConfig(), w, h)
	if again := DailyChart(read, domain.DefaultTrendsConfig(), w, h); again != out {
		t.Fatal("DailyChart is not deterministic for identical input")
	}

	lines := strings.Split(out, "\n")
	assertChartShape(t, lines, w, h+1)
	axis := stripANSI(lines[len(lines)-1])
	if !strings.Contains(axis, "00:00") || !strings.Contains(axis, "24:00") {
		t.Fatalf("daily axis = %q, want 00:00 and 24:00", axis)
	}
	if !strings.Contains(out, "\x1b[38;5;220m") {
		t.Fatalf("daily chart missing gold line color 220:\n%q", out)
	}
	if strings.Contains(out, "\x1b[38;5;39m") {
		t.Fatalf("daily line chart rendered count-bar blue 39:\n%q", out)
	}
	if !strings.Contains(out, "\x1b[2;38;5;238m") {
		t.Fatalf("daily chart missing faint grey grid:\n%q", out)
	}

	plain := stripANSI(strings.Join(lines[:h], "\n"))
	if strings.ContainsRune(plain, glyphPillar) {
		t.Fatalf("daily line chart rendered task-count bars:\n%s", plain)
	}
	if !containsBraille(plain) {
		t.Fatalf("daily chart missing braille line:\n%s", plain)
	}
	if !strings.Contains(plain, "25") || !strings.Contains(plain, "0") {
		t.Fatalf("daily chart missing dynamic y labels:\n%s", plain)
	}
	if countRune(plain, glyphFlatLine) == 0 {
		t.Fatalf("daily chart missing dotted grid:\n%s", plain)
	}
}

func TestWeeklyChartDrawsGridAndDayLabels(t *testing.T) {
	start := time.Date(2026, 7, 6, 0, 0, 0, 0, time.UTC)
	read := domain.EarnedWeekStamps{
		HasData:    true,
		WeekStart:  start,
		Now:        start.AddDate(0, 0, 5),
		Cumulative: true,
		Anchors: []domain.EarnedAnchor{
			{At: start, Cumulative: 0},
			{At: start.AddDate(0, 0, 3).Add(12 * time.Hour), Cumulative: 20},
			{At: start.AddDate(0, 0, 5), Cumulative: 20},
		},
	}
	read.DayCounts[0] = 1
	read.DayCounts[3] = 3

	const w, h = 35, 7
	lines := strings.Split(WeeklyChart(read, domain.DefaultTrendsConfig(), w, h), "\n")
	assertChartShape(t, lines, w, h+1)

	axis := stripANSI(lines[len(lines)-1])
	if !strings.Contains(axis, "Mon") || !strings.Contains(axis, "Sun") {
		t.Fatalf("weekly axis = %q, want weekday labels", axis)
	}

	out := strings.Join(lines, "\n")
	if strings.Contains(out, "\x1b[38;5;39m") {
		t.Fatalf("weekly line chart rendered count-bar blue 39:\n%q", out)
	}
	plain := stripANSI(strings.Join(lines[:h], "\n"))
	if strings.ContainsRune(plain, glyphPillar) {
		t.Fatalf("weekly line chart rendered task-count bars:\n%s", plain)
	}
	if !strings.Contains(out, "\x1b[2;38;5;238m") || countRune(plain, glyphFlatLine) == 0 {
		t.Fatalf("weekly chart missing dotted reference grid:\n%q", out)
	}
}

func TestLineChartsEmptyBlankGrid(t *testing.T) {
	const w, h = 18, 5
	for name, out := range map[string]string{
		"daily":  DailyChart(domain.EarnedIntraday{}, domain.DefaultTrendsConfig(), w, h),
		"weekly": WeeklyChart(domain.EarnedWeekStamps{}, domain.DefaultTrendsConfig(), w, h),
	} {
		t.Run(name, func(t *testing.T) {
			lines := strings.Split(out, "\n")
			assertChartShape(t, lines, w, h+1)
			for i, line := range lines {
				if strings.TrimSpace(stripANSI(line)) != "" {
					t.Fatalf("empty line %d = %q, want blank", i, stripANSI(line))
				}
			}
		})
	}
}

func TestFoldDailySlotCountsMapsHalfHoursToFourHourBuckets(t *testing.T) {
	var slots [48]int
	slots[0] = 1
	slots[7] = 2
	slots[8] = 3
	slots[15] = 4
	slots[24] = 5
	slots[47] = 6

	got := FoldDailySlotCounts(slots)
	want := []int{3, 7, 0, 5, 0, 6}
	if len(got) != len(want) {
		t.Fatalf("bucket count = %d, want %d: %v", len(got), len(want), got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("bucket %d = %d, want %d (all=%v)", i, got[i], want[i], got)
		}
	}
}

func TestCompletionBarPanelLabelsOwnMaxScalingAndDailyTicks(t *testing.T) {
	counts := []int{0, 3, 1, 2, 0, 1}
	const w, h = 23, 6
	out := CompletionBarPanel(counts, DailyCompletionBarTicks, w, h)
	lines := strings.Split(out, "\n")
	assertChartShape(t, lines, w, h)
	if !strings.Contains(out, "\x1b[38;5;39m") {
		t.Fatalf("bar panel missing blue bar color 39:\n%q", out)
	}

	plain := stripANSI(out)
	plainLines := strings.Split(plain, "\n")
	tickRow := plainLines[len(plainLines)-1]
	for _, tick := range DailyCompletionBarTicks {
		if !strings.Contains(tickRow, tick) {
			t.Fatalf("daily tick row %q missing %q", tickRow, tick)
		}
	}

	cols := completionBarColumns(len(counts), w)
	for i := 1; i < len(cols); i++ {
		if gap := cols[i] - cols[i-1] - 1; gap < 1 {
			t.Fatalf("bar columns %v leave gap %d between %d and %d, want >=1", cols, gap, i-1, i)
		}
	}
	for i, count := range counts {
		if count == 0 {
			continue
		}
		if got := runeAt(plainLines[0], cols[i]); got != []rune(strconv.Itoa(count))[0] {
			t.Fatalf("label at bar %d col %d = %q, want %d\n%s", i, cols[i], got, count, plain)
		}
	}

	maxCol := cols[1]
	barCells := 0
	for _, line := range plainLines[1 : h-1] {
		if runeAt(line, maxCol) == glyphBlock {
			barCells++
		}
	}
	if barCells != h-2 {
		t.Fatalf("own-max bar height = %d, want %d\n%s", barCells, h-2, plain)
	}
}

func TestCompletionBarPanelWeeklyTicksAndSevenSeparatedBars(t *testing.T) {
	counts := []int{1, 2, 3, 4, 5, 6, 7}
	const w, h = 13, 5
	lines := strings.Split(CompletionBarPanel(counts, WeeklyCompletionBarTicks, w, h), "\n")
	assertChartShape(t, lines, w, h)
	plainLines := strings.Split(stripANSI(strings.Join(lines, "\n")), "\n")

	tickRow := strings.TrimRight(plainLines[len(plainLines)-1], " ")
	if tickRow != "M T W T F S S" {
		t.Fatalf("weekly tick row = %q, want compact weekday ticks", tickRow)
	}

	cols := completionBarColumns(len(counts), w)
	if len(cols) != 7 {
		t.Fatalf("weekly column count = %d, want 7", len(cols))
	}
	for i := 1; i < len(cols); i++ {
		if gap := cols[i] - cols[i-1] - 1; gap < 1 {
			t.Fatalf("weekly columns %v leave gap %d between %d and %d, want >=1", cols, gap, i-1, i)
		}
	}
	for i, col := range cols {
		found := false
		for _, line := range plainLines[1 : h-1] {
			if runeAt(line, col) == glyphBlock {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("weekly bar %d at col %d missing:\n%s", i, col, strings.Join(plainLines, "\n"))
		}
	}
}

func TestCompletionBarPanelShortHeightUsesPeakReference(t *testing.T) {
	const w, h = 10, 3
	lines := strings.Split(CompletionBarPanel([]int{3}, []string{"M"}, w, h), "\n")
	assertChartShape(t, lines, w, h)
	plain := stripANSI(strings.Join(lines, "\n"))
	if !strings.Contains(plain, "max 3") {
		t.Fatalf("short panel missing peak reference:\n%s", plain)
	}
	if strings.Contains(plain, "\n3") {
		t.Fatalf("short panel rendered per-bar label instead of peak reference:\n%s", plain)
	}
}

func TestCompletionBarPanelEmptyFallback(t *testing.T) {
	const w, h = 16, 4
	for name, counts := range map[string][]int{
		"empty": nil,
		"zero":  {0, 0, 0},
	} {
		t.Run(name, func(t *testing.T) {
			lines := strings.Split(CompletionBarPanel(counts, DailyCompletionBarTicks, w, h), "\n")
			assertChartShape(t, lines, w, h)
			plain := stripANSI(strings.Join(lines, "\n"))
			if !strings.Contains(plain, "No completions") {
				t.Fatalf("empty fallback missing message:\n%s", plain)
			}
			if strings.ContainsRune(plain, glyphBlock) {
				t.Fatalf("empty fallback drew bars:\n%s", plain)
			}
		})
	}
}

func TestDenseChartSeriesPinsAnchorsAndStaysFlatBetween(t *testing.T) {
	start := time.Date(2026, 7, 6, 0, 0, 0, 0, time.UTC)
	anchors := []domain.EarnedAnchor{
		{At: start, Cumulative: 0},
		{At: start.Add(6 * time.Hour), Cumulative: 10},
		{At: start.Add(12 * time.Hour), Cumulative: 20},
		{At: start.Add(18 * time.Hour), Cumulative: 20},
	}

	data, maxY := denseChartSeries(anchors, start, start.Add(24*time.Hour), start.Add(18*time.Hour), 25)
	if maxY != 20 {
		t.Fatalf("maxY = %.1f, want 20", maxY)
	}
	for col, want := range map[int]float64{
		0:  0,
		6:  10,
		11: 10,
		12: 20,
		17: 20,
		18: 20,
	} {
		if data[col] != want {
			t.Fatalf("data[%d] = %.1f, want %.1f (data=%v)", col, data[col], want, data)
		}
	}
}

func TestMomentumNoiseDeterministicAnchorExactAndCapped(t *testing.T) {
	start := time.Date(2026, 7, 6, 0, 0, 0, 0, time.UTC)
	end := start.Add(24 * time.Hour)
	now := start.Add(18 * time.Hour)
	anchors := []domain.EarnedAnchor{
		{At: start, Cumulative: 0},
		{At: start.Add(6 * time.Hour), Cumulative: 10},
		{At: start.Add(12 * time.Hour), Cumulative: 24},
		{At: now, Cumulative: 24},
	}

	const w = 49
	baseline, _ := denseChartSeries(anchors, start, end, now, w)
	noised, _ := chartSeries(anchors, start, end, now, 12, true, dailyNoiseSeed(start, end, w), w)
	again, _ := chartSeries(anchors, start, end, now, 12, true, dailyNoiseSeed(start, end, w), w)
	if !sameFloatSlice(noised, again) {
		t.Fatalf("noise is not deterministic:\n%v\n%v", noised, again)
	}

	maxDelta := 0.0
	for i := range noised {
		delta := math.Abs(noised[i] - baseline[i])
		if delta > maxDelta {
			maxDelta = delta
		}
		if delta > 0.5+1e-9 {
			t.Fatalf("noise delta %.6f at %d exceeds 0.5 cap", delta, i)
		}
	}
	if maxDelta == 0 {
		t.Fatal("noise max delta = 0, want visible cosmetic movement")
	}

	for _, anchor := range anchors {
		col := timeChartColumn(anchor.At, start, end, w)
		if noised[col] != baseline[col] {
			t.Fatalf("anchor column %d moved: got %.6f want %.6f", col, noised[col], baseline[col])
		}
	}
}

func TestMomentumNoiseFlagOffAndZeroVolatilityStayFlat(t *testing.T) {
	start := time.Date(2026, 7, 6, 0, 0, 0, 0, time.UTC)
	end := start.Add(24 * time.Hour)
	now := start.Add(18 * time.Hour)
	anchors := []domain.EarnedAnchor{
		{At: start, Cumulative: 0},
		{At: start.Add(9 * time.Hour), Cumulative: 8},
		{At: now, Cumulative: 8},
	}

	const w = 49
	baseline, baseMax := denseChartSeries(anchors, start, end, now, w)
	off, offMax := chartSeries(anchors, start, end, now, 20, false, dailyNoiseSeed(start, end, w), w)
	if offMax != baseMax || !sameFloatSlice(off, baseline) {
		t.Fatalf("flag-off series changed baseline:\nbase %.2f %v\noff  %.2f %v", baseMax, baseline, offMax, off)
	}

	zero, zeroMax := chartSeries(anchors, start, end, now, 0, true, dailyNoiseSeed(start, end, w), w)
	if zeroMax != baseMax || !sameFloatSlice(zero, baseline) {
		t.Fatalf("zero-volatility series changed baseline:\nbase %.2f %v\nzero %.2f %v", baseMax, baseline, zeroMax, zero)
	}
}

func TestMomentumNoiseVolatilityScalesMonotonicallyBeforeCap(t *testing.T) {
	start := time.Date(2026, 7, 6, 0, 0, 0, 0, time.UTC)
	end := start.Add(24 * time.Hour)
	now := start.Add(18 * time.Hour)
	anchors := []domain.EarnedAnchor{
		{At: start, Cumulative: 0},
		{At: start.Add(12 * time.Hour), Cumulative: 10},
		{At: now, Cumulative: 10},
	}

	const w = 49
	baseline, _ := denseChartSeries(anchors, start, end, now, w)
	low, _ := chartSeries(anchors, start, end, now, 1, true, dailyNoiseSeed(start, end, w), w)
	high, _ := chartSeries(anchors, start, end, now, 4, true, dailyNoiseSeed(start, end, w), w)

	lowDelta := maxAbsDelta(low, baseline)
	highDelta := maxAbsDelta(high, baseline)
	if !(highDelta > lowDelta) {
		t.Fatalf("max delta did not increase with volatility: low %.6f high %.6f", lowDelta, highDelta)
	}
	if highDelta > 0.5+1e-9 {
		t.Fatalf("high max delta %.6f exceeds cap", highDelta)
	}
}

func TestMomentumNoiseSameSlotNowKeepsPastPixelsIdentical(t *testing.T) {
	start := time.Date(2026, 7, 6, 0, 0, 0, 0, time.UTC)
	end := start.Add(24 * time.Hour)
	now := start.Add(18 * time.Hour)
	later := now.Add(time.Minute)
	anchors := []domain.EarnedAnchor{
		{At: start, Cumulative: 0},
		{At: start.Add(8 * time.Hour), Cumulative: 11},
		{At: now, Cumulative: 11},
	}
	laterAnchors := append([]domain.EarnedAnchor(nil), anchors...)
	laterAnchors[len(laterAnchors)-1].At = later

	const w = 49
	if timeChartColumn(now, start, end, w) != timeChartColumn(later, start, end, w) {
		t.Fatal("test setup expected now and later to share a chart column")
	}
	noised, _ := chartSeries(anchors, start, end, now, 5, true, dailyNoiseSeed(start, end, w), w)
	laterNoised, _ := chartSeries(laterAnchors, start, end, later, 5, true, dailyNoiseSeed(start, end, w), w)
	if !sameFloatSlice(noised, laterNoised) {
		t.Fatalf("same-column now changed past pixels:\n%v\n%v", noised, laterNoised)
	}
}

func TestPredictionOverlayDailyDrawsFaintLabelAndStaysDeterministic(t *testing.T) {
	start := time.Date(2026, 7, 6, 0, 0, 0, 0, time.UTC)
	read := domain.EarnedIntraday{
		HasData:  true,
		DayStart: start,
		Now:      start.Add(12 * time.Hour),
		Anchors: []domain.EarnedAnchor{
			{At: start, Cumulative: 0},
			{At: start.Add(8 * time.Hour), Cumulative: 20},
			{At: start.Add(12 * time.Hour), Cumulative: 20},
		},
	}
	read.SlotCounts[16] = 1
	cfg := domain.DefaultTrendsConfig()
	cfg.Prediction = true
	cfg.MomentumNoise = true

	out := DailyChart(read, cfg, 64, 10)
	if again := DailyChart(read, cfg, 64, 10); again != out {
		t.Fatal("prediction overlay is not deterministic for identical input")
	}
	if !strings.Contains(stripANSI(out), predictionLabel) {
		t.Fatalf("daily prediction label missing:\n%s", stripANSI(out))
	}
	if !strings.Contains(out, "\x1b[2;38;5;102m") {
		t.Fatalf("prediction overlay missing faint hue 102:\n%q", out)
	}
	if strings.Contains(out, "\x1b[2;38;5;220m"+predictionLabel) {
		t.Fatalf("prediction label used gold styling:\n%q", out)
	}
	if !strings.Contains(out, "\x1b[38;5;220m") {
		t.Fatalf("gold earned line disappeared:\n%q", out)
	}
	if strings.Contains(out, "\x1b[38;5;39m") {
		t.Fatalf("prediction chart rendered count-bar blue 39:\n%q", out)
	}
}

func TestLineGridDynamicPeakAdaptiveLevelsAndTickDegrade(t *testing.T) {
	if got := friendlyPointPeak(26); got != 50 {
		t.Fatalf("friendlyPointPeak(26) = %d, want 50", got)
	}
	if got := friendlyPointPeak(23); got != 25 {
		t.Fatalf("friendlyPointPeak(23) = %d, want 25", got)
	}
	for h, want := range map[int]int{5: 3, 8: 4, 12: 5} {
		if got := lineGridLevels(h); got != want {
			t.Fatalf("lineGridLevels(%d) = %d, want %d", h, got, want)
		}
	}

	dailyNarrow := chooseLineTicks(dailyLineTicks(), 18)
	if labels := tickLabels(dailyNarrow); labels != "00:00,12:00,24:00" {
		t.Fatalf("narrow daily ticks = %s, want 00:00,12:00,24:00", labels)
	}
	dailyCramped := chooseLineTicks(dailyLineTicks(), 10)
	if labels := tickLabels(dailyCramped); labels != "00:00,24:00" {
		t.Fatalf("cramped daily ticks = %s, want 00:00,24:00", labels)
	}

	start := time.Date(2026, 7, 6, 0, 0, 0, 0, time.UTC)
	weeklyCramped := chooseLineTicks(weeklyLineTicks(start), 14)
	if labels := tickLabels(weeklyCramped); labels != "Mon,Sun" {
		t.Fatalf("cramped weekly ticks = %s, want Mon,Sun", labels)
	}
}

func TestLineGridDrawOrderLetsCurveAndPredictionWin(t *testing.T) {
	start := time.Date(2026, 7, 6, 0, 0, 0, 0, time.UTC)
	read := domain.EarnedIntraday{
		HasData:  true,
		DayStart: start,
		Now:      start.Add(12 * time.Hour),
		Anchors: []domain.EarnedAnchor{
			{At: start, Cumulative: 0},
			{At: start.Add(12 * time.Hour), Cumulative: 10},
		},
	}
	read.SlotCounts[24] = 1
	cfg := domain.DefaultTrendsConfig()
	cfg.Prediction = true

	out := DailyChart(read, cfg, 48, 8)
	plain := stripANSI(out)
	if !containsBraille(plain) {
		t.Fatalf("gold curve did not draw over grid:\n%s", plain)
	}
	if !strings.Contains(out, "\x1b[2;38;5;102m") {
		t.Fatalf("prediction did not draw over grid:\n%q", out)
	}
	if countRune(plain, glyphFlatLine) == 0 {
		t.Fatalf("test setup missing grid/prediction dots:\n%s", plain)
	}
}

func TestPredictionOverlayDailyGuardSuppressesZeroCompletionsAndEarlyElapsed(t *testing.T) {
	start := time.Date(2026, 7, 6, 0, 0, 0, 0, time.UTC)
	cfg := domain.DefaultTrendsConfig()
	cfg.Prediction = true

	zeroCompletions := domain.EarnedIntraday{
		HasData:  true,
		DayStart: start,
		Now:      start.Add(4 * time.Hour),
		Anchors: []domain.EarnedAnchor{
			{At: start, Cumulative: 0},
			{At: start.Add(4 * time.Hour), Cumulative: 0},
		},
	}
	if out := DailyChart(zeroCompletions, cfg, 48, 8); strings.Contains(out, predictionLabel) || strings.Contains(out, "\x1b[2;38;5;102m") {
		t.Fatalf("prediction drew with zero completions:\n%q", out)
	}

	tooEarly := domain.EarnedIntraday{
		HasData:  true,
		DayStart: start,
		Now:      start.Add(90 * time.Minute),
		Anchors: []domain.EarnedAnchor{
			{At: start, Cumulative: 0},
			{At: start.Add(60 * time.Minute), Cumulative: 8},
			{At: start.Add(90 * time.Minute), Cumulative: 8},
		},
	}
	tooEarly.SlotCounts[2] = 1
	if out := DailyChart(tooEarly, cfg, 48, 8); strings.Contains(out, predictionLabel) || strings.Contains(out, "\x1b[2;38;5;102m") {
		t.Fatalf("prediction drew before the 2h daily guard:\n%q", out)
	}
}

func TestPredictionOverlayDailySuppressesClosedFrameAndDropsNarrowLabel(t *testing.T) {
	start := time.Date(2026, 7, 6, 0, 0, 0, 0, time.UTC)
	cfg := domain.DefaultTrendsConfig()
	cfg.Prediction = true

	closed := domain.EarnedIntraday{
		HasData:  true,
		DayStart: start,
		Now:      start.Add(24 * time.Hour),
		Anchors: []domain.EarnedAnchor{
			{At: start, Cumulative: 0},
			{At: start.Add(12 * time.Hour), Cumulative: 20},
			{At: start.Add(24 * time.Hour), Cumulative: 20},
		},
	}
	closed.SlotCounts[24] = 1
	if out := DailyChart(closed, cfg, 48, 8); strings.Contains(out, predictionLabel) || strings.Contains(out, "\x1b[2;38;5;102m") {
		t.Fatalf("prediction drew on a closed daily frame:\n%q", out)
	}

	narrow := closed
	narrow.Now = start.Add(12 * time.Hour)
	narrow.Anchors[len(narrow.Anchors)-1].At = narrow.Now
	out := DailyChart(narrow, cfg, 12, 6)
	if strings.Contains(stripANSI(out), predictionLabel) {
		t.Fatalf("narrow chart should drop prediction label:\n%s", stripANSI(out))
	}
	if !strings.Contains(out, "\x1b[2;38;5;102m") {
		t.Fatalf("narrow chart should still draw the prediction segment:\n%q", out)
	}
}

func TestPredictionOverlayWeeklyGuardAndSawtoothSuppression(t *testing.T) {
	start := time.Date(2026, 7, 6, 0, 0, 0, 0, time.UTC)
	read := domain.EarnedWeekStamps{
		HasData:    true,
		WeekStart:  start,
		Now:        start.Add(36 * time.Hour),
		Cumulative: true,
		Anchors: []domain.EarnedAnchor{
			{At: start, Cumulative: 0},
			{At: start.Add(30 * time.Hour), Cumulative: 18},
			{At: start.Add(36 * time.Hour), Cumulative: 18},
		},
	}
	read.DayCounts[1] = 1
	cfg := domain.DefaultTrendsConfig()
	cfg.Prediction = true
	cfg.WeeklyCumulative = true

	if out := WeeklyChart(read, cfg, 70, 10); !strings.Contains(stripANSI(out), predictionLabel) {
		t.Fatalf("weekly prediction label missing:\n%s", stripANSI(out))
	}

	early := read
	early.Now = start.Add(23 * time.Hour)
	early.Anchors[len(early.Anchors)-1].At = early.Now
	if out := WeeklyChart(early, cfg, 70, 10); strings.Contains(out, predictionLabel) || strings.Contains(out, "\x1b[2;38;5;102m") {
		t.Fatalf("prediction drew before the 24h weekly guard:\n%q", out)
	}

	cfg.WeeklyCumulative = false
	if out := WeeklyChart(read, cfg, 70, 10); strings.Contains(out, predictionLabel) || strings.Contains(out, "\x1b[2;38;5;102m") {
		t.Fatalf("prediction drew on sawtooth weekly:\n%q", out)
	}

	daily := domain.EarnedIntraday{
		HasData:  true,
		DayStart: start,
		Now:      start.Add(12 * time.Hour),
		Anchors: []domain.EarnedAnchor{
			{At: start, Cumulative: 0},
			{At: start.Add(10 * time.Hour), Cumulative: 12},
			{At: start.Add(12 * time.Hour), Cumulative: 12},
		},
	}
	daily.SlotCounts[20] = 1
	if out := DailyChart(daily, cfg, 64, 10); !strings.Contains(stripANSI(out), predictionLabel) {
		t.Fatalf("daily prediction should ignore WeeklyCumulative=false:\n%s", stripANSI(out))
	}
}

func TestNoiseHelperUsesProjectedAnchors(t *testing.T) {
	anchors := []domain.EarnedAnchor{
		{At: time.Unix(0, 0)},
		{At: time.Unix(10, 0)},
	}
	deltas := noise(anchors, 100, 2000, 11)
	if deltas[0] != 0 || deltas[10] != 0 {
		t.Fatalf("projected anchor deltas = %.6f %.6f, want 0", deltas[0], deltas[10])
	}
	if got := maxAbs(deltas); got > 0.5+1e-9 {
		t.Fatalf("max projected delta %.6f exceeds cap", got)
	}
}

func assertChartShape(t *testing.T, lines []string, w, wantLines int) {
	t.Helper()
	if len(lines) != wantLines {
		t.Fatalf("line count = %d, want %d", len(lines), wantLines)
	}
	for i, line := range lines {
		if got := utf8.RuneCountInString(stripANSI(line)); got != w {
			t.Fatalf("line %d width = %d, want %d: %q", i, got, w, stripANSI(line))
		}
	}
}

func containsBraille(s string) bool {
	for _, r := range s {
		if r >= '\u2800' && r <= '\u28ff' {
			return true
		}
	}
	return false
}

func countRune(s string, want rune) int {
	count := 0
	for _, r := range s {
		if r == want {
			count++
		}
	}
	return count
}

func tickLabels(ticks []lineTick) string {
	labels := make([]string, len(ticks))
	for i, tick := range ticks {
		labels[i] = tick.label
	}
	return strings.Join(labels, ",")
}

func sameFloatSlice(a, b []float64) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func maxAbsDelta(a, b []float64) float64 {
	max := 0.0
	for i := range a {
		if delta := math.Abs(a[i] - b[i]); delta > max {
			max = delta
		}
	}
	return max
}

func maxAbs(values []float64) float64 {
	max := 0.0
	for _, value := range values {
		if v := math.Abs(value); v > max {
			max = v
		}
	}
	return max
}
