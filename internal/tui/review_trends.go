package tui

import (
	"image"
	"math"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	ui "github.com/gizak/termui/v3"
	"github.com/gizak/termui/v3/widgets"

	"wingletterminal/internal/domain"
	"wingletterminal/internal/render"
)

// reviewMode selects which body the Review tab renders below the shared
// header row. The zero value is Lists, so an untouched model keeps the shipped
// three-pane report.
type reviewMode int

const (
	reviewModeLists reviewMode = iota
	reviewModeTrends
)

const reviewTrendsEmptyMessage = "No completions yet — finish a Task to see earning rhythm."

const (
	reviewTrendsDropRightColumnMinWidth  = 54
	reviewTrendsDropRightColumnMinHeight = 14
	reviewTrendsDailyOnlyMinHeight       = 10
	reviewTrendsStackedBarEmptyFallback  = "No completions in range"
	reviewTrendsGoalGaugesEmptyFallback  = "No goal progress yet"
	reviewTrendsRollingLogEmptyFallback  = "No activity yet"
)

var reviewTrendsAuxOptions = []string{
	"Stacked Bar",
	"Progress Bars",
	"Rolling Log",
}

type reviewTrendsSettingsRow int

const (
	reviewTrendsSettingMomentum reviewTrendsSettingsRow = iota
	reviewTrendsSettingPrediction
	reviewTrendsSettingWeeklyShape
	reviewTrendsSettingCount
)

func (m *model) toggleReviewMode() tea.Cmd {
	if m.reviewMode == reviewModeTrends {
		m.reviewMode = reviewModeLists
		m.reviewTrendsSettingsOpen = false
		return nil
	}
	m.reviewMode = reviewModeTrends
	m.reviewTrendsAuxIdx = 0
	m.reviewTrendsSettingsOpen = false
	m.reviewTrendsSettingsRow = 0
	return nil
}

func (m *model) resetReviewTrends() {
	m.reviewMode = reviewModeLists
	m.reviewTrendsAuxIdx = 0
	m.reviewTrendsSettingsOpen = false
	m.reviewTrendsSettingsRow = 0
}

func (m model) updateReviewTrends(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if m.reviewTrendsSettingsOpen {
		return m.updateReviewTrendsSettings(msg)
	}
	switch msg.Type {
	case tea.KeyUp:
		m.reviewTrendsAuxIdx = cycleReviewTrendsAuxIdx(m.reviewTrendsAuxIdx, -1)
		return m, nil
	case tea.KeyDown:
		m.reviewTrendsAuxIdx = cycleReviewTrendsAuxIdx(m.reviewTrendsAuxIdx, 1)
		return m, nil
	}
	if msg.String() == "s" {
		m.reviewTrendsSettingsOpen = true
		m.reviewTrendsSettingsRow = 0
		return m, nil
	}
	return m, nil
}

func (m model) updateReviewTrendsSettings(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "s", "esc":
		m.reviewTrendsSettingsOpen = false
		return m, nil
	case "up":
		if m.reviewTrendsSettingsRow > 0 {
			m.reviewTrendsSettingsRow--
		}
		return m, nil
	case "down":
		if m.reviewTrendsSettingsRow < int(reviewTrendsSettingCount)-1 {
			m.reviewTrendsSettingsRow++
		}
		return m, nil
	case "enter", " ":
		m.flipReviewTrendsSetting()
		m.saveErr = m.save()
		return m, nil
	}
	return m, nil
}

func (m *model) flipReviewTrendsSetting() {
	switch reviewTrendsSettingsRow(m.reviewTrendsSettingsRow) {
	case reviewTrendsSettingMomentum:
		m.state.TrendsConfig.MomentumNoise = !m.state.TrendsConfig.MomentumNoise
	case reviewTrendsSettingPrediction:
		m.state.TrendsConfig.Prediction = !m.state.TrendsConfig.Prediction
	case reviewTrendsSettingWeeklyShape:
		m.state.TrendsConfig.WeeklyCumulative = !m.state.TrendsConfig.WeeklyCumulative
	}
}

func (m model) reviewTrendsHeaderSuffix() string {
	return "[Trends]"
}

