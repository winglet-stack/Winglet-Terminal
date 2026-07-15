package tui

import (
	"fmt"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"wingletterminal/internal/domain"
	"wingletterminal/internal/render"
)

// boardClock is a fixed instant the board tests anchor deadlines against.
func boardClock() domain.Clock {
	return domain.NewFakeClock(time.Date(2026, 7, 2, 9, 0, 0, 0, time.UTC))
}

// setTaskLifecycle forces a Task into a lifecycle/marker combination so a fixture
// can populate every board column without driving the full transition UI.
func setTaskLifecycle(t *testing.T, state *domain.State, id int, st domain.Lifecycle, inReview bool) {
	t.Helper()
	for i := range state.Tasks {
		if state.Tasks[i].ID == id {
			state.Tasks[i].State = st
			state.Tasks[i].InReview = inReview
			return
		}
	}
	t.Fatalf("task #%d not found", id)
}

func setTaskFinishedAt(t *testing.T, state *domain.State, id int, at time.Time) {
	t.Helper()
	for i := range state.Tasks {
		if state.Tasks[i].ID == id {
			state.Tasks[i].State = domain.LifecycleDone
			state.Tasks[i].FinishedAt = &at
			return
		}
	}
	t.Fatalf("task #%d not found", id)
}

// TestBoardTabPlacementAndCycling checks the Board sits between Create and
// Analytics and that the numeric keys and the Tab/Shift+Tab + h/l cycle reach all
// four workspace tabs, backward wrap included.
func TestBoardTabPlacementAndCycling(t *testing.T) {
	withANSI256(t)
	clock := boardClock()
	state := stateWithGoals(t, "Get fit")
	m := sizedClockWH(t, state, clock, 80, 24, func() error { return nil })
	m = special(m, tea.KeyEnter) // drill into the Goal (Overview)

	plain := stripANSI(m.View())
	create := strings.Index(plain, "Create")
	board := strings.Index(plain, "Board")
	analytics := strings.Index(plain, "Analytics")
	if create < 0 || board < 0 || analytics < 0 {
		t.Fatalf("workspace tab bar missing a tab: %q", plain)
	}
	if !(create < board && board < analytics) {
		t.Fatalf("Board is not between Create and Analytics: create=%d board=%d analytics=%d", create, board, analytics)
	}

	// Numeric quick-jump reaches each tab from a non-Create tab (the Create flow
	// owns its own keyboard, so digits typed on Create are field input, not jumps).
	m = key(m, "3")
	if m.wsTab != wsBoard {
		t.Fatalf("key 3 -> wsTab %d, want Board", m.wsTab)
	}
	m = key(m, "1")
	if m.wsTab != wsOverview {
		t.Fatalf("key 1 -> wsTab %d, want Overview", m.wsTab)
	}
	m = key(m, "4")
	if m.wsTab != wsAnalytics {
		t.Fatalf("key 4 -> wsTab %d, want Analytics", m.wsTab)
	}
	m = key(m, "2")
	if m.wsTab != wsCreate {
		t.Fatalf("key 2 -> wsTab %d, want Create", m.wsTab)
	}

	// Tab cycles forward across all four tabs and wraps (works even from Create,
	// which owns the keyboard). Reach Overview via Shift+Tab (Create -> Overview)
	// since a digit typed on Create is field input, not a jump.
	m = special(m, tea.KeyShiftTab)
	if m.wsTab != wsOverview {
		t.Fatalf("Shift+Tab from Create -> %d, want Overview", m.wsTab)
	}
	for _, want := range []workspaceTab{wsCreate, wsBoard, wsAnalytics, wsOverview} {
		m = special(m, tea.KeyTab)
		if m.wsTab != want {
			t.Fatalf("Tab forward cycle reached %d, want %d", m.wsTab, want)
		}
	}
	// Shift+Tab wraps backward without an off-by-one at the wrap boundary.
	for _, want := range []workspaceTab{wsAnalytics, wsBoard, wsCreate, wsOverview} {
		m = special(m, tea.KeyShiftTab)
		if m.wsTab != want {
			t.Fatalf("Shift+Tab backward cycle reached %d, want %d", m.wsTab, want)
		}
	}

	// From the Board, Tab still cycles the strip — but h/l no longer do, because
	// Issue 081 repurposes ←/→/h/l as the board column cursor. h/l keep cycling on
	// the non-board tabs.
	m = key(m, "3") // Board
	m = special(m, tea.KeyTab)
	if m.wsTab != wsAnalytics {
		t.Fatalf("Tab from Board -> %d, want Analytics", m.wsTab)
	}
	m = key(m, "h") // Analytics -> Board (h/l still cycle off the board)
	if m.wsTab != wsBoard {
		t.Fatalf("h from Analytics -> %d, want Board", m.wsTab)
	}
}

// TestBoardTopLevelNavStillCyclesThree guards the acceptance criterion that the
// separate top-level Goals/Matrix/Review axis is untouched by the workspace 3->4
// change: at the home root the numeric keys and cycle still move over three tabs.
func TestBoardTopLevelNavStillCyclesThree(t *testing.T) {
	clock := boardClock()
	state := stateWithGoals(t, "Get fit")
	m := sizedClockWH(t, state, clock, 80, 24, func() error { return nil })

	m = key(m, "2")
	if m.active != tabMatrix {
		t.Fatalf("top-level key 2 -> %d, want Matrix", m.active)
	}
	m = key(m, "l") // Matrix -> Review
	if m.active != tabReview {
		t.Fatalf("top-level cycle Matrix -> %d, want Review", m.active)
	}
	// The Review tab owns h/l/Tab for pane focus (Issue 084), so those keys no longer
	// cycle out of it; the numeric tab keys still switch, and the three-tab wrap is
	// still expressed from the Goals root.
	m = key(m, "l")
	if m.active != tabReview {
		t.Fatalf("Review l should stay on Review (pane focus), got %d", m.active)
	}
	m = key(m, "1") // numeric tab keys still switch
	if m.active != tabGoals {
		t.Fatalf("numeric key 1 from Review -> %d, want Goals", m.active)
	}
	m = special(m, tea.KeyShiftTab) // Goals wraps back to Review across the 3-tab axis
	if m.active != tabReview {
		t.Fatalf("shift+tab from Goals -> %d, want Review (3-tab wrap)", m.active)
	}
}

