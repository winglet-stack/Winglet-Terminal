package tui

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"

	"wingletterminal/internal/domain"
	"wingletterminal/internal/render"
)

// The Weekly Review is a three-pane, focused-pane, scroll-only report (Issue 084):
// Completed (left, full height) · Daily Quota (top-right) · Wagers settled
// (bottom-right), each its own scrollable viewport. Below reviewMinColumnWidth the
// three panes stack vertically at full width in reading order. Exactly one pane is
// focused; j/k + ↑/↓ scroll only it, and Tab/Shift+Tab + h/l/←/→ cycle focus in
// reading order (routed by updateNav before top-level tab switching). Rendering is
// read-only (Issue 016): it computes the summary and formats it, never mutating or
// saving State. Per-row formatting is Issue 085: the Completed pane's DD.MM date +
// `total [base +bonus]` composite + Project-hue name in fixed columns, the Daily
// Quota `Date | Quota Met | Exceeded by` table, and the signed green/red Wagers rows.

// reviewDateLayout is the Weekly-Review-local completed-row date: dot-separated
// DD.MM, no year (the rest of the app dates with `-`). reviewQuotaDateLayout adds
// the weekday for the Daily Quota ledger, which reads top-down by day.
const (
	reviewDateLayout      = "02.01"
	reviewQuotaDateLayout = "Mon 02.01"
)

// reviewMetStyle / reviewMissedStyle are the Daily Quota + Wager signal tones:
// green for a met day, positive overshoot, or a winning wager; red for a missed
// day or a losing wager. They stay non-bold so table cells read calmly.
var (
	reviewMetStyle    = colorStyle(render.SignalTone(1))
	reviewMissedStyle = colorStyle(render.SignalTone(5))
)

// The three Weekly Review panes, indexed in reading order.
const (
	reviewPaneCompleted = iota
	reviewPaneQuota
	reviewPaneWagers
	reviewPaneCount
)

const (
	// reviewMinColumnWidth is the narrowest either column of the two-column L-shape
	// may get before the layout collapses to a full-width vertical stack.
	reviewMinColumnWidth = 24
	// reviewPaneChromeW / reviewPaneChromeH are the non-viewport rows/columns each
	// bordered pane spends on its frame: left+right border, and top+bottom border
	// plus the one title line above the viewport.
	reviewPaneChromeW = 2
	reviewPaneChromeH = 3
)

// reviewGainStyle renders the header's Weekly Gain figure in the success-green
// earning tone, distinct from the tab bar's gold lifetime Points Earned one row
// above.
var reviewGainStyle = colorStyle(render.SignalTone(1)).Bold(true)

// reviewPaneTitle is the bordered pane's heading — the old section headers re-homed
// onto the pane frames.
func reviewPaneTitle(idx int) string {
	switch idx {
	case reviewPaneCompleted:
		return "Completed"
	case reviewPaneQuota:
		return "Daily Quota"
	default:
		return "Wagers settled"
	}
}

// reviewGeom is the resolved per-pane geometry for one repaint: the outer (bordered)
// box size each pane occupies, the inner viewport size that leaves room for the
// border and title, and whether the layout collapsed to a vertical stack.
type reviewGeom struct {
	stacked   bool
	paneAreaH int
	outerW    [reviewPaneCount]int
	outerH    [reviewPaneCount]int
	vpWidth   [reviewPaneCount]int
	vpHeight  [reviewPaneCount]int
}