func (m model) renderReviewTrendsBody() string {
	width := m.innerBodyWidth()
	header := m.renderReviewHeader(width)
	headerHeight := lipgloss.Height(lipgloss.NewStyle().Width(width).Render(header))
	bodyHeight := m.innerBodyHeight() - headerHeight - 1
	if bodyHeight < 1 {
		bodyHeight = 1
	}

	now := m.clock.Now()
	daily := m.state.EarnedIntraday(now)
	weekly := m.state.EarnedWeekStamps(now, m.state.TrendsConfig.WeeklyCumulative)
	if !daily.HasData && !weekly.HasData {
		empty := lipgloss.Place(width, bodyHeight,
			lipgloss.Center, lipgloss.Center, mutedStyle.Render(reviewTrendsEmptyMessage))
		return header + "\n\n" + empty
	}

	if reviewTrendsDailyOnly(bodyHeight) {
		dailyBox := m.renderReviewTrendsDailyBox(daily, width, bodyHeight)
		return header + "\n\n" + dailyBox
	}

	grid := reviewTrendsGridFor(width, bodyHeight)
	if reviewTrendsDropRightColumn(width, bodyHeight) {
		dailyBox := m.renderReviewTrendsDailyBox(daily, width, grid.topH)
		weeklyBox := m.renderReviewTrendsWeeklyBox(weekly, width, grid.bottomH)
		return header + "\n\n" + lipgloss.JoinVertical(lipgloss.Left, dailyBox, weeklyBox)
	}

	dailyBox := m.renderReviewTrendsDailyBox(daily, grid.leftW, grid.topH)
	weeklyBox := m.renderReviewTrendsWeeklyBox(weekly, grid.leftW, grid.bottomH)
	menuBox := m.renderReviewTrendsToggleMenuBox(grid.rightW, grid.topH)
	if m.reviewTrendsSettingsOpen {
		menuBox = m.renderReviewTrendsSettingsBox(grid.rightW, grid.topH)
	}
	auxBox := m.renderReviewTrendsAuxBox(now, grid.rightW, grid.bottomH)

	topRow := lipgloss.JoinHorizontal(lipgloss.Top, dailyBox, strings.Repeat(" ", grid.gap), menuBox)
	bottomRow := lipgloss.JoinHorizontal(lipgloss.Top, weeklyBox, strings.Repeat(" ", grid.gap), auxBox)
	return header + "\n\n" + lipgloss.JoinVertical(lipgloss.Left, topRow, bottomRow)
}

func (m model) renderReviewTrendsDailyBox(read domain.EarnedIntraday, width, height int) string {
	contentW, bodyH := reviewTrendsFrameContentSize(width, height)
	split := reviewTrendsBandSplitFor(contentW)
	line := render.DailyChart(read, m.state.TrendsConfig, split.lineW, chartBoxPlotHeight(height))
	bar := ""
	if split.barW > 0 {
		bar = render.CompletionBarPanel(render.FoldDailySlotCounts(read.SlotCounts), render.DailyCompletionBarTicks, split.barW, bodyH)
	}
	return m.renderReviewTrendsFrame("Daily", reviewTrendsBandBody(line, bar, split, bodyH), width, height)
}

func (m model) renderReviewTrendsWeeklyBox(read domain.EarnedWeekStamps, width, height int) string {
	contentW, bodyH := reviewTrendsFrameContentSize(width, height)
	split := reviewTrendsBandSplitFor(contentW)
	line := render.WeeklyChart(read, m.state.TrendsConfig, split.lineW, chartBoxPlotHeight(height))
	bar := ""
	if split.barW > 0 {
		bar = render.CompletionBarPanel(read.DayCounts[:], render.WeeklyCompletionBarTicks, split.barW, bodyH)
	}
	return m.renderReviewTrendsFrame("Weekly", reviewTrendsBandBody(line, bar, split, bodyH), width, height)
}