// TestBoardColumnBucketingAndOrdering builds a fixture spanning every board column
// (including an In-Review and an Abandoned Task) and checks BoardColumn() bucketing,
// urgency-desc ordering with an Abandoned Task excluded, and Done recent-first.
func TestBoardColumnBucketingAndOrdering(t *testing.T) {
	clock := boardClock()
	state := stateWithGoals(t, "Get fit")
	d := domain.TaskDrivers{Importance: 4, Complexity: 3}

	todoSoon := addTask(t, state, "Todo soon", d, clock)
	todoLater := addTask(t, state, "Todo later", d, clock)
	inProg := addTask(t, state, "In progress", d, clock)
	inReview := addTask(t, state, "In review", d, clock)
	doneOld := addTask(t, state, "Done old", d, clock)
	doneNew := addTask(t, state, "Done new", d, clock)
	abandoned := addTask(t, state, "Abandoned", d, clock)

	now := clock.Now()
	// Distinct deadlines so urgency ordering is deterministic: sooner = more urgent.
	forceTaskDeadline(t, state, todoSoon, now.Add(12*time.Hour))
	forceTaskDeadline(t, state, todoLater, now.Add(6*24*time.Hour))

	setTaskLifecycle(t, state, inProg, domain.LifecycleInProgress, false)
	setTaskLifecycle(t, state, inReview, domain.LifecycleInProgress, true)
	setTaskFinishedAt(t, state, doneOld, now.Add(-2*time.Hour))
	setTaskFinishedAt(t, state, doneNew, now.Add(-1*time.Hour))
	setTaskLifecycle(t, state, abandoned, domain.LifecycleAbandoned, false)

	m := sizedClockWH(t, state, clock, 80, 24, func() error { return nil })
	general, _ := state.GeneralProjectForGoal(state.ListGoals()[0].ID)
	tasks := m.boardProjectTasks(general.ID)

	assertColumn := func(col domain.BoardColumn, wantOrder ...string) {
		t.Helper()
		bucket := boardBucket(tasks, col)
		sortBoardColumn(col, bucket, now)
		got := make([]string, len(bucket))
		for i, task := range bucket {
			got[i] = task.Title
		}
		if strings.Join(got, "|") != strings.Join(wantOrder, "|") {
			t.Fatalf("%s column = %v, want %v", boardColumnName(col), got, wantOrder)
		}
	}

	assertColumn(domain.BoardToDo, "Todo soon", "Todo later")
	assertColumn(domain.BoardInProgress, "In progress")
	assertColumn(domain.BoardInReview, "In review")
	assertColumn(domain.BoardDone, "Done new", "Done old")

	// The Abandoned Task belongs to no column.
	for _, col := range boardColumns {
		for _, task := range boardBucket(tasks, col) {
			if task.Title == "Abandoned" {
				t.Fatalf("Abandoned Task leaked into %s column", boardColumnName(col))
			}
		}
	}
	if strings.Contains(stripANSI(m.renderBoard(state.ListGoals()[0].ID)), "Abandoned") {
		t.Fatalf("Abandoned Task must not render on the board")
	}
}

// TestBoardColumnPaletteIsDistinctFromStatusChips verifies the single-sourced
// board palette (blue/orange/yellow/green) and that it does not disturb the
// ADR-0015 Status-chip palette, whose In Progress stays yellow.
func TestBoardColumnPaletteIsDistinctFromStatusChips(t *testing.T) {
	cases := []struct {
		col  domain.BoardColumn
		tone render.ANSI256
	}{
		{domain.BoardToDo, "39"},        // blue
		{domain.BoardInProgress, "208"}, // orange
		{domain.BoardInReview, "220"},   // yellow
		{domain.BoardDone, "34"},        // green
	}
	for _, c := range cases {
		if got := render.BoardColumnTone(c.col); got != c.tone {
			t.Fatalf("BoardColumnTone(%s) = %s, want %s", boardColumnName(c.col), got, c.tone)
		}
	}

	// The board's In-Progress orange must diverge from the Status-chip In Progress
	// yellow (ADR-0024) — the two channels never unify.
	if render.BoardColumnTone(domain.BoardInProgress) == render.TaskStatusStyle(domain.LifecycleInProgress).Foreground {
		t.Fatal("board In-Progress tone must differ from the In Progress Status-chip tone")
	}
	if got := render.TaskStatusStyle(domain.LifecycleInProgress).Foreground; got != "220" {
		t.Fatalf("Status-chip In Progress tone changed to %s, want 220 (ADR-0015 untouched)", got)
	}
}

// TestBoardCardsTintByColumnAndCarryQuadrantFlag checks each column header/card is
// tinted in its board colour and that a card leads with the Eisenhower quadrant
// flag and carries no `[state]` text.
func TestBoardCardsTintByColumnAndCarryQuadrantFlag(t *testing.T) {
	withANSI256(t)
	clock := boardClock()
	state := stateWithGoals(t, "Get fit")
	d := domain.TaskDrivers{Importance: 4, Complexity: 3}
	inProg := addTask(t, state, "Sprint", d, clock)
	setTaskLifecycle(t, state, inProg, domain.LifecycleInProgress, false)

	m := sizedClockWH(t, state, clock, 80, 24, func() error { return nil })
	now := clock.Now()
	general, _ := state.GeneralProjectForGoal(state.ListGoals()[0].ID)
	bucket := boardBucket(m.boardProjectTasks(general.ID), domain.BoardInProgress)
	lines := m.boardColumnLines(domain.BoardInProgress, bucket, now, 16, 6, false, -1, false)

	header := lines[0]
	if !strings.Contains(header, "38;5;208") {
		t.Fatalf("In-Progress header not tinted board orange: %q", header)
	}
	card := lines[1]
	if !strings.Contains(card, "38;5;208") {
		t.Fatalf("In-Progress card title not tinted board orange: %q", card)
	}
	if !strings.Contains(card, "█") {
		t.Fatalf("card missing leading Eisenhower quadrant flag: %q", card)
	}
	if strings.Contains(stripANSI(card), "[") {
		t.Fatalf("card must not carry [state] text: %q", stripANSI(card))
	}
}

