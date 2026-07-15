package render

import (
	"image"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"

	"wingletterminal/internal/domain"

	ui "github.com/gizak/termui/v3"
	"github.com/gizak/termui/v3/widgets"
)

const chartBarBlue ui.Color = 39
const chartLineGold ui.Color = 220
const chartPredictionHue ui.Color = 102
const chartGridGrey ui.Color = 238

const predictionLabel = "prediction"

var tonePrediction = ANSIStyle{Foreground: "102", Faint: true}
var toneChartBar = ANSIStyle{Foreground: ANSI256(strconv.Itoa(int(chartBarBlue)))}
var toneChartGrid = ANSIStyle{Foreground: "238", Faint: true}

var (
	DailyCompletionBarTicks  = []string{"00", "04", "08", "12", "16", "20"}
	WeeklyCompletionBarTicks = []string{"M", "T", "W", "T", "F", "S", "S"}
)

// DailyChart renders today's earning line over a point/timestamp reference grid.
// It returns h chart rows plus one compact x-axis label row.
func DailyChart(d domain.EarnedIntraday, cfg domain.TrendsConfig, w, h int) string {
	w, h = clampDim(w), clampDim(h)
	if !d.HasData {
		return blankChart(w, h)
	}

	start := d.DayStart
	end := start.AddDate(0, 0, 1)
	counts := make([]int, len(d.SlotCounts))
	for i, count := range d.SlotCounts {
		counts[i] = count
	}
	prediction := predictionOverlay(d.Anchors, start, end, d.Now, counts, 2*time.Hour, false, cfg.Prediction)
	return joinLines(drawLineChart(d.Anchors, start, end, d.Now, d.Volatility, cfg.MomentumNoise, dailyNoiseSeed(start, end, w), prediction, dailyLineTicks(), w, h))
}

// WeeklyChart renders this week's earning line over a point/timestamp reference
// grid. It returns h chart rows plus one compact x-axis label row.
func WeeklyChart(wk domain.EarnedWeekStamps, cfg domain.TrendsConfig, w, h int) string {
	w, h = clampDim(w), clampDim(h)
	if !wk.HasData {
		return blankChart(w, h)
	}

	start := wk.WeekStart
	end := start.AddDate(0, 0, 7)
	counts := make([]int, len(wk.DayCounts))
	for i, count := range wk.DayCounts {
		counts[i] = count
	}
	prediction := predictionOverlay(wk.Anchors, start, end, wk.Now, counts, 24*time.Hour, !cfg.WeeklyCumulative, cfg.Prediction)
	return joinLines(drawLineChart(wk.Anchors, start, end, wk.Now, wk.Volatility, cfg.MomentumNoise, weeklyNoiseSeed(start, end, w), prediction, weeklyLineTicks(start), w, h))
}

// FoldDailySlotCounts folds 48 half-hour completion counts into six four-hour
// buckets for the standalone completion-count bar panel.
func FoldDailySlotCounts(slotCounts [48]int) []int {
	buckets := make([]int, 6)
	for i, count := range slotCounts {
		if count > 0 {
			buckets[i/8] += count
		}
	}
	return buckets
}

// CompletionBarPanel renders a standalone vertical completion-count bar panel.
// It returns exactly h rows, including the compact x-tick row.
func CompletionBarPanel(counts []int, ticks []string, w, h int) string {
	w, h = clampDim(w), clampDim(h)
	maxCount := maxPositive(counts)
	if len(counts) == 0 || maxCount == 0 {
		return mutedFallback("No completions", w, h)
	}

	g := newGrid(h, w)
	cols := completionBarColumns(len(counts), w)
	tickRow := h - 1
	if h > 1 {
		drawCompletionTicks(g, cols, ticks, tickRow, w)
	}

	useValueLabels := h >= 4
	barTop := 1
	barRows := h - 2
	if !useValueLabels {
		drawGridText(g, 0, 0, "max "+strconv.Itoa(maxCount), toneAuxGrey)
	}
	if barRows <= 0 {
		return joinLines(renderGrid(g))
	}

	for i, count := range counts {
		if count <= 0 || i >= len(cols) {
			continue
		}
		height := scaleChartCell(count, maxCount, barRows)
		if height <= 0 {
			continue
		}
		col := cols[i]
		for row := tickRow - height; row < tickRow; row++ {
			if row >= barTop && row < tickRow {
				g.set(row, col, glyphBlock, toneChartBar)
			}
		}
		if useValueLabels {
			drawCenteredGridText(g, 0, col, strconv.Itoa(count), toneLabel, w)
		}
	}

	return joinLines(renderGrid(g))
}

