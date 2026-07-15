package tui

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"wingletterminal/internal/domain"
	"wingletterminal/internal/storage"
)

func lineIndexContaining(t *testing.T, lines []string, needle string) int {
	t.Helper()
	for i, line := range lines {
		if strings.Contains(line, needle) {
			return i
		}
	}
	t.Fatalf("rendered output missing line containing %q\n%s", needle, strings.Join(lines, "\n"))
	return -1
}

func TestReviewTrendsToggleRestoresListsExactly(t *testing.T) {
	clock := domain.NewFakeClock(time.Date(2026, 6, 29, 9, 0, 0, 0, time.UTC))
	state := reviewWithFinishedTasks(t, clock, 24)
	m := sizedClockWH(t, state, clock, 80, 24, func() error { return nil })

	m = key(m, "3")
	m = key(m, "j")
	m = key(m, "j")
	m = special(m, tea.KeyTab)
	wantFocus := m.reviewFocus
	wantOffset := m.reviewPanes[reviewPaneCompleted].YOffset
	listsView := m.View()

	m = key(m, "t")
	if m.reviewMode != reviewModeTrends {
		t.Fatalf("t did not enter Trends: mode = %d", m.reviewMode)
	}
	if !strings.Contains(stripANSI(m.View()), "[Trends]") {
		t.Fatalf("Trends view missing the header suffix\n%s", stripANSI(m.View()))
	}

	m = key(m, "t")
	if m.reviewMode != reviewModeLists {
		t.Fatalf("t did not return to Lists: mode = %d", m.reviewMode)
	}
	if m.reviewFocus != wantFocus {
		t.Errorf("Lists focus after round trip = %d, want %d", m.reviewFocus, wantFocus)
	}
	if got := m.reviewPanes[reviewPaneCompleted].YOffset; got != wantOffset {
		t.Errorf("Completed scroll after round trip = %d, want %d", got, wantOffset)
	}
	if got := m.View(); got != listsView {
		t.Errorf("Lists view changed across a Trends round trip\nbefore:\n%s\nafter:\n%s", listsView, got)
	}
}

func TestReviewTrendsRendersFourFrameGridAt80x24(t *testing.T) {
	clock := domain.NewFakeClock(time.Date(2026, 6, 29, 9, 0, 0, 0, time.UTC))
	state := reviewWithFinishedTasks(t, clock, 1)
	saved := false
	m := sizedClockWH(t, state, clock, 80, 24, func() error { saved = true; return nil })

	m = key(m, "3")
	m = key(m, "t")
	raw := m.View()
	view := stripANSI(raw)

	for _, want := range []string{
		"Daily", "Weekly", "Toggle Menu", "Alternating Display",
		"Stacked Bar", "Progress Bars", "Rolling Log",
		"00:00", "24:00", "Mon", "Sun",
	} {
		if !strings.Contains(view, want) {
			t.Errorf("Trends dashboard missing %q\n%s", want, view)
		}
	}
	retiredAuxLabel := "Spark" + "line"
	if strings.Contains(view, retiredAuxLabel) {
		t.Errorf("Trends dashboard should not render retired aux label\n%s", view)
	}
	if line := renderedLineContaining(t, raw, "Stacked Bar"); !strings.Contains(line, "48;5;10") {
		t.Errorf("Stacked Bar row should be highlighted at static index 0\n%q", line)
	}

	lines := strings.Split(view, "\n")
	dailyLine := lineIndexContaining(t, lines, "│Daily")
	weeklyLine := lineIndexContaining(t, lines, "│Weekly")
	toggleLine := lineIndexContaining(t, lines, "│Toggle Menu")
	auxLine := lineIndexContaining(t, lines, "│Alternating Display")
	if dailyLine != toggleLine {
		t.Fatalf("top frames should share title row: Daily=%d Toggle=%d\n%s", dailyLine, toggleLine, view)
	}
	if weeklyLine != auxLine {
		t.Fatalf("bottom frames should share title row: Weekly=%d Aux=%d\n%s", weeklyLine, auxLine, view)
	}
	width := m.innerBodyWidth()
	header := m.renderReviewHeader(width)
	headerHeight := strings.Count(lipgloss.NewStyle().Width(width).Render(header), "\n") + 1
	bodyHeight := m.innerBodyHeight() - headerHeight - 1
	if bodyHeight < 1 {
		bodyHeight = 1
	}
	grid := reviewTrendsGridFor(width, bodyHeight)
	if got := weeklyLine - dailyLine; got != grid.topH {
		t.Fatalf("bottom row starts %d rows after top row, want shared topH %d\n%s", got, grid.topH, view)
	}
	if got := strings.Index(lines[dailyLine], "Toggle Menu"); got < grid.leftW {
		t.Fatalf("right column starts before left frame width %d: col=%d\n%s", grid.leftW, got, lines[dailyLine])
	}

	for _, absent := range []string{"Completed", "Daily Quota", "Wagers settled"} {
		if strings.Contains(view, absent) {
			t.Errorf("Trends body still renders Lists pane %q\n%s", absent, view)
		}
	}
	if saved {
		t.Error("the read-only Trends dashboard ran the save seam")
	}
}