// TestBoardProjectSwitcherChangesVisibleTasks checks the board defaults to General,
// shows the current Project + position, and that `[`/`]` re-scope the visible Tasks.
func TestBoardProjectSwitcherChangesVisibleTasks(t *testing.T) {
	withANSI256(t)
	clock := boardClock()
	state := stateWithGoals(t, "Get fit")
	goal := state.ListGoals()[0]
	other, err := state.AddProject(goal.ID, "Race day", "Health", clock)
	if err != nil {
		t.Fatal(err)
	}
	d := domain.TaskDrivers{Importance: 4, Complexity: 3}
	deadline, err := domain.AnchorDeadline(clock.Now(), 3, nil)
	if err != nil {
		t.Fatal(err)
	}
	// A Task in General and a Task in the second Project.
	addTask(t, state, "General task", d, clock)
	if _, err := state.AddTask(other.ID, "Race task", d, deadline, clock); err != nil {
		t.Fatal(err)
	}

	m := sizedClockWH(t, state, clock, 80, 24, func() error { return nil })
	m = special(m, tea.KeyEnter) // drill into the Goal
	m = key(m, "3")              // Board tab, defaults to General

	view := stripANSI(m.View())
	if !strings.Contains(view, "General") || !strings.Contains(view, "(1/2)") {
		t.Fatalf("board should open on General with position (1/2): %q", view)
	}
	if !strings.Contains(view, "General task") {
		t.Fatalf("board should show General's Task first: %q", view)
	}
	if strings.Contains(view, "Race task") {
		t.Fatalf("board must not show the other Project's Task before switching: %q", view)
	}

	m = key(m, "]") // advance to the second Project
	view = stripANSI(m.View())
	if !strings.Contains(view, "Race day") || !strings.Contains(view, "(2/2)") {
		t.Fatalf("switcher should advance to Race day (2/2): %q", view)
	}
	if !strings.Contains(view, "Race task") || strings.Contains(view, "General task") {
		t.Fatalf("board should now show Race day's Task and not General's: %q", view)
	}

	m = key(m, "[") // wrap/back to General
	view = stripANSI(m.View())
	if !strings.Contains(view, "(1/2)") || !strings.Contains(view, "General task") {
		t.Fatalf("[ should return to General (1/2): %q", view)
	}
}

// boardTaskByID reads a Task back out of the shared State so a test can assert a key
// left it untouched.
func boardTaskByID(t *testing.T, state *domain.State, id int) domain.Task {
	t.Helper()
	for _, task := range state.ListTasks() {
		if task.ID == id {
			return task
		}
	}
	t.Fatalf("task #%d not found", id)
	return domain.Task{}
}

// TestBoardCursorColumnSkipClampAndMemory drives the 2D cursor across columns and
// checks it skips empty columns, clamps the row in shorter columns, restores
// per-column row memory on return, and stops (no wrap) at the outermost column.
func TestBoardCursorColumnSkipClampAndMemory(t *testing.T) {
	clock := boardClock()
	state := stateWithGoals(t, "Get fit")
	d := domain.TaskDrivers{Importance: 4, Complexity: 3}

	// To-Do: 3 cards, In-Progress: empty, In-Review: 1 card, Done: 2 cards.
	addTask(t, state, "Todo A", d, clock)
	addTask(t, state, "Todo B", d, clock)
	addTask(t, state, "Todo C", d, clock)
	review := addTask(t, state, "Review one", d, clock)
	setTaskLifecycle(t, state, review, domain.LifecycleInProgress, true)
	doneOld := addTask(t, state, "Done old", d, clock)
	doneNew := addTask(t, state, "Done new", d, clock)
	setTaskFinishedAt(t, state, doneOld, clock.Now().Add(-2*time.Hour))
	setTaskFinishedAt(t, state, doneNew, clock.Now().Add(-1*time.Hour))

	m := sizedClockWH(t, state, clock, 80, 24, func() error { return nil })
	m = special(m, tea.KeyEnter) // drill into the Goal
	m = key(m, "3")              // Board; cursor seats on first non-empty column (To-Do)

	if m.boardCol != 0 {
		t.Fatalf("cursor should seat on To-Do (col 0), got col %d", m.boardCol)
	}

	// Two downs inside To-Do (3 cards) -> row 2.
	m = special(m, tea.KeyDown)
	m = special(m, tea.KeyDown)
	if m.boardRowMem[0] != 2 {
		t.Fatalf("To-Do row after two downs = %d, want 2", m.boardRowMem[0])
	}

	// Right skips the empty In-Progress column, landing on In-Review (col 2) with the
	// row clamped to its single card.
	m = special(m, tea.KeyRight)
	if m.boardCol != 2 {
		t.Fatalf("Right from To-Do should skip empty In-Progress to In-Review (col 2), got col %d", m.boardCol)
	}
	if m.boardRowMem[2] != 0 {
		t.Fatalf("In-Review row clamped to %d, want 0 (only one card)", m.boardRowMem[2])
	}

	// Right to Done (col 3); down into its second card.
	m = special(m, tea.KeyRight)
	if m.boardCol != 3 {
		t.Fatalf("Right from In-Review should reach Done (col 3), got col %d", m.boardCol)
	}
	m = special(m, tea.KeyDown)
	if m.boardRowMem[3] != 1 {
		t.Fatalf("Done row after down = %d, want 1", m.boardRowMem[3])
	}

	// Left to In-Review, then Left again skips empty In-Progress back to To-Do,
	// restoring the row (2) we last had there.
	m = special(m, tea.KeyLeft)
	if m.boardCol != 2 {
		t.Fatalf("Left from Done should reach In-Review (col 2), got col %d", m.boardCol)
	}
	m = special(m, tea.KeyLeft)
	if m.boardCol != 0 {
		t.Fatalf("Left from In-Review should skip empty In-Progress to To-Do (col 0), got col %d", m.boardCol)
	}
	if m.boardRowMem[0] != 2 {
		t.Fatalf("To-Do row memory not restored: got %d, want 2", m.boardRowMem[0])
	}

	// Left at the leftmost non-empty column stops (no wrap).
	m = special(m, tea.KeyLeft)
	if m.boardCol != 0 {
		t.Fatalf("Left past the leftmost column should stop at col 0, got col %d", m.boardCol)
	}
}