type predictionLine struct {
	enabled        bool
	pointsSoFar    float64
	projectedClose float64
}

type lineTick struct {
	ratio float64
	label string
}

type lineGridLayout struct {
	margin int
	plotW  int
	peak   float64
	levels int
	ticks  []lineTick
}

func drawLineChart(anchors []domain.EarnedAnchor, start, end, now time.Time, volatility float64, momentumNoise bool, seedAt func(int) uint64, prediction predictionLine, tickSets [][]lineTick, w, h int) []string {
	layout, data := resolveLineGridLayout(anchors, start, end, now, volatility, momentumNoise, seedAt, prediction, tickSets, w, h)
	buf := ui.NewBuffer(image.Rect(0, 0, w, h))
	drawReferenceGrid(buf, layout, w, h)

	plot := widgets.NewPlot()
	plot.Border = false
	plot.ShowAxes = false
	plot.Marker = widgets.MarkerBraille
	plot.HorizontalScale = 1
	plot.LineColors = []ui.Color{chartLineGold}
	plot.MaxVal = layout.peak
	plot.Data = [][]float64{data}
	plot.SetRect(layout.margin, 0, layout.margin+layout.plotW, h)
	plot.Draw(buf)

	styles := collectFaintGridStyles(buf)
	for pt, st := range drawPrediction(buf, start, end, now, layout.peak, prediction, layout.plotW, h, layout.margin) {
		styles[pt] = st
	}
	return append(bufferLinesWithStyles(buf, styles), lineAxisLabelRow(w, layout))
}

func resolveLineGridLayout(anchors []domain.EarnedAnchor, start, end, now time.Time, volatility float64, momentumNoise bool, seedAt func(int) uint64, prediction predictionLine, tickSets [][]lineTick, w, h int) (lineGridLayout, []float64) {
	margin := 0
	var data []float64
	peak := 1.0
	for i := 0; i < 4; i++ {
		plotW := maxInt(1, w-margin)
		data, peak = chartSeries(anchors, start, end, now, volatility, momentumNoise, seedAt, plotW)
		if prediction.enabled && prediction.projectedClose > peak {
			peak = prediction.projectedClose
		}
		peak = float64(friendlyPointPeak(peak))
		nextMargin := lineYLabelMargin(peak, w)
		if nextMargin == margin {
			break
		}
		margin = nextMargin
	}
	plotW := maxInt(1, w-margin)
	if len(data) == 0 || len(data) > plotW+1 {
		data, peak = chartSeries(anchors, start, end, now, volatility, momentumNoise, seedAt, plotW)
		if prediction.enabled && prediction.projectedClose > peak {
			peak = prediction.projectedClose
		}
		peak = float64(friendlyPointPeak(peak))
	}
	return lineGridLayout{
		margin: margin,
		plotW:  plotW,
		peak:   peak,
		levels: lineGridLevels(h),
		ticks:  chooseLineTicks(tickSets, plotW),
	}, data
}

func lineYLabelMargin(peak float64, w int) int {
	if w < 8 {
		return 0
	}
	labelW := len(strconv.Itoa(friendlyPointPeak(peak)))
	margin := labelW + 1
	if margin > w-2 {
		return maxInt(0, w-2)
	}
	return margin
}

func friendlyPointPeak(maxY float64) int {
	if maxY <= 1 || math.IsNaN(maxY) || math.IsInf(maxY, 0) {
		return 1
	}
	exp := math.Pow10(int(math.Floor(math.Log10(maxY))))
	for _, mult := range []float64{1, 2, 2.5, 5, 10} {
		peak := mult * exp
		if maxY <= peak {
			return int(math.Ceil(peak))
		}
	}
	return int(math.Ceil(10 * exp))
}

func lineGridLevels(h int) int {
	switch {
	case h >= 10:
		return 5
	case h >= 7:
		return 4
	default:
		return 3
	}
}

