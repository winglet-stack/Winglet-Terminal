// Package matrix renders the Eisenhower coordinate graph: it projects a Task's
// 1.0–5.0 Urgency/Importance scores onto a display-only 1–100 grid, groups
// markers that collide at terminal resolution, and draws the styled ASCII
// canvas. It is presentation only — it never reads or writes domain state, and
// it knows nothing of the TUI's model, the Task legend, or persistence. Callers
// project their Tasks into Points and hand them to Render; the colour of each
// marker still comes from the Task's domain Quadrant.
package matrix

import (
	"fmt"
	"math"
	"sort"
	"strings"

	"github.com/charmbracelet/lipgloss"

	"wingletterminal/internal/domain"
)

// Default and minimum canvas dimensions. Render clamps any requested Size into
// [Min, Default]; the graph never grows past the Default fixed size.
const (
	DefaultWidth  = 70
	DefaultHeight = 20
	MinWidth      = 30
	MinHeight     = 10
)

// Size is the character extent of the canvas. Build one with SizeFor so it is
// always clamped to the legal range.
type Size struct {
	Width  int
	Height int
}

// Point is one Task projected onto the graph: its 1-based legend Index, its
// domain Quadrant, its Urgency and Importance as 1–100 coordinates (see
// Coordinate), and an optional Color. Point carries no Task — the legend that
// names Tasks is the caller's concern.
//
// Color is an optional ANSI-256 foreground for the marker. When set (the
// systematic colour system passes the Task's Goal identity hue), it supersedes
// the Quadrant marker colour so a Goal reads in the same hue here as on Home;
// empty falls back to the Quadrant's marker colour.
type Point struct {
	Index      int
	Quadrant   domain.Quadrant
	Urgency    int
	Importance int
	Color      string
}

// Coordinate projects a 1.0–5.0 Eisenhower score onto the display-only 1–100
// axis, clamped to the endpoints. It is the single source of the projection;
// callers build Point.Urgency / Point.Importance through it.
func Coordinate(score float64) int {
	coord := int(math.Round(((score-1.0)/4.0)*99.0)) + 1
	if coord < 1 {
		return 1
	}
	if coord > 100 {
		return 100
	}
	return coord
}

// SizeFor clamps a requested width/height into the legal canvas range,
// substituting the Default for any non-positive input.
func SizeFor(width, height int) Size {
	if width <= 0 || width > DefaultWidth {
		width = DefaultWidth
	}
	if width < MinWidth {
		width = MinWidth
	}
	if height <= 0 || height > DefaultHeight {
		height = DefaultHeight
	}
	if height < MinHeight {
		height = MinHeight
	}
	return Size{Width: width, Height: height}
}

// FrameWidth returns the rendered graph width for a clamped plot size. The
// frame adds a single-line border and one blank padding cell on each side of the
// unchanged plot grid.
func FrameWidth(size Size) int {
	size = SizeFor(size.Width, size.Height)
	return size.Width + 4
}

// FrameHeight returns the rendered graph height for a clamped plot size. The
// frame adds top/bottom label rows plus a single-line border and one blank
// padding row above and below the unchanged plot grid.
func FrameHeight(size Size) int {
	size = SizeFor(size.Width, size.Height)
	return size.Height + 6
}

// RenderOptions controls graph-only presentation details. It does not affect
// coordinate projection or marker clustering.
type RenderOptions struct {
	FlaggedCorners bool
}

// Render draws the points onto a freshly clamped canvas and returns the styled
// framed graph as newline-joined rows (no trailing newline, no legend). Markers
// at identical coordinates are split into tight clusters where possible; markers
// that still collide at this resolution are grouped into a single "(n+)" marker.
func Render(points []Point, size Size) string {
	return RenderWithOptions(points, size, RenderOptions{})
}

// RenderWithOptions draws the graph with caller-selected presentation options.
func RenderWithOptions(points []Point, size Size, opts RenderOptions) string {
	size = SizeFor(size.Width, size.Height)
	canvas := newCanvas(size)
	for _, mk := range markers(points, size) {
		write(canvas, mk.row, mk.col, mk.label, mk.style, mk.color)
	}
	frame := frameCanvas(canvas, size, opts)
	lines := make([]string, len(frame))
	for i := range frame {
		lines[i] = renderRow(frame[i])
	}
	return strings.Join(lines, "\n")
}