// TestBoardCursorWithinColumnUpDown checks Up/Down (and vim j/k) move within a
// column and clamp at the first/last card without wrapping.
func TestBoardCursorWithinColumnUpDown(t *testing.T) {
	clock := boardClock()
	state := stateWithGoals(t, "Get fit")
	d := domain.TaskDrivers{Importance: 4, Complexity: 3}
	addTask(t, state, "Todo A", d, clock)
	addTask(t, state, "Todo B", d, clock)
	addTask(t, state, "Todo C", d, clock)

	m := sizedClockWH(t, state, clock, 80, 24, func() error { return nil })
	m = special(m, tea.KeyEnter)
	m = key(m, "3")

	// Up at the top row stays put (no wrap).
	m = special(m, tea.KeyUp)
	if m.boardRowMem[0] != 0 {
		t.Fatalf("Up at top row = %d, want 0", m.boardRowMem[0])
	}
	// Down walks the column and clamps at the last card.
	for _, want := range []int{1, 2, 2} {
		m = special(m, tea.KeyDown)
		if m.boardRowMem[0] != want {
			t.Fatalf("Down cursor row = %d, want %d", m.boardRowMem[0], want)
		}
	}
	// Up walks back and clamps at the top.
	for _, want := range []int{1, 0, 0} {
		m = special(m, tea.KeyUp)
		if m.boardRowMem[0] != want {
			t.Fatalf("Up cursor row = %d, want %d", m.boardRowMem[0], want)
		}
	}
	// vim j/k mirror Down/Up.
	m = key(m, "j")
	if m.boardRowMem[0] != 1 {
		t.Fatalf("j cursor row = %d, want 1", m.boardRowMem[0])
	}
	m = key(m, "k")
	if m.boardRowMem[0] != 0 {
		t.Fatalf("k cursor row = %d, want 0", m.boardRowMem[0])
	}
}

// TestBoardScrollFollowKeepsSelectionVisible fills a column past the viewport and
// checks the focused column scroll-follows the cursor: the selected last card
// becomes visible (with the selection band) while the first card scrolls off top.
func TestBoardScrollFollowKeepsSelectionVisible(t *testing.T) {
	withANSI256(t)
	clock := boardClock()
	state := stateWithGoals(t, "Get fit")
	d := domain.TaskDrivers{Importance: 4, Complexity: 3}
	const n = 40
	for i := 0; i < n; i++ {
		addTask(t, state, fmt.Sprintf("Card %02d", i), d, clock)
	}

	m := sizedClockWH(t, state, clock, 80, 24, func() error { return nil })
	m = special(m, tea.KeyEnter)
	m = key(m, "3")

	// The column is far taller than the viewport, so the last card is clipped until
	// the cursor scrolls to it.
	if strings.Contains(stripANSI(m.View()), "Card 39") {
		t.Fatalf("last card should be clipped before scrolling: %q", stripANSI(m.View()))
	}

	for i := 0; i < n-1; i++ {
		m = special(m, tea.KeyDown)
	}
	if m.boardRowMem[0] != n-1 {
		t.Fatalf("cursor row = %d, want %d", m.boardRowMem[0], n-1)
	}

	view := m.View()
	plain := stripANSI(view)
	if !strings.Contains(plain, "Card 39") {
		t.Fatalf("scroll-follow should reveal the selected last card: %q", plain)
	}
	if strings.Contains(plain, "Card 00") {
		t.Fatalf("first card should scroll off the top: %q", plain)
	}
	sel := renderedLineContaining(t, view, "Card 39")
	if !strings.Contains(sel, "48;5;"+string(render.SelectionStyle().Background)) {
		t.Fatalf("selected card missing selection band: %q", sel)
	}
}

// TestBoardDoneFocusableEnterIsNoOp checks the Done column is reachable and its card
// is selectable, but Enter there mutates nothing and does not save (transitions are
// Issue 082).
func TestBoardDoneFocusableEnterIsNoOp(t *testing.T) {
	withANSI256(t)
	clock := boardClock()
	state := stateWithGoals(t, "Get fit")
	d := domain.TaskDrivers{Importance: 4, Complexity: 3}
	addTask(t, state, "Todo task", d, clock)
	doneID := addTask(t, state, "Done task", d, clock)
	setTaskFinishedAt(t, state, doneID, clock.Now().Add(-1*time.Hour))

	saves := 0
	m := sizedClockWH(t, state, clock, 80, 24, func() error { saves++; return nil })
	m = special(m, tea.KeyEnter)
	m = key(m, "3")

	// Right skips the empty In-Progress/In-Review columns to Done (col 3).
	m = special(m, tea.KeyRight)
	if m.boardCol != 3 {
		t.Fatalf("cursor should reach the Done column (col 3), got col %d", m.boardCol)
	}
	sel := renderedLineContaining(t, m.View(), "Done task")
	if !strings.Contains(sel, "48;5;"+string(render.SelectionStyle().Background)) {
		t.Fatalf("Done card should be selectable/highlighted: %q", sel)
	}

	before := boardTaskByID(t, state, doneID)
	m = special(m, tea.KeyEnter)
	after := boardTaskByID(t, state, doneID)
	if after.State != before.State || after.InReview != before.InReview {
		t.Fatalf("Enter on Done mutated the Task: before %+v after %+v", before, after)
	}
	if saves != 0 {
		t.Fatalf("Enter on Done should not save (read-only), saw %d saves", saves)
	}
	if m.boardCol != 3 {
		t.Fatalf("Enter should leave the cursor on Done, got col %d", m.boardCol)
	}
}

