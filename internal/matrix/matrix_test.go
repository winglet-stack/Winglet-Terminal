package matrix

import (
	"regexp"
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"

	"wingletterminal/internal/domain"
)

var testANSIEscape = regexp.MustCompile(`\x1b\[[0-9;]*m`)

func plain(s string) string {
	return testANSIEscape.ReplaceAllString(s, "")
}

func TestCoordinateProjection(t *testing.T) {
	for _, c := range []struct {
		score float64
		want  int
	}{
		{0.0, 1},   // below range clamps to 1
		{1.0, 1},   // axis minimum
		{3.0, 51},  // midpoint
		{5.0, 100}, // axis maximum
		{6.0, 100}, // above range clamps to 100
	} {
		if got := Coordinate(c.score); got != c.want {
			t.Errorf("Coordinate(%v) = %d, want %d", c.score, got, c.want)
		}
	}
}

func TestSizeForClampsToRange(t *testing.T) {
	for _, c := range []struct {
		w, h         int
		wantW, wantH int
	}{
		{0, 0, DefaultWidth, DefaultHeight},       // non-positive -> default
		{1000, 1000, DefaultWidth, DefaultHeight}, // over -> default
		{1, 1, MinWidth, MinHeight},               // under -> minimum
		{50, 15, 50, 15},                          // in range -> unchanged
	} {
		got := SizeFor(c.w, c.h)
		if got.Width != c.wantW || got.Height != c.wantH {
			t.Errorf("SizeFor(%d,%d) = %+v, want {%d %d}", c.w, c.h, got, c.wantW, c.wantH)
		}
	}
}

func TestRenderFrameDimensions(t *testing.T) {
	size := Size{Width: DefaultWidth, Height: DefaultHeight}
	if got := FrameWidth(size); got != DefaultWidth+4 {
		t.Fatalf("FrameWidth(default) = %d, want %d", got, DefaultWidth+4)
	}
	if got := FrameHeight(size); got != DefaultHeight+6 {
		t.Fatalf("FrameHeight(default) = %d, want %d", got, DefaultHeight+6)
	}

	grid := Render(nil, Size{Width: DefaultWidth, Height: DefaultHeight})
	rows := strings.Split(grid, "\n")
	if len(rows) != FrameHeight(size) {
		t.Fatalf("frame height = %d, want %d", len(rows), FrameHeight(size))
	}
	for i, line := range rows {
		if got := lipgloss.Width(line); got != FrameWidth(size) {
			t.Fatalf("frame row %d width = %d, want %d", i, got, FrameWidth(size))
		}
	}
}

func TestRenderFrameLabelsAndBorder(t *testing.T) {
	size := Size{Width: DefaultWidth, Height: DefaultHeight}
	grid := plain(Render(nil, size))
	rows := strings.Split(grid, "\n")

	for _, want := range []string{"Schedule", "Do", "Drop", "Delegate", "Importance", "Urgency"} {
		if !strings.Contains(grid, want) {
			t.Fatalf("framed graph missing %q\n%s", want, grid)
		}
	}
	for _, removed := range []string{"Importance ^", "Urgency ->"} {
		if strings.Contains(grid, removed) {
			t.Fatalf("framed graph should not render old arrow label %q\n%s", removed, grid)
		}
	}

	if !strings.HasPrefix(rows[1], "┌") || !strings.HasSuffix(rows[1], "┐") {
		t.Fatalf("top border missing corners: %q", rows[1])
	}
	if !strings.HasPrefix(rows[len(rows)-2], "└") || !strings.HasSuffix(rows[len(rows)-2], "┘") {
		t.Fatalf("bottom border missing corners: %q", rows[len(rows)-2])
	}
	padding := []rune(rows[2])
	if padding[0] != '│' || padding[1] != ' ' || padding[len(padding)-1] != '│' {
		t.Fatalf("top padding row should keep one blank cell inside border: %q", rows[2])
	}

	plotRows := strings.Join(rows[3:3+DefaultHeight], "\n")
	for _, removed := range []string{"Schedule", "Do", "Drop", "Delegate", "Importance", "Urgency"} {
		if strings.Contains(plotRows, removed) {
			t.Fatalf("plot grid should not contain external label %q\n%s", removed, plotRows)
		}
	}
}