// MarkerLabels returns the visible graph marker label for every plotted point
// index after the same split/group pass used by Render. When several Tasks are
// grouped into "(n+)", every member index maps to that shared label.
func MarkerLabels(points []Point, size Size) map[int]string {
	size = SizeFor(size.Width, size.Height)
	labels := make(map[int]string, len(points))
	for _, g := range markerGroups(points, size) {
		label := fmt.Sprintf("(%d)", g.labelIndex)
		if g.grouped || len(g.members) > 1 {
			label = fmt.Sprintf("(%d+)", g.labelIndex)
		}
		for _, member := range g.members {
			for _, index := range member.indexes {
				labels[index] = label
			}
		}
	}
	return labels
}

// StyledQuadrantLabel returns the Quadrant's label rendered in that Quadrant's
// marker colour, so a caller's legend matches the graph without reaching into
// the engine's private style table.
func StyledQuadrantLabel(q domain.Quadrant) string {
	return styled(styleForQuadrant(q), q.Label())
}

// QuadrantTone returns the ANSI-256 colour used by the graph for a Quadrant.
// Callers can reuse it for companion legend backgrounds without duplicating the
// matrix palette.
func QuadrantTone(q domain.Quadrant) string {
	switch q {
	case domain.QuadrantDo:
		return quadrantDoTone
	case domain.QuadrantSchedule:
		return quadrantScheduleTone
	case domain.QuadrantDelegate:
		return quadrantDelegateTone
	default:
		return quadrantDropTone
	}
}

// --- styles -----------------------------------------------------------------

const (
	stylePlain = iota
	styleAxis
	styleDo
	styleSchedule
	styleDelegate
	styleDrop
)

// Unified Eisenhower quadrant palette (issue 065). QuadrantTone is the single
// source of truth: the graph plot markers, graph axis corner labels, the legend
// flags, and the pinned legend key all read these codes so quadrant colour is
// never duplicated in the TUI package. This is a scoped semantic channel,
// distinct from the ADR-0015 urgency signaling ramp (see ADR-0015 amendment).
const (
	quadrantDoTone       = "196" // red
	quadrantScheduleTone = "39"  // blue
	quadrantDelegateTone = "252" // light grey
	quadrantDropTone     = "240" // dark grey
)

var cellStyles = map[int]lipgloss.Style{
	styleAxis:     lipgloss.NewStyle().Foreground(lipgloss.Color("231")),
	styleDo:       lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color(quadrantDoTone)),
	styleSchedule: lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color(quadrantScheduleTone)),
	styleDelegate: lipgloss.NewStyle().Foreground(lipgloss.Color(quadrantDelegateTone)),
	styleDrop:     lipgloss.NewStyle().Foreground(lipgloss.Color(quadrantDropTone)),
}

func styled(style int, text string) string {
	if style == stylePlain || text == "" {
		return text
	}
	if s, ok := cellStyles[style]; ok {
		return s.Render(text)
	}
	return text
}

// styledColor renders text in an explicit ANSI-256 override colour when one is
// set (a Goal identity hue), otherwise falls back to the quadrant/axis style
// table. Matching Home, the override is a plain foreground — no bold.
func styledColor(style int, color, text string) string {
	if color != "" && text != "" {
		return lipgloss.NewStyle().Foreground(lipgloss.Color(color)).Render(text)
	}
	return styled(style, text)
}

func styleForQuadrant(q domain.Quadrant) int {
	switch q {
	case domain.QuadrantDo:
		return styleDo
	case domain.QuadrantSchedule:
		return styleSchedule
	case domain.QuadrantDelegate:
		return styleDelegate
	default:
		return styleDrop
	}
}

// --- canvas -----------------------------------------------------------------

type cell struct {
	ch    rune
	style int
	color string // optional ANSI-256 override; supersedes style's foreground when set
}