func TestReviewTrendsBandFramesSplitLineAndBarSideBySide(t *testing.T) {
	clock := domain.NewFakeClock(time.Date(2026, 7, 6, 12, 0, 0, 0, time.UTC))
	state := stateWithGoals(t, "Get fit")
	m := sizedClockWH(t, state, clock, 100, 30, func() error { return nil })

	dayStart := time.Date(2026, 7, 6, 0, 0, 0, 0, time.UTC)
	daily := domain.EarnedIntraday{
		HasData:  true,
		DayStart: dayStart,
		Now:      dayStart.Add(18 * time.Hour),
		Anchors: []domain.EarnedAnchor{
			{At: dayStart, Cumulative: 0},
			{At: dayStart.Add(6 * time.Hour), Cumulative: 10},
			{At: dayStart.Add(12 * time.Hour), Cumulative: 20},
			{At: dayStart.Add(18 * time.Hour), Cumulative: 20},
		},
	}
	for _, slot := range []int{0, 8, 16, 24, 32, 40} {
		daily.SlotCounts[slot] = 1
	}
	assertReviewTrendsBandSplit(t, m.renderReviewTrendsDailyBox(daily, 80, 12), 80, 12, "Daily", []string{"00:00", "24:00"}, []string{"00", "04", "08", "12", "16", "20"})

	weekly := domain.EarnedWeekStamps{
		HasData:    true,
		WeekStart:  dayStart,
		Now:        dayStart.AddDate(0, 0, 6),
		Cumulative: true,
		Anchors: []domain.EarnedAnchor{
			{At: dayStart, Cumulative: 0},
			{At: dayStart.AddDate(0, 0, 3), Cumulative: 12},
			{At: dayStart.AddDate(0, 0, 6), Cumulative: 20},
		},
	}
	for i := range weekly.DayCounts {
		weekly.DayCounts[i] = 1
	}
	assertReviewTrendsBandSplit(t, m.renderReviewTrendsWeeklyBox(weekly, 80, 12), 80, 12, "Weekly", []string{"Mon", "Sun"}, []string{"M", "T", "W", "F", "S"})

	narrow := stripANSI(m.renderReviewTrendsDailyBox(daily, 20, 8))
	if !strings.Contains(narrow, "│") {
		t.Fatalf("narrow band should keep the internal split without panicking\n%s", narrow)
	}
}

func assertReviewTrendsBandSplit(t *testing.T, raw string, width, height int, title string, leftNeedles, rightNeedles []string) {
	t.Helper()
	view := stripANSI(raw)
	lines := strings.Split(view, "\n")
	titleLine := lineIndexContaining(t, lines, "│"+title)
	contentW, bodyH := reviewTrendsFrameContentSize(width, height)
	split := reviewTrendsBandSplitFor(contentW)
	dividerCol := 1 + split.lineW

	var bodyLine string
	for _, line := range lines[titleLine+1 : titleLine+1+bodyH] {
		if containsAll(line, leftNeedles) && containsAll(line, rightNeedles) {
			bodyLine = line
			break
		}
	}
	if bodyLine == "" {
		t.Fatalf("%s band missing a shared line/bar row with left %v and right %v\n%s", title, leftNeedles, rightNeedles, view)
	}

	runes := []rune(bodyLine)
	if dividerCol >= len(runes) || runes[dividerCol] != '│' {
		t.Fatalf("%s divider col = %d in %q, want faint internal divider at col %d", title, dividerCol, bodyLine, dividerCol)
	}
	rightEdge := 1 + contentW
	if rightEdge > len(runes) {
		rightEdge = len(runes)
	}
	left := string(runes[1:dividerCol])
	right := string(runes[dividerCol+1 : rightEdge])
	if !containsAll(left, leftNeedles) {
		t.Fatalf("%s left panel missing %v\nleft=%q\nfull=%q", title, leftNeedles, left, bodyLine)
	}
	if !containsAll(right, rightNeedles) {
		t.Fatalf("%s right panel missing %v\nright=%q\nfull=%q", title, rightNeedles, right, bodyLine)
	}
}