func chooseLineTicks(candidates [][]lineTick, plotW int) []lineTick {
	for _, ticks := range candidates {
		if lineTickLabelsFit(ticks, plotW) {
			return ticks
		}
	}
	if len(candidates) == 0 {
		return nil
	}
	return candidates[len(candidates)-1]
}

func lineTickLabelsFit(ticks []lineTick, plotW int) bool {
	lastEnd := -2
	for _, tick := range ticks {
		labelW := len([]rune(tick.label))
		if labelW > plotW {
			return false
		}
		col := ratioColumn(tick.ratio, plotW)
		start := col - labelW/2
		if start < 0 {
			start = 0
		}
		if start+labelW > plotW {
			start = plotW - labelW
		}
		if start <= lastEnd {
			return false
		}
		lastEnd = start + labelW
	}
	return true
}

func dailyLineTicks() [][]lineTick {
	return [][]lineTick{
		{
			{ratio: 0, label: "00:00"},
			{ratio: 0.25, label: "06:00"},
			{ratio: 0.5, label: "12:00"},
			{ratio: 0.75, label: "18:00"},
			{ratio: 1, label: "24:00"},
		},
		{
			{ratio: 0, label: "00:00"},
			{ratio: 0.5, label: "12:00"},
			{ratio: 1, label: "24:00"},
		},
		{
			{ratio: 0, label: "00:00"},
			{ratio: 1, label: "24:00"},
		},
	}
}

func weeklyLineTicks(start time.Time) [][]lineTick {
	full := make([]lineTick, 7)
	for i := range full {
		full[i] = lineTick{ratio: float64(i) / 6, label: start.AddDate(0, 0, i).Format("Mon")}
	}
	return [][]lineTick{
		full,
		{
			{ratio: 0, label: start.Format("Mon")},
			{ratio: 1, label: start.AddDate(0, 0, 6).Format("Mon")},
		},
	}
}

func drawReferenceGrid(buf *ui.Buffer, layout lineGridLayout, w, h int) {
	if w <= 0 || h <= 0 || layout.plotW <= 0 {
		return
	}
	gridStyle := ui.Style{Fg: chartGridGrey, Bg: ui.ColorClear}
	labelStyle := ui.Style{Fg: ui.Color(245), Bg: ui.ColorClear}
	for _, tick := range layout.ticks {
		col := layout.margin + ratioColumn(tick.ratio, layout.plotW)
		for row := 0; row < h; row++ {
			buf.SetCell(ui.Cell{Rune: glyphFlatLine, Style: gridStyle}, image.Pt(col, row))
		}
	}
	for i := 0; i < layout.levels; i++ {
		value := layout.peak * float64(i) / float64(layout.levels-1)
		row := chartValueRow(value, layout.peak, h)
		label := strconv.Itoa(int(math.Round(value)))
		if layout.margin > 0 {
			start := layout.margin - len([]rune(label)) - 1
			if start < 0 {
				start = 0
			}
			buf.SetString(label, labelStyle, image.Pt(start, row))
		}
		for col := layout.margin; col < w; col++ {
			buf.SetCell(ui.Cell{Rune: glyphFlatLine, Style: gridStyle}, image.Pt(col, row))
		}
	}
}

func collectFaintGridStyles(buf *ui.Buffer) map[image.Point]ANSIStyle {
	styles := make(map[image.Point]ANSIStyle)
	for y := buf.Min.Y; y < buf.Max.Y; y++ {
		for x := buf.Min.X; x < buf.Max.X; x++ {
			pt := image.Pt(x, y)
			if buf.GetCell(pt).Style.Fg == chartGridGrey {
				styles[pt] = toneChartGrid
			}
		}
	}
	return styles
}

func lineAxisLabelRow(w int, layout lineGridLayout) string {
	g := newGrid(1, w)
	for _, tick := range layout.ticks {
		col := layout.margin + ratioColumn(tick.ratio, layout.plotW)
		drawCenteredGridText(g, 0, col, tick.label, toneLabel, w)
	}
	return renderGrid(g)[0]
}

func ratioColumn(ratio float64, w int) int {
	if w <= 1 {
		return 0
	}
	if ratio < 0 {
		ratio = 0
	}
	if ratio > 1 {
		ratio = 1
	}
	return int(math.Round(ratio * float64(w-1)))
}