// reviewGeometry lays out the three panes over the current body region. Wide enough
// for two columns it draws the L-shape (Completed left full height; Quota over
// Wagers on the right); too narrow, it stacks all three full width. syncReview sizes
// the viewports from this and renderReviewBody frames the boxes from the same
// numbers, so the two never disagree.
func (m model) reviewGeometry() reviewGeom {
	innerW := m.innerBodyWidth()
	paneAreaH := m.innerBodyHeight() - lipgloss.Height(m.renderReviewHeader(innerW)) - 1
	if paneAreaH < reviewPaneChromeH {
		paneAreaH = reviewPaneChromeH
	}

	g := reviewGeom{paneAreaH: paneAreaH}

	rightW := (innerW - createColumnGutterWidth) / 2
	leftW := innerW - createColumnGutterWidth - rightW

	if leftW < reviewMinColumnWidth || rightW < reviewMinColumnWidth {
		// Narrow fallback: stack all three panes full width, reading order top-down.
		g.stacked = true
		h := paneAreaH / reviewPaneCount
		if h < reviewPaneChromeH {
			h = reviewPaneChromeH
		}
		for i := 0; i < reviewPaneCount; i++ {
			g.outerW[i] = innerW
			g.outerH[i] = h
		}
		// The last pane absorbs any rounding remainder so the stack fills the region.
		if last := paneAreaH - h*(reviewPaneCount-1); last >= reviewPaneChromeH {
			g.outerH[reviewPaneCount-1] = last
		}
	} else {
		quotaH := paneAreaH / 2
		if quotaH < reviewPaneChromeH {
			quotaH = reviewPaneChromeH
		}
		wagersH := paneAreaH - quotaH
		if wagersH < reviewPaneChromeH {
			wagersH = reviewPaneChromeH
		}
		g.outerW[reviewPaneCompleted], g.outerH[reviewPaneCompleted] = leftW, paneAreaH
		g.outerW[reviewPaneQuota], g.outerH[reviewPaneQuota] = rightW, quotaH
		g.outerW[reviewPaneWagers], g.outerH[reviewPaneWagers] = rightW, wagersH
	}

	for i := 0; i < reviewPaneCount; i++ {
		if g.vpWidth[i] = g.outerW[i] - reviewPaneChromeW; g.vpWidth[i] < 1 {
			g.vpWidth[i] = 1
		}
		if g.vpHeight[i] = g.outerH[i] - reviewPaneChromeH; g.vpHeight[i] < 1 {
			g.vpHeight[i] = 1
		}
	}
	return g
}

// syncReview re-reads State.WeeklyReviewSummary into the three pane viewports and
// sizes each to the current body region. It is read-only — it computes the summary
// and formats it, but never mutates or saves State (Issue 016).
func (m *model) syncReview() {
	r := m.state.WeeklyReviewSummary(m.clock.Now())
	geom := m.reviewGeometry()

	contents := [reviewPaneCount]string{
		reviewPaneCompleted: m.reviewCompletedContent(r),
		reviewPaneQuota:     m.reviewQuotaContent(r),
		reviewPaneWagers:    m.reviewWagersContent(r),
	}
	for i := 0; i < reviewPaneCount; i++ {
		m.reviewPanes[i].Width = geom.vpWidth[i]
		m.reviewPanes[i].Height = geom.vpHeight[i]
		m.reviewPanes[i].SetContent(contents[i])
	}
}

// renderReviewBody assembles the active mode's body: the Trends chart board when
// toggled on (Issue 088), otherwise the header row plus the three framed Lists
// panes. bodyStyle padding is applied by the caller (renderBody).
func (m model) renderReviewBody() string {
	if m.reviewMode == reviewModeTrends {
		return m.renderReviewTrendsBody()
	}
	header := m.renderReviewHeader(m.innerBodyWidth())
	geom := m.reviewGeometry()

	if geom.stacked {
		boxes := make([]string, reviewPaneCount)
		for i := 0; i < reviewPaneCount; i++ {
			boxes[i] = m.renderReviewPaneBox(i, geom)
		}
		return header + "\n\n" + lipgloss.JoinVertical(lipgloss.Left, boxes...)
	}

	right := lipgloss.JoinVertical(lipgloss.Left,
		m.renderReviewPaneBox(reviewPaneQuota, geom),
		m.renderReviewPaneBox(reviewPaneWagers, geom),
	)
	row := lipgloss.JoinHorizontal(lipgloss.Top,
		m.renderReviewPaneBox(reviewPaneCompleted, geom),
		strings.Repeat(" ", createColumnGutterWidth),
		right,
	)
	return header + "\n\n" + row
}