// TestBoardArrowsDoNotSwitchWorkspaceTab guards the key precedence: while the Board
// is focused, ←/→/h/l drive the cursor and must not cycle the workspace strip, while
// Tab still does.
func TestBoardArrowsDoNotSwitchWorkspaceTab(t *testing.T) {
	clock := boardClock()
	state := stateWithGoals(t, "Get fit")
	d := domain.TaskDrivers{Importance: 4, Complexity: 3}
	addTask(t, state, "Todo task", d, clock)
	inProg := addTask(t, state, "Prog task", d, clock)
	setTaskLifecycle(t, state, inProg, domain.LifecycleInProgress, false)

	m := sizedClockWH(t, state, clock, 80, 24, func() error { return nil })
	m = special(m, tea.KeyEnter)
	m = key(m, "3")

	for _, k := range []tea.KeyType{tea.KeyRight, tea.KeyLeft} {
		m = special(m, k)
		if m.wsTab != wsBoard {
			t.Fatalf("arrow key switched the workspace tab to %d; the board must keep focus", m.wsTab)
		}
	}
	for _, k := range []string{"l", "h"} {
		m = key(m, k)
		if m.wsTab != wsBoard {
			t.Fatalf("%q switched the workspace tab to %d; the board must keep focus", k, m.wsTab)
		}
	}
	// Tab still cycles off the board.
	m = special(m, tea.KeyTab)
	if m.wsTab != wsAnalytics {
		t.Fatalf("Tab from Board -> %d, want Analytics", m.wsTab)
	}
}

// TestBoardProjectSwitchResetsCursor checks `[`/`]` re-seat the cursor onto the new
// Project's first non-empty column and clear stale per-column row memory.
func TestBoardProjectSwitchResetsCursor(t *testing.T) {
	clock := boardClock()
	state := stateWithGoals(t, "Get fit")
	goal := state.ListGoals()[0]
	other, err := state.AddProject(goal.ID, "Race day", "Health", clock)
	if err != nil {
		t.Fatal(err)
	}
	d := domain.TaskDrivers{Importance: 4, Complexity: 3}
	deadline, err := domain.AnchorDeadline(clock.Now(), 3, nil)
	if err != nil {
		t.Fatal(err)
	}
	// General: two In-Progress cards; Race day: one To-Do card.
	genA := addTask(t, state, "Gen A", d, clock)
	genB := addTask(t, state, "Gen B", d, clock)
	setTaskLifecycle(t, state, genA, domain.LifecycleInProgress, false)
	setTaskLifecycle(t, state, genB, domain.LifecycleInProgress, false)
	if _, err := state.AddTask(other.ID, "Race task", d, deadline, clock); err != nil {
		t.Fatal(err)
	}

	m := sizedClockWH(t, state, clock, 80, 24, func() error { return nil })
	m = special(m, tea.KeyEnter)
	m = key(m, "3") // Board on General; cursor seats on In-Progress (col 1)

	if m.boardCol != 1 {
		t.Fatalf("cursor should seat on In-Progress (col 1) for General, got col %d", m.boardCol)
	}
	m = special(m, tea.KeyDown) // row 1 in In-Progress
	if m.boardRowMem[1] != 1 {
		t.Fatalf("In-Progress row = %d, want 1", m.boardRowMem[1])
	}

	// Switching Project re-seats the cursor on Race day's first non-empty column
	// (To-Do) and clears the stale row memory.
	m = key(m, "]")
	if m.boardCol != 0 {
		t.Fatalf("after switch cursor should seat on Race day's To-Do (col 0), got col %d", m.boardCol)
	}
	if m.boardRowMem[1] != 0 {
		t.Fatalf("stale In-Progress row memory should reset to 0, got %d", m.boardRowMem[1])
	}
}

// enterBoard drills into the first Goal and switches to the Board tab.
func enterBoard(m model) model {
	m = special(m, tea.KeyEnter)
	return key(m, "3")
}

// TestBoardStartFlyoutStartsRebucketsAndSaves arms a To-Do card's fly-out, checks it
// flips out exactly the [In-Progress] chip, and that applying it calls StartTask,
// autosaves, and re-buckets the Task to In-Progress with the cursor following.
func TestBoardStartFlyoutStartsRebucketsAndSaves(t *testing.T) {
	withANSI256(t)
	fc := boardClock()
	state := stateWithGoals(t, "Get fit")
	d := domain.TaskDrivers{Importance: 4, Complexity: 3}
	id := addTask(t, state, "Todo task", d, fc)

	saves := 0
	m := sizedClockWH(t, state, fc, 80, 24, func() error { saves++; return nil })
	m = enterBoard(m)
	if m.boardCol != 0 {
		t.Fatalf("cursor should seat on To-Do (col 0), got %d", m.boardCol)
	}

	m = special(m, tea.KeyEnter) // arm
	if !m.boardArmed {
		t.Fatal("Enter on a To-Do card should arm the transition fly-out")
	}
	if plain := stripANSI(m.View()); !strings.Contains(plain, "[In-Progress]") {
		t.Fatalf("armed To-Do card should flip out the [In-Progress] chip: %q", plain)
	}

	m = special(m, tea.KeyEnter) // apply
	if m.boardArmed {
		t.Fatal("applying a chip should disarm the fly-out")
	}
	task := boardTaskByID(t, state, id)
	if task.State != domain.LifecycleInProgress {
		t.Fatalf("StartTask not applied: state=%v", task.State)
	}
	if task.BoardColumn() != domain.BoardInProgress {
		t.Fatalf("task should re-bucket to In-Progress, got %v", task.BoardColumn())
	}
	if saves != 1 {
		t.Fatalf("apply should autosave once, saw %d", saves)
	}
	if m.boardCol != 1 {
		t.Fatalf("cursor should follow the moved card to In-Progress (col 1), got %d", m.boardCol)
	}
}