// newCanvas paints the axes and the origin onto a blank plot grid. size is
// assumed already clamped (Render clamps before calling).
func newCanvas(size Size) [][]cell {
	canvas := make([][]cell, size.Height)
	for r := range canvas {
		canvas[r] = make([]cell, size.Width)
		for c := range canvas[r] {
			canvas[r][c] = cell{ch: ' ', style: stylePlain}
		}
	}

	centerRow, centerCol := plot(51, 51, size)
	for r := 0; r < size.Height; r++ {
		canvas[r][centerCol] = cell{ch: '|', style: styleAxis}
	}
	for c := 0; c < size.Width; c++ {
		canvas[centerRow][c] = cell{ch: '-', style: styleAxis}
	}
	canvas[centerRow][centerCol] = cell{ch: '+', style: styleAxis}

	return canvas
}

func frameCanvas(plotGrid [][]cell, size Size, opts RenderOptions) [][]cell {
	height, width := FrameHeight(size), FrameWidth(size)
	frame := make([][]cell, height)
	for r := range frame {
		frame[r] = make([]cell, width)
		for c := range frame[r] {
			frame[r][c] = cell{ch: ' ', style: stylePlain}
		}
	}

	topBorder, plotTop := 1, 3
	bottomBorder := height - 2
	rightBorder := width - 1
	for c := 1; c < rightBorder; c++ {
		frame[topBorder][c] = cell{ch: '─', style: styleAxis}
		frame[bottomBorder][c] = cell{ch: '─', style: styleAxis}
	}
	for r := topBorder + 1; r < bottomBorder; r++ {
		frame[r][0] = cell{ch: '│', style: styleAxis}
		frame[r][rightBorder] = cell{ch: '│', style: styleAxis}
	}
	frame[topBorder][0] = cell{ch: '┌', style: styleAxis}
	frame[topBorder][rightBorder] = cell{ch: '┐', style: styleAxis}
	frame[bottomBorder][0] = cell{ch: '└', style: styleAxis}
	frame[bottomBorder][rightBorder] = cell{ch: '┘', style: styleAxis}

	for r := range plotGrid {
		copy(frame[plotTop+r][2:2+size.Width], plotGrid[r])
	}

	_, centerCol := plot(51, 51, size)
	axisCol := 2 + centerCol
	writeCentered(frame, 0, axisCol, "Importance", styleAxis)
	writeCentered(frame, height-1, width/2, "Urgency", styleAxis)
	scheduleLabel := cornerLabel(domain.QuadrantSchedule, opts)
	doLabel := cornerLabel(domain.QuadrantDo, opts)
	dropLabel := cornerLabel(domain.QuadrantDrop, opts)
	delegateLabel := cornerLabel(domain.QuadrantDelegate, opts)
	write(frame, 0, 0, scheduleLabel, styleSchedule, "")
	write(frame, 0, width-len([]rune(doLabel)), doLabel, styleDo, "")
	write(frame, height-1, 0, dropLabel, styleDrop, "")
	write(frame, height-1, width-len([]rune(delegateLabel)), delegateLabel, styleDelegate, "")

	return frame
}

func writeCentered(canvas [][]cell, row, center int, text string, style int) {
	write(canvas, row, center-len([]rune(text))/2, text, style, "")
}

func cornerLabel(q domain.Quadrant, opts RenderOptions) string {
	if opts.FlaggedCorners {
		return "█ " + q.Label()
	}
	return q.Label()
}

// plot maps a 1–100 (urgency, importance) coordinate to a (row, col) cell on a
// clamped canvas, with importance running bottom-to-top.
func plot(urgency, importance int, size Size) (int, int) {
	x := int(math.Round(float64(urgency-1) / 99.0 * float64(size.Width-1)))
	y := size.Height - 1 - int(math.Round(float64(importance-1)/99.0*float64(size.Height-1)))
	if x < 0 {
		x = 0
	}
	if x >= size.Width {
		x = size.Width - 1
	}
	if y < 0 {
		y = 0
	}
	if y >= size.Height {
		y = size.Height - 1
	}
	return y, x
}

