package tui

import (
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"

	"wingletterminal/internal/domain"
	"wingletterminal/internal/matrix"
	"wingletterminal/internal/render"
)

const (
	matrixLegendGap       = 2
	matrixLegendMinWidth  = 40
	matrixLegendTitleMax  = 15
	matrixLegendKeyIndent = 2
	matrixLegendRowIndent = 4
	// matrixLegendFlag is the leading full-block quadrant flag that carries
	// Eisenhower identity on each legend row and in the pinned key (issue 065).
	matrixLegendFlag = "█"
	// matrixLegendDueColumn is the 1-based column, within the legend content
	// area (after the task-row indent), where every row's Due In text
	// begins so countdowns align vertically regardless of title length.
	matrixLegendDueColumn = 24
)

type matrixLegendOptions struct {
	compactDue     bool
	identityTitles bool
}

var (
	globalMatrixLegendOptions    = matrixLegendOptions{compactDue: true, identityTitles: true}
	analyticsMatrixLegendOptions = matrixLegendOptions{compactDue: true, identityTitles: false}
)

// matrixPoint is a Task projected onto the Eisenhower graph, carrying the Task
// itself so the legend (renderMatrixLegendRow) can name it. The geometric
// subset is handed to the matrix engine via enginePoints.
type matrixPoint struct {
	Index      int
	Task       domain.Task
	Quadrant   domain.Quadrant
	Urgency    int
	Importance int
	// Hue is the Task's Goal identity hue (the same palette as Home and the
	// accordion), derived through the Project via GoalForTask — post-032 there is
	// no Task.GoalID. It colours both the plotted marker and the legend row.
	Hue render.ANSI256
}

// matrixPoints projects a Goal's (or the whole State's) open Tasks onto 1–100
// matrix coordinates. Done and Abandoned Tasks are dropped — the graph answers
// "what do I do now", so closed work does not plot. Each point also carries its
// Task's Goal identity hue so a Goal reads in the same colour on the Matrix as
// it does on Home.
func (m model) matrixPoints(buckets []domain.QuadrantBucket, now time.Time) []matrixPoint {
	hueByGoal := m.goalHueIndex()
	var points []matrixPoint
	for _, bk := range buckets {
		for _, t := range bk.Tasks {
			if !matrixTaskOpen(t) {
				continue
			}
			points = append(points, matrixPoint{
				Index:      len(points) + 1,
				Task:       t,
				Quadrant:   bk.Quadrant,
				Urgency:    matrix.Coordinate(t.EffectiveUrgency(now)),
				Importance: matrix.Coordinate(float64(t.Importance)),
				Hue:        m.taskGoalHue(t, hueByGoal),
			})
		}
	}
	return points
}

// goalHueIndex maps each Goal ID to its identity-palette index in creation order
// — the same index Home and the accordion use — so a Goal's hue is identical on
// every surface.
func (m model) goalHueIndex() map[int]int {
	idx := make(map[int]int)
	for i, g := range m.state.ListGoals() {
		idx[g.ID] = i
	}
	return idx
}

// taskGoalHue resolves a Task's Goal through its Project (GoalForTask) and returns
// that Goal's identity hue. A Task whose Goal cannot be resolved falls back to the
// first palette hue.
func (m model) taskGoalHue(t domain.Task, hueByGoal map[int]int) render.ANSI256 {
	if g, ok := m.state.GoalForTask(t); ok {
		return render.IdentityHue(hueByGoal[g.ID])
	}
	return render.IdentityHue(0)
}

func matrixTaskOpen(t domain.Task) bool {
	return t.State != domain.LifecycleDone && t.State != domain.LifecycleAbandoned
}

func enginePoints(points []matrixPoint) []matrix.Point {
	out := make([]matrix.Point, len(points))
	for i, p := range points {
		out[i] = matrix.Point{
			Index:      p.Index,
			Quadrant:   p.Quadrant,
			Urgency:    p.Urgency,
			Importance: p.Importance,
			Color:      string(p.Hue),
		}
	}
	return out
}

// renderGlobalMatrixGraph draws the canonical whole-life Matrix tab: the live
// State.Matrix at the injected clock, projected onto the coordinate graph.
func (m model) renderGlobalMatrixGraph() string {
	now := m.clock.Now()
	buckets := m.state.Matrix(now)

	var b strings.Builder
	b.WriteString(titleStyle.Render("Eisenhower Matrix"))
	b.WriteString("  ")
	b.WriteString(mutedStyle.Render("what to do right now - across all Goals"))
	b.WriteString("\n\n")
	points := m.matrixPoints(buckets, now)
	size, legendWidth, sideBySide := m.globalMatrixGraphLayout()
	if sideBySide {
		b.WriteString(m.renderMatrixGraphSideBySide(points, size, legendWidth, globalMatrixLegendOptions))
	} else {
		b.WriteString(m.renderMatrixGraphSized(points, size, globalMatrixLegendOptions))
	}
	return b.String()
}