func TestRenderCoordinateProjectionUnchangedInsideFrame(t *testing.T) {
	size := Size{Width: DefaultWidth, Height: DefaultHeight}
	point := Point{Index: 1, Quadrant: domain.QuadrantDo, Urgency: 100, Importance: 100}
	grid := plain(Render([]Point{point}, size))
	rows := strings.Split(grid, "\n")

	row, center := plot(point.Urgency, point.Importance, SizeFor(size.Width, size.Height))
	wantRow := 3 + row
	wantCol := 2 + markerStart(center, "(1)", SizeFor(size.Width, size.Height))
	gotIndex := strings.Index(rows[wantRow], "(1)")
	if gotIndex < 0 {
		t.Fatalf("marker missing from projected frame row\n%s", grid)
	}
	if got := lipgloss.Width(rows[wantRow][:gotIndex]); got != wantCol {
		t.Fatalf("marker frame position = row %d col %d, want row %d col %d\n%s", wantRow, got, wantRow, wantCol, grid)
	}
}

func TestRenderSplitsTwoIdenticalCoordinateMarkers(t *testing.T) {
	points := []Point{
		{Index: 1, Quadrant: domain.QuadrantDo, Urgency: 80, Importance: 80},
		{Index: 2, Quadrant: domain.QuadrantDo, Urgency: 80, Importance: 80},
	}
	size := SizeFor(DefaultWidth, DefaultHeight)
	got := markers(points, size)
	if len(got) != 2 {
		t.Fatalf("identical points rendered %d markers, want 2: %+v", len(got), got)
	}
	labels := map[string]bool{}
	for _, mk := range got {
		labels[mk.label] = true
	}
	for _, want := range []string{"(1)", "(2)"} {
		if !labels[want] {
			t.Fatalf("split marker missing %q: %+v", want, got)
		}
	}
	centerRow, centerCol := plot(51, 51, size)
	for _, mk := range got {
		if mk.row >= centerRow || mk.col <= centerCol {
			t.Fatalf("split marker crossed Do quadrant boundary: %+v center=(%d,%d)", mk, centerRow, centerCol)
		}
	}
	grid := Render(points, size)
	if strings.Contains(grid, "(1+)") || !strings.Contains(grid, "(1)") || !strings.Contains(grid, "(2)") {
		t.Fatalf("identical points did not render individual markers\n%s", grid)
	}
}

func TestRenderGroupsSixIdenticalCoordinateMarkers(t *testing.T) {
	points := []Point{
		{Index: 1, Quadrant: domain.QuadrantDo, Urgency: 80, Importance: 80},
		{Index: 2, Quadrant: domain.QuadrantDo, Urgency: 80, Importance: 80},
		{Index: 3, Quadrant: domain.QuadrantDo, Urgency: 80, Importance: 80},
		{Index: 4, Quadrant: domain.QuadrantDo, Urgency: 80, Importance: 80},
		{Index: 5, Quadrant: domain.QuadrantDo, Urgency: 80, Importance: 80},
		{Index: 6, Quadrant: domain.QuadrantDo, Urgency: 80, Importance: 80},
	}
	got := markers(points, SizeFor(DefaultWidth, DefaultHeight))
	if len(got) != 1 || got[0].label != "(1+)" {
		t.Fatalf("six identical points = %+v, want one (1+) marker", got)
	}
}

func TestRenderBoundaryBlockedIdenticalCoordinatesFallBackToGroup(t *testing.T) {
	points := []Point{
		{Index: 1, Quadrant: domain.QuadrantDo, Urgency: 51, Importance: 51},
		{Index: 2, Quadrant: domain.QuadrantDo, Urgency: 51, Importance: 51},
	}
	got := markers(points, SizeFor(DefaultWidth, DefaultHeight))
	if len(got) != 1 || got[0].label != "(1+)" {
		t.Fatalf("boundary-blocked split = %+v, want one (1+) marker", got)
	}
}

func TestRenderStillGroupsNearOverlappingDifferentCoordinates(t *testing.T) {
	points := []Point{
		{Index: 1, Quadrant: domain.QuadrantDo, Urgency: 60, Importance: 60},
		{Index: 2, Quadrant: domain.QuadrantDo, Urgency: 62, Importance: 60},
	}
	got := markers(points, SizeFor(DefaultWidth, DefaultHeight))
	if len(got) != 1 || got[0].label != "(1+)" {
		t.Fatalf("near-overlapping different points = %+v, want one (1+) marker", got)
	}
}