func write(canvas [][]cell, row, col int, text string, style int, color string) {
	if row < 0 || row >= len(canvas) || len(canvas[row]) == 0 {
		return
	}
	runes := []rune(text)
	if col < 0 {
		col = 0
	}
	if col+len(runes) > len(canvas[row]) {
		col = len(canvas[row]) - len(runes)
	}
	for i, r := range runes {
		canvas[row][col+i] = cell{ch: r, style: style, color: color}
	}
}

func renderRow(row []cell) string {
	var b strings.Builder
	for i := 0; i < len(row); {
		style := row[i].style
		color := row[i].color
		j := i + 1
		for j < len(row) && row[j].style == style && row[j].color == color {
			j++
		}
		var segment strings.Builder
		for _, c := range row[i:j] {
			segment.WriteRune(c.ch)
		}
		b.WriteString(styledColor(style, color, segment.String()))
		i = j
	}
	return b.String()
}

// --- marker grouping --------------------------------------------------------

type marker struct {
	row   int
	col   int
	label string
	style int
	color string
}

type plotted struct {
	point   Point
	indexes []int
	row     int
	center  int
	start   int
	end     int
	label   string
	grouped bool
}

type group struct {
	members     []plotted
	row         int
	end         int
	labelIndex  int
	labelCenter int
	grouped     bool
}

type coordKey struct {
	urgency    int
	importance int
}

type clusterOffset struct {
	row int
	col int
}

// markers plots each point, force-splits exact-coordinate groups when the
// quadrant has room, sorts the resulting markers by position, then merges those
// that touch or overlap on the same row into one grouped marker labelled "(n+)".
func markers(points []Point, size Size) []marker {
	groups := markerGroups(points, size)
	out := make([]marker, 0, len(groups))
	for _, g := range groups {
		label := fmt.Sprintf("(%d)", g.labelIndex)
		if g.grouped || len(g.members) > 1 {
			label = fmt.Sprintf("(%d+)", g.labelIndex)
		}
		out = append(out, marker{
			row:   g.row,
			col:   markerStart(g.labelCenter, label, size),
			label: label,
			style: styleForQuadrant(g.members[0].point.Quadrant),
			color: g.members[0].point.Color,
		})
	}
	return out
}

func markerGroups(points []Point, size Size) []group {
	ps := expandIdenticalCoordinates(points, size)

	sort.SliceStable(ps, func(i, j int) bool {
		if ps[i].row != ps[j].row {
			return ps[i].row < ps[j].row
		}
		if ps[i].start != ps[j].start {
			return ps[i].start < ps[j].start
		}
		return ps[i].point.Index < ps[j].point.Index
	})

	groups := make([]group, 0, len(ps))
	for _, p := range ps {
		if len(groups) == 0 || !overlaps(p, groups[len(groups)-1]) {
			groups = append(groups, group{
				members:     []plotted{p},
				row:         p.row,
				end:         p.end,
				labelIndex:  p.point.Index,
				labelCenter: p.center,
				grouped:     p.grouped,
			})
			continue
		}
		g := &groups[len(groups)-1]
		g.members = append(g.members, p)
		if p.end > g.end {
			g.end = p.end
		}
		if p.point.Index < g.labelIndex {
			g.labelIndex = p.point.Index
			g.labelCenter = p.center
		}
		g.grouped = true
	}
	return groups
}

func expandIdenticalCoordinates(points []Point, size Size) []plotted {
	byCoord := make(map[coordKey][]Point)
	keys := make([]coordKey, 0)
	for _, p := range points {
		key := coordKey{urgency: p.Urgency, importance: p.Importance}
		if _, ok := byCoord[key]; !ok {
			keys = append(keys, key)
		}
		byCoord[key] = append(byCoord[key], p)
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i].importance != keys[j].importance {
			return keys[i].importance > keys[j].importance
		}
		return keys[i].urgency < keys[j].urgency
	})

	out := make([]plotted, 0, len(points))
	for _, key := range keys {
		group := byCoord[key]
		sort.SliceStable(group, func(i, j int) bool {
			return group[i].Index < group[j].Index
		})
		switch {
		case len(group) == 1:
			out = append(out, plottedForPoint(group[0], pointLabel(group[0]), false, size))
		case len(group) >= 6:
			out = append(out, groupedPlotted(group, size))
		default:
			split, ok := splitExactGroup(group, size)
			if !ok {
				out = append(out, groupedPlotted(group, size))
				continue
			}
			out = append(out, split...)
		}
	}
	return out
}