// TestBoardEnterReviewFlyout arms an In-Progress card and checks the [In-Review]
// chip drives EnterReview (marker set, Task re-buckets to In-Review).
func TestBoardEnterReviewFlyout(t *testing.T) {
	withANSI256(t)
	fc := boardClock()
	state := stateWithGoals(t, "Get fit")
	d := domain.TaskDrivers{Importance: 4, Complexity: 3}
	id := addTask(t, state, "Sprint", d, fc)
	setTaskLifecycle(t, state, id, domain.LifecycleInProgress, false)

	saves := 0
	m := sizedClockWH(t, state, fc, 80, 24, func() error { saves++; return nil })
	m = enterBoard(m)
	if m.boardCol != 1 {
		t.Fatalf("cursor should seat on In-Progress (col 1), got %d", m.boardCol)
	}

	m = special(m, tea.KeyEnter) // arm
	if plain := stripANSI(m.View()); !strings.Contains(plain, "[In-Review]") {
		t.Fatalf("armed In-Progress card should flip out the [In-Review] chip: %q", plain)
	}
	m = special(m, tea.KeyEnter) // apply

	task := boardTaskByID(t, state, id)
	if task.State != domain.LifecycleInProgress || !task.InReview {
		t.Fatalf("EnterReview not applied: state=%v inReview=%v", task.State, task.InReview)
	}
	if task.BoardColumn() != domain.BoardInReview {
		t.Fatalf("task should re-bucket to In-Review, got %v", task.BoardColumn())
	}
	if saves != 1 {
		t.Fatalf("apply should autosave once, saw %d", saves)
	}
	if m.boardCol != 2 {
		t.Fatalf("cursor should follow the moved card to In-Review (col 2), got %d", m.boardCol)
	}
}

// TestBoardFinishFlyoutFromReview arms an In-Review card and checks it flips out both
// chips ([Done] first, [To-Do] destructive), and that the default [Done] chip drives
// FinishTask (accept) — the Task re-buckets to Done with its marker cleared.
func TestBoardFinishFlyoutFromReview(t *testing.T) {
	withANSI256(t)
	fc := boardClock()
	state := stateWithGoals(t, "Get fit")
	d := domain.TaskDrivers{Importance: 4, Complexity: 3}
	id := addTask(t, state, "Review me", d, fc)
	setTaskLifecycle(t, state, id, domain.LifecycleInProgress, true)

	saves := 0
	m := sizedClockWH(t, state, fc, 80, 24, func() error { saves++; return nil })
	m = enterBoard(m)
	if m.boardCol != 2 {
		t.Fatalf("cursor should seat on In-Review (col 2), got %d", m.boardCol)
	}

	m = special(m, tea.KeyEnter) // arm
	plain := stripANSI(m.View())
	if !strings.Contains(plain, "[Done]") || !strings.Contains(plain, "[To-Do]") {
		t.Fatalf("armed In-Review card should flip out [Done] and [To-Do] chips: %q", plain)
	}
	if m.boardChipSel != 0 {
		t.Fatalf("default In-Review chip should be [Done] (index 0), got %d", m.boardChipSel)
	}

	m = special(m, tea.KeyEnter) // apply default [Done]
	task := boardTaskByID(t, state, id)
	if task.State != domain.LifecycleDone || task.InReview {
		t.Fatalf("FinishTask not applied: state=%v inReview=%v", task.State, task.InReview)
	}
	if task.FinishedAt == nil {
		t.Fatal("finished Task should be stamped with FinishedAt")
	}
	if task.BoardColumn() != domain.BoardDone {
		t.Fatalf("task should re-bucket to Done, got %v", task.BoardColumn())
	}
	if saves != 1 {
		t.Fatalf("apply should autosave once, saw %d", saves)
	}
}

// TestBoardChipPaletteAndSelectionBand checks the fly-out chip colours follow the
// action palette (ADR-0015/0024): forward [Done] in board green, the destructive
// reject [To-Do] in red, and the highlighted chip carrying the selection band.
func TestBoardChipPaletteAndSelectionBand(t *testing.T) {
	withANSI256(t)
	fc := boardClock()
	state := stateWithGoals(t, "Get fit")
	d := domain.TaskDrivers{Importance: 4, Complexity: 3}
	id := addTask(t, state, "Review me", d, fc)
	setTaskLifecycle(t, state, id, domain.LifecycleInProgress, true)

	m := sizedClockWH(t, state, fc, 80, 24, func() error { return nil })
	m = enterBoard(m)
	m = special(m, tea.KeyEnter) // arm, default chip [Done]

	fly := renderedLineContaining(t, m.View(), "[Done]")
	if !strings.Contains(fly, "38;5;34") {
		t.Fatalf("forward [Done] chip should be board green (34): %q", fly)
	}
	if !strings.Contains(fly, "38;5;196") {
		t.Fatalf("destructive [To-Do] reject chip should be red (196): %q", fly)
	}
	band := "48;5;" + string(render.SelectionStyle().Background)
	if !strings.Contains(fly, band) {
		t.Fatalf("highlighted chip should carry the selection band: %q", fly)
	}
}

// TestBoardRejectImmediateWhenNothingAtStake checks that rejecting an In-Review Task
// with no active wager and zero elapsed applies at once (no confirm gate).
func TestBoardRejectImmediateWhenNothingAtStake(t *testing.T) {
	withANSI256(t)
	fc := boardClock()
	state := stateWithGoals(t, "Get fit")
	d := domain.TaskDrivers{Importance: 4, Complexity: 3}
	id := addTask(t, state, "Review me", d, fc)
	setTaskLifecycle(t, state, id, domain.LifecycleInProgress, true) // no wager, zero elapsed

	saves := 0
	m := sizedClockWH(t, state, fc, 80, 24, func() error { saves++; return nil })
	m = enterBoard(m)
	m = special(m, tea.KeyEnter)  // arm
	m = special(m, tea.KeyRight)  // traverse to the [To-Do] reject chip
	if m.boardChipSel != 1 {
		t.Fatalf("Right should land on the reject chip (index 1), got %d", m.boardChipSel)
	}
	m = special(m, tea.KeyEnter) // apply reject

	if m.boardRejectConfirm {
		t.Fatal("nothing is at stake, so reject must not arm a confirm")
	}
	task := boardTaskByID(t, state, id)
	if task.State != domain.LifecycleToDo || task.InReview {
		t.Fatalf("RejectReview not applied: state=%v inReview=%v", task.State, task.InReview)
	}
	if saves != 1 {
		t.Fatalf("immediate reject should autosave once, saw %d", saves)
	}
}