func predictionOverlay(anchors []domain.EarnedAnchor, start, end, now time.Time, counts []int, minElapsed time.Duration, suppress bool, enabled bool) predictionLine {
	if !enabled || suppress || !now.After(start) || !now.Before(end) {
		return predictionLine{}
	}
	if now.Sub(start) < minElapsed {
		return predictionLine{}
	}
	completions := 0
	for _, count := range counts {
		completions += count
	}
	if completions < 1 {
		return predictionLine{}
	}

	elapsed := now.Sub(start).Seconds()
	total := end.Sub(start).Seconds()
	if elapsed <= 0 || total <= 0 {
		return predictionLine{}
	}
	points := cumulativeAt(anchors, now)
	projected := points * total / elapsed
	if projected < 0 || math.IsNaN(projected) || math.IsInf(projected, 0) {
		projected = 0
	}
	return predictionLine{enabled: true, pointsSoFar: points, projectedClose: projected}
}

func cumulativeAt(anchors []domain.EarnedAnchor, at time.Time) float64 {
	if len(anchors) == 0 {
		return 0
	}
	sorted := append([]domain.EarnedAnchor(nil), anchors...)
	sort.Slice(sorted, func(i, j int) bool {
		if sorted[i].At.Equal(sorted[j].At) {
			return sorted[i].Cumulative < sorted[j].Cumulative
		}
		return sorted[i].At.Before(sorted[j].At)
	})
	current := 0
	for _, anchor := range sorted {
		if anchor.At.After(at) {
			break
		}
		current = anchor.Cumulative
	}
	return float64(current)
}

func drawPrediction(buf *ui.Buffer, start, end, now time.Time, maxY float64, prediction predictionLine, w, h, xOffset int) map[image.Point]ANSIStyle {
	if !prediction.enabled || w < 2 || h < 1 || maxY <= 0 {
		return nil
	}
	x0 := timeChartColumn(now, start, end, w)
	x1 := w - 1
	if x0 >= x1 {
		return nil
	}
	y0 := chartValueRow(prediction.pointsSoFar, maxY, h)
	y1 := chartValueRow(prediction.projectedClose, maxY, h)

	styles := make(map[image.Point]ANSIStyle)
	lineCells := make(map[image.Point]struct{})
	for x := x0; x <= x1; x++ {
		if x != x1 && (x-x0)%4 >= 2 {
			continue
		}
		t := 0.0
		if x1 > x0 {
			t = float64(x-x0) / float64(x1-x0)
		}
		y := int(math.Round(float64(y0) + (float64(y1)-float64(y0))*t))
		if y < 0 {
			y = 0
		}
		if y >= h {
			y = h - 1
		}
		pt := image.Pt(xOffset+x, y)
		lineCells[pt] = struct{}{}
		buf.SetCell(ui.Cell{Rune: glyphFlatLine, Style: ui.Style{Fg: chartPredictionHue, Bg: ui.ColorClear}}, pt)
		styles[pt] = tonePrediction
	}
	drawPredictionLabel(buf, styles, lineCells, xOffset+x1, y1, xOffset+w, h)
	return styles
}

func chartValueRow(value, maxY float64, h int) int {
	if h <= 1 || maxY <= 0 || value <= 0 {
		return h - 1
	}
	cells := int(math.Round(value / maxY * float64(h)))
	if cells < 1 {
		cells = 1
	}
	if cells > h {
		cells = h
	}
	return h - cells
}

func drawPredictionLabel(buf *ui.Buffer, styles map[image.Point]ANSIStyle, lineCells map[image.Point]struct{}, endX, endY, w, h int) {
	label := []rune(predictionLabel)
	if w < len(label)+3 || h < 2 {
		return
	}

	rows := []int{endY - 1, endY + 1}
	if endY > 0 && endY < h-1 {
		rows = append(rows, endY)
	}
	for _, row := range rows {
		if row < 0 || row >= h {
			continue
		}
		maxStart := w - len(label)
		for start := maxStart; start >= 0; start-- {
			if start+len(label)-1 > endX {
				continue
			}
			if predictionLabelCollides(lineCells, start, row, len(label)) {
				continue
			}
			for i, r := range label {
				pt := image.Pt(start+i, row)
				buf.SetCell(ui.Cell{Rune: r, Style: ui.Style{Fg: chartPredictionHue, Bg: ui.ColorClear}}, pt)
				styles[pt] = tonePrediction
			}
			return
		}
	}
}

