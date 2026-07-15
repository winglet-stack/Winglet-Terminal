package tui

import (
	"strconv"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"

	"wingletterminal/internal/domain"
	"wingletterminal/internal/matrix"
	"wingletterminal/internal/render"
)

const analyticsProgressWidth = 24

// goalQuadrantBuckets classifies this Goal's open Tasks into the four Eisenhower
// quadrants at the given time, reusing the same QuadrantOf classification the
// global matrix uses, just filtered to one Goal. The four quadrants are returned
// in their fixed order so the matrix remains stable.
func (m model) goalQuadrantBuckets(goalID int, now time.Time) []domain.QuadrantBucket {
	return quadrantBucketsForTasks(m.state.TasksForGoal(goalID), now)
}

func quadrantBucketsForTasks(tasks []domain.Task, now time.Time) []domain.QuadrantBucket {
	buckets := []domain.QuadrantBucket{
		{Quadrant: domain.QuadrantDo},
		{Quadrant: domain.QuadrantSchedule},
		{Quadrant: domain.QuadrantDelegate},
		{Quadrant: domain.QuadrantDrop},
	}
	for _, t := range tasks {
		if !matrixTaskOpen(t) {
			continue
		}
		buckets[domain.QuadrantOf(t, now)].Tasks = append(buckets[domain.QuadrantOf(t, now)].Tasks, t)
	}
	return buckets
}

type goalAnalyticsTotals struct {
	completed int
	open      int
	total     int
}

// analyticsTotals returns the Completed/Open/Total figures for one Goal using
// the same Done + Open basis as GoalCompletionPercent: Done counts as completed,
// To Do and In Progress count as open, and Abandoned is excluded.
func (m model) analyticsTotals(goalID int) goalAnalyticsTotals {
	var totals goalAnalyticsTotals
	for _, t := range m.state.TasksForGoal(goalID) {
		switch t.State {
		case domain.LifecycleDone:
			totals.completed++
		case domain.LifecycleToDo, domain.LifecycleInProgress:
			totals.open++
		}
	}
	totals.total = totals.completed + totals.open
	return totals
}

// renderAnalytics draws the Goal workspace's Analytics tab: Goal progress in
// the header, a compact right-aligned completion strip directly beneath the
// progress bar, and the Goal-scoped Eisenhower matrix overlay.
func (m model) renderAnalytics(goalID int) string {
	header, ok := m.renderAnalyticsHeader(goalID)
	if !ok {
		return header
	}
	strip := m.renderAnalyticsStrip(goalID)

	graphHeight := m.innerBodyHeight() - lipgloss.Height(header) - lipgloss.Height(strip)
	if graphHeight < matrix.MinHeight {
		graphHeight = matrix.MinHeight
	}

	var b strings.Builder
	b.WriteString(header)
	b.WriteString("\n")
	b.WriteString(strip)
	b.WriteString("\n")
	b.WriteString(m.renderAnalyticsMatrix(goalID, m.innerBodyWidth(), graphHeight))
	return strings.TrimRight(b.String(), "\n")
}

func (m model) renderAnalyticsHeader(goalID int) (string, bool) {
	goal, ok := m.findGoal(goalID)
	if !ok {
		return titleStyle.Render("Goal not found"), false
	}

	left := titleStyle.Render(goal.Title) + "  " + mutedStyle.Render("#"+strconv.Itoa(goal.ID))
	bar := renderWideProgressBar(m.state.GoalCompletionPercent(goalID), analyticsProgressWidth)
	progressSlot := lipgloss.NewStyle().
		Width(30).
		Align(lipgloss.Right).
		Render(bar)

	gap := m.innerBodyWidth() - lipgloss.Width(left) - lipgloss.Width(progressSlot)
	if gap < 2 {
		gap = 2
	}
	return left + strings.Repeat(" ", gap) + progressSlot, true
}