// renderReviewHeader is the body-heading row shared by both Review modes:
// `Weekly Review` plus the window dates on the left, and `Weekly Gain: N`
// right-aligned in the success-green earning tone. The Weekly Gain figure and
// dates stay the trailing-seven-day lens whatever Trends shows (ADR-0026).
// Trends appends its mode readout after the dates; Lists appends the muted
// `· t for trends` tease after the Gain figure, but only when the whole line
// still fits the body width (Issue 088 dynamic fit).
func (m model) renderReviewHeader(width int) string {
	r := m.state.WeeklyReviewSummary(m.clock.Now())
	left := titleStyle.Render("Weekly Review") + "  " +
		mutedStyle.Render(r.WindowStart.Format(render.DateLayout)+" to "+r.WindowEnd.Format(render.DateLayout))
	if m.reviewMode == reviewModeTrends {
		left += "  " + mutedStyle.Render(m.reviewTrendsHeaderSuffix())
	}
	gain := reviewGainStyle.Render(fmt.Sprintf("Weekly Gain: %d", r.WeeklyGain))
	if m.reviewMode == reviewModeLists {
		tease := mutedStyle.Render(" · t for trends")
		if lipgloss.Width(left)+lipgloss.Width(gain)+lipgloss.Width(tease)+1 <= width {
			gain += tease
		}
	}
	gap := width - lipgloss.Width(left) - lipgloss.Width(gain)
	if gap < 1 {
		gap = 1
	}
	return left + strings.Repeat(" ", gap) + gain
}

// renderReviewPaneBox frames one pane: a title line over its scrollable viewport,
// inside a rounded border. The focused pane's border and title carry the highlight
// tone; the others stay muted, so exactly one pane always reads as focused.
func (m model) renderReviewPaneBox(idx int, geom reviewGeom) string {
	title := mutedStyle.Render(reviewPaneTitle(idx))
	borderColor := lipgloss.Color("238")
	if m.reviewFocus == idx {
		title = titleStyle.Render("▸ " + reviewPaneTitle(idx))
		borderColor = lipgloss.Color("63")
	}
	inner := lipgloss.JoinVertical(lipgloss.Left, title, m.reviewPanes[idx].View())
	return lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(borderColor).
		Width(geom.outerW[idx] - reviewPaneChromeW).
		Render(inner)
}

// reviewCompletedContent is the Completed pane body (Finished Task Tally): one row
// per Task finished in the window, `DD.MM   total [base +bonus]   name`, newest
// first. Date is muted DD.MM; the points reuse the Overview gold/green composite
// (base-only gold for a late finish); the name carries its Project identity hue
// with no `#id`. Date and points sit in fixed columns so names left-align. Empty
// renders a muted (none).
func (m model) reviewCompletedContent(r domain.WeeklyReview) string {
	if len(r.FinishedTasks) == 0 {
		return mutedStyle.Render("  (none)")
	}
	tasks := append([]domain.ReviewedTask(nil), r.FinishedTasks...)
	sort.SliceStable(tasks, func(a, b int) bool {
		return tasks[a].FinishedAt.After(tasks[b].FinishedAt)
	})

	// Widest points cell fixes the column so names align into a common column.
	ptsWidth := 0
	for _, t := range tasks {
		if w := lipgloss.Width(render.PlainPointsCompositeParts(t.Points, t.Bonus)); w > ptsWidth {
			ptsWidth = w
		}
	}

	now := m.clock.Now()
	rows := make([]string, len(tasks))
	for i, t := range tasks {
		date := mutedStyle.Render(t.FinishedAt.Format(reviewDateLayout))
		pts := renderPointsSegments(render.PointsCompositeParts(t.Points, t.Bonus))
		ptsPad := strings.Repeat(" ", ptsWidth-lipgloss.Width(render.PlainPointsCompositeParts(t.Points, t.Bonus)))
		name := colorStyle(m.reviewNameHue(t.ID, now)).Render(t.Title)
		rows[i] = "  " + date + "   " + pts + ptsPad + "   " + name
	}
	return strings.Join(rows, "\n")
}

// reviewQuotaContent is the Daily Quota pane body: the fixed-column table
// `Date | Quota Met | Exceeded by` over the trailing seven local days, always
// seven chronological rows (WeeklyReviewSummary yields them ascending). The Met
// cell reads met/missed/`missed -N`/`--`; Exceeded-by reads mode-aware `+N pts` /
// `+N tasks`, `—` on a miss, or `--` for a no-record or pre-overshoot day.
func (m model) reviewQuotaContent(r domain.WeeklyReview) string {
	type qcell struct {
		text  string
		style lipgloss.Style
	}
	rows := [][3]qcell{{
		{"Date", mutedStyle}, {"Quota Met", mutedStyle}, {"Exceeded by", mutedStyle},
	}}
	for _, day := range r.QuotaDays {
		metText, metStyle := reviewQuotaMetCell(day)
		exText, exStyle := reviewQuotaExceededCell(day)
		rows = append(rows, [3]qcell{
			{day.Date.Format(reviewQuotaDateLayout), mutedStyle},
			{metText, metStyle},
			{exText, exStyle},
		})
	}

	var widths [3]int
	for _, row := range rows {
		for c := 0; c < 3; c++ {
			if w := lipgloss.Width(row[c].text); w > widths[c] {
				widths[c] = w
			}
		}
	}

	lines := make([]string, len(rows))
	for i, row := range rows {
		cells := make([]string, 3)
		for c := 0; c < 3; c++ {
			pad := strings.Repeat(" ", widths[c]-lipgloss.Width(row[c].text))
			cells[c] = row[c].style.Render(row[c].text) + pad
		}
		lines[i] = "  " + strings.Join(cells, "   ")
	}
	return strings.Join(lines, "\n")
}

