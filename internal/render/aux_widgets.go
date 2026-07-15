package render

import (
	"image"
	"math"
	"sort"
	"strconv"
	"strings"

	ui "github.com/gizak/termui/v3"
	"github.com/gizak/termui/v3/widgets"

	"wingletterminal/internal/domain"
)

const (
	glyphBlock = '█'

	projectMixSideLegendMinWidth = 24
)

var (
	toneAuxGrey  = ANSIStyle{Foreground: FieldTone(FieldToneCount), Faint: true}
	toneOtherBar = ANSIStyle{Foreground: FieldTone(FieldToneCount)}
)

// ProjectMixBar renders last week and this week as two comparable vertical
// stacked bars. Slot order is bottom-to-top, with the domain-provided Other slot
// therefore landing at the top.
func ProjectMixBar(mix domain.ProjectMix, w, h int) string {
	w, h = clampDim(w), clampDim(h)
	if !mix.HasData || len(mix.Slots) == 0 {
		return oneLineFallback("No completions in range", w, h)
	}

	g := newGrid(h, w)
	lastTotal := sumInts(mix.LastWeek)
	thisTotal := sumInts(mix.ThisWeek)
	maxTotal := maxInt(lastTotal, thisTotal)
	if maxTotal <= 0 {
		return oneLineFallback("No completions in range", w, h)
	}

	if projectMixUseSideLegend(w, h, len(mix.Slots)) {
		drawProjectMixSideLegend(g, mix, maxTotal)
	} else if projectMixUseBelowLegend(h, len(mix.Slots)) {
		drawProjectMixBelowLegend(g, mix, maxTotal)
	} else {
		drawProjectMixSwatchesOnly(g, mix, maxTotal)
	}

	return joinLines(renderGrid(g))
}

// GoalGauges renders up to four Goal completion gauges through termui's
// headless Gauge widget. The TUI owns any surrounding frame/title.
func GoalGauges(gp domain.GoalProgress, w, h int) string {
	w, h = clampDim(w), clampDim(h)
	if !gp.HasData || len(gp.Goals) == 0 {
		return oneLineFallback("No goal progress yet", w, h)
	}

	goals := gp.Goals
	if len(goals) > 4 {
		goals = goals[:4]
	}
	if len(goals) > h {
		goals = goals[:h]
	}

	buf := ui.NewBuffer(image.Rect(0, 0, w, h))
	top := 0
	for i, goal := range goals {
		bottom := int(math.Round(float64(i+1) * float64(h) / float64(len(goals))))
		if bottom <= top {
			bottom = top + 1
		}
		if bottom > h {
			bottom = h
		}

		gauge := widgets.NewGauge()
		gauge.Border = false
		gauge.SetRect(-1, top-1, w+1, bottom+1)
		gauge.Percent = clampPercent(goal.Percent)
		gauge.Label = goal.Title
		gauge.BarColor = termuiColor(goal.Hue)
		gauge.Draw(buf)
		top = bottom
	}

	return joinLines(BufferLines(buf))
}

// RollingLog renders earning-feed events as a bottom-anchored termui List. Rows
// use termui ParseStyles markup for semantic token colors.
func RollingLog(events []domain.EarningEvent, w, h int) string {
	w, h = clampDim(w), clampDim(h)
	if len(events) == 0 {
		return oneLineFallback("No activity yet", w, h)
	}

	if len(events) > h {
		events = events[len(events)-h:]
	}
	rows := make([]string, 0, h+1)
	rows = append(rows, "")
	for len(rows)+len(events) < h+1 {
		rows = append(rows, "")
	}
	for _, event := range events {
		rows = append(rows, earningLogRow(event))
	}

	list := widgets.NewList()
	list.Border = false
	list.SetRect(-1, -2, w+1, h+1)
	list.Rows = rows
	list.TextStyle = ui.Style{Fg: ui.ColorClear, Bg: ui.ColorClear}
	list.SelectedRow = 0
	list.SelectedRowStyle = list.TextStyle

	buf := ui.NewBuffer(image.Rect(0, 0, w, h))
	list.Draw(buf)
	return joinLines(BufferLines(buf))
}

func drawProjectStack(g grid, cols []int, slots []domain.ProjectSlot, counts []int, maxTotal int) {
	total := sumInts(counts)
	totalHeight := scaleChartCell(total, maxTotal, len(g))
	heights := stackHeights(counts, totalHeight)

	row := len(g)
	for i, height := range heights {
		if height <= 0 || i >= len(slots) {
			continue
		}
		row -= height
		style := projectSlotStyle(slots[i])
		for r := row; r < row+height; r++ {
			for _, col := range cols {
				g.set(r, col, glyphBlock, style)
			}
		}
	}
}