// globalMatrixGraphLayout fits the global Matrix tab to the current window.
// At the target shell width, the side legend gets room before the graph returns
// to its old 70-column comfort width. Cramped widths keep the existing stacked
// graph-then-legend fallback.
func (m model) globalMatrixGraphLayout() (matrix.Size, int, bool) {
	width := m.width
	if width < 1 {
		width = 80
	}
	innerWidth := width - bodyStyle.GetHorizontalPadding()
	if innerWidth < 1 {
		innerWidth = 1
	}
	graphHeight := matrix.FrameHeight(matrix.Size{Width: matrix.DefaultWidth, Height: matrix.DefaultHeight})
	if m.height > 0 {
		graphHeight = m.bodyHeight(width) - bodyStyle.GetVerticalPadding() - 2
	}
	sideBySide := innerWidth >= matrix.FrameWidth(matrix.Size{Width: matrix.MinWidth, Height: matrix.MinHeight})+matrixLegendGap+matrixLegendMinWidth
	if !sideBySide {
		return matrix.SizeFor(plotWidthForFrameWidth(innerWidth), plotHeightForFrameHeight(graphHeight)), 0, false
	}

	available := innerWidth - matrixLegendGap
	graphWidth := plotWidthForFrameWidth(available - matrixLegendMinWidth)
	if graphWidth > matrix.DefaultWidth {
		graphWidth = matrix.DefaultWidth
	}
	if graphWidth < matrix.MinWidth {
		graphWidth = matrix.MinWidth
	}
	legendWidth := available - matrix.FrameWidth(matrix.Size{Width: graphWidth, Height: plotHeightForFrameHeight(graphHeight)})
	if legendWidth < matrixLegendMinWidth {
		legendWidth = matrixLegendMinWidth
	}
	return matrix.SizeFor(graphWidth, plotHeightForFrameHeight(graphHeight)), legendWidth, true
}

// renderMatrixGraph draws the graph at the engine's default size.
func (m model) renderMatrixGraph(points []matrixPoint) string {
	return m.renderMatrixGraphSized(points, matrix.Size{Width: matrix.DefaultWidth, Height: matrix.DefaultHeight}, globalMatrixLegendOptions)
}

// renderMatrixGraphSized composes the engine's grid with this package's Task
// legend: the grid is pure presentation from the matrix engine; the legend
// names each plotted Task and is the seam where domain detail re-enters.
func (m model) renderMatrixGraphSized(points []matrixPoint, size matrix.Size, opts matrixLegendOptions) string {
	var b strings.Builder
	b.WriteString(matrix.Render(enginePoints(points), size))
	b.WriteString("\n\n")
	b.WriteString(m.renderMatrixLegend(points, 0, 0, opts))
	return strings.TrimRight(b.String(), "\n")
}

func (m model) renderMatrixGraphOnly(points []matrixPoint, size matrix.Size, opts matrix.RenderOptions) string {
	return matrix.RenderWithOptions(enginePoints(points), size, opts)
}

func (m model) renderMatrixGraphSideBySide(points []matrixPoint, size matrix.Size, legendWidth int, opts matrixLegendOptions) string {
	size = matrix.SizeFor(size.Width, size.Height)
	frameWidth := matrix.FrameWidth(size)
	frameHeight := matrix.FrameHeight(size)
	graph := lipgloss.NewStyle().Width(frameWidth).Render(matrix.Render(enginePoints(points), size))
	legend := m.renderMatrixLegend(points, frameHeight, legendWidth, opts)
	return lipgloss.JoinHorizontal(lipgloss.Top, graph, strings.Repeat(" ", matrixLegendGap), legend)
}

func (m model) renderMatrixLegend(points []matrixPoint, maxHeight, legendWidth int, opts matrixLegendOptions) string {
	var b strings.Builder
	b.WriteString(bucketStyle.Render("Legend:"))
	if maxHeight == 1 {
		return b.String()
	}
	b.WriteString("\n")
	b.WriteString(matrixLegendIndent(matrixLegendKeyIndent))
	b.WriteString(renderMatrixLegendQuadrantKey(matrixLegendContentWidth(legendWidth, matrixLegendKeyIndent)))
	if len(points) == 0 {
		if maxHeight == 2 {
			return b.String()
		}
		b.WriteString("\n")
		b.WriteString(matrixLegendIndent(matrixLegendRowIndent))
		b.WriteString(mutedStyle.Render("(no open tasks)"))
		return b.String()
	}

	rowLimit := len(points)
	overflow := 0
	if maxHeight > 0 {
		rowSlots := maxHeight - 2
		if rowSlots < 1 {
			return b.String()
		}
		if len(points) > rowSlots {
			rowLimit = rowSlots - 1
			if rowLimit < 0 {
				rowLimit = 0
			}
			overflow = len(points) - rowLimit
		}
	}
	for _, p := range points[:rowLimit] {
		b.WriteString("\n")
		b.WriteString(matrixLegendIndent(matrixLegendRowIndent))
		b.WriteString(m.renderMatrixLegendRowWithOptions(p, matrixLegendContentWidth(legendWidth, matrixLegendRowIndent), opts))
	}
	if overflow > 0 {
		b.WriteString("\n")
		b.WriteString(matrixLegendIndent(matrixLegendRowIndent))
		b.WriteString(mutedStyle.Render(fmt.Sprintf("+%d more open Tasks", overflow)))
	}
	return strings.TrimRight(b.String(), "\n")
}