func containsAll(s string, needles []string) bool {
	for _, needle := range needles {
		if !strings.Contains(s, needle) {
			return false
		}
	}
	return true
}

func TestReviewTrendsAuxMenuCyclesAndPreviewsLive(t *testing.T) {
	clock := domain.NewFakeClock(time.Date(2026, 6, 29, 9, 0, 0, 0, time.UTC))
	state := reviewWithFinishedTasks(t, clock, 24)
	saved := false
	m := sizedClockWH(t, state, clock, 80, 24, func() error { saved = true; return nil })

	m = key(m, "3")
	m = key(m, "t")
	if m.reviewTrendsAuxIdx != 0 {
		t.Fatalf("entering Trends aux index = %d, want 0", m.reviewTrendsAuxIdx)
	}
	firstAux := stripANSI(m.renderReviewTrendsAuxBox(clock.Now(), 30, 10))
	if line := renderedLineContaining(t, m.View(), "Stacked Bar"); !strings.Contains(line, "48;5;10") {
		t.Fatalf("Stacked Bar should be highlighted on Trends entry\n%q", line)
	}

	m = special(m, tea.KeyDown)
	if m.reviewTrendsAuxIdx != 1 {
		t.Fatalf("down aux index = %d, want 1", m.reviewTrendsAuxIdx)
	}
	if aux := stripANSI(m.renderReviewTrendsAuxBox(clock.Now(), 30, 10)); aux == firstAux {
		t.Fatalf("Alternating Display did not update after selecting Progress Bars\n%s", aux)
	}
	if line := renderedLineContaining(t, m.View(), "Progress Bars"); !strings.Contains(line, "48;5;10") {
		t.Fatalf("Progress Bars should be highlighted after down\n%q", line)
	}

	m = special(m, tea.KeyDown)
	if m.reviewTrendsAuxIdx != 2 {
		t.Fatalf("after two downs aux index = %d, want 2", m.reviewTrendsAuxIdx)
	}
	if line := renderedLineContaining(t, m.View(), "Rolling Log"); !strings.Contains(line, "48;5;10") {
		t.Fatalf("Rolling Log should be highlighted at the bottom edge\n%q", line)
	}

	m = special(m, tea.KeyDown)
	if m.reviewTrendsAuxIdx != 0 {
		t.Fatalf("down should wrap to Stacked Bar, got %d", m.reviewTrendsAuxIdx)
	}
	m = special(m, tea.KeyUp)
	if m.reviewTrendsAuxIdx != 2 {
		t.Fatalf("up should wrap to Rolling Log, got %d", m.reviewTrendsAuxIdx)
	}

	m = key(m, "t")
	m = key(m, "t")
	if m.reviewTrendsAuxIdx != 0 {
		t.Fatalf("re-entering Trends aux index = %d, want reset to 0", m.reviewTrendsAuxIdx)
	}
	if saved {
		t.Fatal("cycling the Trends aux menu or entering Trends should not save")
	}
}

func TestReviewListsHeaderTeaseFitsDynamically(t *testing.T) {
	clock := domain.NewFakeClock(time.Date(2026, 6, 29, 9, 0, 0, 0, time.UTC))

	wide := sizedClockWH(t, stateWithGoals(t, "Get fit"), clock, 80, 40, func() error { return nil })
	wide = key(wide, "3")
	if view := stripANSI(wide.View()); !strings.Contains(view, "· t for trends") {
		t.Errorf("wide Lists header missing the t tease\n%s", view)
	}

	trends := key(wide, "t")
	if view := stripANSI(trends.View()); strings.Contains(view, "t for trends") {
		t.Errorf("Trends header should drop the Lists tease\n%s", view)
	}

	narrow := sizedClockWH(t, stateWithGoals(t, "Get fit"), clock, 70, 40, func() error { return nil })
	narrow = key(narrow, "3")
	if view := stripANSI(narrow.View()); strings.Contains(view, "t for trends") {
		t.Errorf("narrow Lists header should drop the tease when it cannot fit\n%s", view)
	}
}