func drawProjectMixSideLegend(g grid, mix domain.ProjectMix, maxTotal int) {
	w, h := gridSize(g)
	barH := maxInt(1, h-1)
	legendW := projectMixSideLegendWidth(w)
	barW := w - legendW - 1
	if barW < 1 {
		barW = 1
	}

	lastCols, thisCols := projectMixColumns(barW)
	drawProjectStack(g[:barH], lastCols, mix.Slots, mix.LastWeek, maxTotal)
	drawProjectStack(g[:barH], thisCols, mix.Slots, mix.ThisWeek, maxTotal)
	drawProjectMixBarLabels(g, barH, lastCols, thisCols)

	legendCol := barW + 1
	for i, slot := range mix.Slots {
		if i >= h {
			break
		}
		drawProjectMixLegendRow(g, i, legendCol, legendW, slot, true)
	}
}

func drawProjectMixBelowLegend(g grid, mix domain.ProjectMix, maxTotal int) {
	w, h := gridSize(g)
	legendRows := len(mix.Slots)
	barH := h - legendRows - 1
	if barH < 1 {
		barH = 1
	}
	labelRow := barH

	lastCols, thisCols := projectMixColumns(w)
	drawProjectStack(g[:barH], lastCols, mix.Slots, mix.LastWeek, maxTotal)
	drawProjectStack(g[:barH], thisCols, mix.Slots, mix.ThisWeek, maxTotal)
	drawProjectMixBarLabels(g, labelRow, lastCols, thisCols)

	for i, slot := range mix.Slots {
		row := labelRow + 1 + i
		if row >= h {
			break
		}
		drawProjectMixLegendRow(g, row, 0, w, slot, true)
	}
}

func drawProjectMixSwatchesOnly(g grid, mix domain.ProjectMix, maxTotal int) {
	w, h := gridSize(g)
	swatchRow := h - 1
	labelRow := h - 1
	barH := h - 1
	if h >= 3 {
		labelRow = h - 2
		barH = h - 2
	}
	if barH < 1 {
		barH = 1
	}

	lastCols, thisCols := projectMixColumns(w)
	drawProjectStack(g[:barH], lastCols, mix.Slots, mix.LastWeek, maxTotal)
	drawProjectStack(g[:barH], thisCols, mix.Slots, mix.ThisWeek, maxTotal)
	if h >= 3 {
		drawProjectMixBarLabels(g, labelRow, lastCols, thisCols)
	}

	for i, slot := range mix.Slots {
		col := spacedColumn(i, len(mix.Slots), w)
		g.set(swatchRow, col, glyphBlock, projectSlotStyle(slot))
	}
}

func drawProjectMixBarLabels(g grid, row int, lastCols, thisCols []int) {
	drawCenteredLabel(g, row, lastCols, "Last")
	drawCenteredLabel(g, row, thisCols, "This")
}

func drawCenteredLabel(g grid, row int, cols []int, label string) {
	if len(cols) == 0 || row < 0 || row >= len(g) {
		return
	}
	labelW := len([]rune(label))
	center := (cols[0] + cols[len(cols)-1]) / 2
	start := center - labelW/2
	if start < 0 {
		start = 0
	}
	if start+labelW > len(g[row]) {
		start = len(g[row]) - labelW
	}
	if start < 0 {
		return
	}
	g.placeString(row, start, label, toneLabel)
}

func drawProjectMixLegendRow(g grid, row, col, width int, slot domain.ProjectSlot, named bool) {
	if width <= 0 {
		return
	}
	g.set(row, col, glyphBlock, projectSlotStyle(slot))
	if !named || width < 3 {
		return
	}
	name := fitPlainLineWithEllipsis(slot.Name, width-2)
	g.placeString(row, col+2, name, toneLabel)
}

func projectMixUseSideLegend(w, h, slots int) bool {
	return w >= projectMixSideLegendMinWidth && h >= slots+1
}

func projectMixUseBelowLegend(h, slots int) bool {
	return h >= slots+3
}

func projectMixSideLegendWidth(w int) int {
	legendW := w - 12
	if legendW < 8 {
		legendW = 8
	}
	maxLegendW := w / 2
	if maxLegendW < 8 {
		maxLegendW = 8
	}
	if legendW > maxLegendW {
		legendW = maxLegendW
	}
	if legendW > 20 {
		legendW = 20
	}
	return legendW
}

func gridSize(g grid) (int, int) {
	if len(g) == 0 {
		return 0, 0
	}
	return len(g[0]), len(g)
}