// TestBoardRejectConfirmWhenAtStake checks the proportional confirm: a wager+elapsed
// In-Review reject first arms a one-step confirm (composed from the live stakes) that
// mutates nothing; Esc cancels it back to the armed chips; a second Enter then
// forfeits the wager, wipes elapsed, and returns the Task to To-Do.
func TestBoardRejectConfirmWhenAtStake(t *testing.T) {
	withANSI256(t)
	fc := domain.NewFakeClock(time.Date(2026, 7, 2, 9, 0, 0, 0, time.UTC))
	state := stateWithGoals(t, "Get fit")
	state.Balance = domain.Balance{Available: 100}
	d := domain.TaskDrivers{Importance: 4, Complexity: 3}
	id := addTask(t, state, "Review me", d, fc)
	if _, err := state.PlaceTimeWager(id, 10, time.Hour, fc); err != nil {
		t.Fatal(err)
	}
	if err := state.StartTask(id, fc); err != nil {
		t.Fatal(err)
	}
	fc.Advance(20 * time.Minute) // bank some Elapsed Time
	if err := state.EnterReview(id, fc); err != nil {
		t.Fatal(err)
	}

	saves := 0
	m := sizedClockWH(t, state, fc, 80, 24, func() error { saves++; return nil })
	m = enterBoard(m)
	m = special(m, tea.KeyEnter) // arm
	m = special(m, tea.KeyRight) // to reject chip
	m = special(m, tea.KeyEnter) // request reject -> confirm

	if !m.boardRejectConfirm {
		t.Fatal("reject with a wager + elapsed at stake should arm the confirm gate")
	}
	if got := boardTaskByID(t, state, id); got.State != domain.LifecycleInProgress || !got.InReview {
		t.Fatalf("confirm gate must not mutate the Task yet: state=%v inReview=%v", got.State, got.InReview)
	}
	if saves != 0 {
		t.Fatalf("arming the confirm must not save, saw %d", saves)
	}
	banner := stripANSI(m.View())
	if !strings.Contains(banner, "forfeits wager") || !strings.Contains(banner, "clears") {
		t.Fatalf("confirm banner should spell out the forfeited wager + cleared elapsed: %q", banner)
	}

	// Esc cancels the confirm back to the armed chips without applying.
	m = special(m, tea.KeyEsc)
	if m.boardRejectConfirm || !m.boardArmed {
		t.Fatalf("Esc should cancel the confirm but keep the fly-out armed: confirm=%v armed=%v", m.boardRejectConfirm, m.boardArmed)
	}
	if got := boardTaskByID(t, state, id); got.State != domain.LifecycleInProgress {
		t.Fatalf("cancelled confirm must not mutate the Task: state=%v", got.State)
	}

	// Re-request, then a second Enter confirms the reset.
	m = special(m, tea.KeyEnter) // request again -> confirm
	if !m.boardRejectConfirm {
		t.Fatal("re-requesting reject should re-arm the confirm")
	}
	m = special(m, tea.KeyEnter) // confirm

	task := boardTaskByID(t, state, id)
	if task.State != domain.LifecycleToDo || task.InReview {
		t.Fatalf("confirmed reject should return the Task to To-Do: state=%v inReview=%v", task.State, task.InReview)
	}
	if len(task.WorkIntervals) != 0 || task.RunningSince != nil {
		t.Fatalf("reject should wipe Elapsed Time: intervals=%d running=%v", len(task.WorkIntervals), task.RunningSince)
	}
	if task.Wager == nil || task.Wager.Outcome != domain.WagerLost {
		t.Fatalf("reject should forfeit the wager as a loss, got %+v", task.Wager)
	}
	if saves != 1 {
		t.Fatalf("confirmed reject should autosave once, saw %d", saves)
	}
	if m.boardArmed || m.boardRejectConfirm {
		t.Fatal("a confirmed reject should fully disarm the fly-out")
	}
}

// TestBoardTimeWagerStartBlocked replicates the ADR-0018 start gate on the board:
// starting a Time-wagered To-Do Task while another Time-wagered Task holds the single
// active slot is refused with a transient notice and no save.
func TestBoardTimeWagerStartBlocked(t *testing.T) {
	withANSI256(t)
	fc := boardClock()
	state := stateWithGoals(t, "Get fit")
	state.Balance = domain.Balance{Available: 100}
	d := domain.TaskDrivers{Importance: 4, Complexity: 3}

	occupied := addTask(t, state, "Occupied", d, fc)
	if _, err := state.PlaceTimeWager(occupied, 10, time.Hour, fc); err != nil {
		t.Fatal(err)
	}
	if err := state.StartTask(occupied, fc); err != nil { // holds the Time-wager slot
		t.Fatal(err)
	}
	blocked := addTask(t, state, "Blocked", d, fc)
	if _, err := state.PlaceTimeWager(blocked, 10, time.Hour, fc); err != nil {
		t.Fatal(err)
	}

	saves := 0
	m := sizedClockWH(t, state, fc, 80, 24, func() error { saves++; return nil })
	m = enterBoard(m)
	if m.boardCol != 0 {
		t.Fatalf("cursor should seat on To-Do (col 0) where the blocked Task sits, got %d", m.boardCol)
	}
	m = special(m, tea.KeyEnter) // arm [In-Progress]
	m = special(m, tea.KeyEnter) // apply -> blocked by the gate

	if got := boardTaskByID(t, state, blocked); got.State != domain.LifecycleToDo {
		t.Fatalf("blocked Task must stay To-Do, got %v", got.State)
	}
	if m.notice != timeWagerBlockedNotice {
		t.Fatalf("start gate should surface the Time-wager notice, got %q", m.notice)
	}
	if saves != 0 {
		t.Fatalf("a blocked start must not save, saw %d", saves)
	}
	if !strings.Contains(stripANSI(m.View()), timeWagerBlockedNotice) {
		t.Fatalf("board should render the transient block notice: %q", stripANSI(m.View()))
	}
}