func TestReviewHintAdvertisesNewTrendsVocabulary(t *testing.T) {
	clock := domain.NewFakeClock(time.Date(2026, 6, 29, 9, 0, 0, 0, time.UTC))
	m := sizedClockWH(t, stateWithGoals(t, "Get fit"), clock, 80, 40, func() error { return nil })
	m = key(m, "3")

	if hint := stripANSI(m.renderHint(120)); !strings.Contains(hint, "t: trends") {
		t.Errorf("Lists footer missing t: trends — %s", hint)
	}
	m = key(m, "t")
	hint := stripANSI(m.renderHint(120))
	for _, want := range []string{"t: lists", "↑/↓: metric", "s: settings", "1/2/3: tab"} {
		if !strings.Contains(hint, want) {
			t.Errorf("Trends footer missing %q — %s", want, hint)
		}
	}
}

func TestReviewSwitchTabResetsTrendsToLists(t *testing.T) {
	clock := domain.NewFakeClock(time.Date(2026, 6, 29, 9, 0, 0, 0, time.UTC))
	m := sizedClockWH(t, stateWithGoals(t, "Get fit"), clock, 80, 40, func() error { return nil })

	m = key(m, "3")
	m = key(m, "t")
	m = key(m, "1")
	m = key(m, "3")
	if m.reviewMode != reviewModeLists {
		t.Fatalf("Review re-entry mode = %d, want Lists", m.reviewMode)
	}
}

func TestReviewTrendsRemovedKeysAreInertButTabsStillWork(t *testing.T) {
	clock := domain.NewFakeClock(time.Date(2026, 6, 29, 9, 0, 0, 0, time.UTC))
	state := reviewWithFinishedTasks(t, clock, 24)
	m := sizedClockWH(t, state, clock, 80, 24, func() error { return nil })

	m = key(m, "3")
	m = key(m, "t")
	view := m.View()
	for _, k := range []string{"d", "w", "c", "[", "]", "h", "l", "j", "k"} {
		m = key(m, k)
	}
	m = special(m, tea.KeyLeft)
	m = special(m, tea.KeyRight)
	if got := m.View(); got != view {
		t.Fatalf("removed Trends keys changed the dashboard\nbefore:\n%s\nafter:\n%s", view, got)
	}

	if got := key(m, "2").active; got != tabMatrix {
		t.Fatalf("2 from Trends should switch to Matrix, got %v", got)
	}
	if got := special(m, tea.KeyTab).active; got != tabGoals {
		t.Fatalf("Tab from Trends should switch top-level tab, got %v", got)
	}
}