func stackHeights(counts []int, totalHeight int) []int {
	heights := make([]int, len(counts))
	if totalHeight <= 0 {
		return heights
	}
	total := sumInts(counts)
	if total <= 0 {
		return heights
	}

	type weightedSlot struct {
		index int
		count int
		rem   float64
	}
	positive := make([]weightedSlot, 0, len(counts))
	for i, count := range counts {
		if count > 0 {
			positive = append(positive, weightedSlot{index: i, count: count})
		}
	}
	if len(positive) == 0 {
		return heights
	}
	if totalHeight < len(positive) {
		sort.SliceStable(positive, func(i, j int) bool {
			return positive[i].count > positive[j].count
		})
		for i := 0; i < totalHeight; i++ {
			heights[positive[i].index] = 1
		}
		return heights
	}

	remaining := totalHeight
	for _, slot := range positive {
		heights[slot.index] = 1
		remaining--
	}
	if remaining == 0 {
		return heights
	}

	assigned := 0
	for i := range positive {
		exact := float64(positive[i].count) * float64(remaining) / float64(total)
		extra := int(math.Floor(exact))
		heights[positive[i].index] += extra
		positive[i].rem = exact - float64(extra)
		assigned += extra
	}
	leftover := remaining - assigned
	sort.SliceStable(positive, func(i, j int) bool {
		if positive[i].rem == positive[j].rem {
			return positive[i].count > positive[j].count
		}
		return positive[i].rem > positive[j].rem
	})
	for i := 0; i < leftover; i++ {
		heights[positive[i%len(positive)].index]++
	}
	return heights
}

func projectSlotStyle(slot domain.ProjectSlot) ANSIStyle {
	if slot.IsOther {
		return toneOtherBar
	}
	if slot.Hue == "" {
		return ANSIStyle{Foreground: FieldTone(FieldToneCount)}
	}
	return ANSIStyle{Foreground: ANSI256(slot.Hue)}
}

func projectMixColumns(w int) (last, this []int) {
	if w <= 1 {
		return []int{0}, []int{0}
	}
	barWidth := 1
	if w >= 12 {
		barWidth = 3
	} else if w >= 8 {
		barWidth = 2
	}
	gap := maxInt(1, w/8)
	total := barWidth*2 + gap
	start := (w - total) / 2
	if start < 0 {
		start = 0
	}
	thisStart := start + barWidth + gap
	if thisStart >= w {
		thisStart = w - 1
	}
	last = contiguousColumns(start, barWidth, w)
	this = contiguousColumns(thisStart, barWidth, w)
	return last, this
}

func contiguousColumns(start, width, limit int) []int {
	cols := make([]int, 0, width)
	for col := start; col < start+width && col < limit; col++ {
		if col >= 0 {
			cols = append(cols, col)
		}
	}
	if len(cols) == 0 {
		return []int{0}
	}
	return cols
}

func earningLogRow(event domain.EarningEvent) string {
	stamp := event.At.Format("15:04")
	switch event.Kind {
	case domain.EventCompletion:
		row := stamp + " ✓ " + event.Title + " " +
			termuiMarkup("+"+strconv.Itoa(event.Points)+" pts", FieldTone(FieldTonePoints))
		if event.Project != "" {
			row += " · " + termuiMarkup(event.Project, ANSI256(event.Hue))
		}
		return row
	case domain.EventQuotaMet:
		return stamp + " " + termuiMarkup("★ Daily quota met", SignalTone(1))
	case domain.EventPenalty:
		return stamp + " " + termuiMarkup("✗ Quota missed −"+strconv.Itoa(event.Points), SignalTone(5))
	default:
		return stamp
	}
}

func termuiMarkup(text string, fg ANSI256) string {
	if fg == "" {
		return text
	}
	return "[" + text + "](fg:" + string(fg) + ")"
}

func termuiColor(hue string) ui.Color {
	n, err := strconv.Atoi(hue)
	if err != nil || n < 0 || n > 255 {
		return ui.ColorClear
	}
	return ui.Color(n)
}

func spacedColumn(i, n, w int) int {
	if w <= 1 {
		return 0
	}
	if n <= 1 {
		return w / 2
	}
	return int(math.Round(float64(i) * float64(w-1) / float64(n-1)))
}

func oneLineFallback(message string, w, h int) string {
	lines := make([]string, h)
	lines[0] = fitPlainLine(message, w)
	for i := 1; i < h; i++ {
		lines[i] = strings.Repeat(" ", w)
	}
	return joinLines(lines)
}

func fitPlainLine(s string, w int) string {
	runes := []rune(s)
	if len(runes) > w {
		runes = runes[:w]
	}
	if len(runes) < w {
		return string(runes) + strings.Repeat(" ", w-len(runes))
	}
	return string(runes)
}

func fitPlainLineWithEllipsis(s string, w int) string {
	runes := []rune(s)
	if w <= 0 {
		return ""
	}
	if len(runes) <= w {
		return string(runes)
	}
	if w == 1 {
		return "…"
	}
	return string(runes[:w-1]) + "…"
}

func sumInts(values []int) int {
	total := 0
	for _, value := range values {
		if value > 0 {
			total += value
		}
	}
	return total
}

func absInt(n int) int {
	if n < 0 {
		return -n
	}
	return n
}