func (m model) renderMatrixLegendRow(p matrixPoint) string {
	return m.renderMatrixLegendRowWithOptions(p, 0, globalMatrixLegendOptions)
}

// renderMatrixLegendRowWithOptions renders one v3 legend row: a leading
// quadrant flag, the plot marker, the (styled) Task title, and a Due In value
// left-bound at a fixed column so countdowns align across rows. The row carries
// a neutral background — quadrant identity lives in the flag, not a full-row
// tint (issue 065).
func (m model) renderMatrixLegendRowWithOptions(p matrixPoint, width int, opts matrixLegendOptions) string {
	now := m.clock.Now()

	identity := p.Hue
	if !opts.identityTitles {
		identity = ""
	}
	title, titleStyle := render.WagerTaskTitle(matrixLegendTitle(p.Task), p.Task.Wager, identity)
	dueText := matrixLegendDueIn(p.Task.DueDate, now, opts.compactDue)
	dueTone := render.DueTone(p.Task.EffectiveUrgency(now), isOverdue(p.Task.DueDate, now))

	marker := fmt.Sprintf("(%d)", p.Index)
	// Pad the marker+title segment so Due In always starts at the anchor column.
	// The flag occupies column 1; the space before Due In lands the value at
	// matrixLegendDueColumn. A minimum of one space guards against pathological
	// overflow where marker+title already exceed the anchor.
	used := len([]rune(marker)) + 1 + len([]rune(title))
	pad := matrixLegendDueColumn - 2 - used
	if pad < 1 {
		pad = 1
	}

	row := matrixLegendFlagFor(p.Quadrant) +
		colorStyle(p.Hue).Render(marker) +
		" " +
		styleFromANSI(titleStyle).Render(title) +
		strings.Repeat(" ", pad) +
		colorStyle(dueTone).Render(dueText)
	if width > 0 {
		row = lipgloss.NewStyle().Width(width).Render(row)
	}
	return row
}

// matrixLegendFlagFor renders the full-block quadrant flag in the Eisenhower
// palette from the matrix engine, the single source of quadrant colour.
func matrixLegendFlagFor(q domain.Quadrant) string {
	return colorStyle(render.ANSI256(matrix.QuadrantTone(q))).Render(matrixLegendFlag)
}

func renderMatrixLegendQuadrantKey(width int) string {
	quads := []domain.Quadrant{
		domain.QuadrantDo,
		domain.QuadrantSchedule,
		domain.QuadrantDelegate,
		domain.QuadrantDrop,
	}
	parts := make([]string, 0, len(quads))
	for _, q := range quads {
		parts = append(parts, matrixLegendFlagFor(q)+" "+q.Label())
	}
	key := strings.Join(parts, mutedStyle.Render(" · "))
	// Pad-only: the pinned key is a fixed header that must stay on one line, so it
	// never wraps. When it is naturally wider than the legend slot it extends
	// rather than folding under itself.
	if width > 0 && lipgloss.Width(key) < width {
		key = lipgloss.NewStyle().Width(width).Render(key)
	}
	return key
}

func matrixLegendIndent(width int) string {
	return strings.Repeat(" ", width)
}

func matrixLegendContentWidth(width, indent int) int {
	if width <= indent {
		return 0
	}
	return width - indent
}

func matrixLegendTitle(t domain.Task) string {
	title := strings.NewReplacer("\r\n", " ", "\n", " ", "\r", " ").Replace(t.Title)
	return truncate(fmt.Sprintf("#%d %s", t.ID, title), matrixLegendTitleMax)
}

func matrixLegendDueIn(due *time.Time, now time.Time, compact bool) string {
	if !compact {
		return render.TimeLeft(due, now)
	}
	if due == nil {
		return "no deadline"
	}
	diff := due.Sub(now)
	prefix := ""
	if diff < 0 {
		prefix = "+"
		diff = -diff
	}
	hours := int(diff / time.Hour)
	if diff%time.Hour != 0 {
		hours++
	}
	return fmt.Sprintf("%s%dh", prefix, hours)
}