func (m model) renderReviewTrendsToggleMenuBox(width, height int) string {
	contentW, contentH := reviewTrendsFrameContentSize(width, height)
	list := widgets.NewList()
	list.Border = false
	list.SetRect(-1, -1, contentW+1, contentH+1)
	list.Rows = reviewTrendsAuxOptions
	list.SelectedRow = clampReviewTrendsAuxIdx(m.reviewTrendsAuxIdx)
	list.TextStyle = ui.Style{Fg: ui.ColorClear, Bg: ui.ColorClear}
	list.SelectedRowStyle = ui.Style{Fg: ui.ColorBlack, Bg: ui.Color(10), Modifier: ui.ModifierBold}

	buf := ui.NewBuffer(image.Rect(0, 0, contentW, contentH))
	list.Draw(buf)
	return m.renderReviewTrendsFrame("Toggle Menu", strings.Join(render.BufferLines(buf), "\n"), width, height)
}

func (m model) renderReviewTrendsSettingsBox(width, height int) string {
	rows := []struct {
		label string
		value string
	}{
		{"Momentum noise", onOffLabel(m.state.TrendsConfig.MomentumNoise)},
		{"Prediction", onOffLabel(m.state.TrendsConfig.Prediction)},
		{"Weekly shape", weeklyShapeLabel(m.state.TrendsConfig.WeeklyCumulative)},
	}
	var b strings.Builder
	selected := clampReviewTrendsSettingsRow(m.reviewTrendsSettingsRow)
	for i, row := range rows {
		if i > 0 {
			b.WriteString("\n")
		}
		line := row.label + ": " + row.value
		if i == selected {
			b.WriteString(selectedStyle.Render("> " + line))
		} else {
			b.WriteString("  ")
			b.WriteString(mutedStyle.Render(line))
		}
	}
	return m.renderReviewTrendsFrame("Settings", b.String(), width, height)
}

func onOffLabel(on bool) string {
	if on {
		return "on"
	}
	return "off"
}

func weeklyShapeLabel(cumulative bool) string {
	if cumulative {
		return "cumulative"
	}
	return "sawtooth"
}

func (m model) renderReviewTrendsAuxBox(now time.Time, width, height int) string {
	contentW, contentH := reviewTrendsFrameContentSize(width, height)
	var body string
	switch clampReviewTrendsAuxIdx(m.reviewTrendsAuxIdx) {
	case 0:
		read := m.state.ProjectMix(now)
		if !read.HasData {
			body = reviewTrendsFallbackLine(reviewTrendsStackedBarEmptyFallback, contentW)
		} else {
			body = render.ProjectMixBar(read, contentW, contentH)
		}
	case 1:
		read := m.state.GoalProgress(now)
		if !read.HasData {
			body = reviewTrendsFallbackLine(reviewTrendsGoalGaugesEmptyFallback, contentW)
		} else {
			body = render.GoalGauges(read, contentW, contentH)
		}
	default:
		read := m.state.EarningFeed(now, contentH)
		if len(read) == 0 {
			body = reviewTrendsFallbackLine(reviewTrendsRollingLogEmptyFallback, contentW)
		} else {
			body = render.RollingLog(read, contentW, contentH)
		}
	}
	return m.renderReviewTrendsFrame("Alternating Display", body, width, height)
}

func reviewTrendsFallbackLine(message string, width int) string {
	if width <= 0 {
		return ""
	}
	if len(message) > width {
		message = message[:width]
	}
	return mutedStyle.Render(message)
}

func chartBoxInnerWidth(width int) int {
	if width < 4 {
		width = 4
	}
	return width - 2
}

func chartBoxPlotHeight(height int) int {
	bodyH := chartBoxBodyHeight(height)
	if bodyH <= 1 {
		return 1
	}
	return bodyH - 1
}

func chartBoxBodyHeight(height int) int {
	_, bodyH := reviewTrendsFrameContentSize(4, height)
	if bodyH < 1 {
		return 1
	}
	return bodyH
}

type reviewTrendsBandSplit struct {
	lineW    int
	dividerW int
	barW     int
}

func reviewTrendsBandSplitFor(contentW int) reviewTrendsBandSplit {
	if contentW < 1 {
		return reviewTrendsBandSplit{lineW: 1}
	}
	if contentW < 3 {
		return reviewTrendsBandSplit{lineW: contentW}
	}
	panelW := contentW - 1
	lineW := int(math.Round(float64(panelW) * 0.6))
	if lineW < 1 {
		lineW = 1
	}
	if lineW > panelW-1 {
		lineW = panelW - 1
	}
	return reviewTrendsBandSplit{lineW: lineW, dividerW: 1, barW: panelW - lineW}
}