func TestReviewTrendsSettingsPanelRoutesFlipsAndPersists(t *testing.T) {
	clock := domain.NewFakeClock(time.Date(2026, 6, 30, 12, 0, 0, 0, time.UTC))
	state := stateWithGoals(t, "Get fit")
	clock.Set(time.Date(2026, 6, 29, 10, 0, 0, 0, time.UTC))
	id := addTask(t, state, "Yesterday", domain.TaskDrivers{Importance: 3, Complexity: 3}, clock)
	if err := state.StartTask(id, clock); err != nil {
		t.Fatal(err)
	}
	if err := state.FinishTask(id, clock); err != nil {
		t.Fatal(err)
	}
	clock.Set(time.Date(2026, 6, 30, 12, 0, 0, 0, time.UTC))

	store := storage.NewStore(filepath.Join(t.TempDir(), storage.DataFileName))
	saves := 0
	m := sizedClockWH(t, state, clock, 100, 30, func() error {
		saves++
		return store.Save(state)
	})

	m = key(m, "3")
	m = key(m, "t")
	m = special(m, tea.KeyDown)
	if m.reviewTrendsAuxIdx != 1 {
		t.Fatalf("setup aux index = %d, want 1", m.reviewTrendsAuxIdx)
	}

	m = key(m, "s")
	if !m.reviewTrendsSettingsOpen {
		t.Fatal("s did not open Trends settings")
	}
	if view := stripANSI(m.View()); !strings.Contains(view, "Settings") ||
		!strings.Contains(view, "Momentum noise: on") ||
		!strings.Contains(view, "Prediction: off") ||
		!strings.Contains(view, "Weekly shape: cumulative") {
		t.Fatalf("settings panel missing expected rows\n%s", view)
	}
	m = key(m, "s")
	if m.reviewTrendsSettingsOpen {
		t.Fatal("s did not close Trends settings")
	}
	m = key(m, "s")

	m = special(m, tea.KeyDown)
	if m.reviewTrendsSettingsRow != int(reviewTrendsSettingPrediction) {
		t.Fatalf("settings down row = %d, want Prediction", m.reviewTrendsSettingsRow)
	}
	if m.reviewTrendsAuxIdx != 1 {
		t.Fatalf("settings down leaked into aux index = %d, want 1", m.reviewTrendsAuxIdx)
	}

	m = special(m, tea.KeyEnter)
	if !state.TrendsConfig.Prediction || saves != 1 {
		t.Fatalf("Prediction flip failed: cfg=%+v saves=%d", state.TrendsConfig, saves)
	}
	got, err := store.Load()
	if err != nil {
		t.Fatal(err)
	}
	if !got.TrendsConfig.Prediction {
		t.Fatalf("persisted TrendsConfig did not keep Prediction=true: %+v", got.TrendsConfig)
	}
	if view := stripANSI(m.View()); !strings.Contains(view, "prediction") {
		t.Fatalf("Prediction flip did not repaint the chart with overlay\n%s", view)
	}

	m = special(m, tea.KeyDown)
	m = key(m, " ")
	if state.TrendsConfig.WeeklyCumulative || saves != 2 {
		t.Fatalf("Weekly shape flip failed: cfg=%+v saves=%d", state.TrendsConfig, saves)
	}
	got, err = store.Load()
	if err != nil {
		t.Fatal(err)
	}
	if got.TrendsConfig.WeeklyCumulative {
		t.Fatalf("persisted TrendsConfig did not keep WeeklyCumulative=false: %+v", got.TrendsConfig)
	}
	if weekly := state.EarnedWeekStamps(clock.Now(), state.TrendsConfig.WeeklyCumulative); weekly.Cumulative {
		t.Fatalf("Weekly read did not receive sawtooth setting: %+v", weekly)
	}
	if view := stripANSI(m.View()); strings.Contains(view, "prediction") ||
		!strings.Contains(view, "Weekly shape: sawtooth") {
		t.Fatalf("Weekly shape flip did not repaint as sawtooth\n%s", view)
	}

	m = special(m, tea.KeyUp)
	m = special(m, tea.KeyUp)
	m = special(m, tea.KeyEnter)
	if state.TrendsConfig.MomentumNoise || saves != 3 {
		t.Fatalf("Momentum flip failed: cfg=%+v saves=%d", state.TrendsConfig, saves)
	}
	got, err = store.Load()
	if err != nil {
		t.Fatal(err)
	}
	if got.TrendsConfig.MomentumNoise {
		t.Fatalf("persisted TrendsConfig did not keep MomentumNoise=false: %+v", got.TrendsConfig)
	}

	m = special(m, tea.KeyEsc)
	if m.reviewTrendsSettingsOpen {
		t.Fatal("Esc did not close Trends settings")
	}
	m = special(m, tea.KeyUp)
	if m.reviewTrendsAuxIdx != 0 {
		t.Fatalf("after settings close, up should drive aux menu: got %d", m.reviewTrendsAuxIdx)
	}
}

func TestReviewTrendsMomentumSettingRepaintsDailyChart(t *testing.T) {
	clock := domain.NewFakeClock(time.Date(2026, 6, 30, 8, 0, 0, 0, time.UTC))
	state := stateWithGoals(t, "Get fit")
	m := sizedClockWH(t, state, clock, 100, 30, func() error { return nil })
	m = key(m, "3")
	m = key(m, "t")

	start := time.Date(2026, 6, 30, 0, 0, 0, 0, time.UTC)
	read := domain.EarnedIntraday{
		HasData:    true,
		DayStart:   start,
		Now:        start.Add(18 * time.Hour),
		Volatility: 10,
		Anchors: []domain.EarnedAnchor{
			{At: start, Cumulative: 0},
			{At: start.Add(6 * time.Hour), Cumulative: 1},
			{At: start.Add(12 * time.Hour), Cumulative: 2},
			{At: start.Add(18 * time.Hour), Cumulative: 2},
		},
	}
	before := m.renderReviewTrendsDailyBox(read, 60, 12)
	m = key(m, "s")
	m = special(m, tea.KeyEnter)
	after := m.renderReviewTrendsDailyBox(read, 60, 12)
	if before == after {
		t.Fatalf("Momentum noise flip did not change the Daily chart\n%s", stripANSI(after))
	}
}