// TestBoardChipWrapTraversal checks In-Review's two chips wrap-traverse with
// Left/Right and the vim h/l aliases.
func TestBoardChipWrapTraversal(t *testing.T) {
	fc := boardClock()
	state := stateWithGoals(t, "Get fit")
	d := domain.TaskDrivers{Importance: 4, Complexity: 3}
	id := addTask(t, state, "Review me", d, fc)
	setTaskLifecycle(t, state, id, domain.LifecycleInProgress, true)

	m := sizedClockWH(t, state, fc, 80, 24, func() error { return nil })
	m = enterBoard(m)
	m = special(m, tea.KeyEnter) // arm, chip 0
	if m.boardChipSel != 0 {
		t.Fatalf("armed In-Review should start on chip 0, got %d", m.boardChipSel)
	}
	for i, step := range []struct {
		press func(model) model
		want  int
	}{
		{func(m model) model { return special(m, tea.KeyRight) }, 1},
		{func(m model) model { return special(m, tea.KeyRight) }, 0}, // wrap
		{func(m model) model { return special(m, tea.KeyLeft) }, 1},  // wrap back
		{func(m model) model { return key(m, "h") }, 0},
		{func(m model) model { return key(m, "l") }, 1},
	} {
		m = step.press(m)
		if m.boardChipSel != step.want {
			t.Fatalf("step %d: chipSel = %d, want %d", i, m.boardChipSel, step.want)
		}
	}
}

// TestBoardArmedArrowsDoNotMoveColumnsOrTabs guards the armed key precedence:
// Left/Right/h/l traverse chips (not the column cursor, not the workspace tab), while
// Up disarms the fly-out.
func TestBoardArmedArrowsDoNotMoveColumnsOrTabs(t *testing.T) {
	fc := boardClock()
	state := stateWithGoals(t, "Get fit")
	d := domain.TaskDrivers{Importance: 4, Complexity: 3}
	inProg := addTask(t, state, "Prog", d, fc)
	inReview := addTask(t, state, "Review", d, fc)
	setTaskLifecycle(t, state, inProg, domain.LifecycleInProgress, false)
	setTaskLifecycle(t, state, inReview, domain.LifecycleInProgress, true)

	m := sizedClockWH(t, state, fc, 80, 24, func() error { return nil })
	m = enterBoard(m)
	m = special(m, tea.KeyRight) // move to In-Review (col 2)
	if m.boardCol != 2 {
		t.Fatalf("cursor should be on In-Review (col 2), got %d", m.boardCol)
	}
	m = special(m, tea.KeyEnter) // arm

	for _, press := range []func(model) model{
		func(m model) model { return special(m, tea.KeyLeft) },
		func(m model) model { return special(m, tea.KeyRight) },
		func(m model) model { return key(m, "h") },
		func(m model) model { return key(m, "l") },
	} {
		m = press(m)
		if m.boardCol != 2 {
			t.Fatalf("armed arrow moved the column cursor to %d; it must traverse chips instead", m.boardCol)
		}
		if m.wsTab != wsBoard {
			t.Fatalf("armed arrow switched the workspace tab to %d; the board must keep focus", m.wsTab)
		}
		if !m.boardArmed {
			t.Fatal("chip traversal must not disarm the fly-out")
		}
	}

	m = special(m, tea.KeyUp) // Up disarms
	if m.boardArmed {
		t.Fatal("Up should disarm the fly-out")
	}
	if m.boardCol != 2 {
		t.Fatalf("the disarming Up should not move the column cursor, got %d", m.boardCol)
	}
}

// TestBoardArmedEscCollapsesThenPops checks Esc first collapses the armed fly-out
// (staying on the Board) and only a second Esc pops the Board tab.
func TestBoardArmedEscCollapsesThenPops(t *testing.T) {
	fc := boardClock()
	state := stateWithGoals(t, "Get fit")
	d := domain.TaskDrivers{Importance: 4, Complexity: 3}
	addTask(t, state, "Todo", d, fc)

	m := sizedClockWH(t, state, fc, 80, 24, func() error { return nil })
	m = enterBoard(m)
	if len(m.stack) == 0 {
		t.Fatal("should be drilled into the Goal workspace")
	}
	m = special(m, tea.KeyEnter) // arm
	if !m.boardArmed {
		t.Fatal("Enter should arm the fly-out")
	}

	m = special(m, tea.KeyEsc) // collapse fly-out, stay on the board
	if m.boardArmed {
		t.Fatal("first Esc should collapse the fly-out")
	}
	if len(m.stack) == 0 {
		t.Fatal("first Esc should not pop the Board tab while a fly-out was armed")
	}
	if m.wsTab != wsBoard {
		t.Fatalf("first Esc should keep the Board tab focused, got %d", m.wsTab)
	}

	m = special(m, tea.KeyEsc) // now pop the workspace
	if len(m.stack) != 0 {
		t.Fatalf("second Esc should pop the Board tab back to the Goals home, stack depth %d", len(m.stack))
	}
}

// TestBoardDoneEnterStillNoOp checks Enter on a Done card arms nothing (Done is a
// terminal display column with no legal transition).
func TestBoardDoneEnterStillNoOp(t *testing.T) {
	withANSI256(t)
	fc := boardClock()
	state := stateWithGoals(t, "Get fit")
	d := domain.TaskDrivers{Importance: 4, Complexity: 3}
	doneID := addTask(t, state, "Done task", d, fc)
	setTaskFinishedAt(t, state, doneID, fc.Now().Add(-time.Hour))

	saves := 0
	m := sizedClockWH(t, state, fc, 80, 24, func() error { saves++; return nil })
	m = enterBoard(m)
	if m.boardCol != 3 {
		t.Fatalf("cursor should seat on the only non-empty column Done (col 3), got %d", m.boardCol)
	}
	m = special(m, tea.KeyEnter)
	if m.boardArmed {
		t.Fatal("Enter on a Done card must not arm any fly-out")
	}
	if saves != 0 {
		t.Fatalf("Enter on Done must not save, saw %d", saves)
	}
}