func reviewTrendsBandBody(linePanel, barPanel string, split reviewTrendsBandSplit, height int) string {
	if height < 1 {
		height = 1
	}
	lineRows := strings.Split(linePanel, "\n")
	barRows := strings.Split(barPanel, "\n")
	divider := lipgloss.NewStyle().Foreground(lipgloss.Color("238")).Faint(true).Render("│")

	rows := make([]string, height)
	for i := 0; i < height; i++ {
		row := reviewTrendsPanelRow(lineRows, i, split.lineW)
		if split.dividerW > 0 {
			row += divider
		}
		if split.barW > 0 {
			row += reviewTrendsPanelRow(barRows, i, split.barW)
		}
		rows[i] = row
	}
	return strings.Join(rows, "\n")
}

func reviewTrendsPanelRow(rows []string, idx, width int) string {
	if width <= 0 {
		return ""
	}
	if idx >= 0 && idx < len(rows) {
		return rows[idx]
	}
	return strings.Repeat(" ", width)
}

func reviewTrendsFrameContentSize(width, height int) (int, int) {
	if width < 4 {
		width = 4
	}
	if height < 4 {
		height = 4
	}
	return width - 2, height - 3
}

func (m model) renderReviewTrendsFrame(title string, body string, width, height int) string {
	contentW, _ := reviewTrendsFrameContentSize(width, height)
	innerH := height - 2
	inner := lipgloss.JoinVertical(lipgloss.Left, titleStyle.Render(title), body)
	return lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(lipgloss.Color("238")).
		Width(contentW).
		Height(innerH).
		Render(inner)
}

type reviewTrendsGrid struct {
	leftW   int
	gap     int
	rightW  int
	topH    int
	bottomH int
}

func reviewTrendsDailyOnly(bodyH int) bool {
	return bodyH < reviewTrendsDailyOnlyMinHeight
}

func reviewTrendsDropRightColumn(bodyW, bodyH int) bool {
	return bodyW < reviewTrendsDropRightColumnMinWidth || bodyH < reviewTrendsDropRightColumnMinHeight
}

func reviewTrendsGridFor(bodyW, bodyH int) reviewTrendsGrid {
	gap := 1
	leftW := int(math.Round(float64(bodyW) * 0.6))
	rightW := bodyW - leftW - gap
	if leftW < 4 {
		leftW = 4
		rightW = bodyW - leftW - gap
	}
	if rightW < 4 {
		rightW = 4
		leftW = bodyW - rightW - gap
		if leftW < 4 {
			leftW = 4
		}
	}

	topH := int(math.Round(float64(bodyH) / 2))
	bottomH := bodyH - topH
	if topH < 4 {
		topH = 4
		bottomH = bodyH - topH
	}
	if bottomH < 4 {
		bottomH = 4
		topH = bodyH - bottomH
		if topH < 4 {
			topH = 4
		}
	}
	return reviewTrendsGrid{leftW: leftW, gap: gap, rightW: rightW, topH: topH, bottomH: bottomH}
}

func clampReviewTrendsAuxIdx(idx int) int {
	if idx < 0 || idx >= len(reviewTrendsAuxOptions) {
		return 0
	}
	return idx
}

func clampReviewTrendsSettingsRow(row int) int {
	if row < 0 || row >= int(reviewTrendsSettingCount) {
		return 0
	}
	return row
}

func cycleReviewTrendsAuxIdx(idx, delta int) int {
	n := len(reviewTrendsAuxOptions)
	if n == 0 {
		return 0
	}
	return (clampReviewTrendsAuxIdx(idx) + delta + n) % n
}

func (m model) reviewHint() []string {
	if m.reviewMode == reviewModeTrends {
		return []string{"t: lists", "↑/↓: metric", "s: settings", "1/2/3: tab", "esc: leave", "q: quit"}
	}
	return []string{"j/k: scroll", "tab/h/l: pane", "t: trends", "1/2/3: tab", "esc: leave", "q: quit"}
}