func (m model) renderAnalyticsMatrix(goalID, width, height int) string {
	now := m.clock.Now()
	buckets := m.goalQuadrantBuckets(goalID, now)
	points := m.matrixPoints(buckets, now)
	size, legendWidth, sideBySide := matrixPaneLayout(width, height)

	var b strings.Builder
	b.WriteString(bucketStyle.Render("Eisenhower Matrix"))
	b.WriteString("\n")
	if sideBySide {
		b.WriteString(m.renderMatrixGraphSideBySide(points, size, legendWidth, analyticsMatrixLegendOptions))
	} else {
		b.WriteString(m.renderMatrixGraphSized(points, size, analyticsMatrixLegendOptions))
	}
	return b.String()
}

func analyticsMatrixGraphLayout(width, height int) (matrix.Size, int, bool) {
	return matrixPaneLayout(width, height)
}

func matrixPaneLayout(width, height int) (matrix.Size, int, bool) {
	if width < 1 {
		width = 76
	}
	sideBySide := width >= matrix.FrameWidth(matrix.Size{Width: matrix.MinWidth, Height: matrix.MinHeight})+matrixLegendGap+matrixLegendMinWidth
	if !sideBySide {
		return matrix.SizeFor(plotWidthForFrameWidth(width), plotHeightForFrameHeight(height)), 0, false
	}

	available := width - matrixLegendGap
	graphWidth := plotWidthForFrameWidth(available - matrixLegendMinWidth)
	if graphWidth > matrix.DefaultWidth {
		graphWidth = matrix.DefaultWidth
	}
	if graphWidth < matrix.MinWidth {
		graphWidth = matrix.MinWidth
	}
	size := matrix.SizeFor(graphWidth, plotHeightForFrameHeight(height))
	legendWidth := available - matrix.FrameWidth(size)
	if legendWidth < matrixLegendMinWidth {
		legendWidth = matrixLegendMinWidth
	}
	return size, legendWidth, true
}

func plotWidthForFrameWidth(width int) int {
	frameOverhead := matrix.FrameWidth(matrix.Size{Width: matrix.MinWidth, Height: matrix.MinHeight}) - matrix.MinWidth
	return width - frameOverhead
}

func plotHeightForFrameHeight(height int) int {
	frameOverhead := matrix.FrameHeight(matrix.Size{Width: matrix.MinWidth, Height: matrix.MinHeight}) - matrix.MinHeight
	return height - frameOverhead
}

// renderAnalyticsStrip renders the compact completion strip that sits directly
// under the header progress bar: muted labels with colour-coded counts, right-
// bound to the same edge as the progress bar. Completed carries the Done status
// green, Open the In-Progress yellow, and Total the neutral count grey.
func (m model) renderAnalyticsStrip(goalID int) string {
	totals := m.analyticsTotals(goalID)

	completedTone := colorStyle(render.TaskStatusStyle(domain.LifecycleDone).Foreground)
	openTone := colorStyle(render.TaskStatusStyle(domain.LifecycleInProgress).Foreground)
	totalTone := colorStyle(render.FieldTone(render.FieldToneCount))

	content := mutedStyle.Render("Completed ") + completedTone.Render(strconv.Itoa(totals.completed)) +
		mutedStyle.Render("  Open ") + openTone.Render(strconv.Itoa(totals.open)) +
		mutedStyle.Render("  Total ") + totalTone.Render(strconv.Itoa(totals.total))

	return lipgloss.NewStyle().
		Width(m.innerBodyWidth()).
		Align(lipgloss.Right).
		Render(content)
}

func renderWideProgressBar(percent, width int) string {
	filled, track, suffix := progressBarSegments(percent, width)
	return colorStyle(render.ProgressBarFillTone()).Render(filled) +
		colorStyle(render.ProgressBarTrackTone()).Render(track) +
		colorStyle(render.FieldTone(render.FieldToneCount)).Render(suffix)
}

func progressBarSegments(percent, width int) (filled, track, suffix string) {
	if percent < 0 {
		percent = 0
	}
	if percent > 100 {
		percent = 100
	}
	if width < 10 {
		width = 10
	}
	filledCells := (percent*width + 50) / 100
	if filledCells > width {
		filledCells = width
	}
	return strings.Repeat("█", filledCells),
		strings.Repeat("░", width-filledCells),
		" " + strconv.Itoa(percent) + "%"
}