func predictionLabelCollides(lineCells map[image.Point]struct{}, start, row, width int) bool {
	for x := start; x < start+width; x++ {
		if _, ok := lineCells[image.Pt(x, row)]; ok {
			return true
		}
	}
	return false
}

func maxPositive(values []int) int {
	maxValue := 0
	for _, value := range values {
		if value > maxValue {
			maxValue = value
		}
	}
	return maxValue
}

func completionBarColumns(n, w int) []int {
	cols := make([]int, n)
	for i := range cols {
		cols[i] = spacedColumn(i, n, w)
	}
	return cols
}

func drawCompletionTicks(g grid, cols []int, ticks []string, row, w int) {
	for i, col := range cols {
		if i >= len(ticks) {
			return
		}
		drawCenteredGridText(g, row, col, ticks[i], toneLabel, w)
	}
}

func mutedFallback(message string, w, h int) string {
	g := newGrid(h, w)
	drawGridText(g, 0, 0, message, toneAuxGrey)
	return joinLines(renderGrid(g))
}

func drawCenteredGridText(g grid, row, center int, text string, style ANSIStyle, w int) {
	runes := []rune(text)
	start := center - len(runes)/2
	if start < 0 {
		start = 0
	}
	if start+len(runes) > w {
		start = w - len(runes)
	}
	drawGridText(g, row, start, text, style)
}

func drawGridText(g grid, row, col int, text string, style ANSIStyle) {
	if row < 0 || row >= len(g) || col >= len(g[row]) {
		return
	}
	for i, r := range text {
		if col+i < 0 {
			continue
		}
		if col+i >= len(g[row]) {
			return
		}
		g.set(row, col+i, r, style)
	}
}

func denseChartSeries(anchors []domain.EarnedAnchor, start, end, now time.Time, w int) ([]float64, float64) {
	if w < 1 {
		w = 1
	}
	nowX := timeChartColumn(now, start, end, w)
	if nowX < 1 {
		nowX = 1
	}
	data := make([]float64, nowX+1)
	if len(anchors) == 0 {
		return data, 1
	}

	sorted := append([]domain.EarnedAnchor(nil), anchors...)
	sort.Slice(sorted, func(i, j int) bool {
		if sorted[i].At.Equal(sorted[j].At) {
			return sorted[i].Cumulative < sorted[j].Cumulative
		}
		return sorted[i].At.Before(sorted[j].At)
	})

	maxY := 0
	anchorIdx := 0
	current := sorted[0].Cumulative
	for x := range data {
		for anchorIdx < len(sorted) && timeChartColumn(sorted[anchorIdx].At, start, end, w) <= x {
			current = sorted[anchorIdx].Cumulative
			if current > maxY {
				maxY = current
			}
			anchorIdx++
		}
		data[x] = float64(current)
		if current > maxY {
			maxY = current
		}
	}
	if maxY < 1 {
		maxY = 1
	}
	return data, float64(maxY)
}

func chartSeries(anchors []domain.EarnedAnchor, start, end, now time.Time, volatility float64, momentumNoise bool, seedAt func(int) uint64, w int) ([]float64, float64) {
	data, maxY := denseChartSeries(anchors, start, end, now, w)
	if !momentumNoise || volatility <= 0 || len(data) == 0 {
		return data, maxY
	}

	deltas := noiseFromColumns(anchorColumns(anchors, start, end, w, len(data)), volatility, seedAt, len(data))
	for i, delta := range deltas {
		data[i] += delta
		if data[i] > maxY {
			maxY = data[i]
		}
	}
	if maxY < 1 {
		maxY = 1
	}
	return data, maxY
}

// noise returns deterministic cosmetic deltas for already projected anchor
// columns. The anchor At Unix second is interpreted as the column, which keeps
// the issue's pure helper signature while production uses noiseFromColumns with
// the chart's exact time-to-column projection.
func noise(anchors []domain.EarnedAnchor, volatility float64, seedSpace int, width int) []float64 {
	columns := make([]int, 0, len(anchors))
	for _, anchor := range anchors {
		columns = append(columns, int(anchor.At.Unix()))
	}
	return noiseFromColumns(columns, volatility, func(i int) uint64 {
		return uint64(seedSpace + i)
	}, width)
}