// reviewWagersContent is the Wagers settled pane body: `name   ±N` for every
// wager settled in the window (losses included), signed net in green on a win and
// red on a loss, newest first. No aggregate line. Empty renders a muted (none).
func (m model) reviewWagersContent(r domain.WeeklyReview) string {
	if len(r.WagersSettled) == 0 {
		return mutedStyle.Render("  (none)")
	}
	wagers := append([]domain.ReviewedWager(nil), r.WagersSettled...)
	sort.SliceStable(wagers, func(a, b int) bool {
		return wagers[a].ResolvedAt.After(wagers[b].ResolvedAt)
	})

	// Fixed name column so the signed nets align into a scannable ± column.
	nameWidth := 0
	for _, w := range wagers {
		if l := lipgloss.Width(w.TaskTitle); l > nameWidth {
			nameWidth = l
		}
	}

	rows := make([]string, len(wagers))
	for i, w := range wagers {
		style := reviewMetStyle
		if w.NetPoints < 0 {
			style = reviewMissedStyle
		}
		pad := strings.Repeat(" ", nameWidth-lipgloss.Width(w.TaskTitle))
		rows[i] = "  " + goalStyle.Render(w.TaskTitle) + pad + "   " +
			style.Render(fmt.Sprintf("%+d", w.NetPoints))
	}
	return strings.Join(rows, "\n")
}

// reviewQuotaMetCell picks the Quota-Met cell text and tone: met (green), missed
// or `missed -N` when a penalty was debited (red), or `--` when the day has no
// persisted record (pre-config or the still-open current day).
func reviewQuotaMetCell(day domain.ReviewedQuotaDay) (string, lipgloss.Style) {
	if !day.HasRecord {
		return "--", mutedStyle
	}
	if day.Met {
		return "met", reviewMetStyle
	}
	if day.PenaltyDebited > 0 {
		return fmt.Sprintf("missed -%d", day.PenaltyDebited), reviewMissedStyle
	}
	return "missed", reviewMissedStyle
}

// reviewQuotaExceededCell picks the Exceeded-by cell: the mode-aware signed
// overshoot `+N pts` / `+N tasks` on a met day, `—` on a missed day, or `--` when
// overshoot cannot be shown — a day with no record or a pre-ADR-0025 record that
// predates overshoot storage (Target == 0).
func reviewQuotaExceededCell(day domain.ReviewedQuotaDay) (string, lipgloss.Style) {
	if !day.HasRecord || day.Target == 0 {
		return "--", mutedStyle
	}
	if !day.Met {
		return "—", mutedStyle
	}
	unit := "pts"
	if day.Mode == domain.QuotaModeTaskCount {
		unit = "tasks"
	}
	return fmt.Sprintf("+%d %s", day.Progress-day.Target, unit), reviewMetStyle
}

// reviewNameHue is the Project identity hue the Completed pane paints a finished
// Task's name with — the same TaskTint the Overview grid uses for that Task, so
// the two surfaces read as one colour system.
func (m model) reviewNameHue(taskID int, now time.Time) render.ANSI256 {
	task, ok := m.state.TaskByID(taskID)
	if !ok {
		return render.IdentityHue(0)
	}
	goal, ok := m.state.GoalForTask(task)
	if !ok {
		return render.IdentityHue(0)
	}
	return render.TaskTint(m.goalIndex(goal.ID), m.taskTintIndex(goal.ID, now)[taskID])
}

// renderPointsSegments flattens a styled points composite into a single coloured
// string for the plain-text panes.
func renderPointsSegments(segs []render.StyledTextSegment) string {
	var b strings.Builder
	for _, s := range segs {
		b.WriteString(styleFromANSI(s.Style).Render(s.Text))
	}
	return b.String()
}