func splitExactGroup(points []Point, size Size) ([]plotted, bool) {
	row, center := plot(points[0].Urgency, points[0].Importance, size)
	offsets := clusterOffsets(maxPointLabelWidth(points))
	out := make([]plotted, 0, len(points))
	offsetIndex := 0
	for _, p := range points {
		label := pointLabel(p)
		placed := false
		for offsetIndex < len(offsets) {
			offset := offsets[offsetIndex]
			offsetIndex++
			candidate, ok := plottedAt(p, label, row+offset.row, center+offset.col, false, size)
			if !ok || !markerWithinQuadrant(candidate, size) || collidesWithAny(candidate, out) {
				continue
			}
			out = append(out, candidate)
			placed = true
			break
		}
		if !placed {
			return nil, false
		}
	}
	return out, true
}

func clusterOffsets(labelWidth int) []clusterOffset {
	horizontalStep := labelWidth + 2
	return []clusterOffset{
		{0, 0},
		{-1, 0},
		{1, 0},
		{0, -horizontalStep},
		{0, horizontalStep},
		{-1, -horizontalStep},
		{-1, horizontalStep},
		{1, -horizontalStep},
		{1, horizontalStep},
		{-2, 0},
		{2, 0},
		{0, -2 * horizontalStep},
		{0, 2 * horizontalStep},
	}
}

func maxPointLabelWidth(points []Point) int {
	width := 0
	for _, p := range points {
		if w := len([]rune(pointLabel(p))); w > width {
			width = w
		}
	}
	return width
}

func plottedForPoint(p Point, label string, grouped bool, size Size) plotted {
	row, center := plot(p.Urgency, p.Importance, size)
	out, _ := plottedAt(p, label, row, center, grouped, size)
	return out
}

func plottedAt(p Point, label string, row, center int, grouped bool, size Size) (plotted, bool) {
	if row < 0 || row >= size.Height || center < 0 || center >= size.Width {
		return plotted{}, false
	}
	start, end := markerSpan(center, label, size)
	return plotted{
		point:   p,
		indexes: []int{p.Index},
		row:     row,
		center:  center,
		start:   start,
		end:     end,
		label:   label,
		grouped: grouped,
	}, true
}

func groupedPlotted(points []Point, size Size) plotted {
	p := points[0]
	out := plottedForPoint(p, fmt.Sprintf("(%d+)", p.Index), true, size)
	out.indexes = make([]int, len(points))
	for i, point := range points {
		out.indexes[i] = point.Index
	}
	return out
}

func pointLabel(p Point) string {
	return fmt.Sprintf("(%d)", p.Index)
}

func markerWithinQuadrant(p plotted, size Size) bool {
	centerRow, centerCol := plot(51, 51, size)
	switch p.point.Quadrant {
	case domain.QuadrantDo:
		return p.row < centerRow && p.start > centerCol
	case domain.QuadrantSchedule:
		return p.row < centerRow && p.end < centerCol
	case domain.QuadrantDelegate:
		return p.row > centerRow && p.start > centerCol
	default:
		return p.row > centerRow && p.end < centerCol
	}
}

func collidesWithAny(p plotted, others []plotted) bool {
	for _, other := range others {
		if p.row == other.row && p.start <= other.end+1 && other.start <= p.end+1 {
			return true
		}
	}
	return false
}

func overlaps(m plotted, g group) bool {
	return m.row == g.row && m.start <= g.end+1
}

func markerSpan(center int, label string, size Size) (int, int) {
	start := markerStart(center, label, size)
	return start, start + len([]rune(label)) - 1
}

func markerStart(center int, label string, size Size) int {
	width := len([]rune(label))
	if width >= size.Width {
		return 0
	}
	start := center - width/2
	if start < 0 {
		return 0
	}
	if start+width > size.Width {
		return size.Width - width
	}
	return start
}