func TestReviewTrendsEmptyState(t *testing.T) {
	clock := domain.NewFakeClock(time.Date(2026, 6, 29, 9, 0, 0, 0, time.UTC))
	m := sizedClockWH(t, stateWithGoals(t, "Get fit"), clock, 80, 24, func() error { return nil })
	m = key(m, "3")
	m = key(m, "t")

	view := stripANSI(m.View())
	if !strings.Contains(view, reviewTrendsEmptyMessage) {
		t.Fatalf("empty Trends missing the locked message\n%s", view)
	}
	for _, absent := range []string{"Daily", "00:00", "24:00"} {
		if strings.Contains(view, absent) {
			t.Fatalf("empty Trends should not render chart frame %q\n%s", absent, view)
		}
	}
}

func TestReviewTrendsWeeklyShapeConfigFeedsWeeklyChart(t *testing.T) {
	clock := domain.NewFakeClock(time.Date(2026, 6, 30, 12, 0, 0, 0, time.UTC))
	state := stateWithGoals(t, "Get fit")
	clock.Set(time.Date(2026, 6, 29, 10, 0, 0, 0, time.UTC))
	id := addTask(t, state, "Yesterday", domain.TaskDrivers{Importance: 3, Complexity: 3}, clock)
	if err := state.StartTask(id, clock); err != nil {
		t.Fatal(err)
	}
	if err := state.FinishTask(id, clock); err != nil {
		t.Fatal(err)
	}
	clock.Set(time.Date(2026, 6, 30, 12, 0, 0, 0, time.UTC))
	state.TrendsConfig.Prediction = true
	m := sizedClockWH(t, state, clock, 100, 30, func() error { return nil })

	m = key(m, "3")
	m = key(m, "t")
	if view := stripANSI(m.View()); !strings.Contains(view, "prediction") {
		t.Fatalf("cumulative weekly chart should allow the prediction overlay\n%s", view)
	}

	state.TrendsConfig.WeeklyCumulative = false
	if view := stripANSI(m.View()); strings.Contains(view, "prediction") {
		t.Fatalf("sawtooth weekly chart should suppress the prediction overlay\n%s", view)
	}
}

func TestReviewTrendsResponsiveR1Thresholds(t *testing.T) {
	if !reviewTrendsDropRightColumn(53, 20) {
		t.Fatalf("bodyW below %d should drop the right column", reviewTrendsDropRightColumnMinWidth)
	}
	if !reviewTrendsDropRightColumn(80, 13) {
		t.Fatalf("bodyH below %d should drop the right column", reviewTrendsDropRightColumnMinHeight)
	}
	if !reviewTrendsDailyOnly(9) {
		t.Fatalf("bodyH below %d should render the daily chart only", reviewTrendsDailyOnlyMinHeight)
	}
	if reviewTrendsDropRightColumn(54, 14) {
		t.Fatal("bodyW/bodyH at the R1 threshold should keep the full grid")
	}

	grid := reviewTrendsGridFor(54, 14)
	if got := grid.leftW + grid.gap + grid.rightW; got != 54 {
		t.Fatalf("full grid widths should fill body: got %d", got)
	}
	if got := grid.topH + grid.bottomH; got != 14 {
		t.Fatalf("full grid heights should fill body: got %d", got)
	}
}

func TestReviewTrendsAuxWidgetsShowOwnEmptyFallbacks(t *testing.T) {
	clock := domain.NewFakeClock(time.Date(2026, 7, 5, 12, 0, 0, 0, time.UTC))
	m := model{
		state: stateWithGoals(t, "Get fit"),
		clock: clock,
	}

	tests := []struct {
		name     string
		auxIdx   int
		fallback string
	}{
		{"stacked bar", 0, reviewTrendsStackedBarEmptyFallback},
		{"gauges", 1, reviewTrendsGoalGaugesEmptyFallback},
		{"rolling log", 2, reviewTrendsRollingLogEmptyFallback},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m.reviewTrendsAuxIdx = tt.auxIdx
			got := stripANSI(m.renderReviewTrendsAuxBox(clock.Now(), 44, 8))
			if !strings.Contains(got, tt.fallback) {
				t.Fatalf("missing fallback %q in:\n%s", tt.fallback, got)
			}
		})
	}
}