func noiseFromColumns(columns []int, volatility float64, seedAt func(int) uint64, width int) []float64 {
	deltas := make([]float64, width)
	if width < 1 || volatility <= 0 || len(columns) < 2 || seedAt == nil {
		return deltas
	}

	sort.Ints(columns)
	unique := columns[:0]
	for _, col := range columns {
		if col < 0 || col >= width {
			continue
		}
		if len(unique) == 0 || unique[len(unique)-1] != col {
			unique = append(unique, col)
		}
	}
	if len(unique) < 2 {
		return deltas
	}

	amplitude := math.Min(0.1*volatility, 0.5)
	if amplitude <= 0 {
		return deltas
	}

	for i := 0; i < len(unique)-1; i++ {
		i0, i1 := unique[i], unique[i+1]
		if i1 <= i0 {
			continue
		}
		span := float64(i1 - i0)
		for x := i0; x <= i1; x++ {
			if x == i0 || x == i1 {
				continue
			}
			u := float64(x-i0) / span
			envelope := math.Sin(math.Pi * u)
			deltas[x] = amplitude * envelope * hashWave(seedAt(x))
		}
	}
	return deltas
}

func anchorColumns(anchors []domain.EarnedAnchor, start, end time.Time, w, dataLen int) []int {
	columns := make([]int, 0, len(anchors))
	for _, anchor := range anchors {
		col := timeChartColumn(anchor.At, start, end, w)
		if col >= 0 && col < dataLen {
			columns = append(columns, col)
		}
	}
	return columns
}

func dailyNoiseSeed(start, end time.Time, w int) func(int) uint64 {
	day := start.Unix() / int64((24 * time.Hour).Seconds())
	return func(col int) uint64 {
		at := chartColumnTime(col, start, end, w)
		slot := int(at.Sub(start) / (30 * time.Minute))
		if slot < 0 {
			slot = 0
		}
		if slot > 47 {
			slot = 47
		}
		return uint64(day*48 + int64(slot))
	}
}

func weeklyNoiseSeed(start, end time.Time, w int) func(int) uint64 {
	base := start.Unix() / int64((12 * time.Hour).Seconds())
	return func(col int) uint64 {
		at := chartColumnTime(col, start, end, w)
		stamp := int(at.Sub(start) / (12 * time.Hour))
		if stamp < 0 {
			stamp = 0
		}
		if stamp > 13 {
			stamp = 13
		}
		return uint64(base + int64(stamp))
	}
}

func chartColumnTime(col int, start, end time.Time, w int) time.Time {
	if w <= 1 || !end.After(start) {
		return start
	}
	if col < 0 {
		col = 0
	}
	if col >= w {
		col = w - 1
	}
	dur := end.Sub(start)
	return start.Add(time.Duration(float64(dur) * float64(col) / float64(w-1)))
}

func hashWave(seed uint64) float64 {
	h := splitmix64(seed)
	const scale = 1.0 / (1 << 53)
	unit := float64(h>>11) * scale
	return unit*2 - 1
}

func splitmix64(x uint64) uint64 {
	x += 0x9e3779b97f4a7c15
	x = (x ^ (x >> 30)) * 0xbf58476d1ce4e5b9
	x = (x ^ (x >> 27)) * 0x94d049bb133111eb
	return x ^ (x >> 31)
}

func timeChartColumn(at, start, end time.Time, w int) int {
	if w <= 1 || !end.After(start) {
		return 0
	}
	if at.Before(start) {
		return 0
	}
	if at.After(end) {
		return w - 1
	}
	ratio := at.Sub(start).Seconds() / end.Sub(start).Seconds()
	col := int(math.Round(ratio * float64(w-1)))
	if col < 0 {
		return 0
	}
	if col >= w {
		return w - 1
	}
	return col
}

func endpointLabelRow(w int, left, right string) string {
	row := make([]rune, w)
	for i := range row {
		row[i] = ' '
	}
	writeRunes(row, 0, left, w)
	if len(right) < w {
		start := w - len([]rune(right))
		if start > len([]rune(left)) {
			writeRunes(row, start, right, w)
		}
	}
	return ansiWrap(strings.TrimRight(string(row), " "), toneLabel) + strings.Repeat(" ", trailingSpaces(row))
}

func blankChart(w, h int) string {
	lines := make([]string, h+1)
	for i := range lines {
		lines[i] = strings.Repeat(" ", w)
	}
	return joinLines(lines)
}
