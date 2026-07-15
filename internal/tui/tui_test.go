package tui

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"

	"wingletterminal/internal/domain"
	"wingletterminal/internal/matrix"
	"wingletterminal/internal/render"
)

// sized returns a model over the given state after a WindowSizeMsg, so View
// renders with a real width/height the way a launched program would.
func sized(t *testing.T, state *domain.State, save func() error) model {
	t.Helper()
	m := newModel(state, domain.RealClock{}, save)
	next, _ := m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	return next.(model)
}

// stateWithGoals builds a State seeded with the given Goal titles, past the
// first-run onboarding gate.
func stateWithGoals(t *testing.T, titles ...string) *domain.State {
	t.Helper()
	state := domain.NewState()
	for _, title := range titles {
		if _, err := state.AddGoal(title, domain.RealClock{}); err != nil {
			t.Fatal(err)
		}
	}
	return state
}

func key(m model, s string) model {
	next, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s)})
	return next.(model)
}

func special(m model, k tea.KeyType) model {
	next, _ := m.Update(tea.KeyMsg{Type: k})
	return next.(model)
}

func renderedLineContaining(t *testing.T, output, needle string) string {
	t.Helper()
	for _, line := range strings.Split(output, "\n") {
		if strings.Contains(line, needle) {
			return line
		}
	}
	t.Fatalf("rendered output missing line containing %q\n%s", needle, output)
	return ""
}

var ansiEscape = regexp.MustCompile(`\x1b\[[0-9;]*m`)

func stripANSI(s string) string {
	return ansiEscape.ReplaceAllString(s, "")
}

func renderedPlainLineContaining(t *testing.T, output, needle string) string {
	t.Helper()
	return stripANSI(renderedLineContaining(t, output, needle))
}

func requiredIndex(t *testing.T, s, needle string) int {
	t.Helper()
	i := strings.Index(s, needle)
	if i < 0 {
		t.Fatalf("%q missing from %q", needle, s)
	}
	return i
}

func assertOffset(t *testing.T, line, needle string, want int) {
	t.Helper()
	i := strings.Index(line, needle)
	if i < 0 {
		t.Fatalf("%q missing from %q", needle, line)
	}
	if got := lipgloss.Width(line[:i]); got != want {
		t.Fatalf("%q display offset = %d, want %d in %q", needle, got, want, line)
	}
}

func assertTextAt(t *testing.T, line, want string, offset int) {
	t.Helper()
	if offset < 0 || offset+len(want) > len(line) || line[offset:offset+len(want)] != want {
		got := ""
		if offset >= 0 && offset < len(line) {
			end := offset + len(want)
			if end > len(line) {
				end = len(line)
			}
			got = line[offset:end]
		}
		t.Fatalf("line at offset %d = %q, want %q in %q", offset, got, want, line)
	}
}

func assertSelectedLineOnlyUsesSelectionANSI(t *testing.T, line string) {
	t.Helper()
	selection := render.SelectionStyle()
	if !strings.Contains(line, "38;5;"+string(selection.Foreground)) {
		t.Fatalf("selected line missing selection foreground %s: %q", selection.Foreground, line)
	}
	if !strings.Contains(line, "48;5;"+string(selection.Background)) {
		t.Fatalf("selected line missing selection background %s: %q", selection.Background, line)
	}
	if got := strings.Count(line, "\x1b["); got != 2 {
		t.Fatalf("selected line should have only the wrapper ANSI open/reset, got %d escapes: %q", got, line)
	}
}

func assertLineContainsDueTone(t *testing.T, output, needle, due string, tone render.ANSI256) {
	t.Helper()
	line := renderedLineContaining(t, output, needle)
	if !strings.Contains(line, due) {
		t.Fatalf("line containing %q missing due %q: %q", needle, due, line)
	}
	if code := "38;5;" + string(tone); !strings.Contains(line, code) {
		t.Fatalf("line containing %q missing due tone %s: %q", needle, code, line)
	}
}

func withANSI256(t *testing.T) {
	t.Helper()
	previous := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.ANSI256)
	t.Cleanup(func() {
		lipgloss.SetColorProfile(previous)
	})
}

func TestTabBarsShowGoldPointsEarned(t *testing.T) {
	withANSI256(t)
	state := stateWithGoals(t, "Get fit")
	state.PointsEarned = 1240
	m := sized(t, state, func() error { return nil })

	assertPointsEarnedTabBar := func(label, raw, leftNeedle string) {
		t.Helper()
		plain := stripANSI(raw)
		if !strings.Contains(plain, leftNeedle) || !strings.Contains(plain, "1240 pts") {
			t.Fatalf("%s tab bar missing tabs or Points Earned: %q", label, plain)
		}
		if got := lipgloss.Width(plain); got != 80 {
			t.Fatalf("%s tab bar width = %d, want 80: %q", label, got, plain)
		}
		if !strings.HasSuffix(strings.TrimRight(plain, " "), "1240 pts") {
			t.Fatalf("%s Points Earned is not right-aligned: %q", label, plain)
		}
		if code := "38;5;" + string(render.FieldTone(render.FieldTonePoints)); !strings.Contains(raw, code) {
			t.Fatalf("%s tab bar missing gold tone %s: %q", label, code, raw)
		}
	}

	assertPointsEarnedTabBar("top-level", m.renderTabBar(80), "Goals")
	m.stack = []frame{{goalID: state.ListGoals()[0].ID}}
	m.wsTab = wsOverview
	assertPointsEarnedTabBar("workspace", m.renderTabBar(80), "Overview")
}

func TestTabBarsShowConfiguredQuotaProgressAfterPoints(t *testing.T) {
	withANSI256(t)
	clock := domain.NewFakeClock(time.Date(2026, 7, 2, 9, 0, 0, 0, time.UTC))
	state := stateWithGoals(t, "Get fit")
	state.PointsEarned = 1240
	if err := state.ConfigureDailyQuota(domain.QuotaModeTaskCount, 5, 0, clock.Now()); err != nil {
		t.Fatal(err)
	}
	state.DailyQuotaDay.Progress = 3

	m := sizedClockWH(t, state, clock, 100, 24, func() error { return nil })
	raw := m.renderTabBar(100)
	plain := stripANSI(raw)
	if !strings.Contains(plain, "1240 pts  3/5 tasks") || !strings.Contains(plain, "60%") {
		t.Fatalf("tab bar missing compact quota progress after points: %q", plain)
	}
	if strings.Index(plain, "1240 pts") > strings.Index(plain, "3/5 tasks") {
		t.Fatalf("points should lead quota progress: %q", plain)
	}
	if code := "\x1b[38;5;" + string(render.TaskStatusStyle(domain.LifecycleDone).Foreground) + "m"; !strings.Contains(raw, code) {
		t.Fatalf("unmet quota fill missing green tone %q: %q", code, raw)
	}
}

func TestTabBarsUseGoldQuotaFillWhenMet(t *testing.T) {
	withANSI256(t)
	clock := domain.NewFakeClock(time.Date(2026, 7, 2, 9, 0, 0, 0, time.UTC))
	state := stateWithGoals(t, "Get fit")
	state.PointsEarned = 1240
	if err := state.ConfigureDailyQuota(domain.QuotaModePoints, 50, 0, clock.Now()); err != nil {
		t.Fatal(err)
	}
	state.DailyQuotaDay.Progress = 75
	state.DailyQuotaDay.Met = true

	m := sizedClockWH(t, state, clock, 100, 24, func() error { return nil })
	raw := m.renderTabBar(100)
	plain := stripANSI(raw)
	if !strings.Contains(plain, "75/50 pts") || !strings.Contains(plain, "100%") {
		t.Fatalf("met quota header should keep true numeric progress and cap percent: %q", plain)
	}
	if code := "\x1b[38;5;" + string(render.FieldTone(render.FieldTonePoints)) + "m████"; !strings.Contains(raw, code) {
		t.Fatalf("met quota fill missing gold block tone %q: %q", code, raw)
	}
}

func TestTabBarsDropQuotaLabelBeforeBarAtNarrowWidths(t *testing.T) {
	clock := domain.NewFakeClock(time.Date(2026, 7, 2, 9, 0, 0, 0, time.UTC))
	state := stateWithGoals(t, "Get fit")
	state.PointsEarned = 1240
	if err := state.ConfigureDailyQuota(domain.QuotaModeTaskCount, 5, 0, clock.Now()); err != nil {
		t.Fatal(err)
	}
	state.DailyQuotaDay.Progress = 3

	m := sizedClockWH(t, state, clock, 54, 24, func() error { return nil })
	plain := stripANSI(m.renderTabBar(54))
	if !strings.Contains(plain, "1240 pts") || !strings.Contains(plain, "60%") {
		t.Fatalf("narrow tab bar should keep points and quota bar: %q", plain)
	}
	if strings.Contains(plain, "3/5 tasks") {
		t.Fatalf("narrow tab bar should drop quota label before the bar: %q", plain)
	}
}

// sizedClock is sized() over a caller-supplied clock, so time-dependent views
// (Elapsed Time, the live stopwatch) can be advanced deterministically.
func sizedClock(t *testing.T, state *domain.State, clock domain.Clock, save func() error) model {
	t.Helper()
	m := newModel(state, clock, save)
	next, _ := m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	return next.(model)
}

func sizedClockWH(t *testing.T, state *domain.State, clock domain.Clock, width, height int, save func() error) model {
	t.Helper()
	m := newModel(state, clock, save)
	next, _ := m.Update(tea.WindowSizeMsg{Width: width, Height: height})
	return next.(model)
}

// addTask seeds a Task under the first Goal's General Project with the given
// drivers and an in-horizon Scheduled Deadline (3 days out), returning its id.
func addTask(t *testing.T, state *domain.State, title string, d domain.TaskDrivers, clock domain.Clock) int {
	t.Helper()
	goal := state.ListGoals()[0]
	project, ok := state.GeneralProjectForGoal(goal.ID)
	if !ok {
		t.Fatalf("General Project missing for Goal #%d", goal.ID)
	}
	deadline, err := domain.AnchorDeadline(clock.Now(), 3, nil)
	if err != nil {
		t.Fatal(err)
	}
	task, err := state.AddTask(project.ID, title, d, deadline, clock)
	if err != nil {
		t.Fatal(err)
	}
	return task.ID
}

func forceTaskDeadline(t *testing.T, state *domain.State, taskID int, due time.Time) domain.Task {
	t.Helper()
	for i := range state.Tasks {
		if state.Tasks[i].ID == taskID {
			state.Tasks[i].DueDate = &due
			return state.Tasks[i]
		}
	}
	t.Fatalf("task #%d not found", taskID)
	return domain.Task{}
}

// openFirstTask drills into the first Goal and selects its first listed Task row.
func openFirstTask(m model) model {
	m = special(m, tea.KeyEnter) // drill into the Goal
	return key(m, "j")
}

// selectStateRowFromTaskRow opens the selected Task's Inspector and moves to its
// State row.
func selectStateRowFromTaskRow(m model) model {
	m = special(m, tea.KeyEnter)
	return key(m, "j")
}

// selectTitleRowFromTaskRow opens the selected Task's Inspector and moves to its
// Title row.
func selectTitleRowFromTaskRow(m model) model {
	m = special(m, tea.KeyEnter)
	m = key(m, "j")
	return key(m, "j")
}

// selectDueRowFromTaskRow opens the selected Task's Inspector and moves to its
// Exact due date row.
func selectDueRowFromTaskRow(m model) model {
	m = special(m, tea.KeyEnter)
	m = key(m, "j")
	m = key(m, "j")
	return key(m, "j")
}

// selectWagerRowFromTaskRow opens the selected Task's Inspector and moves to its
// Wager row.
func selectWagerRowFromTaskRow(m model) model {
	m = selectDueRowFromTaskRow(m)
	return key(m, "j")
}

// applyStateTransition opens the selected State row's editor and applies option
// index 0 or 1.
func applyStateTransition(m model, option int) model {
	m = special(m, tea.KeyEnter)
	for i := 0; i < option; i++ {
		m = special(m, tea.KeyRight)
	}
	return special(m, tea.KeyEnter)
}

func startSelectedTaskFromInspector(m model) model {
	return applyStateTransition(selectStateRowFromTaskRow(m), 0)
}

func clearTaskTitleEditor(m model) model {
	for m.titleEditor != nil && m.titleEditor.value != "" {
		m = special(m, tea.KeyBackspace)
	}
	return m
}

// openCreate drills into the first Goal, switches to the Create tab, and accepts
// the default General Project picker selection.
func openCreate(m model) model {
	m = special(m, tea.KeyEnter) // drill into the Goal (Overview)
	m = key(m, "2")              // switch to the Create tab
	return special(m, tea.KeyEnter)
}

// typeCreateField types s into the current Create field and submits it with Enter.
func typeCreateField(m model, s string) model {
	m = key(m, s)
	return special(m, tea.KeyEnter)
}

func TestCoreLoopStartFinishAwardsPointsAndElapses(t *testing.T) {
	clock := domain.NewFakeClock(time.Date(2026, 6, 29, 9, 0, 0, 0, time.UTC))
	saved := 0
	state := stateWithGoals(t, "Get fit")
	addTask(t, state, "Buy running shoes",
		domain.TaskDrivers{Importance: 4, Complexity: 2}, clock)

	m := openFirstTask(sizedClock(t, state, clock, func() error { saved++; return nil }))

	m = startSelectedTaskFromInspector(m)
	if running, ok := m.runningTask(); !ok || running.Title != "Buy running shoes" {
		t.Fatalf("start did not begin timing the Task: %+v ok=%v", running, ok)
	}
	if !m.ticking {
		t.Error("starting a Task did not arm the live ticker")
	}
	if !strings.Contains(m.View(), "▶ Buy running shoes") || !strings.Contains(m.View(), "00:00:00") {
		t.Errorf("status bar not showing the running stopwatch\n%s", m.View())
	}

	clock.Advance(65 * time.Second)
	if !strings.Contains(m.View(), "00:01:05") {
		t.Errorf("stopwatch did not advance with the clock\n%s", m.View())
	}

	m = applyStateTransition(m, 0)
	if _, ok := m.runningTask(); ok {
		t.Error("finishing left a Task running")
	}
	if state.Balance.Available != 13 {
		t.Errorf("finishing did not award the frozen points: balance = %+v", state.Balance)
	}
	if got, _ := state.TaskByID(state.ListTasks()[0].ID); got.State != domain.LifecycleDone {
		t.Errorf("finished Task state = %s, want Done", got.State.Label())
	}
	if !strings.Contains(m.View(), "⏱ idle") {
		t.Errorf("status bar not idle after finish\n%s", m.View())
	}
	if saved < 2 {
		t.Errorf("start and finish should each autosave, saw %d saves", saved)
	}
}

func TestStartingSecondNoWagerTaskDoesNotPauseFirst(t *testing.T) {
	clock := domain.NewFakeClock(time.Date(2026, 6, 29, 9, 0, 0, 0, time.UTC))
	state := stateWithGoals(t, "Get fit")
	goalID := state.ListGoals()[0].ID
	firstID := addTask(t, state, "First", domain.TaskDrivers{Importance: 3, Complexity: 3}, clock)
	secondID := addTask(t, state, "Second", domain.TaskDrivers{Importance: 3, Complexity: 3}, clock)

	m := sizedClock(t, state, clock, func() error { return nil })

	// Start the first Task.
	m = openFirstTask(m)
	m = startSelectedTaskFromInspector(m)

	// Select and start the second Task row.
	m.taskSel = m.overviewTaskIndex(goalID, secondID, clock.Now())
	m = startSelectedTaskFromInspector(m)

	first, _ := state.TaskByID(firstID)
	second, _ := state.TaskByID(secondID)
	if !first.IsRunning() || !second.IsRunning() {
		t.Fatalf("no-wager Tasks should run concurrently: first running=%v second running=%v", first.IsRunning(), second.IsRunning())
	}
}

func TestDateWagerAndNoWagerTasksStartConcurrently(t *testing.T) {
	clock := domain.NewFakeClock(time.Date(2026, 6, 29, 9, 0, 0, 0, time.UTC))
	state := stateWithGoals(t, "Get fit")
	goalID := state.ListGoals()[0].ID
	dateID := addTask(t, state, "Date wager", domain.TaskDrivers{Importance: 3, Complexity: 3}, clock)
	plainID := addTask(t, state, "Plain", domain.TaskDrivers{Importance: 3, Complexity: 3}, clock)
	state.Balance = domain.Balance{Available: 100}
	if _, err := state.PlaceDateWager(dateID, 10, clock.Now().Add(time.Hour), clock); err != nil {
		t.Fatal(err)
	}

	m := sizedClock(t, state, clock, func() error { return nil })
	m = special(m, tea.KeyEnter)
	m = key(m, "j")
	m = startSelectedTaskFromInspector(m)
	m.taskSel = m.overviewTaskIndex(goalID, plainID, clock.Now())
	m = startSelectedTaskFromInspector(m)

	dateTask, _ := state.TaskByID(dateID)
	plainTask, _ := state.TaskByID(plainID)
	if !dateTask.IsRunning() || !plainTask.IsRunning() {
		t.Fatalf("Date-wager and no-wager Tasks should run concurrently: date=%v plain=%v", dateTask.IsRunning(), plainTask.IsRunning())
	}
}

func TestTickDoesNotSave(t *testing.T) {
	clock := domain.NewFakeClock(time.Date(2026, 6, 29, 9, 0, 0, 0, time.UTC))
	saved := 0
	state := stateWithGoals(t, "Get fit")
	addTask(t, state, "Task", domain.TaskDrivers{Importance: 3, Complexity: 3}, clock)

	m := openFirstTask(sizedClock(t, state, clock, func() error { saved++; return nil }))
	m = startSelectedTaskFromInspector(m) // start (saves once)
	saved = 0

	next, cmd := m.Update(tickMsg(time.Now()))
	if saved != 0 {
		t.Errorf("a timer tick must not save, saw %d saves", saved)
	}
	if cmd == nil {
		t.Error("the ticker should keep ticking while a Task runs")
	}
	_ = next.(model)
}

func TestTickStopsWhenIdle(t *testing.T) {
	state := stateWithGoals(t, "Get fit")
	addTask(t, state, "Task", domain.TaskDrivers{Importance: 3, Complexity: 3}, domain.RealClock{})

	m := sized(t, state, func() error { return nil })
	// Nothing has been started, so a stray tick should not reschedule.
	next, cmd := m.Update(tickMsg(time.Now()))
	if cmd != nil {
		t.Error("the ticker should not reschedule when no Task is running")
	}
	if next.(model).ticking {
		t.Error("ticking flag should clear when idle")
	}
}

func TestInitStartsBackgroundAnimation(t *testing.T) {
	m := newModel(stateWithGoals(t, "Get fit"), domain.RealClock{}, func() error { return nil })

	if cmd := m.Init(); cmd == nil {
		t.Fatal("Init should start the cosmetic background animation")
	}
}

func TestBackgroundTickAdvancesWithoutSaving(t *testing.T) {
	saved := 0
	m := sized(t, stateWithGoals(t, "Get fit"), func() error { saved++; return nil })

	next, cmd := m.Update(backgroundTickMsg(time.Now()))
	if cmd == nil {
		t.Fatal("background tick should keep the animation running")
	}
	if saved != 0 {
		t.Fatalf("background tick must not save, saw %d saves", saved)
	}
	if got := next.(model).backgroundFrame; got != m.backgroundFrame+1 {
		t.Fatalf("background frame = %d, want %d", got, m.backgroundFrame+1)
	}
}

func TestEmptyBackgroundAssetRendersNoProvisionalAnimation(t *testing.T) {
	m := sized(t, stateWithGoals(t, "Get fit"), func() error { return nil })
	body := m.renderBodyWithBackground(40, 5, "alpha\nbeta")
	lines := strings.Split(body, "\n")

	if len(lines) != 5 {
		t.Fatalf("rendered %d body lines, want 5\n%s", len(lines), body)
	}
	if !strings.Contains(lines[0], "alpha") || !strings.Contains(lines[1], "beta") {
		t.Fatalf("foreground content was disturbed\n%s", body)
	}
	if strings.Contains(body, ".") || strings.Contains(body, "*") {
		t.Fatalf("empty background asset should render no placeholder animation\n%s", body)
	}
}

func TestBackgroundFramesRenderOnlyBelowBodyContent(t *testing.T) {
	original := backgroundAnimationFrames
	backgroundAnimationFrames = []string{"."}
	defer func() { backgroundAnimationFrames = original }()

	m := sized(t, stateWithGoals(t, "Get fit"), func() error { return nil })
	body := m.renderBodyWithBackground(40, 5, "alpha\nbeta")
	lines := strings.Split(body, "\n")

	if strings.Contains(lines[0], ".") || strings.Contains(lines[1], ".") {
		t.Fatalf("background should not be drawn through foreground rows\n%s", body)
	}
	if !strings.Contains(strings.Join(lines[2:], "\n"), ".") {
		t.Fatalf("background filler missing below content\n%s", body)
	}
}

func TestParseASCIIAnimationFrames(t *testing.T) {
	frames := parseASCIIAnimation("ab\ncd\n---\nef\n")

	if len(frames) != 2 {
		t.Fatalf("parsed %d frames, want 2", len(frames))
	}
	if frames[0] != "ab\ncd" || frames[1] != "ef" {
		t.Fatalf("unexpected frames: %#v", frames)
	}
}

func TestASCIIBackgroundFrameTilesAndCrops(t *testing.T) {
	got := renderASCIIBackgroundFrame("ab\nXYZ", 5, 3, 0)
	want := "ababa\nXYZXY\nababa"

	if got != want {
		t.Fatalf("background frame:\n%s\nwant:\n%s", got, want)
	}
}

func TestOverviewRowLifecycleQuickKeysAreIgnored(t *testing.T) {
	clock := domain.NewFakeClock(time.Date(2026, 6, 29, 9, 0, 0, 0, time.UTC))
	state := stateWithGoals(t, "Get fit")
	id := addTask(t, state, "Task", domain.TaskDrivers{Importance: 3, Complexity: 3}, clock)

	m := openFirstTask(sizedClock(t, state, clock, func() error { return nil }))

	for _, quickKey := range []string{"s", "p", "r", "f", "a"} {
		m = key(m, quickKey)
		if got, _ := state.TaskByID(id); got.State != domain.LifecycleToDo {
			t.Fatalf("row quick-key %q changed state to %s", quickKey, got.State.Label())
		}
	}
	if view := m.View(); strings.Contains(view, "s: start") || strings.Contains(view, "a: abandon") {
		t.Errorf("Task row should not advertise lifecycle quick-keys\n%s", view)
	}
}

func TestGoalsTabListsGoalsWithChrome(t *testing.T) {
	state := stateWithGoals(t, "Get fit", "Ship the app")

	view := sized(t, state, func() error { return nil }).View()

	for _, want := range []string{"Goals", "Matrix", "Review", "Get fit", "Ship the app"} {
		if !strings.Contains(view, want) {
			t.Errorf("Goals view missing %q\n%s", want, view)
		}
	}
	// Persistent chrome: hint line + status bar on every screen.
	for _, want := range []string{"q: quit", "switch", "idle", "saved"} {
		if !strings.Contains(view, want) {
			t.Errorf("chrome missing %q\n%s", want, view)
		}
	}
}

// TestGoalsTabRendersGoalTable covers the Main Screen Goal table (Issue 026): the
// column headers plus a Goal's computed Task Count, Date Created (DD.MM.YYYY), and
// Progress, with Abandoned Tasks excluded from both projections.
func TestGoalsTabRendersGoalTable(t *testing.T) {
	clock := domain.NewFakeClock(time.Date(2026, 6, 25, 9, 0, 0, 0, time.UTC))
	state := domain.NewState()
	g, err := state.AddGoal("Get fit", clock)
	if err != nil {
		t.Fatal(err)
	}
	d := domain.TaskDrivers{Importance: 3, Complexity: 3}
	deadline, _ := domain.AnchorDeadline(clock.Now(), 3, nil)
	done, err := state.AddTask(g.ID, "Done one", d, deadline, clock)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := state.AddTask(g.ID, "Open one", d, deadline, clock); err != nil {
		t.Fatal(err)
	}
	gone, err := state.AddTask(g.ID, "Gone one", d, deadline, clock)
	if err != nil {
		t.Fatal(err)
	}
	if err := state.StartTask(done.ID, clock); err != nil {
		t.Fatal(err)
	}
	if err := state.FinishTask(done.ID, clock); err != nil {
		t.Fatal(err)
	}
	if err := state.AbandonTask(gone.ID, clock); err != nil {
		t.Fatal(err)
	}

	view := sizedClock(t, state, clock, func() error { return nil }).View()

	// 1 Done + 1 Open (the Abandoned Task is excluded) -> Progress 50%.
	for _, want := range []string{
		"Name", "Task Count", "Date Created", "Progress",
		"Get fit", "25.06.2026", "50%",
	} {
		if !strings.Contains(view, want) {
			t.Errorf("Goal table missing %q\n%s", want, view)
		}
	}
}

func TestGoalTableSelectedRowUsesPlainTextInSelectionStyle(t *testing.T) {
	withANSI256(t)

	clock := domain.NewFakeClock(time.Date(2026, 6, 25, 9, 0, 0, 0, time.UTC))
	state := domain.NewState()
	goal, err := state.AddGoal("Get fit", clock)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := state.AddProject(goal.ID, "Race logistics", "Health", clock); err != nil {
		t.Fatal(err)
	}
	if _, err := state.AddGoal("Ship the app", clock); err != nil {
		t.Fatal(err)
	}

	m := sizedClock(t, state, clock, func() error { return nil })
	table := m.renderGoalTable(state.ListGoals(), 0)
	selected := renderedLineContaining(t, table, "Get fit")

	assertSelectedLineOnlyUsesSelectionANSI(t, selected)
	if strings.Contains(selected, "38;5;"+string(render.IdentityHue(0))) {
		t.Fatalf("selected Goal row should drop identity hue codes: %q", selected)
	}
	if strings.Contains(selected, "38;5;"+string(render.FieldTone(render.FieldToneCount))) {
		t.Fatalf("selected Goal row should drop field hue codes: %q", selected)
	}
}

// TestGoalsTabRendersDashForLegacyGoalDate covers a Goal persisted before the
// CreatedAt timestamp existed (zero time) rendering "-" in the Date Created column.
func TestGoalsTabRendersDashForLegacyGoalDate(t *testing.T) {
	state := domain.NewState()
	// A legacy Goal carries no creation timestamp (zero time).
	state.Goals = append(state.Goals, domain.Goal{ID: 1, Title: "Legacy goal"})
	state.NextGoalID = 2

	view := sizedClock(t, state, domain.RealClock{}, func() error { return nil }).View()

	if !strings.Contains(view, "Legacy goal") || !strings.Contains(view, "-") {
		t.Errorf("legacy Goal should render a \"-\" Date Created\n%s", view)
	}
}

func TestGoalTableAggregatesDistinctProjectCategories(t *testing.T) {
	clock := domain.NewFakeClock(time.Date(2026, 6, 25, 9, 0, 0, 0, time.UTC))
	state := domain.NewState()
	goal, err := state.AddGoal("Get fit", clock)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := state.AddProject(goal.ID, "Run a 5k", "Health", clock); err != nil {
		t.Fatal(err)
	}
	if _, err := state.AddProject(goal.ID, "Meal prep", "Health", clock); err != nil {
		t.Fatal(err)
	}
	if _, err := state.AddProject(goal.ID, "Race logistics", "Admin", clock); err != nil {
		t.Fatal(err)
	}

	m := sizedClock(t, state, clock, func() error { return nil })
	categories := m.goalCategories(goal.ID)
	if got, want := strings.Join(categories, ","), "Health,Admin"; got != want {
		t.Fatalf("goalCategories = %q, want %q", got, want)
	}

	view := m.View()
	for _, want := range []string{"Categories", "[Health]", "[Admin]"} {
		if !strings.Contains(view, want) {
			t.Errorf("Goal table missing category %q\n%s", want, view)
		}
	}
}

func TestGoalsHomeHorizontalSplitIsLeftBoundAtTarget(t *testing.T) {
	state := stateWithGoals(t, "Get fit", "Ship the app")

	m := sizedClockWH(t, state, domain.RealClock{}, 80, 38, func() error { return nil })
	view := stripANSI(m.renderGoalList())
	lines := strings.Split(view, "\n")

	if len(lines) == 0 || !strings.HasPrefix(lines[0], "Goals") {
		t.Fatalf("Goals heading should be left-bound at column 0\n%s", view)
	}
	if got := lipgloss.Width(lines[0]); got != m.innerBodyWidth() {
		t.Fatalf("Goals split row width = %d, want inner body width %d\n%s", got, m.innerBodyWidth(), view)
	}
	header := renderedPlainLineContaining(t, view, "Name")
	assertOffset(t, header, "Name", 2)
	for _, want := range []string{"Get fit", "Ship the app"} {
		if !strings.Contains(view, want) {
			t.Errorf("Goals list missing %q\n%s", want, view)
		}
	}
}

func TestGoalsHomeSplitUsesNaturalTableWidthAndTwoColumnGutter(t *testing.T) {
	state := stateWithGoals(t, "Get fit", "Ship the app")
	m := sizedClockWH(t, state, domain.RealClock{}, 80, 38, func() error { return nil })
	goals := state.ListGoals()

	table := m.renderGoalTable(goals, 0)
	tableW := goalHomePaneWidth(table)
	left := titleStyle.Render("Goals") + "\n\n" + table
	leftW, rightW := goalHomeSplitWidths(m.innerBodyWidth(), goalHomePaneWidth(left))

	if createColumnGutterWidth != 2 {
		t.Fatalf("Goals home gutter = %d, want 2", createColumnGutterWidth)
	}
	if leftW != tableW {
		t.Fatalf("left pane width = %d, want natural table width %d", leftW, tableW)
	}
	if rightW <= 0 {
		t.Fatalf("right pane should receive remaining width at 80x38, got %d", rightW)
	}
	if got, want := leftW+createColumnGutterWidth+rightW, m.innerBodyWidth(); got != want {
		t.Fatalf("split widths = %d, want inner body width %d", got, want)
	}
}

func TestGoalsHomeQuotaHubRendersUnconfiguredPrompt(t *testing.T) {
	state := stateWithGoals(t, "Fit", "Ship")
	m := sizedClockWH(t, state, domain.RealClock{}, 100, 38, func() error { return nil })

	view := stripANSI(m.renderGoalList())
	for _, want := range []string{"Daily Quota", "press m to configure"} {
		if !strings.Contains(view, want) {
			t.Fatalf("unconfigured quota hub missing %q\n%s", want, view)
		}
	}
}

func TestGoalsHomeQuotaHubRendersConfiguredProgressInRightPane(t *testing.T) {
	withANSI256(t)
	clock := domain.NewFakeClock(time.Date(2026, 7, 2, 9, 0, 0, 0, time.UTC))
	state := stateWithGoals(t, "Fit", "Ship")
	if err := state.ConfigureDailyQuota(domain.QuotaModePoints, 50, 0, clock.Now()); err != nil {
		t.Fatal(err)
	}
	state.DailyQuotaDay.Progress = 32
	m := sizedClockWH(t, state, clock, 100, 38, func() error { return nil })

	view := stripANSI(m.renderGoalList())
	first := strings.Split(view, "\n")[0]
	if !strings.Contains(first, "Goals") || !strings.Contains(first, "Daily Quota") {
		t.Fatalf("wide Goals home should render quota hub in the right pane\n%s", view)
	}
	for _, want := range []string{"32/50 pts", "██████░░░░  64%"} {
		if !strings.Contains(view, want) {
			t.Fatalf("configured quota hub missing %q\n%s", want, view)
		}
	}
	progressLine := renderedLineContaining(t, m.renderGoalList(), "64%")
	if code := "\x1b[38;5;" + string(render.TaskStatusStyle(domain.LifecycleDone).Foreground) + "m"; !strings.Contains(progressLine, code) {
		t.Fatalf("unmet quota hub fill missing green tone %q: %q", code, progressLine)
	}
}

func TestGoalsHomeQuotaHubRendersMetState(t *testing.T) {
	withANSI256(t)
	clock := domain.NewFakeClock(time.Date(2026, 7, 2, 9, 0, 0, 0, time.UTC))
	state := stateWithGoals(t, "Fit", "Ship")
	if err := state.ConfigureDailyQuota(domain.QuotaModeTaskCount, 5, 0, clock.Now()); err != nil {
		t.Fatal(err)
	}
	state.DailyQuotaDay.Progress = 5
	state.DailyQuotaDay.Met = true
	m := sizedClockWH(t, state, clock, 100, 38, func() error { return nil })

	view := stripANSI(m.renderGoalList())
	for _, want := range []string{"5/5 tasks", "100%", "2x active"} {
		if !strings.Contains(view, want) {
			t.Fatalf("met quota hub missing %q\n%s", want, view)
		}
	}
	progressLine := renderedLineContaining(t, m.renderGoalList(), "100%")
	if code := "\x1b[38;5;" + string(render.FieldTone(render.FieldTonePoints)) + "m"; !strings.Contains(progressLine, code) {
		t.Fatalf("met quota hub fill missing gold tone %q: %q", code, progressLine)
	}
}

func TestGoalsHomeQuotaHubStacksWhenRightPaneIsCramped(t *testing.T) {
	clock := domain.NewFakeClock(time.Date(2026, 7, 2, 9, 0, 0, 0, time.UTC))
	state := stateWithGoals(t, "Build the weekly planning system", "Maintain household routines")
	if err := state.ConfigureDailyQuota(domain.QuotaModeTaskCount, 5, 0, clock.Now()); err != nil {
		t.Fatal(err)
	}
	state.DailyQuotaDay.Progress = 3
	m := sizedClockWH(t, state, clock, 80, 24, func() error { return nil })

	view := stripANSI(m.renderGoalList())
	if quotaAt, tableAt := strings.Index(view, "Daily Quota"), strings.Index(view, "Build the weekly planning system"); quotaAt < 0 || quotaAt < tableAt {
		t.Fatalf("cramped Goals home should stack quota hub below Goal table\n%s", view)
	}
	if !strings.Contains(view, "3/5 tasks") {
		t.Fatalf("stacked quota hub missing progress\n%s", view)
	}
}

func TestGoalsHomePaneFocusUsesHLWithoutSwitchingTabs(t *testing.T) {
	m := sized(t, stateWithGoals(t, "First", "Second"), func() error { return nil })

	m = key(m, "l")
	if m.active != tabGoals || m.goalHomeFocus != goalHomeFocusQuota {
		t.Fatalf("l should focus quota hub without switching tabs, active=%v focus=%v", m.active, m.goalHomeFocus)
	}
	if view := stripANSI(m.renderGoalList()); !strings.Contains(view, "> Daily Quota") || strings.Contains(renderedPlainLineContaining(t, view, "First"), "> First") {
		t.Fatalf("quota focus indicator not rendered exclusively on hub\n%s", view)
	}
	m = key(m, "h")
	if m.active != tabGoals || m.goalHomeFocus != goalHomeFocusList {
		t.Fatalf("h should return focus to Goal list without switching tabs, active=%v focus=%v", m.active, m.goalHomeFocus)
	}
	if got := special(m, tea.KeyTab).active; got != tabMatrix {
		t.Fatalf("tab should still switch top-level tabs from Goals home, got %v", got)
	}
}

func TestGoalsHomeQuotaPenaltyNoticeAppearsOnceAfterRollover(t *testing.T) {
	clock := domain.NewFakeClock(time.Date(2026, 7, 2, 9, 0, 0, 0, time.UTC))
	state := stateWithGoals(t, "Fit")
	state.Balance.Available = 100
	state.DailyQuotaConfig = domain.DailyQuotaConfig{
		Enabled: true,
		Mode:    domain.QuotaModePoints,
		Target:  50,
		Penalty: 25,
	}
	state.DailyQuotaDay = domain.DailyQuotaDay{
		Date:     time.Date(2026, 7, 1, 0, 0, 0, 0, time.UTC),
		Progress: 10,
		Met:      false,
	}

	saved := 0
	m := sizedClockWH(t, state, clock, 100, 38, func() error {
		saved++
		return nil
	})
	if state.Balance.Available != 75 {
		t.Fatalf("rollover penalty did not debit balance, got %d", state.Balance.Available)
	}
	if saved != 1 {
		t.Fatalf("quota rollover should autosave once, saw %d", saved)
	}
	if view := stripANSI(m.renderGoalList()); !strings.Contains(view, "Quota missed yesterday: -25 pts") {
		t.Fatalf("quota penalty notice missing\n%s", view)
	}

	m = key(m, "l")
	if view := stripANSI(m.renderGoalList()); strings.Contains(view, "Quota missed yesterday") {
		t.Fatalf("quota penalty notice should dismiss on the next keypress\n%s", view)
	}
	if records := state.EnsureQuotaDay(clock.Now()); len(records) != 0 {
		t.Fatalf("quota penalty should appear only once, got %v", records)
	}
}

func TestGoalsHomeQuotaMenuTogglesOnlyFromHubAndEscCollapsesInOrder(t *testing.T) {
	clock := domain.NewFakeClock(time.Date(2026, 7, 2, 9, 0, 0, 0, time.UTC))
	state := stateWithGoals(t, "Fit")
	if err := state.ConfigureDailyQuota(domain.QuotaModePoints, 20, 0, clock.Now()); err != nil {
		t.Fatal(err)
	}
	state.DailyQuotaDay.Progress = 5
	m := sizedClockWH(t, state, clock, 100, 38, func() error { return nil })

	m = key(m, "m")
	if m.quotaMenu != nil {
		t.Fatal("m on Goal list focus should not open quota menu")
	}
	m = key(m, "l")
	m = key(m, "m")
	if m.quotaMenu == nil {
		t.Fatal("m on quota hub focus should open quota menu")
	}
	if view := stripANSI(m.renderGoalList()); !strings.Contains(view, "Set Quota") || strings.Contains(view, "5/20 pts") {
		t.Fatalf("open menu should replace progress content\n%s", view)
	}
	m = special(m, tea.KeyEnter)
	if m.quotaMenu == nil || m.quotaMenu.expanded != int(quotaMenuSetQuota) {
		t.Fatalf("Enter should expand selected section, menu=%+v", m.quotaMenu)
	}
	m = special(m, tea.KeyEsc)
	if m.quotaMenu == nil || m.quotaMenu.expanded != -1 {
		t.Fatalf("first Esc should collapse expanded section, menu=%+v", m.quotaMenu)
	}
	m = special(m, tea.KeyEsc)
	if m.quotaMenu != nil {
		t.Fatalf("second Esc should close menu, menu=%+v", m.quotaMenu)
	}
	if view := stripANSI(m.renderGoalList()); !strings.Contains(view, "5/20 pts") {
		t.Fatalf("closed menu should return to progress view\n%s", view)
	}
}

func TestGoalsHomeQuotaMenuEnterOnUnconfiguredPromptOpens(t *testing.T) {
	state := stateWithGoals(t, "Fit")
	m := sizedClockWH(t, state, domain.RealClock{}, 100, 38, func() error { return nil })

	m = key(m, "l")
	m = special(m, tea.KeyEnter)
	if m.quotaMenu == nil {
		t.Fatal("Enter on unconfigured quota prompt should open quota menu")
	}
	if view := stripANSI(m.renderGoalList()); !strings.Contains(view, "Set Quota") {
		t.Fatalf("quota menu did not render after prompt Enter\n%s", view)
	}
}

func TestGoalsHomeQuotaMenuConfiguresQuotaAndPenalty(t *testing.T) {
	clock := domain.NewFakeClock(time.Date(2026, 7, 2, 9, 0, 0, 0, time.UTC))
	state := stateWithGoals(t, "Fit")
	saved := 0
	m := sizedClockWH(t, state, clock, 100, 38, func() error { saved++; return nil })

	m = key(m, "l")
	m = key(m, "m")
	m = special(m, tea.KeyEnter)
	m = special(m, tea.KeyRight)
	m = key(m, "10")
	m = special(m, tea.KeyEnter)
	if !state.DailyQuotaConfig.Enabled || state.DailyQuotaConfig.Mode != domain.QuotaModeTaskCount || state.DailyQuotaConfig.Target != 10 {
		t.Fatalf("quota config = %+v, want enabled task-count target 10", state.DailyQuotaConfig)
	}
	if saved != 1 {
		t.Fatalf("quota configure should autosave once, saw %d", saved)
	}

	m = key(m, "j")
	m = special(m, tea.KeyEnter)
	m = special(m, tea.KeyBackspace)
	m = key(m, "7")
	m = special(m, tea.KeyEnter)
	if state.DailyQuotaConfig.Penalty != 7 {
		t.Fatalf("quota penalty = %d, want 7", state.DailyQuotaConfig.Penalty)
	}
	if saved != 2 {
		t.Fatalf("penalty configure should autosave once, total saves %d", saved)
	}
}

func TestGoalsHomeQuotaMenuValidationErrorsDoNotSave(t *testing.T) {
	clock := domain.NewFakeClock(time.Date(2026, 7, 2, 9, 0, 0, 0, time.UTC))
	state := stateWithGoals(t, "Fit")
	saved := 0
	m := sizedClockWH(t, state, clock, 100, 38, func() error { saved++; return nil })

	m = key(m, "l")
	m = key(m, "m")
	m = special(m, tea.KeyEnter)
	m = key(m, "0")
	m = special(m, tea.KeyEnter)
	if state.DailyQuotaConfig.Enabled || saved != 0 {
		t.Fatalf("invalid quota target should not configure or save, config=%+v saves=%d", state.DailyQuotaConfig, saved)
	}
	if view := stripANSI(m.renderGoalList()); !strings.Contains(view, "target must be an integer >= 1") {
		t.Fatalf("target validation error missing\n%s", view)
	}

	m = special(m, tea.KeyBackspace)
	m = key(m, "5")
	m = special(m, tea.KeyEnter)
	m = key(m, "j")
	m = special(m, tea.KeyEnter)
	m = special(m, tea.KeyBackspace)
	m = key(m, "-1")
	m = special(m, tea.KeyEnter)
	if state.DailyQuotaConfig.Penalty != 0 || saved != 1 {
		t.Fatalf("invalid penalty should not change penalty or save again, config=%+v saves=%d", state.DailyQuotaConfig, saved)
	}
	if view := stripANSI(m.renderGoalList()); !strings.Contains(view, "penalty must be an integer >= 0") {
		t.Fatalf("penalty validation error missing\n%s", view)
	}
}

func TestGoalsHomeQuotaMenuResetPointsShowsEscrowGuard(t *testing.T) {
	clock := domain.NewFakeClock(time.Date(2026, 7, 2, 9, 0, 0, 0, time.UTC))
	state := stateWithGoals(t, "Fit")
	if err := state.ConfigureDailyQuota(domain.QuotaModePoints, 20, 0, clock.Now()); err != nil {
		t.Fatal(err)
	}
	state.Balance = domain.Balance{Available: 50, Escrowed: 10}
	saved := 0
	m := sizedClockWH(t, state, clock, 100, 38, func() error { saved++; return nil })

	m = key(m, "l")
	m = key(m, "m")
	m = key(m, "j")
	m = key(m, "j")
	m = special(m, tea.KeyEnter)
	m = special(m, tea.KeyLeft)
	m = special(m, tea.KeyEnter)
	if state.Balance.Available != 50 || saved != 0 {
		t.Fatalf("blocked reset changed balance or saved, balance=%+v saves=%d", state.Balance, saved)
	}
	if m.quotaMenu == nil || !strings.Contains(m.quotaMenu.err, "cannot reset available points while escrow is open") {
		t.Fatalf("reset guard error missing, menu=%+v", m.quotaMenu)
	}

	state.Balance.Escrowed = 0
	m = special(m, tea.KeyEnter)
	if state.Balance.Available != 0 {
		t.Fatalf("reset after escrow clears left Available=%d, want 0", state.Balance.Available)
	}
	if saved != 1 {
		t.Fatalf("successful reset should autosave once, saw %d", saved)
	}
}

func TestGoalsHomeQuotaMenuDisableQuotaReturnsToPrompt(t *testing.T) {
	clock := domain.NewFakeClock(time.Date(2026, 7, 2, 9, 0, 0, 0, time.UTC))
	state := stateWithGoals(t, "Fit")
	if err := state.ConfigureDailyQuota(domain.QuotaModeTaskCount, 3, 5, clock.Now()); err != nil {
		t.Fatal(err)
	}
	saved := 0
	m := sizedClockWH(t, state, clock, 100, 38, func() error { saved++; return nil })

	m = key(m, "l")
	m = key(m, "m")
	m = key(m, "j")
	m = key(m, "j")
	m = key(m, "j")
	m = special(m, tea.KeyEnter)
	m = special(m, tea.KeyRight)
	m = special(m, tea.KeyEnter)
	if state.DailyQuotaConfig.Enabled || !state.DailyQuotaDay.Date.IsZero() {
		t.Fatalf("Disable Quota left state active: config=%+v day=%+v", state.DailyQuotaConfig, state.DailyQuotaDay)
	}
	if m.quotaMenu != nil {
		t.Fatalf("Disable Quota should close menu, menu=%+v", m.quotaMenu)
	}
	if saved != 1 {
		t.Fatalf("Disable Quota should autosave once, saw %d", saved)
	}
	if view := stripANSI(m.renderGoalList()); !strings.Contains(view, "press m to configure") {
		t.Fatalf("disabled quota should return to off prompt\n%s", view)
	}
}

func TestGoalsHomeLogoPaneReachesFullSquareAtComfortSize(t *testing.T) {
	state := stateWithGoals(t, "Fit", "Ship")
	m := sizedClockWH(t, state, domain.RealClock{}, 90, 40, func() error { return nil })
	left := titleStyle.Render("Goals") + "\n\n" + m.renderGoalTable(state.ListGoals(), 0)
	_, rightW := goalHomeSplitWidths(m.innerBodyWidth(), goalHomePaneWidth(left))

	logo := stripANSI(renderGoalLogoPane(rightW, m.innerBodyHeight()))
	lines := strings.Split(logo, "\n")

	if len(lines) != 24 {
		t.Fatalf("90x40 logo square height = %d, want 24\n%s", len(lines), logo)
	}
	for i, line := range lines {
		if got := lipgloss.Width(line); got != rightW {
			t.Fatalf("90x40 logo line %d width = %d, want right pane width %d\n%s", i, got, rightW, logo)
		}
	}
	if !strings.Contains(logo, "##") || !strings.Contains(logo, "-") {
		t.Fatalf("24x24 logo crop should keep recognizable artwork\n%s", logo)
	}
}

func TestGoalsHomeLogoPaneAppliesPerCellColor(t *testing.T) {
	withANSI256(t)
	raw := renderGoalLogoPane(24, 24)
	if raw == "" {
		t.Fatal("expected colored logo pane output")
	}
	if raw == stripANSI(raw) {
		t.Fatalf("logo pane should carry ANSI color codes\n%s", raw)
	}
}

func TestGoalsHomeLogoPaneShowsRecognizableSquareAtTarget(t *testing.T) {
	state := stateWithGoals(t, "Get fit", "Ship the app")
	m := sizedClockWH(t, state, domain.RealClock{}, 80, 38, func() error { return nil })
	left := titleStyle.Render("Goals") + "\n\n" + m.renderGoalTable(state.ListGoals(), 0)
	_, rightW := goalHomeSplitWidths(m.innerBodyWidth(), goalHomePaneWidth(left))

	logo := stripANSI(renderGoalLogoPane(rightW, m.innerBodyHeight()))
	if logo == "" {
		t.Fatalf("80x38 should show the logo when side >= %d; right pane width = %d", minSquareSide, rightW)
	}
	lines := strings.Split(logo, "\n")
	if len(lines) < minSquareSide {
		t.Fatalf("80x38 logo height = %d, want at least %d\n%s", len(lines), minSquareSide, logo)
	}
	for i, line := range lines {
		if got := lipgloss.Width(line); got != len(lines) {
			t.Fatalf("80x38 logo line %d width = %d, want square side %d\n%s", i, got, len(lines), logo)
		}
	}
	if !strings.Contains(logo, "##") || !strings.Contains(logo, "-") {
		t.Fatalf("80x38 logo crop should keep recognizable artwork\n%s", logo)
	}
}

func TestGoalsHomeMinimumHeightHidesLogoAndUsesFullWidthList(t *testing.T) {
	state := stateWithGoals(t, "Build the weekly planning system", "Maintain household routines")
	m := sizedClockWH(t, state, domain.RealClock{}, 80, 24, func() error { return nil })
	view := stripANSI(m.renderGoalList())
	lines := strings.Split(view, "\n")

	if len(lines) == 0 || lipgloss.Width(lines[0]) != m.innerBodyWidth() {
		t.Fatalf("80x24 hidden-logo fallback should give Goals list full body width\n%s", view)
	}
	if strings.Contains(view, "++++++##") || strings.Contains(view, "#+.-##") {
		t.Fatalf("80x24 should hide the logo when the square side is below %d\n%s", minSquareSide, view)
	}
}

func TestGoalsHomeManyGoalsStillShowsSquareLogo(t *testing.T) {
	state := stateWithGoals(t,
		"One", "Two", "Three", "Four", "Five", "Six", "Seven", "Eight",
		"Nine", "Ten", "Eleven", "Twelve",
	)

	m := sizedClockWH(t, state, domain.RealClock{}, 80, 38, func() error { return nil })
	view := stripANSI(m.renderGoalList())

	if !strings.Contains(view, "One") || !strings.Contains(view, "Twelve") {
		t.Errorf("Goals list should remain primary with many Goals\n%s", view)
	}
	if showGoalLogoPane {
		if !strings.Contains(view, "##") || !strings.Contains(view, "-") {
			t.Fatalf("12+ Goals at 80x38 should not hide the logo due to row count\n%s", view)
		}
	} else if strings.Contains(view, "#+.-##") {
		t.Fatalf("logo pane is disabled; emblem should not appear in Goals home view\n%s", view)
	}
}

func TestOnboardingUsesGoalsHomeHorizontalSplit(t *testing.T) {
	m := sizedClockWH(t, domain.NewState(), domain.RealClock{}, 80, 38, func() error { return nil })
	view := stripANSI(m.renderOnboarding())
	lines := strings.Split(view, "\n")

	if len(lines) == 0 || !strings.HasPrefix(lines[0], "Welcome to Winglet Terminal") {
		t.Fatalf("onboarding heading should be left-bound at column 0\n%s", view)
	}
	if got := lipgloss.Width(lines[0]); got != m.innerBodyWidth() {
		t.Fatalf("onboarding split row width = %d, want inner body width %d\n%s", got, m.innerBodyWidth(), view)
	}
	for _, want := range []string{"Every Task ladders up to a Goal", "Goal:"} {
		if !strings.Contains(view, want) {
			t.Errorf("onboarding split missing %q\n%s", want, view)
		}
	}

	wide := sizedClockWH(t, domain.NewState(), domain.RealClock{}, 90, 38, func() error { return nil })
	wideView := stripANSI(wide.renderOnboarding())
	if showGoalLogoPane {
		if !strings.Contains(wideView, "##") || !strings.Contains(wideView, "-") {
			t.Fatalf("onboarding should show the square logo when horizontal space allows\n%s", wideView)
		}
	} else if strings.Contains(wideView, "#+.-##") {
		t.Fatalf("logo pane is disabled; emblem should not appear in onboarding view\n%s", wideView)
	}
}

func TestGoalsHomeLogoOutputIsStaticAcrossBackgroundFrames(t *testing.T) {
	state := stateWithGoals(t, "Get fit", "Ship the app")
	m := sizedClockWH(t, state, domain.RealClock{}, 80, 38, func() error { return nil })

	before := m.renderGoalList()
	m.backgroundFrame += 7
	after := m.renderGoalList()

	if before != after {
		t.Fatalf("Goals home logo output should not change with background frames\nbefore:\n%s\nafter:\n%s", before, after)
	}
}

func TestOnboardingShownWhenNoGoals(t *testing.T) {
	view := sized(t, domain.NewState(), func() error { return nil }).View()
	for _, want := range []string{"Welcome to Winglet Terminal", "Goal:", "enter: create"} {
		if !strings.Contains(view, want) {
			t.Errorf("onboarding view missing %q\n%s", want, view)
		}
	}
}

func TestOnboardingCreatesGoalAndLandsOnList(t *testing.T) {
	saved := false
	m := sized(t, domain.NewState(), func() error { saved = true; return nil })

	m = key(m, "Get fit")
	m = special(m, tea.KeyEnter)

	if !saved {
		t.Error("creating the first Goal did not autosave")
	}
	if m.inputMode != inputNone {
		t.Errorf("after onboarding, inputMode = %v, want inputNone", m.inputMode)
	}
	if got := m.state.ListGoals(); len(got) != 1 || got[0].Title != "Get fit" {
		t.Errorf("Goal not created: %+v", got)
	}
	view := m.View()
	if !strings.Contains(view, "Get fit") || strings.Contains(view, "Welcome to Winglet Terminal") {
		t.Errorf("did not land on the Goal list\n%s", view)
	}
}

func TestNewGoalWithN(t *testing.T) {
	saved := false
	m := sized(t, stateWithGoals(t, "Get fit"), func() error { saved = true; return nil })

	m = key(m, "n")
	if m.inputMode != inputNewGoal {
		t.Fatalf("`n` did not open the new-goal capture: %v", m.inputMode)
	}
	m = key(m, "Ship the app")
	m = special(m, tea.KeyEnter)

	if !saved {
		t.Error("creating a Goal with `n` did not autosave")
	}
	if got := m.state.ListGoals(); len(got) != 2 || got[1].Title != "Ship the app" {
		t.Errorf("Goal not appended: %+v", got)
	}
	if !strings.Contains(m.View(), "Ship the app") {
		t.Errorf("new Goal not shown in the list\n%s", m.View())
	}
}

func TestNewGoalEscCancels(t *testing.T) {
	m := sized(t, stateWithGoals(t, "Get fit"), func() error { return nil })

	m = key(m, "n")
	m = key(m, "throwaway")
	m = special(m, tea.KeyEsc)

	if m.inputMode != inputNone {
		t.Errorf("Esc did not cancel the capture: %v", m.inputMode)
	}
	if got := m.state.ListGoals(); len(got) != 1 {
		t.Errorf("Esc should not create a Goal, got %+v", got)
	}
}

func TestDrillInAndEscReturns(t *testing.T) {
	state := stateWithGoals(t, "Get fit")
	goal := state.ListGoals()[0]
	dl, _ := domain.AnchorDeadline(domain.RealClock{}.Now(), 3, nil)
	if _, err := state.AddTask(goal.ID, "Buy running shoes",
		domain.TaskDrivers{Importance: 4, Complexity: 2}, dl, domain.RealClock{}); err != nil {
		t.Fatal(err)
	}

	m := sized(t, state, func() error { return nil })
	m = special(m, tea.KeyEnter) // drill into the selected Goal

	if m.depth() != 2 {
		t.Fatalf("Enter did not drill in: depth = %d", m.depth())
	}
	view := m.View()
	for _, want := range []string{"Get fit", "Buy running shoes", "esc: back"} {
		if !strings.Contains(view, want) {
			t.Errorf("Goal screen missing %q\n%s", want, view)
		}
	}

	m = special(m, tea.KeyEsc)
	if m.depth() != 1 {
		t.Errorf("Esc did not return to the list: depth = %d", m.depth())
	}
}

func TestDrillInEmptyGoalShowsEmptyState(t *testing.T) {
	m := sized(t, stateWithGoals(t, "Get fit"), func() error { return nil })
	m = special(m, tea.KeyEnter)
	for _, want := range []string{"General", "Project / Task", "Category", "Due in", "Pts", "Wager", "0%"} {
		if !strings.Contains(m.View(), want) {
			t.Errorf("empty Goal overview missing %q\n%s", want, m.View())
		}
	}
}

// TestCreateFromGoalHappyPath covers the in-goal Create tab and a full chat-style
// creation into the default General Project: switching to Create starts with the
// Project picker, then the unchanged Title -> Importance -> Complexity -> Deadline
// questionnaire, and confirming freezes the points through AddTask.
func TestCreateFromGoalHappyPath(t *testing.T) {
	saved := false
	state := stateWithGoals(t, "Get fit")
	goal := state.ListGoals()[0]
	general, ok := state.GeneralProjectForGoal(goal.ID)
	if !ok {
		t.Fatal("General Project missing")
	}
	m := sized(t, state, func() error { saved = true; return nil })

	m = special(m, tea.KeyEnter) // drill into Get fit (Overview)
	m = key(m, "2")              // switch to the Create tab
	if m.wsTab != wsCreate {
		t.Fatal("key 2 inside a Goal did not open the Create tab")
	}
	if m.create == nil || m.create.step != createProject {
		t.Fatalf("the Create flow should start on the Project picker")
	}
	if view := m.View(); !strings.Contains(view, "Choose Project") || !strings.Contains(view, "General") {
		t.Fatalf("Create Project picker missing General default\n%s", view)
	}

	m = special(m, tea.KeyEnter) // accept General

	m = typeCreateField(m, "Buy shoes") // title
	m = typeCreateField(m, "4")         // importance (1–5)
	m = typeCreateField(m, "2")         // complexity (1–5)
	m = typeCreateField(m, "3")         // due in 3 days (mandatory)
	if m.create.step != createConfirm {
		t.Fatalf("after the four fields the flow should be on confirm, got %v", m.create.step)
	}
	m = special(m, tea.KeyEnter) // confirm → create

	if !saved {
		t.Error("creating a Task did not autosave")
	}
	tasks := state.ListTasks()
	if len(tasks) != 1 {
		t.Fatalf("want 1 task created, got %d", len(tasks))
	}
	got := tasks[0]
	gotGoal, ok := state.GoalForTask(got)
	if got.Title != "Buy shoes" || !ok || gotGoal.ID != goal.ID || got.ProjectID != general.ID {
		t.Errorf("task title/goal wrong: %+v", got)
	}
	if got.Importance != 4 || got.Complexity != 2 {
		t.Errorf("drivers not collected through the Create flow: %+v", got)
	}
	// Frozen Base Points = Importance × Complexity = 4 × 2 = 8 (ADR-0010).
	if got.Points != 8 {
		t.Errorf("frozen points = %d, want 8", got.Points)
	}
	if m.create == nil || m.create.step != createProject {
		t.Error("the flow should reset to the Project picker after creating")
	}
	openPane := stripANSI(m.renderCreateOpenTasksPane(goal.ID, 80, 20))
	matrixPane := stripANSI(m.renderCreateMatrixPane(goal.ID, 80, 20))
	if !strings.Contains(openPane, "Buy shoes") {
		t.Errorf("new task not shown immediately in the Create open-task list\n%s", openPane)
	}
	if !strings.Contains(matrixPane, "(1)") || strings.Contains(matrixPane, "Legend:") {
		t.Errorf("new task not plotted immediately on the Create matrix graph\n%s", matrixPane)
	}
	if totals := m.analyticsTotals(goal.ID); totals.open != 1 || totals.total != 1 {
		t.Errorf("analytics totals after Create = %+v, want open=1 total=1", totals)
	}
	m.setWorkspaceTab(wsOverview, goal.ID)
	if view := m.View(); !strings.Contains(view, "General") || !strings.Contains(view, "Buy shoes") {
		t.Errorf("new task not shown under General in the Overview accordion\n%s", view)
	}
}

func TestCreateCanFileTaskUnderUserProject(t *testing.T) {
	clock := domain.NewFakeClock(time.Date(2026, 6, 29, 9, 0, 0, 0, time.UTC))
	state := stateWithGoals(t, "Get fit")
	goal := state.ListGoals()[0]
	project, err := state.AddProject(goal.ID, "Release", "Career", clock)
	if err != nil {
		t.Fatal(err)
	}
	m := sizedClockWH(t, state, clock, 90, 40, func() error { return nil })

	m = special(m, tea.KeyEnter) // Goal workspace
	m = key(m, "2")              // Create tab, Project picker
	m = key(m, "j")              // Release (General is preselected first)
	m = special(m, tea.KeyEnter)
	if m.create == nil || m.create.step != createTitle || m.create.projectID != project.ID {
		t.Fatalf("Project picker did not choose Release: %+v", m.create)
	}
	if view := m.View(); !strings.Contains(view, "Project: Release") || !strings.Contains(view, "[Career]") {
		t.Fatalf("chosen Project header missing title/category\n%s", view)
	}

	m = typeCreateField(m, "Ship slice")
	m = typeCreateField(m, "5")
	m = typeCreateField(m, "3")
	m = typeCreateField(m, "2")
	m = special(m, tea.KeyEnter)

	tasks := state.ListTasks()
	if len(tasks) != 1 {
		t.Fatalf("want 1 task, got %d", len(tasks))
	}
	if tasks[0].ProjectID != project.ID {
		t.Fatalf("task ProjectID = %d, want %d", tasks[0].ProjectID, project.ID)
	}
	m.setWorkspaceTab(wsOverview, goal.ID)
	view := m.View()
	if !strings.Contains(view, "Release") || !strings.Contains(view, "Ship slice") {
		t.Fatalf("task not shown under user Project in Overview accordion\n%s", view)
	}
}

func TestCreateOpenTasksAndMatrixFollowConfirmedProjectScope(t *testing.T) {
	clock := domain.NewFakeClock(time.Date(2026, 6, 29, 9, 0, 0, 0, time.UTC))
	state := stateWithGoals(t, "Get fit")
	goal := state.ListGoals()[0]
	general, ok := state.GeneralProjectForGoal(goal.ID)
	if !ok {
		t.Fatal("General Project missing")
	}
	release, err := state.AddProject(goal.ID, "Release", "Career", clock)
	if err != nil {
		t.Fatal(err)
	}
	deadline, _ := domain.AnchorDeadline(clock.Now(), 3, nil)
	if _, err := state.AddTask(general.ID, "Gen", domain.TaskDrivers{Importance: 4, Complexity: 2}, deadline, clock); err != nil {
		t.Fatal(err)
	}
	if _, err := state.AddTask(release.ID, "Rel", domain.TaskDrivers{Importance: 5, Complexity: 2}, deadline, clock); err != nil {
		t.Fatal(err)
	}
	m := sizedClockWH(t, state, clock, 130, 40, func() error { return nil })

	m = special(m, tea.KeyEnter) // Goal workspace
	m = key(m, "2")              // Create tab, Project picker
	table := stripANSI(m.renderCreateOpenTasksPane(goal.ID, 90, 20))
	matrixPane := stripANSI(m.renderCreateMatrixPane(goal.ID, 90, 20))
	for _, want := range []string{"[General] Gen", "[Release] Rel"} {
		if !strings.Contains(table, want) {
			t.Fatalf("Goal-wide Create table missing %q\n%s", want, table)
		}
	}
	for _, want := range []string{"(1)", "(2)"} {
		if !strings.Contains(matrixPane, want) {
			t.Fatalf("Goal-wide Create matrix missing marker %q\n%s", want, matrixPane)
		}
	}

	m = key(m, "j") // Move picker cursor to Release; this must not scope yet.
	table = stripANSI(m.renderCreateOpenTasksPane(goal.ID, 90, 20))
	matrixPane = stripANSI(m.renderCreateMatrixPane(goal.ID, 90, 20))
	if !strings.Contains(table, "[General] Gen") || !strings.Contains(table, "[Release] Rel") ||
		!strings.Contains(matrixPane, "(1)") || !strings.Contains(matrixPane, "(2)") {
		t.Fatalf("picker cursor changed scope before Enter\ntable:\n%s\nmatrix:\n%s", table, matrixPane)
	}

	m = special(m, tea.KeyEnter) // Confirm Release.
	table = stripANSI(m.renderCreateOpenTasksPane(goal.ID, 90, 20))
	matrixPane = stripANSI(m.renderCreateMatrixPane(goal.ID, 90, 20))
	if strings.Contains(table, "Gen") || strings.Contains(matrixPane, "(2)") {
		t.Fatalf("Project-scoped Create panes leaked General task\ntable:\n%s\nmatrix:\n%s", table, matrixPane)
	}
	if !strings.Contains(table, "Rel") || strings.Contains(table, "[Release]") || !strings.Contains(matrixPane, "(1)") {
		t.Fatalf("Project-scoped Create panes missing title-only Release task\ntable:\n%s\nmatrix:\n%s", table, matrixPane)
	}

	m = special(m, tea.KeyEsc) // Back to picker; scope returns Goal-wide.
	table = stripANSI(m.renderCreateOpenTasksPane(goal.ID, 90, 20))
	if !strings.Contains(table, "[General] Gen") || !strings.Contains(table, "[Release] Rel") {
		t.Fatalf("Esc back to picker did not restore Goal-wide scope\n%s", table)
	}
}

func TestGoalListTNoLongerStartsTaskCreation(t *testing.T) {
	state := stateWithGoals(t, "Get fit", "Ship the app")
	m := sized(t, state, func() error { return nil })

	before := m.View()
	m = key(m, "t")
	if m.depth() != 1 || m.inputMode != inputNone || len(state.ListTasks()) != 0 {
		t.Fatalf("global t should be a no-op, depth=%d inputMode=%v tasks=%d", m.depth(), m.inputMode, len(state.ListTasks()))
	}
	if strings.Contains(m.renderHint(120), "t: new task") {
		t.Fatalf("Goal-list hint still advertises global task creation: %s", m.renderHint(120))
	}
	if strings.Contains(m.View(), "Choose Project") || strings.Contains(m.View(), "New Task") || m.View() != before {
		t.Fatalf("global t changed the Goal list view\nbefore:\n%s\nafter:\n%s", before, m.View())
	}
}

// TestCreateSetsDeadline covers the mandatory relative deadline flowing through the
// chat flow to the Task: "5" anchors a deadline five days out, stored as an absolute
// instant.
func TestCreateSetsDeadline(t *testing.T) {
	clock := domain.NewFakeClock(time.Date(2026, 6, 29, 9, 0, 0, 0, time.UTC))
	state := stateWithGoals(t, "Get fit")
	m := sizedClock(t, state, clock, func() error { return nil })

	m = openCreate(m)
	m = typeCreateField(m, "Dated task")
	m = typeCreateField(m, "3")  // importance
	m = typeCreateField(m, "3")  // complexity
	m = typeCreateField(m, "5")  // due in 5 days
	m = special(m, tea.KeyEnter) // confirm → create

	tasks := state.ListTasks()
	if len(tasks) != 1 {
		t.Fatalf("want 1 task, got %d", len(tasks))
	}
	if tasks[0].DueDate == nil {
		t.Fatalf("deadline not applied: %+v", tasks[0].DueDate)
	}
	if days := domain.DaysUntil(*tasks[0].DueDate, clock.Now()); days != 5 {
		t.Errorf("deadline anchored %d days out, want 5", days)
	}
}

// TestCreateDailyLoadWarningThreshold covers the soft Daily Load guard surviving in
// the chat flow: the 7th Task on a due-day creates without warning, the 8th warns
// (naming the day and Goal) but is still created. After the first creation the flow
// has reset, so the second Task is typed straight away without re-opening Create.
func TestCreateDailyLoadWarningThreshold(t *testing.T) {
	clock := domain.NewFakeClock(time.Date(2026, 6, 29, 9, 0, 0, 0, time.UTC))
	state := stateWithGoals(t, "Get fit")
	for i := 0; i < 6; i++ {
		addTask(t, state, "Seed task", domain.TaskDrivers{Importance: 3, Complexity: 3}, clock)
	}
	m := sizedClock(t, state, clock, func() error { return nil })

	m = openCreate(m)
	m = typeCreateField(m, "Seventh task")
	m = typeCreateField(m, "3")  // importance
	m = typeCreateField(m, "3")  // complexity
	m = typeCreateField(m, "3")  // due in 3 days
	m = special(m, tea.KeyEnter) // create the 7th
	if len(state.ListTasks()) != 7 {
		t.Fatalf("7th task was not created, got %d tasks", len(state.ListTasks()))
	}
	if strings.Contains(m.View(), "Daily Load") {
		t.Errorf("post-create view for the 7th task should not warn\n%s", m.View())
	}

	m = special(m, tea.KeyEnter) // accept General again after the flow reset
	m = typeCreateField(m, "Eighth task")
	m = typeCreateField(m, "3")
	m = typeCreateField(m, "3")
	m = typeCreateField(m, "3")
	m = special(m, tea.KeyEnter) // create the 8th
	if len(state.ListTasks()) != 8 {
		t.Fatalf("8th task should still be created, got %d tasks", len(state.ListTasks()))
	}
	view := m.View()
	for _, want := range []string{"Daily Load", "2026-07-02", "Get fit"} {
		if !strings.Contains(view, want) {
			t.Fatalf("8th-task warning missing %q\n%s", want, view)
		}
	}
}

// TestCreateRejectsBadDeadlineInline covers inline validation: a non-numeric
// deadline is rejected via render.ParseRelativeDeadline, blocks advancing, and
// creates nothing.
func TestCreateRejectsBadDeadlineInline(t *testing.T) {
	state := stateWithGoals(t, "Get fit")
	m := sized(t, state, func() error { return nil })

	m = openCreate(m)
	m = typeCreateField(m, "Task")
	m = typeCreateField(m, "3") // importance
	m = typeCreateField(m, "3") // complexity
	m = key(m, "not-a-number")
	m = special(m, tea.KeyEnter) // submit the deadline → rejected

	if m.create == nil {
		t.Fatal("a bad deadline should not leave the Create flow")
	}
	if m.create.step != createDeadline {
		t.Error("a bad deadline should keep the flow on the deadline field")
	}
	if view := m.renderCreate(state.ListGoals()[0].ID); !strings.Contains(view, "days must be") {
		t.Errorf("inline deadline error not shown\n%s", view)
	}
	if len(state.ListTasks()) != 0 {
		t.Error("a blocked submit should not create a task")
	}
}

// TestCreateRejectsDeadlineBeyondHorizon covers the hard horizon at creation: a
// deadline more than 7 days out is rejected inline and nothing is created.
func TestCreateRejectsDeadlineBeyondHorizon(t *testing.T) {
	state := stateWithGoals(t, "Get fit")
	m := sized(t, state, func() error { return nil })

	m = openCreate(m)
	m = typeCreateField(m, "Task")
	m = typeCreateField(m, "3") // importance
	m = typeCreateField(m, "3") // complexity
	m = key(m, "8")             // beyond the 0–7 day Planning Horizon
	m = special(m, tea.KeyEnter)

	if m.create == nil || m.create.step != createDeadline {
		t.Fatal("an out-of-horizon deadline should keep the flow on the deadline field")
	}
	if len(state.ListTasks()) != 0 {
		t.Error("an out-of-horizon deadline should create no task")
	}
}

// TestCreateEscLeavesToOverview covers Esc on the first Create field returning to
// the Overview tab without creating anything and staying inside the workspace.
func TestCreateEscLeavesToOverview(t *testing.T) {
	state := stateWithGoals(t, "Get fit")
	m := sized(t, state, func() error { return nil })

	m = special(m, tea.KeyEnter) // drill in (depth 2, Overview)
	m = key(m, "2")              // Create tab, on the title field
	m = key(m, "Half-typed")     // type into the title
	m = special(m, tea.KeyEsc)   // Esc on the first field → back to Overview

	if m.wsTab != wsOverview {
		t.Errorf("Esc on the first Create field should return to Overview, got %v", m.wsTab)
	}
	if len(state.ListTasks()) != 0 {
		t.Error("leaving the Create flow should not create a task")
	}
	if m.depth() != 2 {
		t.Errorf("leaving Create should stay in the workspace, depth = %d", m.depth())
	}
}

// TestCreateEscStepsBack covers Esc on a later Create field returning to the
// previous field while preserving what was already entered.
func TestCreateEscStepsBack(t *testing.T) {
	state := stateWithGoals(t, "Get fit")
	m := sized(t, state, func() error { return nil })

	m = openCreate(m)
	m = typeCreateField(m, "Task") // accept the title → importance field
	if m.create.step != createImportance {
		t.Fatalf("expected to advance to the importance field")
	}

	m = special(m, tea.KeyEsc)
	if m.create == nil {
		t.Fatal("Esc on a later field should step back, not leave")
	}
	if m.create.step != createTitle {
		t.Errorf("Esc did not step back to the title field")
	}
	if m.create.input != "Task" {
		t.Errorf("the title buffer was lost on step-back: %q", m.create.input)
	}
}

// TestCreateInvalidThenValidField covers per-field validation: an out-of-range
// Importance re-prompts the same field without recording a score, and a corrected
// value then advances (Issue 028 acceptance: one invalid-then-valid field).
func TestCreateInvalidThenValidField(t *testing.T) {
	state := stateWithGoals(t, "Get fit")
	m := sized(t, state, func() error { return nil })

	m = openCreate(m)
	m = typeCreateField(m, "Task") // title accepted → importance

	m = key(m, "9")              // 9 is outside the 1–5 Likert range
	m = special(m, tea.KeyEnter) // rejected: stay on importance
	if m.create.step != createImportance {
		t.Fatalf("an invalid Importance should re-prompt the same field, got %v", m.create.step)
	}
	if m.create.importance != 0 {
		t.Errorf("an invalid Importance should not be recorded, got %d", m.create.importance)
	}
	if view := m.renderCreate(state.ListGoals()[0].ID); !strings.Contains(view, "1–5") {
		t.Errorf("inline Likert error not shown\n%s", view)
	}

	m = special(m, tea.KeyBackspace) // clear the bad "9"
	m = typeCreateField(m, "4")      // a valid value advances
	if m.create.step != createComplexity {
		t.Errorf("a valid Importance should advance to Complexity, got %v", m.create.step)
	}
	if m.create.importance != 4 {
		t.Errorf("importance not recorded: %d", m.create.importance)
	}
}

// TestCreateShowsOpenTasksAndMiniMatrix covers the Create tab's companion panes:
// the fused open-task table and graph-only mini-matrix.
func TestCreateShowsOpenTasksAndMiniMatrix(t *testing.T) {
	withANSI256(t)

	clock := domain.NewFakeClock(time.Date(2026, 6, 29, 9, 0, 0, 0, time.UTC))
	state := stateWithGoals(t, "Get fit")
	taskID := addTask(t, state, "Run 5k", domain.TaskDrivers{Importance: 4, Complexity: 2}, clock)
	m := sizedClock(t, state, clock, func() error { return nil })

	m = openCreate(m)
	view := m.renderCreate(state.ListGoals()[0].ID)
	for _, want := range []string{"Open tasks", "Status", "Name", "Due In", "Mk", "[To Do]", "Run 5k", "(1)", "Matrix", "Importance", "Urgency", "█ Schedule", "█ Drop"} {
		if !strings.Contains(view, want) {
			t.Errorf("Create right pane missing %q\n%s", want, view)
		}
	}
	plain := stripANSI(view)
	for _, removed := range []string{"EH Eval", "Points", "Legend:"} {
		if strings.Contains(plain, removed) {
			t.Fatalf("Create panes should not render %q\n%s", removed, view)
		}
	}
	if line := renderedLineContaining(t, view, "Run 5k"); !strings.Contains(line, "38;5;"+string(render.TaskStatusStyle(domain.LifecycleToDo).Foreground)) {
		t.Fatalf("Create Status cell should use TaskStatusChip colour\n%s", line)
	}
	if line := renderedLineContaining(t, view, "Run 5k"); !strings.Contains(line, "38;5;"+matrix.QuadrantTone(domain.QuadrantSchedule)) {
		t.Fatalf("Create row should include a quadrant flag in the Eisenhower palette\n%s", line)
	}
	if line := renderedLineContaining(t, view, "Run 5k"); !strings.Contains(line, "38;5;"+string(render.IdentityHue(0))) {
		t.Fatalf("Create Mk should use the Goal identity hue\n%s", line)
	}
	task, _ := state.TaskByID(taskID)
	name := m.createOpenTaskName(task, false, 20)
	if !strings.Contains(name, "38;5;"+string(render.DepthTone(render.DepthProject))) {
		t.Fatalf("unwagered Create title should use Project depth tone\n%s", name)
	}
	if strings.Contains(name, "38;5;"+string(render.IdentityHue(0))) {
		t.Fatalf("unwagered Create title should not use Goal identity hue\n%s", name)
	}
}

func TestCreateOpenTaskNameUsesWagerStyling(t *testing.T) {
	withANSI256(t)

	clock := domain.NewFakeClock(time.Date(2026, 6, 29, 9, 0, 0, 0, time.UTC))
	state := stateWithGoals(t, "Get fit")
	taskID := addTask(t, state, "Timed stake", domain.TaskDrivers{Importance: 4, Complexity: 2}, clock)
	state.Balance = domain.Balance{Available: 100}
	if _, err := state.PlaceTimeWager(taskID, 10, time.Hour, clock); err != nil {
		t.Fatal(err)
	}
	task, _ := state.TaskByID(taskID)
	m := sizedClock(t, state, clock, func() error { return nil })

	name := m.createOpenTaskName(task, false, 20)
	if !strings.Contains(stripANSI(name), "★ Timed stake") {
		t.Fatalf("Create title should include active Time wager marker\n%s", name)
	}
	if !strings.Contains(name, "38;5;"+string(render.FieldTone(render.FieldToneWager))) {
		t.Fatalf("Create wager title should use wager styling\n%s", name)
	}
}

func TestCreateOpenTasksOverflowCapsRowsButMatrixKeepsAllScopedTasks(t *testing.T) {
	clock := domain.NewFakeClock(time.Date(2026, 6, 29, 9, 0, 0, 0, time.UTC))
	state := stateWithGoals(t, "Get fit")
	for i := 1; i <= 5; i++ {
		addTask(t, state, fmt.Sprintf("Task %d", i), domain.TaskDrivers{Importance: 3, Complexity: 3}, clock)
	}
	goalID := state.ListGoals()[0].ID
	m := sizedClockWH(t, state, clock, 130, 40, func() error { return nil })
	m = special(m, tea.KeyEnter)
	m = key(m, "2")

	table := stripANSI(m.renderCreateOpenTasksPane(goalID, 90, 5))
	if !strings.Contains(table, "(+3 more)") {
		t.Fatalf("Create open-task overflow hint missing\n%s", table)
	}

	buckets := quadrantBucketsForTasks(m.createOpenTasks(goalID, 0, clock.Now()), clock.Now())
	if points := m.matrixPoints(buckets, clock.Now()); len(points) != 5 {
		t.Fatalf("Create matrix should still plot all scoped tasks, got %d points", len(points))
	}
}

func TestCreateOpenTasksShowsGroupedMatrixMarkerParity(t *testing.T) {
	clock := domain.NewFakeClock(time.Date(2026, 6, 29, 9, 0, 0, 0, time.UTC))
	state := stateWithGoals(t, "Get fit")
	for i := 1; i <= 6; i++ {
		addTask(t, state, fmt.Sprintf("Task %d", i), domain.TaskDrivers{Importance: 3, Complexity: 3}, clock)
	}
	goalID := state.ListGoals()[0].ID
	m := sizedClockWH(t, state, clock, 130, 40, func() error { return nil })
	m = special(m, tea.KeyEnter)
	m = key(m, "2")

	table := stripANSI(m.renderCreateOpenTasksPane(goalID, 90, 20))
	for i := 1; i <= 6; i++ {
		line := renderedPlainLineContaining(t, table, fmt.Sprintf("Task %d", i))
		if !strings.Contains(line, "(1+)") {
			t.Fatalf("grouped Create row should share graph marker (1+), got %q\n%s", line, table)
		}
	}
	graph := stripANSI(m.renderCreateMatrixPane(goalID, 90, 20))
	if !strings.Contains(graph, "(1+)") {
		t.Fatalf("Create graph missing grouped marker\n%s", graph)
	}
}

func TestCreateMatrixSplitsExactCoordinatePairAtStandardWidth(t *testing.T) {
	clock := domain.NewFakeClock(time.Date(2026, 6, 29, 9, 0, 0, 0, time.UTC))
	state := stateWithGoals(t, "Get fit")
	addTask(t, state, "Exact one", domain.TaskDrivers{Importance: 3, Complexity: 3}, clock)
	addTask(t, state, "Exact two", domain.TaskDrivers{Importance: 3, Complexity: 3}, clock)
	goalID := state.ListGoals()[0].ID
	m := sizedClockWH(t, state, clock, 80, 24, func() error { return nil })
	m = special(m, tea.KeyEnter)
	m = key(m, "2")

	_, _, matrixW := createColumnWidths(m.innerBodyWidth())
	graph := stripANSI(m.renderCreateMatrixPane(goalID, matrixW, m.innerBodyHeight()))
	if strings.Contains(graph, "(1+)") {
		t.Fatalf("Create exact pair should split, not group\n%s", graph)
	}
	for _, want := range []string{"(1)", "(2)"} {
		if !strings.Contains(graph, want) {
			t.Fatalf("Create exact pair missing split marker %q\n%s", want, graph)
		}
	}
}

func TestCreateTabThreeColumnLayoutAt80UsesGraphOnlyMatrix(t *testing.T) {
	clock := domain.NewFakeClock(time.Date(2026, 6, 29, 9, 0, 0, 0, time.UTC))
	state := stateWithGoals(t, "Get fit")
	addTask(t, state, "Run 5k", domain.TaskDrivers{Importance: 4, Complexity: 2}, clock)
	m := sizedClockWH(t, state, clock, 80, 24, func() error { return nil })

	m = openCreate(m)
	view := stripANSI(m.renderCreate(state.ListGoals()[0].ID))
	columns := renderedPlainLineContaining(t, view, "Project: General")
	chatIdx := requiredIndex(t, columns, "Project: General")
	openIdx := requiredIndex(t, columns, "Open tasks")
	matrixIdx := requiredIndex(t, columns, "Matrix")
	if !(chatIdx < openIdx && openIdx < matrixIdx) {
		t.Fatalf("Create columns not ordered chat/open/matrix in %q", columns)
	}

	graphLine := renderedPlainLineContaining(t, view, "Importance")
	if strings.Contains(graphLine, "Legend:") {
		t.Fatalf("80x24 Create matrix should not render a side legend, got %q", graphLine)
	}
	if strings.Contains(view, "Legend:") {
		t.Fatalf("80x24 Create matrix should render graph only\n%s", view)
	}
}

func TestCreateTabWideLayoutCapsChatAndKeepsGraphOnlyMatrix(t *testing.T) {
	clock := domain.NewFakeClock(time.Date(2026, 6, 29, 9, 0, 0, 0, time.UTC))
	state := stateWithGoals(t, "Get fit")
	addTask(t, state, "Run 5k", domain.TaskDrivers{Importance: 4, Complexity: 2}, clock)
	m := sizedClockWH(t, state, clock, 180, 40, func() error { return nil })

	m = openCreate(m)
	view := stripANSI(m.renderCreate(state.ListGoals()[0].ID))
	columns := renderedPlainLineContaining(t, view, "Project: General")
	assertOffset(t, columns, "Open tasks", createChatMaxWidth+createColumnGutterWidth)
	assertOffset(t, columns, "Matrix", createChatMaxWidth+createColumnGutterWidth+createOpenTasksWidth+createColumnGutterWidth)

	graphLine := renderedPlainLineContaining(t, view, "Importance")
	if strings.Contains(graphLine, "Legend:") || strings.Contains(view, "Legend:") {
		t.Fatalf("wide Create matrix should render graph only\n%s", view)
	}
}

func TestGoalListSelectionMoves(t *testing.T) {
	m := sized(t, stateWithGoals(t, "First", "Second", "Third"), func() error { return nil })

	if m.selected != 0 {
		t.Fatalf("initial selection = %d, want 0", m.selected)
	}
	m = key(m, "j")
	m = key(m, "j")
	if m.selected != 2 {
		t.Errorf("after two j: selected = %d, want 2", m.selected)
	}
	m = key(m, "j") // clamped at the bottom
	if m.selected != 2 {
		t.Errorf("j past the end: selected = %d, want 2", m.selected)
	}
	m = key(m, "k")
	if m.selected != 1 {
		t.Errorf("after k: selected = %d, want 1", m.selected)
	}

	// Enter drills into the selected (second) Goal.
	m = special(m, tea.KeyEnter)
	if !strings.Contains(m.View(), "Second") {
		t.Errorf("did not drill into the selected Goal\n%s", m.View())
	}
}

func TestTabSwitching(t *testing.T) {
	m := sized(t, stateWithGoals(t, "Get fit"), func() error { return nil })

	// Number keys jump directly to a tab.
	if got := key(m, "2").active; got != tabMatrix {
		t.Errorf("key 2: active = %v, want Matrix", got)
	}
	if got := key(m, "3").active; got != tabReview {
		t.Errorf("key 3: active = %v, want Review", got)
	}

	// Tab cycles forward and wraps; Shift+Tab goes back.
	fwd, _ := m.Update(tea.KeyMsg{Type: tea.KeyTab})
	if got := fwd.(model).active; got != tabMatrix {
		t.Errorf("tab: active = %v, want Matrix", got)
	}
	back, _ := m.Update(tea.KeyMsg{Type: tea.KeyShiftTab})
	if got := back.(model).active; got != tabReview {
		t.Errorf("shift+tab from Goals should wrap to Review, got %v", got)
	}

	if mv := key(m, "2").View(); !strings.Contains(mv, "Matrix") {
		t.Errorf("Matrix tab body missing title\n%s", mv)
	}
}

// TestMatrixTabShowsCoordinateGraph covers the global Matrix tab rendering the
// graph presentation while preserving the existing quadrant meanings in the
// legend.
func TestMatrixTabShowsCoordinateGraph(t *testing.T) {
	clock := domain.NewFakeClock(time.Date(2026, 6, 29, 9, 0, 0, 0, time.UTC))
	state := stateWithGoals(t, "Get fit")
	urgentID := addTask(t, state, "Urgent important",
		domain.TaskDrivers{Importance: 5, Complexity: 3}, clock)
	due := clock.Now()
	if err := state.SetTaskDueDate(urgentID, &due, clock); err != nil {
		t.Fatal(err)
	}
	lowID := addTask(t, state, "Low low",
		domain.TaskDrivers{Importance: 1, Complexity: 1}, clock)
	// Anchor the low task at the far edge of the horizon (7 days) for the least
	// urgent it can be: at the 7-day end the computed urgency floors to 1.0 →
	// coordinate 1, importance 1 → 1.
	lowDue, _ := domain.AnchorDeadline(clock.Now(), 7, nil)
	if err := state.SetTaskDueDate(lowID, &lowDue, clock); err != nil {
		t.Fatal(err)
	}

	m := sizedClockWH(t, state, clock, 90, 40, func() error { return nil })
	view := key(m, "2").View() // jump to the Matrix tab

	urgentTitle := truncate(fmt.Sprintf("#%d Urgent important", urgentID), matrixLegendTitleMax)
	for _, want := range []string{
		"Eisenhower Matrix", "Importance", "Urgency",
		"Do", "Schedule", "Delegate", "Drop",
		"(1)", "(2)", "Legend:", urgentTitle, "Low low",
		"0h", "183h",
	} {
		if !strings.Contains(view, want) {
			t.Errorf("Matrix tab missing %q\n%s", want, view)
		}
	}
	for _, removed := range []string{"U=", "I=", "⚑"} {
		if strings.Contains(view, removed) {
			t.Errorf("Matrix tab should not render %q in legend rows\n%s", removed, view)
		}
	}

	for _, removed := range []string{"15 pts", "1 pts", "7d 14:59"} {
		if strings.Contains(view, removed) {
			t.Errorf("Matrix tab should not render old legend content %q\n%s", removed, view)
		}
	}

	urgentLine := renderedPlainLineContaining(t, view, urgentTitle)
	urgentLine = urgentLine[requiredIndex(t, urgentLine, "(1)"):]
	for _, want := range []string{
		"(1)",
		urgentTitle,
		"0h",
	} {
		if !strings.Contains(urgentLine, want) {
			t.Fatalf("urgent legend row missing %q: %q", want, urgentLine)
		}
	}
	for _, removed := range []string{"pts", "Schedule", "Delegate", "Drop"} {
		if strings.Contains(urgentLine, removed) {
			t.Fatalf("urgent legend row should not contain %q: %q", removed, urgentLine)
		}
	}
	if !(requiredIndex(t, urgentLine, "(1)") <
		requiredIndex(t, urgentLine, urgentTitle) &&
		requiredIndex(t, urgentLine, urgentTitle) <
			requiredIndex(t, urgentLine, "0h")) {
		t.Fatalf("legend row columns are out of order: %q", urgentLine)
	}
}

func TestGlobalMatrixSideBySideAtTargetSize(t *testing.T) {
	clock := domain.NewFakeClock(time.Date(2026, 6, 29, 9, 0, 0, 0, time.UTC))
	state := stateWithGoals(t, "Get fit")
	addTask(t, state, "Target task",
		domain.TaskDrivers{Importance: 1, Complexity: 1}, clock)

	m := sizedClockWH(t, state, clock, 80, 38, func() error { return nil })
	if matrixLegendMinWidth != 40 {
		t.Fatalf("matrixLegendMinWidth = %d, want 40", matrixLegendMinWidth)
	}
	size, legendWidth, sideBySide := m.globalMatrixGraphLayout()
	if !sideBySide {
		t.Fatal("80x38 global Matrix should use side-by-side graph and legend")
	}
	if size.Width >= matrix.DefaultWidth {
		t.Fatalf("80x38 graph width = %d, want narrower than old %d-column canvas", size.Width, matrix.DefaultWidth)
	}
	if legendWidth < matrixLegendMinWidth {
		t.Fatalf("legend width = %d, want at least %d", legendWidth, matrixLegendMinWidth)
	}

	view := stripANSI(key(m, "2").View())
	line := renderedPlainLineContaining(t, view, "Importance")
	if !strings.Contains(line, "Legend:") {
		t.Fatalf("target Matrix did not render the legend beside the graph\n%s", view)
	}
}

func TestGlobalMatrixSideBySideExpandsAtComfortSize(t *testing.T) {
	clock := domain.NewFakeClock(time.Date(2026, 6, 29, 9, 0, 0, 0, time.UTC))
	state := stateWithGoals(t, "Get fit")
	addTask(t, state, "Comfort task",
		domain.TaskDrivers{Importance: 4, Complexity: 3}, clock)

	target := sizedClockWH(t, state, clock, 80, 38, func() error { return nil })
	targetSize, _, _ := target.globalMatrixGraphLayout()
	comfort := sizedClockWH(t, state, clock, 90, 40, func() error { return nil })
	comfortSize, legendWidth, sideBySide := comfort.globalMatrixGraphLayout()

	if !sideBySide {
		t.Fatal("90x40 global Matrix should keep the side legend")
	}
	if comfortSize.Width <= targetSize.Width {
		t.Fatalf("90x40 graph width = %d, want wider than 80x38 width %d", comfortSize.Width, targetSize.Width)
	}
	if legendWidth < matrixLegendMinWidth {
		t.Fatalf("90x40 legend width = %d, want usable side legend", legendWidth)
	}
	if line := renderedPlainLineContaining(t, stripANSI(key(comfort, "2").View()), "Importance"); !strings.Contains(line, "Legend:") {
		t.Fatalf("comfort Matrix did not keep side-by-side layout: %q", line)
	}
}

func TestGlobalMatrixMinimumSizeRemainsUsable(t *testing.T) {
	clock := domain.NewFakeClock(time.Date(2026, 6, 29, 9, 0, 0, 0, time.UTC))
	state := stateWithGoals(t, "Get fit")
	addTask(t, state, "Minimum task",
		domain.TaskDrivers{Importance: 1, Complexity: 1}, clock)

	m := sizedClockWH(t, state, clock, 80, 24, func() error { return nil })
	view := key(m, "2").View()

	for _, want := range []string{"Eisenhower Matrix", "Importance", "Urgency", "Legend:", "Minimum task"} {
		if !strings.Contains(view, want) {
			t.Errorf("80x24 Matrix missing %q\n%s", want, view)
		}
	}
	if strings.Contains(view, "compact matrix/list") {
		t.Errorf("80x24 Matrix should not render the compact fallback\n%s", view)
	}
}

func TestGlobalMatrixLegendOverflowCapsRowsButPlotsAllPoints(t *testing.T) {
	clock := domain.NewFakeClock(time.Date(2026, 6, 29, 9, 0, 0, 0, time.UTC))
	m := model{clock: clock}
	points := make([]matrixPoint, 0, 20)
	for i := 1; i <= 19; i++ {
		points = append(points, matrixPoint{
			Index:      i,
			Task:       domain.Task{ID: i, Title: fmt.Sprintf("Task %02d", i), Points: i},
			Quadrant:   domain.QuadrantDo,
			Urgency:    10,
			Importance: 10,
			Hue:        render.IdentityHue(0),
		})
	}
	points = append(points, matrixPoint{
		Index:      20,
		Task:       domain.Task{ID: 20, Title: "Task 20", Points: 20},
		Quadrant:   domain.QuadrantDo,
		Urgency:    95,
		Importance: 95,
		Hue:        render.IdentityHue(0),
	})

	view := stripANSI(m.renderMatrixGraphSideBySide(points, matrix.SizeFor(70, matrix.MinHeight), matrixLegendMinWidth, globalMatrixLegendOptions))

	if !strings.Contains(view, "+7 more open Tasks") {
		t.Fatalf("capped legend missing overflow summary\n%s", view)
	}
	if !strings.Contains(view, "█ Do · █ Schedule · █ Delegate · █ Drop") {
		t.Fatalf("capped legend should keep the quadrant key pinned\n%s", view)
	}
	if strings.Contains(view, "Task 20") {
		t.Fatalf("overflowed Task should not appear in the capped visible legend\n%s", view)
	}
	if !strings.Contains(view, "(20)") {
		t.Fatalf("overflowed Task marker should still be plotted on the graph\n%s", view)
	}
}

func TestMatrixGraphFrameIsFixedSize(t *testing.T) {
	m := model{}
	graph := m.renderMatrixGraph(nil)
	canvas := strings.Split(strings.SplitN(graph, "\n\n", 2)[0], "\n")
	size := matrix.Size{Width: matrix.DefaultWidth, Height: matrix.DefaultHeight}
	if len(canvas) != matrix.FrameHeight(size) {
		t.Fatalf("frame height = %d, want %d\n%s", len(canvas), matrix.FrameHeight(size), graph)
	}
	for i, line := range canvas {
		if got := lipgloss.Width(line); got != matrix.FrameWidth(size) {
			t.Fatalf("frame row %d width = %d, want %d\n%q", i, got, matrix.FrameWidth(size), line)
		}
	}
}

func TestMatrixGraphSplitsExactCoordinateCollisions(t *testing.T) {
	points := []matrixPoint{
		{
			Index:      1,
			Task:       domain.Task{ID: 101, Title: "Exact one", Points: 10},
			Quadrant:   domain.QuadrantDo,
			Urgency:    80,
			Importance: 80,
		},
		{
			Index:      2,
			Task:       domain.Task{ID: 102, Title: "Exact two", Points: 11},
			Quadrant:   domain.QuadrantDo,
			Urgency:    80,
			Importance: 80,
		},
	}

	graph := model{clock: domain.RealClock{}}.renderMatrixGraph(points)
	parts := strings.SplitN(graph, "\n\n", 2)
	if len(parts) != 2 {
		t.Fatalf("graph missing legend separator\n%s", graph)
	}
	canvas, legend := parts[0], parts[1]

	if strings.Contains(canvas, "(1+)") {
		t.Fatalf("two-point exact collision should split, not group\n%s", graph)
	}
	for _, want := range []string{"(1)", "(2)"} {
		if !strings.Contains(canvas, want) {
			t.Fatalf("exact collision missing split marker %q\n%s", want, graph)
		}
	}
	for _, want := range []string{"#101 Exact one", "#102 Exact two"} {
		if !strings.Contains(legend, want) {
			t.Errorf("legend missing collided Task %q\n%s", want, graph)
		}
	}
}

func TestMatrixGraphGroupsNearOverlappingMarkers(t *testing.T) {
	points := []matrixPoint{
		{
			Index:      1,
			Task:       domain.Task{ID: 101, Title: "Near one", Points: 10},
			Quadrant:   domain.QuadrantDo,
			Urgency:    60,
			Importance: 60,
		},
		{
			Index:      2,
			Task:       domain.Task{ID: 102, Title: "Near two", Points: 11},
			Quadrant:   domain.QuadrantDo,
			Urgency:    62,
			Importance: 60,
		},
	}

	graph := model{clock: domain.RealClock{}}.renderMatrixGraph(points)
	canvas := strings.SplitN(graph, "\n\n", 2)[0]

	if !strings.Contains(canvas, "(1+)") {
		t.Fatalf("near-overlap did not render a grouped marker\n%s", graph)
	}
	if strings.Contains(canvas, "(2)") {
		t.Fatalf("near-overlapped marker should be hidden behind grouped marker\n%s", graph)
	}
	for _, want := range []string{"#101 Near one", "#102 Near two"} {
		if !strings.Contains(graph, want) {
			t.Errorf("legend missing near-overlapped Task %q\n%s", want, graph)
		}
	}
}

func TestMatrixTabPlotsOnlyOpenTasks(t *testing.T) {
	clock := domain.NewFakeClock(time.Date(2026, 6, 29, 9, 0, 0, 0, time.UTC))
	state := stateWithGoals(t, "Get fit")
	addTask(t, state, "Open task",
		domain.TaskDrivers{Importance: 5, Complexity: 3}, clock)
	closedID := addTask(t, state, "Finished task",
		domain.TaskDrivers{Importance: 5, Complexity: 3}, clock)
	if err := state.StartTask(closedID, clock); err != nil {
		t.Fatal(err)
	}
	if err := state.FinishTask(closedID, clock); err != nil {
		t.Fatal(err)
	}

	m := sizedClockWH(t, state, clock, 90, 40, func() error { return nil })
	view := key(m, "2").View()

	if !strings.Contains(view, "Open task") {
		t.Errorf("open task missing from Matrix legend\n%s", view)
	}
	if strings.Contains(view, "Finished task") {
		t.Errorf("closed task should not appear in Matrix graph or legend\n%s", view)
	}
}

func TestMatrixShowsGraphForNarrowViewport(t *testing.T) {
	clock := domain.NewFakeClock(time.Date(2026, 6, 29, 9, 0, 0, 0, time.UTC))
	state := stateWithGoals(t, "Get fit")
	id := addTask(t, state, "Small screen task",
		domain.TaskDrivers{Importance: 5, Complexity: 3}, clock)
	due := clock.Now()
	if err := state.SetTaskDueDate(id, &due, clock); err != nil {
		t.Fatal(err)
	}

	m := sizedClockWH(t, state, clock, 60, 40, func() error { return nil })
	view := key(m, "2").View()

	for _, want := range []string{
		"Importance", "Urgency", "Small scree", "Do", "Schedule", "Delegate", "Drop", "0h",
	} {
		if !strings.Contains(view, want) {
			t.Errorf("narrow graph missing %q\n%s", want, view)
		}
	}
	if strings.Contains(view, "U=") || strings.Contains(view, "I=") {
		t.Errorf("narrow graph legend should not render coordinates\n%s", view)
	}
	if strings.Contains(view, "15 pts") || strings.Contains(view, "00:00") {
		t.Errorf("narrow graph legend should not render old v1 content\n%s", view)
	}
	if strings.Contains(view, "compact matrix/list") {
		t.Errorf("narrow viewport should not render the compact fallback\n%s", view)
	}
}

func TestMatrixShowsGraphForShortViewport(t *testing.T) {
	clock := domain.NewFakeClock(time.Date(2026, 6, 29, 9, 0, 0, 0, time.UTC))
	state := stateWithGoals(t, "Get fit")
	addTask(t, state, "Short screen task",
		domain.TaskDrivers{Importance: 1, Complexity: 1}, clock)

	m := sizedClockWH(t, state, clock, 90, 24, func() error { return nil })
	view := key(m, "2").View()

	for _, want := range []string{"Importance", "Urgency", "Short scree", "Legend:"} {
		if !strings.Contains(view, want) {
			t.Errorf("short graph missing %q\n%s", want, view)
		}
	}
	if strings.Contains(view, "compact matrix/list") {
		t.Errorf("short viewport should not render the compact fallback\n%s", view)
	}
}

func TestGlobalMatrixGraphIncludesAllGoalsInNarrowViewport(t *testing.T) {
	clock := domain.NewFakeClock(time.Date(2026, 6, 29, 9, 0, 0, 0, time.UTC))
	state := stateWithGoals(t, "Get fit", "Ship the app")
	addTask(t, state, "Mine small",
		domain.TaskDrivers{Importance: 5, Complexity: 3}, clock)
	other := state.ListGoals()[1]
	otherDL, _ := domain.AnchorDeadline(clock.Now(), 3, nil)
	if _, err := state.AddTask(other.ID, "Theirs small",
		domain.TaskDrivers{Importance: 1, Complexity: 1}, otherDL, clock); err != nil {
		t.Fatal(err)
	}

	m := sizedClockWH(t, state, clock, 60, 40, func() error { return nil })
	global := key(m, "2").View() // the global Matrix tab

	if !strings.Contains(global, "Importance") || !strings.Contains(global, "Urgency") {
		t.Errorf("narrow global Matrix did not render the coordinate graph\n%s", global)
	}
	if strings.Contains(global, "compact matrix/list") {
		t.Errorf("narrow global Matrix should not use the compact fallback\n%s", global)
	}
	// The global matrix spans all Goals, so both Tasks appear.
	for _, want := range []string{"Mine small", "Theirs small"} {
		if !strings.Contains(global, want) {
			t.Errorf("global graph should include all open tasks, missing %q\n%s", want, global)
		}
	}
}

// TestMatrixProjectionColoursTasksByGoalHue covers Issue 037: the matrix derives
// each Task's Goal through its Project (GoalForTask, post-032 there is no
// Task.GoalID) and colours the projection in that Goal's identity hue — the same
// palette as Home — so two Tasks under different Goals resolve to their Goals'
// distinct hues.
func TestMatrixProjectionColoursTasksByGoalHue(t *testing.T) {
	clock := domain.NewFakeClock(time.Date(2026, 6, 29, 9, 0, 0, 0, time.UTC))
	state := stateWithGoals(t, "Get fit", "Ship the app")
	addTask(t, state, "Mine",
		domain.TaskDrivers{Importance: 5, Complexity: 3}, clock)
	other := state.ListGoals()[1]
	otherDL, _ := domain.AnchorDeadline(clock.Now(), 3, nil)
	if _, err := state.AddTask(other.ID, "Theirs",
		domain.TaskDrivers{Importance: 1, Complexity: 1}, otherDL, clock); err != nil {
		t.Fatal(err)
	}

	m := sizedClock(t, state, clock, func() error { return nil })
	points := m.matrixPoints(m.state.Matrix(clock.Now()), clock.Now())

	hues := map[string]render.ANSI256{}
	for _, p := range points {
		hues[p.Task.Title] = p.Hue
	}
	wantMine := render.IdentityHue(0)   // first Goal in creation order
	wantTheirs := render.IdentityHue(1) // second Goal
	if hues["Mine"] != wantMine {
		t.Errorf("Mine hue = %q, want first Goal hue %q", hues["Mine"], wantMine)
	}
	if hues["Theirs"] != wantTheirs {
		t.Errorf("Theirs hue = %q, want second Goal hue %q", hues["Theirs"], wantTheirs)
	}
	if hues["Mine"] == hues["Theirs"] {
		t.Errorf("Tasks under different Goals shared hue %q", hues["Mine"])
	}
}

// TestMatrixLegendSharedContractStylesTitlesAndDropsBadges covers the shared
// marker, Task, Points, Due In, Quadrant row schema used by both Matrix surfaces.
func TestMatrixLegendSharedContractStylesTitlesAndDropsBadges(t *testing.T) {
	withANSI256(t)

	clock := domain.NewFakeClock(time.Date(2026, 6, 29, 9, 0, 0, 0, time.UTC))
	state := stateWithGoals(t, "Get fit", "Ship the app")
	plainID := addTask(t, state, "Plain stake",
		domain.TaskDrivers{Importance: 3, Complexity: 3}, clock)
	timeID := addTask(t, state, "Time stake",
		domain.TaskDrivers{Importance: 3, Complexity: 3}, clock)
	other := state.ListGoals()[1]
	otherDL, _ := domain.AnchorDeadline(clock.Now(), 3, nil)
	dateTask, err := state.AddTask(other.ID, "Date stake",
		domain.TaskDrivers{Importance: 3, Complexity: 3}, otherDL, clock)
	if err != nil {
		t.Fatal(err)
	}
	state.Balance = domain.Balance{Available: 100}
	if _, err := state.PlaceTimeWager(timeID, 10, time.Hour, clock); err != nil {
		t.Fatal(err)
	}
	if _, err := state.PlaceDateWager(dateTask.ID, 10, clock.Now().Add(2*time.Hour), clock); err != nil {
		t.Fatal(err)
	}
	guardID := addTask(t, state, "Line one\nLine two with a very long tail",
		domain.TaskDrivers{Importance: 1, Complexity: 1}, clock)

	m := sizedClockWH(t, state, clock, 110, 40, func() error { return nil })
	points := m.matrixPoints(m.state.Matrix(clock.Now()), clock.Now())
	byID := map[int]matrixPoint{}
	for _, p := range points {
		byID[p.Task.ID] = p
	}
	assertLegendTitle := func(id int) string {
		t.Helper()
		p, ok := byID[id]
		if !ok {
			t.Fatalf("missing matrix point for task #%d", id)
		}
		legend := m.renderMatrixLegendRow(p)
		title, titleStyle := render.WagerTaskTitle(matrixLegendTitle(p.Task), p.Task.Wager, p.Hue)
		if styledTitle := styleFromANSI(titleStyle).Render(title); !strings.Contains(legend, styledTitle) {
			t.Fatalf("legend title did not use expected styling %q in %q", styledTitle, legend)
		}
		for _, removed := range []string{"U=", "I=", "⚑"} {
			if strings.Contains(legend, removed) {
				t.Fatalf("legend should not render %q: %q", removed, legend)
			}
		}
		plain := stripANSI(legend)
		for _, removed := range []string{"pts", p.Quadrant.Label()} {
			if strings.Contains(plain, removed) {
				t.Fatalf("legend should not render old v1 content %q: %q", removed, plain)
			}
		}
		// v3 quadrant identity is a leading flag in the palette foreground, not a
		// full-row background wash.
		if code := "38;5;" + matrix.QuadrantTone(p.Quadrant); !strings.Contains(legend, code) {
			t.Fatalf("legend missing quadrant flag foreground %s: %q", code, legend)
		}
		assertNoBackground(t, legend, render.ANSI256(matrix.QuadrantTone(p.Quadrant)))
		if !strings.HasPrefix(plain, matrixLegendFlag) {
			t.Fatalf("legend row should lead with the quadrant flag: %q", plain)
		}
		for _, want := range []string{
			fmt.Sprintf("(%d)", p.Index),
			matrixLegendTitle(p.Task),
			matrixLegendDueIn(p.Task.DueDate, clock.Now(), true),
		} {
			if !strings.Contains(plain, want) {
				t.Fatalf("legend missing %q: %q", want, plain)
			}
		}
		return legend
	}

	plainLegend := assertLegendTitle(plainID)
	assertLineContainsDueTone(t, plainLegend, "Plain stake", "87h",
		render.DueTone(byID[plainID].Task.EffectiveUrgency(clock.Now()), false))
	assertLegendTitle(timeID)
	assertLegendTitle(dateTask.ID)
	guardLegend := stripANSI(assertLegendTitle(guardID))
	if strings.Contains(guardLegend, "\n") || strings.Contains(guardLegend, "\r") {
		t.Fatalf("legend title guard did not collapse embedded line breaks: %q", guardLegend)
	}
	if want := "#4 Line one Li…"; !strings.Contains(guardLegend, want) {
		t.Fatalf("legend title guard = %q, want truncated %q", guardLegend, want)
	}
	if got := utf8.RuneCountInString(matrixLegendTitle(byID[guardID].Task)); got != matrixLegendTitleMax {
		t.Fatalf("guarded title length = %d, want %d", got, matrixLegendTitleMax)
	}

	assertLegendIndent := func(name, legend string) {
		t.Helper()
		lines := strings.Split(stripANSI(legend), "\n")
		if len(lines) < 3 {
			t.Fatalf("%s legend should render header, key, and first row\n%s", name, legend)
		}
		keyPrefix := matrixLegendIndent(matrixLegendKeyIndent) + matrixLegendFlag + " Do"
		if !strings.HasPrefix(lines[1], keyPrefix) {
			t.Fatalf("%s key line should start with two-space key indent before Do flag: %q", name, lines[1])
		}
		if strings.HasPrefix(lines[1], matrixLegendIndent(matrixLegendRowIndent)+matrixLegendFlag) {
			t.Fatalf("%s key line should not use task-row indent: %q", name, lines[1])
		}
		if lines[2] == "" {
			t.Fatalf("%s legend should not insert a blank spacer between key and task rows\n%s", name, legend)
		}
		if !strings.HasPrefix(lines[2], matrixLegendIndent(matrixLegendRowIndent)+matrixLegendFlag) {
			t.Fatalf("%s task row should start with four-space row indent before flag: %q", name, lines[2])
		}
		assertOffset(t, lines[2], "87h", matrixLegendRowIndent+matrixLegendDueColumn-1)
	}
	assertLegendIndent("global", m.renderMatrixLegend(points[:1], 0, matrixLegendMinWidth, globalMatrixLegendOptions))
	assertLegendIndent("analytics", m.renderMatrixLegend(points[:1], 0, matrixLegendMinWidth, analyticsMatrixLegendOptions))
	emptyLegend := strings.Split(stripANSI(m.renderMatrixLegend(nil, 0, matrixLegendMinWidth, globalMatrixLegendOptions)), "\n")
	if len(emptyLegend) < 3 || !strings.HasPrefix(emptyLegend[2], matrixLegendIndent(matrixLegendRowIndent)+"(no open tasks)") {
		t.Fatalf("empty legend line should use four-space row indent\n%s", strings.Join(emptyLegend, "\n"))
	}

	legend := m.renderMatrixLegend(points, 3, matrixLegendMinWidth, globalMatrixLegendOptions)
	plainLegendBlock := stripANSI(legend)
	const pinnedKey = "█ Do · █ Schedule · █ Delegate · █ Drop"
	if !(strings.Index(plainLegendBlock, "Legend:") < strings.Index(plainLegendBlock, pinnedKey) &&
		strings.Index(plainLegendBlock, pinnedKey) < strings.Index(plainLegendBlock, "+")) {
		t.Fatalf("legend key should stay pinned under header and above overflow\n%s", plainLegendBlock)
	}
	if overflowLine := renderedPlainLineContaining(t, plainLegendBlock, "+"); !strings.HasPrefix(overflowLine, matrixLegendIndent(matrixLegendRowIndent)+"+") {
		t.Fatalf("overflow summary should use four-space row indent: %q", overflowLine)
	}

	analytics := special(m, tea.KeyEnter) // drill into the first Goal workspace
	analytics = key(analytics, "4")       // Analytics is the fourth workspace tab (after Board)
	view := analytics.View()
	for _, want := range []string{"Legend:", "Plain stake", "Time stake", "87h"} {
		if !strings.Contains(view, want) {
			t.Fatalf("Analytics matrix legend missing %q\n%s", want, view)
		}
	}
	if key := stripANSI(renderMatrixLegendQuadrantKey(0)); !strings.Contains(stripANSI(view), key) {
		t.Fatalf("Analytics matrix legend missing quadrant key %q\n%s", key, view)
	}
	for _, removed := range []string{"U=", "I=", "⚑", "Date stake"} {
		if strings.Contains(view, removed) {
			t.Fatalf("Analytics matrix legend should not render %q\n%s", removed, view)
		}
	}
	for _, removed := range []string{"9 pts", "3d 14:59"} {
		if strings.Contains(view, removed) {
			t.Fatalf("Analytics matrix legend should not render old v1 content %q\n%s", removed, view)
		}
	}
	analyticsLegend := m.renderMatrixLegendRowWithOptions(byID[plainID], 0, analyticsMatrixLegendOptions)
	identityTitleCode := "38;5;" + string(byID[plainID].Hue) + "m" + matrixLegendTitle(byID[plainID].Task)
	if strings.Contains(analyticsLegend, identityTitleCode) {
		t.Fatalf("Analytics unwagered title should not use Goal identity hue: %q", analyticsLegend)
	}
}

// TestMatrixLegendV3FixedDueColumnPaletteAndFlag covers the issue 065 legend v3
// contract: the unified Eisenhower palette (single source in the matrix engine),
// the leading quadrant flag with no full-row background wash, and the
// fixed-column Due In anchor.
func TestMatrixLegendV3FixedDueColumnPaletteAndFlag(t *testing.T) {
	withANSI256(t)
	clock := domain.NewFakeClock(time.Date(2026, 6, 29, 9, 0, 0, 0, time.UTC))
	m := model{clock: clock}

	// Unified palette is single-sourced in the matrix engine.
	for _, qc := range []struct {
		q    domain.Quadrant
		tone string
	}{
		{domain.QuadrantDo, "196"},
		{domain.QuadrantSchedule, "39"},
		{domain.QuadrantDelegate, "252"},
		{domain.QuadrantDrop, "240"},
	} {
		if got := matrix.QuadrantTone(qc.q); got != qc.tone {
			t.Fatalf("QuadrantTone(%v) = %s, want %s", qc.q, got, qc.tone)
		}
	}

	due := clock.Now().Add(87 * time.Hour)
	p := matrixPoint{
		Index:      3,
		Task:       domain.Task{ID: 7, Title: "Ship it", DueDate: &due},
		Quadrant:   domain.QuadrantDo,
		Urgency:    60,
		Importance: 60,
		Hue:        render.IdentityHue(0),
	}

	row := m.renderMatrixLegendRowWithOptions(p, matrixLegendContentWidth(matrixLegendMinWidth, matrixLegendRowIndent), globalMatrixLegendOptions)
	plain := []rune(stripANSI(row))
	if string(plain[0]) != matrixLegendFlag {
		t.Fatalf("row should lead with the quadrant flag: %q", string(plain))
	}

	dueText := matrixLegendDueIn(p.Task.DueDate, clock.Now(), true)
	if dueText != "87h" {
		t.Fatalf("compact Due In = %q, want 87h", dueText)
	}
	anchor := matrixLegendDueColumn - 1 // 1-based column → 0-based rune index
	if got := string(plain[anchor : anchor+len([]rune(dueText))]); got != dueText {
		t.Fatalf("Due In not left-bound at column %d: got %q in %q", matrixLegendDueColumn, got, string(plain))
	}

	// Flag palette rides the foreground; there is no quadrant background wash.
	if !strings.Contains(row, "38;5;196") {
		t.Fatalf("row missing Do flag palette code 38;5;196: %q", row)
	}
	assertNoBackground(t, row, render.ANSI256(matrix.QuadrantTone(domain.QuadrantDo)))

}

// TestOverviewTableIsFlatPerGoalAndUrgentFirst covers the Goal workspace Overview
// (Issue 027): drilling into a Goal shows a flat, urgent-first Task table (no
// Planning-Horizon bucket headers, no per-goal overlay - that moves to Analytics in
// 029), filtered to the Goal's own Tasks. "Mine" (Do, due now) sorts ahead of
// "Also mine" (Drop, 7 days out); another Goal's Task does not leak in.
func TestOverviewProjectsAccordionAndUrgentFirst(t *testing.T) {
	clock := domain.NewFakeClock(time.Date(2026, 6, 29, 9, 0, 0, 0, time.UTC))
	state := stateWithGoals(t, "Get fit", "Ship the app")
	mineID := addTask(t, state, "Mine",
		domain.TaskDrivers{Importance: 5, Complexity: 3}, clock)
	due := clock.Now()
	if err := state.SetTaskDueDate(mineID, &due, clock); err != nil {
		t.Fatal(err)
	}
	alsoID := addTask(t, state, "Also mine",
		domain.TaskDrivers{Importance: 1, Complexity: 1}, clock)
	alsoDue, _ := domain.AnchorDeadline(clock.Now(), 7, nil)
	if err := state.SetTaskDueDate(alsoID, &alsoDue, clock); err != nil {
		t.Fatal(err)
	}
	// A Task under the second Goal must not appear in the first Goal's Overview.
	other := state.ListGoals()[1]
	theirsDL, _ := domain.AnchorDeadline(clock.Now(), 3, nil)
	if _, err := state.AddTask(other.ID, "Theirs",
		domain.TaskDrivers{Importance: 5, Complexity: 3}, theirsDL, clock); err != nil {
		t.Fatal(err)
	}

	m := sizedClockWH(t, state, clock, 90, 40, func() error { return nil })
	m = special(m, tea.KeyEnter) // drill into the first Goal's workspace
	view := m.View()

	for _, want := range []string{
		"Project / Task", "Category", "Imp", "Urg", "Cmp", "Due in", "Pts", "Wager", "Progress",
		"General", "Mine", "Also mine", "00:00", "7d 14:59",
	} {
		if !strings.Contains(view, want) {
			t.Errorf("Overview table missing %q\n%s", want, view)
		}
	}
	if strings.Contains(view, "Theirs") {
		t.Errorf("Overview leaked another Goal's Task\n%s", view)
	}
	if strings.Contains(view, "EH Eval") {
		t.Errorf("Overview task rows should not render the EH Eval quadrant column\n%s", view)
	}
	// Flat table: no Planning-Horizon bucket headers and no per-goal overlay here.
	if strings.Contains(view, "Priority overlay:") || strings.Contains(view, "Urgency") {
		t.Errorf("Overview should not render the per-goal matrix overlay\n%s", view)
	}
	// Urgent-first: "Mine" (Do) sorts ahead of "Also mine" (Drop).
	if strings.Index(view, "Mine ") > strings.Index(view, "Also mine") {
		t.Errorf("Overview not sorted urgent-first (Do before Drop)\n%s", view)
	}
}

func TestTUIDueDisplaysUseTimeLeftAndDueTone(t *testing.T) {
	withANSI256(t)

	clock := domain.NewFakeClock(time.Date(2026, 6, 29, 9, 0, 0, 0, time.UTC))
	state := stateWithGoals(t, "Get fit")
	goalID := state.ListGoals()[0].ID
	taskID := addTask(t, state, "Overdue task",
		domain.TaskDrivers{Importance: 3, Complexity: 3}, clock)
	overdue := clock.Now().Add(-2 * time.Hour)
	task := forceTaskDeadline(t, state, taskID, overdue)
	redTone := render.DueTone(task.EffectiveUrgency(clock.Now()), true)

	m := sizedClockWH(t, state, clock, 100, 40, func() error { return nil })
	m.expandGeneralProject(goalID)

	overview := m.renderOverviewTable(goalID, m.overviewRows(goalID, clock.Now()), -1)
	assertLineContainsDueTone(t, overview, "General", "+02:00", redTone)
	assertLineContainsDueTone(t, overview, "Overdue task", "+02:00", redTone)

	points := m.matrixPoints(m.state.Matrix(clock.Now()), clock.Now())
	if len(points) == 0 {
		t.Fatal("matrix did not project the open task")
	}
	legend := m.renderMatrixLegendRow(points[0])
	assertLineContainsDueTone(t, legend, "Overdue task", "+2h", redTone)

	createOpenTasks := m.renderCreateOpenTasksPane(goalID, 90, 20)
	assertLineContainsDueTone(t, createOpenTasks, "Overdue task", "+02:00", redTone)

	previewDue, err := render.ParseRelativeDeadline("0 10:00", clock.Now())
	if err != nil {
		t.Fatal(err)
	}
	previewTask := domain.Task{Complexity: 3, DueDate: &previewDue}
	previewTone := render.DueTone(previewTask.EffectiveUrgency(clock.Now()), false)
	chat := m.renderCreateChat(&createForm{
		goalID:     goalID,
		projectID:  state.ListProjects(goalID)[0].ID,
		step:       createConfirm,
		titleRaw:   "Preview task",
		importance: 3,
		complexity: 3,
		dueRaw:     "0 10:00",
	})
	assertLineContainsDueTone(t, chat, "01:00", "01:00", previewTone)
}

func TestOverviewTaskInspectorExpandCollapseAndRows(t *testing.T) {
	clock := domain.NewFakeClock(time.Date(2026, 6, 29, 9, 0, 0, 0, time.UTC))
	state := stateWithGoals(t, "Get fit")
	goalID := state.ListGoals()[0].ID
	taskID := addTask(t, state, "Buy running shoes",
		domain.TaskDrivers{Importance: 4, Complexity: 2}, clock)

	m := sizedClockWH(t, state, clock, 110, 40, func() error { return nil })
	m = special(m, tea.KeyEnter) // workspace, General expanded, Project row selected

	m = special(m, tea.KeySpace)
	if rows := m.overviewRows(goalID, clock.Now()); !overviewRowsContainTask(rows, taskID) {
		t.Fatalf("space should not collapse the Project accordion")
	}
	m = special(m, tea.KeyEnter)
	if rows := m.overviewRows(goalID, clock.Now()); overviewRowsContainTask(rows, taskID) {
		t.Fatalf("enter on Project should collapse it")
	}
	m = special(m, tea.KeySpace)
	if rows := m.overviewRows(goalID, clock.Now()); overviewRowsContainTask(rows, taskID) {
		t.Fatalf("space should not expand the Project accordion")
	}
	m = special(m, tea.KeyEnter)
	m = key(m, "j")              // Task row
	m = special(m, tea.KeySpace) // no Task toggle
	if rows := m.overviewRows(goalID, clock.Now()); overviewInspectorLabels(rows, taskID) != "" {
		t.Fatalf("space should not expand the Task Inspector")
	}

	m = special(m, tea.KeyEnter) // open inspector
	if m.depth() != 2 {
		t.Fatalf("Task Inspector must stay inline at workspace depth, got %d", m.depth())
	}
	rows := m.overviewRows(goalID, clock.Now())
	if got, want := overviewInspectorLabels(rows, taskID), "State,Title,Exact due date,Wager"; got != want {
		t.Fatalf("inspector rows = %q, want %q", got, want)
	}
	view := stripANSI(m.View())
	for _, want := range []string{"State", "To Do", "Title", "Buy running shoes", "Exact due date", "Thu 02-07-2026 23:59", "Wager", "set wager"} {
		if !strings.Contains(view, want) {
			t.Fatalf("Task Inspector missing %q\n%s", want, view)
		}
	}
	if strings.Contains(view, "Elapsed") {
		t.Fatalf("Elapsed should be hidden before the Task starts\n%s", view)
	}

	m = key(m, "j") // State inspector row
	m = applyStateTransition(m, 0)
	clock.Advance(time.Minute)
	if got, want := overviewInspectorLabels(m.overviewRows(goalID, clock.Now()), taskID), "State,Title,Exact due date,Wager,Elapsed"; got != want {
		t.Fatalf("started inspector rows = %q, want %q", got, want)
	}
	if view := stripANSI(m.View()); !strings.Contains(view, "Elapsed") || !strings.Contains(view, "1m0s") {
		t.Fatalf("started Task Inspector should show elapsed time\n%s", view)
	}

	m = applyStateTransition(m, 0)
	if got, _ := state.TaskByID(taskID); got.State != domain.LifecycleDone {
		t.Fatalf("Inspector State finish did not work, got %s", got.State.Label())
	}
	if got := overviewInspectorLabels(m.overviewRows(goalID, clock.Now()), taskID); got != "" {
		t.Fatalf("finishing a Task should collapse the inspector, got rows %q", got)
	}
	if row, ok := selectedOverviewRow(m.overviewRows(goalID, clock.Now()), m.taskSel); !ok || row.kind != overviewTaskRow || row.task.ID != taskID {
		t.Fatalf("finishing should return selection to parent Task, got %+v ok=%v", row, ok)
	}
	m = special(m, tea.KeyEnter)
	if got := overviewInspectorLabels(m.overviewRows(goalID, clock.Now()), taskID); !strings.Contains(got, "Elapsed") {
		t.Fatalf("closed Task should reopen read-only with elapsed, got rows %q", got)
	}
	m = key(m, "j")
	m = special(m, tea.KeyEnter)
	if m.isTaskStateEditorExpanded(taskID) {
		t.Fatal("terminal Task should not arm the State switch")
	}

	m = special(m, tea.KeyEsc) // collapse inspector, stay in workspace
	if m.depth() != 2 {
		t.Fatalf("Esc from an open inspector should collapse before popping, depth = %d", m.depth())
	}
	if got := overviewInspectorLabels(m.overviewRows(goalID, clock.Now()), taskID); got != "" {
		t.Fatalf("Esc did not collapse inspector, rows = %q", got)
	}
	if row, ok := selectedOverviewRow(m.overviewRows(goalID, clock.Now()), m.taskSel); !ok || row.kind != overviewTaskRow || row.task.ID != taskID {
		t.Fatalf("Esc from inspector row should return selection to parent Task, got %+v ok=%v", row, ok)
	}
	m = special(m, tea.KeyEsc)
	if m.depth() != 1 {
		t.Fatalf("Esc with no open inspector should pop workspace, depth = %d", m.depth())
	}
}

func TestOverviewTaskStatusChipCarriesDownWhileInspectorExpanded(t *testing.T) {
	clock := domain.NewFakeClock(time.Date(2026, 6, 29, 9, 0, 0, 0, time.UTC))
	state := stateWithGoals(t, "Get fit")
	goalID := state.ListGoals()[0].ID
	taskID := addTask(t, state, "Buy running shoes",
		domain.TaskDrivers{Importance: 4, Complexity: 2}, clock)
	if err := state.StartTask(taskID, clock); err != nil {
		t.Fatal(err)
	}

	m := sizedClockWH(t, state, clock, 110, 40, func() error { return nil })
	m.expandGeneralProject(goalID)
	m.setTaskInspectorExpanded(taskID, true)

	table := m.renderOverviewTable(goalID, m.overviewRows(goalID, clock.Now()), -1)
	taskLine := renderedPlainLineContaining(t, table, "Buy running shoes")
	stateLine := renderedPlainLineContaining(t, table, "State")
	chip := render.PlainTaskStatusChip(domain.LifecycleInProgress)
	if strings.Contains(taskLine, chip) {
		t.Fatalf("expanded Task card should blank its Status cell\n%s", taskLine)
	}
	if !strings.Contains(stateLine, chip) {
		t.Fatalf("Inspector State row should carry the Status chip %q\n%s", chip, stateLine)
	}
	if got := strings.Count(stripANSI(table), chip); got != 1 {
		t.Fatalf("Status chip should appear exactly once while expanded, got %d\n%s", got, stripANSI(table))
	}

	taskIndex := m.overviewTaskIndex(goalID, taskID, clock.Now())
	selectedTable := m.renderOverviewTable(goalID, m.overviewRows(goalID, clock.Now()), taskIndex)
	selectedTaskLine := renderedPlainLineContaining(t, selectedTable, "Buy running shoes")
	if strings.Contains(selectedTaskLine, chip) {
		t.Fatalf("selected expanded Task card should blank its plain Status cell\n%s", selectedTaskLine)
	}
}

func TestOverviewTaskStatusChipRestoredOnFold(t *testing.T) {
	clock := domain.NewFakeClock(time.Date(2026, 6, 29, 9, 0, 0, 0, time.UTC))
	state := stateWithGoals(t, "Get fit")
	goalID := state.ListGoals()[0].ID
	taskID := addTask(t, state, "Buy running shoes",
		domain.TaskDrivers{Importance: 4, Complexity: 2}, clock)

	m := sizedClockWH(t, state, clock, 110, 40, func() error { return nil })
	m.expandGeneralProject(goalID)
	m.setTaskInspectorExpanded(taskID, true)
	m.setTaskInspectorExpanded(taskID, false)

	table := m.renderOverviewTable(goalID, m.overviewRows(goalID, clock.Now()), -1)
	taskLine := renderedPlainLineContaining(t, table, "Buy running shoes")
	chip := render.PlainTaskStatusChip(domain.LifecycleToDo)
	if !strings.Contains(taskLine, chip) {
		t.Fatalf("folded Task card should restore its Status chip %q\n%s", chip, taskLine)
	}
	if strings.Contains(stripANSI(table), "State") {
		t.Fatalf("folded Task should not render Inspector State row\n%s", stripANSI(table))
	}
}

func TestOverviewInlineStateSwitchRenderAndPalette(t *testing.T) {
	withANSI256(t)

	clock := domain.NewFakeClock(time.Date(2026, 6, 29, 9, 0, 0, 0, time.UTC))
	state := stateWithGoals(t, "Get fit")
	addTask(t, state, "Buy running shoes",
		domain.TaskDrivers{Importance: 4, Complexity: 2}, clock)

	m := openFirstTask(sizedClockWH(t, state, clock, 110, 40, func() error { return nil }))
	m = selectStateRowFromTaskRow(m)
	m = special(m, tea.KeyEnter)

	line := renderedLineContaining(t, m.View(), "State")
	plain := stripANSI(line)
	if !strings.Contains(plain, "[To Do] - [In Progress] [Abandon]") {
		t.Fatalf("armed State row should render inline transition chips\n%s", plain)
	}
	for _, code := range []string{
		"38;5;" + string(render.TaskStatusStyle(domain.LifecycleToDo).Foreground),
		"38;5;" + string(render.TaskStatusStyle(domain.LifecycleInProgress).Foreground),
		"38;5;" + string(render.SignalTone(5)),
		"48;5;" + string(render.SelectionStyle().Background),
	} {
		if !strings.Contains(line, code) {
			t.Fatalf("armed State row missing ANSI code %s: %q", code, line)
		}
	}
}

func TestOverviewInlineStateSwitchWrapsAndDoesNotCycleTabsWhileArmed(t *testing.T) {
	clock := domain.NewFakeClock(time.Date(2026, 6, 29, 9, 0, 0, 0, time.UTC))
	state := stateWithGoals(t, "Get fit")
	id := addTask(t, state, "Buy running shoes",
		domain.TaskDrivers{Importance: 4, Complexity: 2}, clock)

	m := openFirstTask(sizedClockWH(t, state, clock, 110, 40, func() error { return nil }))
	m = selectStateRowFromTaskRow(m)
	m = special(m, tea.KeyEnter)

	m = special(m, tea.KeyRight)
	if got := m.taskStateTransitionSelections[id]; got != 1 {
		t.Fatalf("right should select Abandon chip, got index %d", got)
	}
	if m.wsTab != wsOverview {
		t.Fatalf("right while armed cycled workspace tab to %v", m.wsTab)
	}
	m = special(m, tea.KeyRight)
	if got := m.taskStateTransitionSelections[id]; got != 0 {
		t.Fatalf("right should wrap to forward chip, got index %d", got)
	}
	m = key(m, "h")
	if got := m.taskStateTransitionSelections[id]; got != 1 {
		t.Fatalf("h should wrap to Abandon chip, got index %d", got)
	}
	m = key(m, "l")
	if got := m.taskStateTransitionSelections[id]; got != 0 {
		t.Fatalf("l should wrap to forward chip, got index %d", got)
	}

	m = special(m, tea.KeyEsc)
	m = special(m, tea.KeyRight)
	if m.wsTab != wsCreate {
		t.Fatalf("right when disarmed should cycle workspace tab, got %v", m.wsTab)
	}
}

func TestOverviewInlineStateSwitchAppliesTransitions(t *testing.T) {
	for _, tc := range []struct {
		name  string
		setup func(*testing.T, *domain.State, int, domain.Clock)
		index int
		want  domain.Lifecycle
	}{
		{name: "to do forward", index: 0, want: domain.LifecycleInProgress},
		{name: "in progress forward", setup: func(t *testing.T, s *domain.State, id int, c domain.Clock) {
			t.Helper()
			if err := s.StartTask(id, c); err != nil {
				t.Fatal(err)
			}
		}, index: 0, want: domain.LifecycleDone},
		{name: "abandon", index: 1, want: domain.LifecycleAbandoned},
	} {
		t.Run(tc.name, func(t *testing.T) {
			clock := domain.NewFakeClock(time.Date(2026, 6, 29, 9, 0, 0, 0, time.UTC))
			state := stateWithGoals(t, "Get fit")
			id := addTask(t, state, "Buy running shoes",
				domain.TaskDrivers{Importance: 4, Complexity: 2}, clock)
			saved := 0
			if tc.setup != nil {
				tc.setup(t, state, id, clock)
			}

			m := openFirstTask(sizedClockWH(t, state, clock, 110, 40, func() error { saved++; return nil }))
			m = selectStateRowFromTaskRow(m)
			m = applyStateTransition(m, tc.index)

			got, _ := state.TaskByID(id)
			if got.State != tc.want {
				t.Fatalf("state = %s, want %s", got.State.Label(), tc.want.Label())
			}
			if m.isTaskStateEditorExpanded(id) {
				t.Fatal("applying a transition should disarm the State switch")
			}
			if saved != 1 {
				t.Fatalf("transition should autosave once, saw %d", saved)
			}
		})
	}
}

func TestOverviewDoneTransitionCollapsesInspectorAndKeepsTaskSelected(t *testing.T) {
	clock := domain.NewFakeClock(time.Date(2026, 6, 29, 9, 0, 0, 0, time.UTC))
	state := stateWithGoals(t, "Get fit")
	goalID := state.ListGoals()[0].ID
	doneID := addTask(t, state, "Finish the urgent task",
		domain.TaskDrivers{Importance: 5, Complexity: 1}, clock)
	openID := addTask(t, state, "Keep planning",
		domain.TaskDrivers{Importance: 1, Complexity: 1}, clock)
	forceTaskDeadline(t, state, doneID, clock.Now().Add(time.Hour))
	forceTaskDeadline(t, state, openID, clock.Now().Add(72*time.Hour))
	if err := state.StartTask(doneID, clock); err != nil {
		t.Fatal(err)
	}
	saved := 0

	m := sizedClockWH(t, state, clock, 110, 40, func() error { saved++; return nil })
	m = special(m, tea.KeyEnter) // drill into the Goal workspace
	m.taskSel = m.overviewTaskIndex(goalID, doneID, clock.Now())
	m = selectStateRowFromTaskRow(m)
	m = applyStateTransition(m, 0)

	got, _ := state.TaskByID(doneID)
	if got.State != domain.LifecycleDone {
		t.Fatalf("state = %s, want Done", got.State.Label())
	}
	if m.isTaskInspectorExpanded(doneID) {
		t.Fatal("finishing from Overview should collapse the Task Inspector")
	}
	if m.isTaskStateEditorExpanded(doneID) {
		t.Fatal("finishing from Overview should disarm the State switch")
	}
	doneIndex := m.overviewTaskIndex(goalID, doneID, clock.Now())
	openIndex := m.overviewTaskIndex(goalID, openID, clock.Now())
	if doneIndex <= openIndex {
		t.Fatalf("Done task should sort below the open task, got done=%d open=%d", doneIndex, openIndex)
	}
	row, ok := selectedOverviewRow(m.overviewRows(goalID, clock.Now()), m.taskSel)
	if !ok || row.kind != overviewTaskRow || row.task.ID != doneID {
		t.Fatalf("selection should remain on the folded Done task row, got %+v ok=%v", row, ok)
	}
	if m.taskSel != doneIndex {
		t.Fatalf("selection index = %d, want completed task index %d", m.taskSel, doneIndex)
	}
	if saved != 1 {
		t.Fatalf("finish should autosave once, saw %d", saved)
	}
}

func TestOverviewInlineStateSwitchMoveAndEscCancel(t *testing.T) {
	clock := domain.NewFakeClock(time.Date(2026, 6, 29, 9, 0, 0, 0, time.UTC))
	state := stateWithGoals(t, "Get fit")
	id := addTask(t, state, "Buy running shoes",
		domain.TaskDrivers{Importance: 4, Complexity: 2}, clock)
	goalID := state.ListGoals()[0].ID

	m := openFirstTask(sizedClockWH(t, state, clock, 110, 40, func() error { return nil }))
	m = selectStateRowFromTaskRow(m)
	stateRow := m.taskSel
	m = special(m, tea.KeyEnter)
	m = key(m, "j")
	if m.isTaskStateEditorExpanded(id) {
		t.Fatal("down should disarm the State switch")
	}
	if row, ok := selectedOverviewRow(m.overviewRows(goalID, clock.Now()), m.taskSel); !ok || row.inspectorField != taskInspectorTitle {
		t.Fatalf("down should move to Title row, got %+v ok=%v", row, ok)
	}
	got, _ := state.TaskByID(id)
	if got.State != domain.LifecycleToDo {
		t.Fatalf("down changed state to %s", got.State.Label())
	}

	m.taskSel = stateRow
	m = special(m, tea.KeyEnter)
	m = special(m, tea.KeyUp)
	if m.isTaskStateEditorExpanded(id) {
		t.Fatal("up should disarm the State switch")
	}
	if row, ok := selectedOverviewRow(m.overviewRows(goalID, clock.Now()), m.taskSel); !ok || row.kind != overviewTaskRow {
		t.Fatalf("up should move to parent Task row, got %+v ok=%v", row, ok)
	}

	m.taskSel = stateRow
	m = special(m, tea.KeyEnter)
	m = special(m, tea.KeyEsc)
	if m.isTaskStateEditorExpanded(id) {
		t.Fatal("Esc should disarm the State switch")
	}
	if m.taskSel != stateRow {
		t.Fatalf("Esc should keep selection on State row, got %d want %d", m.taskSel, stateRow)
	}
	got, _ = state.TaskByID(id)
	if got.State != domain.LifecycleToDo {
		t.Fatalf("Esc changed state to %s", got.State.Label())
	}
}

func TestOverviewClosedTaskStatusChipCarriesDown(t *testing.T) {
	clock := domain.NewFakeClock(time.Date(2026, 6, 29, 9, 0, 0, 0, time.UTC))
	state := stateWithGoals(t, "Get fit")
	goalID := state.ListGoals()[0].ID
	doneID := addTask(t, state, "Done task", domain.TaskDrivers{Importance: 4, Complexity: 2}, clock)
	abandonedID := addTask(t, state, "Abandoned task", domain.TaskDrivers{Importance: 4, Complexity: 2}, clock)
	if err := state.StartTask(doneID, clock); err != nil {
		t.Fatal(err)
	}
	if err := state.FinishTask(doneID, clock); err != nil {
		t.Fatal(err)
	}
	if err := state.AbandonTask(abandonedID, clock); err != nil {
		t.Fatal(err)
	}

	m := sizedClockWH(t, state, clock, 110, 40, func() error { return nil })
	m.expandGeneralProject(goalID)
	m.setTaskInspectorExpanded(doneID, true)
	m.setTaskInspectorExpanded(abandonedID, true)

	table := m.renderOverviewTable(goalID, m.overviewRows(goalID, clock.Now()), -1)
	for _, tc := range []struct {
		title string
		chip  string
	}{
		{"Done task", render.PlainTaskStatusChip(domain.LifecycleDone)},
		{"Abandoned task", render.PlainTaskStatusChip(domain.LifecycleAbandoned)},
	} {
		taskLine := renderedPlainLineContaining(t, table, tc.title)
		if strings.Contains(taskLine, tc.chip) {
			t.Fatalf("expanded closed Task card should blank %q\n%s", tc.chip, taskLine)
		}
		if got := strings.Count(stripANSI(table), tc.chip); got != 1 {
			t.Fatalf("closed Status chip %q should appear exactly once while expanded, got %d\n%s", tc.chip, got, stripANSI(table))
		}
	}
}

func overviewRowsContainTask(rows []overviewRow, taskID int) bool {
	for _, row := range rows {
		if row.kind == overviewTaskRow && row.task.ID == taskID {
			return true
		}
	}
	return false
}

func overviewInspectorLabels(rows []overviewRow, taskID int) string {
	var labels []string
	for _, row := range rows {
		if row.kind != overviewTaskInspectorRow || row.task.ID != taskID {
			continue
		}
		label, _ := taskInspectorPlainValue(row, time.Time{})
		labels = append(labels, label)
	}
	return strings.Join(labels, ",")
}

func TestOverviewSelectionPreservesStyledCells(t *testing.T) {
	withANSI256(t)

	clock := domain.NewFakeClock(time.Date(2026, 6, 29, 9, 0, 0, 0, time.UTC))
	state := stateWithGoals(t, "Get fit")
	goalID := state.ListGoals()[0].ID
	openID := addTask(t, state, "Open colorful task",
		domain.TaskDrivers{Importance: 4, Complexity: 2}, clock)
	closedID := addTask(t, state, "Finished task",
		domain.TaskDrivers{Importance: 5, Complexity: 3}, clock)
	if err := state.StartTask(closedID, clock); err != nil {
		t.Fatal(err)
	}
	if err := state.FinishTask(closedID, clock); err != nil {
		t.Fatal(err)
	}

	m := sizedClock(t, state, clock, func() error { return nil })
	m.expandGeneralProject(goalID)
	rows := m.overviewRows(goalID, clock.Now())

	projectTable := m.renderOverviewTable(goalID, rows, 0)
	selectedProject := renderedLineContaining(t, projectTable, "General")
	selection := render.SelectionStyle()
	if !strings.Contains(selectedProject, "48;5;"+string(selection.Background)) {
		t.Fatalf("selected Project row missing selection background %s: %q", selection.Background, selectedProject)
	}
	if !strings.Contains(selectedProject, "38;5;"+string(render.ProgressBarTrackTone())) {
		t.Fatalf("selected Project row should preserve progress track tone: %q", selectedProject)
	}

	taskIndex := 0
	for i, row := range rows {
		if row.kind == overviewTaskRow && row.task.ID == openID {
			taskIndex = i
			break
		}
	}
	unselectedTable := m.renderOverviewTable(goalID, rows, -1)
	unselectedTask := renderedPlainLineContaining(t, unselectedTable, "Open colorful task")
	taskTable := m.renderOverviewTable(goalID, rows, taskIndex)
	selectedTask := renderedLineContaining(t, taskTable, "Open colorful task")
	selectedTaskPlain := stripANSI(selectedTask)
	if got, want := renderedTableWidth(taskTable), renderedTableWidth(unselectedTable); got != want {
		t.Fatalf("selected table width = %d, want unchanged %d", got, want)
	}
	assertOffset(t, selectedTaskPlain, "[+]", overviewTaskIndentColumn)
	assertOffset(t, selectedTaskPlain, ">", overviewTaskIndentColumn-2)
	for _, needle := range []string{"[To Do]", "4", "2", plainDueTime(rows[taskIndex].task.DueDate, clock.Now())} {
		if got, want := requiredIndex(t, selectedTaskPlain, needle), requiredIndex(t, unselectedTask, needle); got != want {
			t.Fatalf("selected Task %q offset = %d, want unchanged %d\nselected: %q\nplain:    %q", needle, got, want, selectedTaskPlain, unselectedTask)
		}
	}
	for _, want := range []string{
		"38;5;" + string(render.SignalTone(4)),
		"38;5;" + string(render.SignalTone(int(rows[taskIndex].task.EffectiveUrgency(clock.Now())))),
		"38;5;" + string(render.DepthTone(render.DepthTask)),
		"38;5;" + string(render.FieldTone(render.FieldToneWager)),
	} {
		if !strings.Contains(selectedTask, want) {
			t.Fatalf("selected Task row should preserve styled metric %s: %q", want, selectedTask)
		}
	}
	assertBackgroundSpan(t, selectedTask, selection.Background, overviewTaskIndentColumn, renderedTableWidth(taskTable))

	closedLine := renderedLineContaining(t, taskTable, "Finished task")
	if !strings.Contains(closedLine, "38;5;"+string(render.ClosedTaskStyle().Foreground)) {
		t.Fatalf("closed non-selected task should still be dimmed: %q", closedLine)
	}
}

func TestOverviewTaskTitleWagerStyling(t *testing.T) {
	withANSI256(t)

	clock := domain.NewFakeClock(time.Date(2026, 6, 29, 9, 0, 0, 0, time.UTC))
	state := stateWithGoals(t, "Get fit")
	state.Balance = domain.Balance{Available: 100}
	timeID := addTask(t, state, "Time stake",
		domain.TaskDrivers{Importance: 4, Complexity: 2}, clock)
	dateID := addTask(t, state, "Date stake",
		domain.TaskDrivers{Importance: 3, Complexity: 2}, clock)
	plainID := addTask(t, state, "Plain task",
		domain.TaskDrivers{Importance: 2, Complexity: 2}, clock)
	closedID := addTask(t, state, "Closed stake",
		domain.TaskDrivers{Importance: 1, Complexity: 1}, clock)

	if _, err := state.PlaceTimeWager(timeID, 10, time.Hour, clock); err != nil {
		t.Fatal(err)
	}
	if _, err := state.PlaceDateWager(dateID, 10, clock.Now().Add(2*time.Hour), clock); err != nil {
		t.Fatal(err)
	}
	if _, err := state.PlaceTimeWager(closedID, 10, time.Hour, clock); err != nil {
		t.Fatal(err)
	}
	if err := state.StartTask(closedID, clock); err != nil {
		t.Fatal(err)
	}
	if err := state.FinishTask(closedID, clock); err != nil {
		t.Fatal(err)
	}

	m := sizedClock(t, state, clock, func() error { return nil })
	task := func(id int) domain.Task {
		t.Helper()
		task, ok := state.TaskByID(id)
		if !ok {
			t.Fatalf("task #%d missing", id)
		}
		return task
	}

	timeTitle := m.overviewTaskCells(task(timeID), 0, 0, clock.Now())[0]
	if plain := stripANSI(timeTitle); !strings.Contains(plain, " ★ [+] Time stake") {
		t.Fatalf("time wager title = %q, want leading star", plain)
	}
	if code := "38;5;" + string(render.FieldTone(render.FieldToneWager)); !strings.Contains(timeTitle, code) {
		t.Fatalf("time wager title missing wager tone %s: %q", code, timeTitle)
	}

	dateTitle := m.overviewTaskCells(task(dateID), 0, 1, clock.Now())[0]
	if plain := stripANSI(dateTitle); strings.Contains(plain, "★") || !strings.Contains(plain, "    [+] Date stake") {
		t.Fatalf("date wager title = %q, want no star", plain)
	}
	if code := "38;5;" + string(render.FieldTone(render.FieldTonePoints)); !strings.Contains(dateTitle, code) {
		t.Fatalf("date wager title missing points tone %s: %q", code, dateTitle)
	}

	plainTitle := m.overviewTaskCells(task(plainID), 0, 2, clock.Now())[0]
	if plain := stripANSI(plainTitle); strings.Contains(plain, "★") {
		t.Fatalf("plain title should not include wager star: %q", plain)
	}
	if code := "38;5;" + string(render.TaskTint(0, 2)); !strings.Contains(plainTitle, code) {
		t.Fatalf("plain title missing identity tint %s: %q", code, plainTitle)
	}

	closedTitle := m.overviewTaskCells(task(closedID), 0, 3, clock.Now())[0]
	if plain := stripANSI(closedTitle); strings.Contains(plain, "★") {
		t.Fatalf("closed title should not include wager star: %q", plain)
	}
	if code := "38;5;" + string(render.ClosedTaskStyle().Foreground); !strings.Contains(closedTitle, code) {
		t.Fatalf("closed title missing closed style %s: %q", code, closedTitle)
	}
}

func TestOverviewProjectHeaderRowsUseBackgroundBar(t *testing.T) {
	withANSI256(t)

	clock := domain.NewFakeClock(time.Date(2026, 6, 29, 9, 0, 0, 0, time.UTC))
	state := stateWithGoals(t, "Get fit")
	goalID := state.ListGoals()[0].ID
	project, err := state.AddProject(goalID, "Run a 5k", "Health", clock)
	if err != nil {
		t.Fatal(err)
	}
	deadline, _ := domain.AnchorDeadline(clock.Now(), 3, nil)
	if _, err := state.AddTask(project.ID, "Buy shoes",
		domain.TaskDrivers{Importance: 4, Complexity: 2}, deadline, clock); err != nil {
		t.Fatal(err)
	}

	m := sizedClockWH(t, state, clock, 100, 40, func() error { return nil })
	m.setProjectExpanded(project.ID, true)
	rows := m.overviewRows(goalID, clock.Now())
	table := m.renderOverviewTable(goalID, rows, -1)
	backgroundCode := "48;5;" + string(render.ProjectHeaderStyle().Background)

	projectLine := renderedLineContaining(t, table, "Run a 5k")
	taskLine := renderedLineContaining(t, table, "Buy shoes")
	if !strings.Contains(projectLine, backgroundCode) {
		t.Fatalf("project row missing header background %s: %q", backgroundCode, projectLine)
	}
	if got, want := lipgloss.Width(stripANSI(projectLine)), renderedTableWidth(table); got != want {
		t.Fatalf("project row width = %d, want full table width %d: %q", got, want, stripANSI(projectLine))
	}
	if strings.Contains(taskLine, backgroundCode) {
		t.Fatalf("task row should not carry project header background: %q", taskLine)
	}

	m.projectInput = &projectCreateForm{goalID: goalID}
	draftTable := m.renderOverviewTable(goalID, m.overviewRows(goalID, clock.Now()), -1)
	draftLine := renderedLineContaining(t, draftTable, "Name:")
	if !strings.Contains(draftLine, backgroundCode) {
		t.Fatalf("draft project row missing header background %s: %q", backgroundCode, draftLine)
	}

	selectedTable := m.renderOverviewTable(goalID, rows, 1)
	selectedProject := renderedLineContaining(t, selectedTable, "Run a 5k")
	selectionBackground := "48;5;" + string(render.SelectionStyle().Background)
	if !strings.Contains(selectedProject, selectionBackground) {
		t.Fatalf("selected project row missing selection background %s: %q", selectionBackground, selectedProject)
	}
	if !strings.Contains(selectedProject, "38;5;"+string(render.ProgressBarTrackTone())) {
		t.Fatalf("selected project row should keep progress track tone: %q", selectedProject)
	}
	if strings.Contains(selectedProject, backgroundCode) {
		t.Fatalf("selected project row should use selection background, not tile background: %q", selectedProject)
	}
}

func TestOverviewProjectHeaderRowsStayAnchoredWhenProjectExpands(t *testing.T) {
	clock := domain.NewFakeClock(time.Date(2026, 6, 29, 9, 0, 0, 0, time.UTC))
	state := stateWithGoals(t, "Get fit")
	goalID := state.ListGoals()[0].ID
	project, err := state.AddProject(goalID, "Run a 5k", "Health", clock)
	if err != nil {
		t.Fatal(err)
	}
	deadline, _ := domain.AnchorDeadline(clock.Now(), 3, nil)
	if _, err := state.AddTask(project.ID, "Buy shoes and compare several training plans before checkout",
		domain.TaskDrivers{Importance: 4, Complexity: 2}, deadline, clock); err != nil {
		t.Fatal(err)
	}

	m := sizedClockWH(t, state, clock, 100, 40, func() error { return nil })
	collapsed := m.renderOverviewTable(goalID, m.overviewRows(goalID, clock.Now()), -1)
	collapsedOffsets := overviewMetricOffsets(t, collapsed)
	collapsedProject := renderedPlainLineContaining(t, collapsed, "Run a 5k")
	collapsedWidth := renderedTableWidth(collapsed)
	if collapsedWidth != m.innerBodyWidth() {
		t.Fatalf("collapsed Project card width = %d, want right-bound body width %d\n%s",
			collapsedWidth, m.innerBodyWidth(), stripANSI(collapsed))
	}

	m.setProjectExpanded(project.ID, true)
	expanded := m.renderOverviewTable(goalID, m.overviewRows(goalID, clock.Now()), -1)
	expandedOffsets := overviewMetricOffsets(t, expanded)
	expandedProject := renderedPlainLineContaining(t, expanded, "Run a 5k")
	expandedWidth := renderedTableWidth(expanded)

	if collapsedWidth != expandedWidth {
		t.Fatalf("Project expansion changed table width from %d to %d\ncollapsed:\n%s\nexpanded:\n%s",
			collapsedWidth, expandedWidth, stripANSI(collapsed), stripANSI(expanded))
	}
	for key, want := range collapsedOffsets {
		if got := expandedOffsets[key]; got != want {
			t.Fatalf("expanded %s offset = %d, want %d\ncollapsed:\n%s\nexpanded:\n%s",
				key, got, want, stripANSI(collapsed), stripANSI(expanded))
		}
	}
	assertOffset(t, collapsedProject, "[Health]", collapsedOffsets["Category"])
	assertOffset(t, expandedProject, "[Health]", collapsedOffsets["Category"])
	assertOffset(t, collapsedProject, render.ProgressBar(0), collapsedOffsets["Progress"])
	assertOffset(t, expandedProject, render.ProgressBar(0), collapsedOffsets["Progress"])
}

func TestOverviewExpandedTaskRowsUseInsetModuleTile(t *testing.T) {
	withANSI256(t)

	clock := domain.NewFakeClock(time.Date(2026, 6, 29, 9, 0, 0, 0, time.UTC))
	state := stateWithGoals(t, "Get fit")
	goalID := state.ListGoals()[0].ID
	taskID := addTask(t, state, "Buy shoes", domain.TaskDrivers{Importance: 4, Complexity: 2}, clock)

	m := sizedClockWH(t, state, clock, 100, 40, func() error { return nil })
	m.expandGeneralProject(goalID)
	m.setTaskInspectorExpanded(taskID, true)
	table := m.renderOverviewTable(goalID, m.overviewRows(goalID, clock.Now()), -1)
	lockedWidth := renderedTableWidth(table)
	moduleBackground := render.TaskModuleStyle().Background
	projectBackground := render.ProjectHeaderStyle().Background

	taskLine := renderedLineContaining(t, table, "Buy shoes")
	stateLine := renderedLineContaining(t, table, "State")
	titleLine := renderedLineContaining(t, table, "Title")

	assertBackgroundSpan(t, taskLine, moduleBackground, overviewTaskIndentColumn, lockedWidth)
	assertBackgroundSpan(t, stateLine, moduleBackground, overviewTaskIndentColumn, lockedWidth)
	assertBackgroundSpan(t, titleLine, moduleBackground, overviewTaskIndentColumn, lockedWidth)
	assertNoBackground(t, taskLine, projectBackground)

	taskPlain := stripANSI(taskLine)
	statePlain := stripANSI(stateLine)
	assertOffset(t, taskPlain, "[-]", overviewTaskIndentColumn)
	assertOffset(t, statePlain, "State", overviewTaskIndentColumn+4)
}

func TestOverviewCollapsedTaskRowsDoNotUseModuleTile(t *testing.T) {
	withANSI256(t)

	clock := domain.NewFakeClock(time.Date(2026, 6, 29, 9, 0, 0, 0, time.UTC))
	state := stateWithGoals(t, "Get fit")
	goalID := state.ListGoals()[0].ID
	addTask(t, state, "Buy shoes", domain.TaskDrivers{Importance: 4, Complexity: 2}, clock)

	m := sizedClockWH(t, state, clock, 100, 40, func() error { return nil })
	m.expandGeneralProject(goalID)
	table := m.renderOverviewTable(goalID, m.overviewRows(goalID, clock.Now()), -1)

	taskLine := renderedLineContaining(t, table, "Buy shoes")
	assertNoBackground(t, taskLine, render.TaskModuleStyle().Background)
}

func assertBackgroundSpan(t *testing.T, line string, background render.ANSI256, start, end int) {
	t.Helper()
	covered := backgroundColumns(line, background)
	if len(covered) < end {
		t.Fatalf("line width = %d, want at least %d: %q", len(covered), end, stripANSI(line))
	}
	for col := 0; col < end; col++ {
		if got, want := covered[col], col >= start; got != want {
			t.Fatalf("background %s at column %d = %v, want %v in %q", background, col, got, want, stripANSI(line))
		}
	}
	for col := end; col < len(covered); col++ {
		if covered[col] {
			t.Fatalf("background %s should stop at locked width %d, still active at column %d in %q", background, end, col, stripANSI(line))
		}
	}
}

func assertNoBackground(t *testing.T, line string, background render.ANSI256) {
	t.Helper()
	for col, covered := range backgroundColumns(line, background) {
		if covered {
			t.Fatalf("background %s unexpectedly active at column %d in %q", background, col, stripANSI(line))
		}
	}
}

func backgroundColumns(line string, background render.ANSI256) []bool {
	var covered []bool
	active := false
	for i := 0; i < len(line); {
		if line[i] == '\x1b' {
			j := i + 1
			if j < len(line) && line[j] == '[' {
				j++
				start := j
				for j < len(line) && line[j] != 'm' {
					j++
				}
				if j < len(line) {
					params := line[start:j]
					if params == "0" || strings.HasPrefix(params, "0;") || strings.Contains(params, ";0;") {
						active = false
					}
					if strings.Contains(params, "48;5;"+string(background)) {
						active = true
					}
					if params == "49" || strings.Contains(params, ";49") {
						active = false
					}
					j++
				}
			}
			i = j
			continue
		}
		r, size := utf8.DecodeRuneInString(line[i:])
		width := lipgloss.Width(string(r))
		for c := 0; c < width; c++ {
			covered = append(covered, active)
		}
		i += size
	}
	return covered
}

func renderedTableWidth(table string) int {
	width := 0
	for _, line := range strings.Split(table, "\n") {
		if w := lipgloss.Width(stripANSI(line)); w > width {
			width = w
		}
	}
	return width
}

func TestOverviewProjectAndTaskRowsShareGridOffsets(t *testing.T) {
	clock := domain.NewFakeClock(time.Date(2026, 6, 29, 9, 0, 0, 0, time.UTC))
	state := stateWithGoals(t, "Get fit")
	goalID := state.ListGoals()[0].ID
	project, err := state.AddProject(goalID, "Run a 5k", "Health", clock)
	if err != nil {
		t.Fatal(err)
	}
	deadline, _ := domain.AnchorDeadline(clock.Now(), 3, nil)
	task, err := state.AddTask(project.ID, "Buy shoes", domain.TaskDrivers{Importance: 4, Complexity: 2}, deadline, clock)
	if err != nil {
		t.Fatal(err)
	}
	state.Balance = domain.Balance{Available: 20}
	if _, err := state.PlaceTimeWager(task.ID, 5, time.Hour, clock); err != nil {
		t.Fatal(err)
	}

	m := sizedClockWH(t, state, clock, 100, 40, func() error { return nil })
	m.setProjectExpanded(project.ID, true)
	table := m.renderOverviewTable(goalID, m.overviewRows(goalID, clock.Now()), -1)
	header := renderedPlainLineContaining(t, table, "Project / Task")
	projectLine := renderedPlainLineContaining(t, table, "Run a 5k")
	taskLine := renderedPlainLineContaining(t, table, "Buy shoes")

	dueCol := requiredIndex(t, header, "Due in")
	ptsCol := requiredIndex(t, header, "Pts")
	wagerCol := requiredIndex(t, header, "Wager")
	categoryCol := requiredIndex(t, header, "Category")
	progressCol := requiredIndex(t, header, "Progress")
	badge := strings.TrimSpace(render.WagerBadge(&domain.Wager{Outcome: domain.WagerPending}))

	assertOffset(t, projectLine, "[Health]", categoryCol)
	assertOffset(t, taskLine, "[To Do]", categoryCol)
	assertOffset(t, projectLine, "3d 14:59", dueCol)
	assertOffset(t, taskLine, "3d 14:59", dueCol)
	assertOffset(t, projectLine, "8", ptsCol)
	assertOffset(t, taskLine, "8", ptsCol)
	assertTextAt(t, projectLine, "1", wagerCol)
	assertOffset(t, taskLine, badge, wagerCol)
	assertOffset(t, projectLine, render.ProgressBar(0), progressCol)
	if strings.Contains(taskLine, "%") {
		t.Fatalf("task row should leave Progress blank:\n%s", table)
	}
}

func TestOverviewMetricColumnsStayLockedAcrossInspectorEditors(t *testing.T) {
	clock := domain.NewFakeClock(time.Date(2026, 6, 29, 9, 0, 0, 0, time.UTC))
	state := stateWithGoals(t, "Get fit")
	goalID := state.ListGoals()[0].ID
	taskID := addTask(t, state, "Row task", domain.TaskDrivers{Importance: 4, Complexity: 2}, clock)

	m := sizedClockWH(t, state, clock, 160, 40, func() error { return nil })
	m.expandGeneralProject(goalID)
	collapsed := m.renderOverviewTable(goalID, m.overviewRows(goalID, clock.Now()), -1)
	wantOffsets := overviewMetricOffsets(t, collapsed)
	lockedWidth := renderedTableWidth(collapsed)
	assertOverviewMetricCellsAtOffsets(t, state, taskID, collapsed, wantOffsets, clock.Now())

	expanded := m
	expanded.setTaskInspectorExpanded(taskID, true)
	assertLockedOverviewMetrics(t, state, taskID, expanded, wantOffsets, clock.Now(), "expanded")

	stateEditor := expanded
	stateEditor.setTaskStateEditorExpanded(taskID, true)
	assertLockedOverviewMetrics(t, state, taskID, stateEditor, wantOffsets, clock.Now(), "state editor")

	titleEditor := expanded
	longTitle := strings.Repeat("unclamped-title-", 12) + "tail"
	titleEditor.titleEditor = &taskTitleEditForm{goalID: goalID, taskID: taskID, value: longTitle}
	titleTable := assertLockedOverviewMetrics(t, state, taskID, titleEditor, wantOffsets, clock.Now(), "title editor")
	titleLine := renderedPlainLineContaining(t, titleTable, "Title")
	if !strings.Contains(titleLine, longTitle) {
		t.Fatalf("title editor input was truncated\n%s", titleLine)
	}
	assertOffset(t, titleLine, longTitle, wantOffsets["Category"])
	if got := lipgloss.Width(titleLine); got <= lockedWidth {
		t.Fatalf("long title editor should soft-overflow past locked width %d, got %d: %q", lockedWidth, got, titleLine)
	}
	if idx, ok := titleEditor.overviewInspectorFieldIndex(goalID, taskID, taskInspectorTitle, clock.Now()); ok {
		selectedTable := titleEditor.renderOverviewTable(goalID, titleEditor.overviewRows(goalID, clock.Now()), idx)
		selectedLine := renderedPlainLineContaining(t, selectedTable, "Title")
		if !strings.Contains(selectedLine, longTitle+"|") {
			t.Fatalf("selected title editor input was truncated\n%s", selectedLine)
		}
	} else {
		t.Fatal("missing Title inspector row")
	}

	deadlineEditor := expanded
	longDeadline := strings.Repeat("02-07 ", 18) + "18:45"
	deadlineEditor.deadlineEditor = &taskDeadlineEditForm{goalID: goalID, taskID: taskID, year: 2026, value: longDeadline}
	deadlineTable := assertLockedOverviewMetrics(t, state, taskID, deadlineEditor, wantOffsets, clock.Now(), "deadline editor")
	deadlineLine := renderedPlainLineContaining(t, deadlineTable, "Exact due date")
	if !strings.Contains(deadlineLine, "2026 "+longDeadline) {
		t.Fatalf("deadline editor input was truncated\n%s", deadlineLine)
	}

	wagerEditor := expanded
	wagerEditor.wager = &wagerForm{taskID: taskID}
	assertLockedOverviewMetrics(t, state, taskID, wagerEditor, wantOffsets, clock.Now(), "wager editor")
}

func overviewMetricOffsets(t *testing.T, table string) map[string]int {
	t.Helper()
	header := renderedPlainLineContaining(t, table, "Project / Task")
	offsets := map[string]int{}
	for _, label := range []string{"Category", "Imp", "Urg", "Cmp", "Due in", "Pts", "Wager", "Progress"} {
		offsets[label] = requiredIndex(t, header, label)
	}
	return offsets
}

func assertLockedOverviewMetrics(t *testing.T, state *domain.State, taskID int, m model, want map[string]int, now time.Time, label string) string {
	t.Helper()
	goalID := state.ListGoals()[0].ID
	table := m.renderOverviewTable(goalID, m.overviewRows(goalID, now), -1)
	got := overviewMetricOffsets(t, table)
	for key, wantOffset := range want {
		if got[key] != wantOffset {
			t.Fatalf("%s %s offset = %d, want %d\n%s", label, key, got[key], wantOffset, stripANSI(table))
		}
	}
	assertOverviewMetricCellsAtOffsets(t, state, taskID, table, want, now)
	return table
}

func assertOverviewMetricCellsAtOffsets(t *testing.T, state *domain.State, taskID int, table string, offsets map[string]int, now time.Time) {
	t.Helper()
	task, ok := state.TaskByID(taskID)
	if !ok {
		t.Fatalf("task #%d missing", taskID)
	}
	projectLine := renderedPlainLineContaining(t, table, "General")
	taskLine := renderedPlainLineContaining(t, table, "Row task")

	assertTextAt(t, projectLine, "-", offsets["Category"])
	statusChip := render.PlainTaskStatusChip(task.State)
	if strings.Contains(taskLine, "[-]") {
		if strings.Contains(taskLine, statusChip) {
			t.Fatalf("expanded Task card should blank its Status cell\n%s", taskLine)
		}
	} else {
		assertOffset(t, taskLine, statusChip, offsets["Category"])
	}
	assertTextAt(t, taskLine, strconv.Itoa(task.Importance), offsets["Imp"])
	assertTextAt(t, taskLine, strconv.Itoa(int(task.EffectiveUrgency(now))), offsets["Urg"])
	assertTextAt(t, taskLine, strconv.Itoa(task.Complexity), offsets["Cmp"])
	assertTextAt(t, taskLine, plainDueTime(task.DueDate, now), offsets["Due in"])
	assertTextAt(t, taskLine, render.PlainPointsComposite(task), offsets["Pts"])
	assertTextAt(t, taskLine, "-", offsets["Wager"])
	assertOffset(t, projectLine, render.ProgressBar(0), offsets["Progress"])
}

func TestOverviewPointsCompositeShowsEarnedBonusOnly(t *testing.T) {
	withANSI256(t)

	clock := domain.NewFakeClock(time.Date(2026, 6, 29, 9, 0, 0, 0, time.UTC))
	state := stateWithGoals(t, "Get fit")
	goalID := state.ListGoals()[0].ID
	project, err := state.AddProject(goalID, "Run a 5k", "Health", clock)
	if err != nil {
		t.Fatal(err)
	}
	deadline, _ := domain.AnchorDeadline(clock.Now(), 3, nil)
	done, err := state.AddTask(project.ID, "Buy shoes", domain.TaskDrivers{Importance: 4, Complexity: 2}, deadline, clock)
	if err != nil {
		t.Fatal(err)
	}
	open, err := state.AddTask(project.ID, "Stretch", domain.TaskDrivers{Importance: 4, Complexity: 2}, deadline, clock)
	if err != nil {
		t.Fatal(err)
	}
	if err := state.StartTask(done.ID, clock); err != nil {
		t.Fatal(err)
	}
	clock.Advance(time.Minute)
	if err := state.FinishTask(done.ID, clock); err != nil {
		t.Fatal(err)
	}
	done, _ = state.TaskByID(done.ID)
	open, _ = state.TaskByID(open.ID)

	m := sizedClockWH(t, state, clock, 100, 40, func() error { return nil })
	donePointsCell := m.overviewTaskCells(done, 0, 0, clock.Now())[6]
	if got, want := stripANSI(donePointsCell), render.PlainPointsComposite(done); got != want || !strings.Contains(got, "+") {
		t.Fatalf("done-on-time points cell = %q, want earned composite %q", got, want)
	}
	for _, code := range []string{
		"38;5;" + string(render.FieldTone(render.FieldTonePoints)),
		"38;5;" + string(render.SignalTone(1)),
	} {
		if !strings.Contains(donePointsCell, code) {
			t.Fatalf("done-on-time points cell missing colour %s: %q", code, donePointsCell)
		}
	}
	if got := stripANSI(m.overviewTaskCells(open, 0, 1, clock.Now())[6]); strings.Contains(got, "+") || got != render.PlainPointsComposite(open) {
		t.Fatalf("open points cell revealed bonus early: %q", got)
	}

	m.setProjectExpanded(project.ID, true)
	table := m.renderOverviewTable(goalID, m.overviewRows(goalID, clock.Now()), -1)
	header := renderedPlainLineContaining(t, table, "Project / Task")
	doneLine := renderedPlainLineContaining(t, table, "Buy shoes")
	openLine := renderedPlainLineContaining(t, table, "Stretch")
	ptsCol := requiredIndex(t, header, "Pts")
	assertOffset(t, doneLine, render.PlainPointsComposite(done), ptsCol)
	assertTextAt(t, openLine, render.PlainPointsComposite(open), ptsCol)
}

func TestOverviewTaskStatusChipUsesSharedCategoryColumnWidth(t *testing.T) {
	clock := domain.NewFakeClock(time.Date(2026, 6, 29, 9, 0, 0, 0, time.UTC))
	state := stateWithGoals(t, "Get fit")
	goalID := state.ListGoals()[0].ID
	project, err := state.AddProject(goalID, "Run a 5k", "Health", clock)
	if err != nil {
		t.Fatal(err)
	}
	deadline, _ := domain.AnchorDeadline(clock.Now(), 3, nil)
	task, err := state.AddTask(project.ID, "Buy shoes", domain.TaskDrivers{Importance: 4, Complexity: 2}, deadline, clock)
	if err != nil {
		t.Fatal(err)
	}
	if err := state.StartTask(task.ID, clock); err != nil {
		t.Fatal(err)
	}

	m := sizedClockWH(t, state, clock, 100, 40, func() error { return nil })
	m.setProjectExpanded(project.ID, true)
	table := m.renderOverviewTable(goalID, m.overviewRows(goalID, clock.Now()), -1)
	header := renderedPlainLineContaining(t, table, "Project / Task")
	projectLine := renderedPlainLineContaining(t, table, "Run a 5k")
	taskLine := renderedPlainLineContaining(t, table, "Buy shoes")

	categoryCol := requiredIndex(t, header, "Category")
	dueCol := requiredIndex(t, header, "Due in")
	assertOffset(t, projectLine, "[Health]", categoryCol)
	assertOffset(t, taskLine, "[In Progress]", categoryCol)
	assertOffset(t, projectLine, "3d 14:59", dueCol)
	assertOffset(t, taskLine, "3d 14:59", dueCol)
}

func TestOverviewExpandedStatusBlankKeepsReservedColumnWidth(t *testing.T) {
	clock := domain.NewFakeClock(time.Date(2026, 6, 29, 9, 0, 0, 0, time.UTC))
	state := stateWithGoals(t, "Get fit")
	goalID := state.ListGoals()[0].ID
	taskID := addTask(t, state, "Widest status",
		domain.TaskDrivers{Importance: 4, Complexity: 2}, clock)
	if err := state.StartTask(taskID, clock); err != nil {
		t.Fatal(err)
	}

	m := sizedClockWH(t, state, clock, 110, 40, func() error { return nil })
	m.expandGeneralProject(goalID)
	collapsed := m.renderOverviewTable(goalID, m.overviewRows(goalID, clock.Now()), -1)
	wantOffsets := overviewMetricOffsets(t, collapsed)

	m.setTaskInspectorExpanded(taskID, true)
	expanded := m.renderOverviewTable(goalID, m.overviewRows(goalID, clock.Now()), -1)
	gotOffsets := overviewMetricOffsets(t, expanded)
	for key, want := range wantOffsets {
		if gotOffsets[key] != want {
			t.Fatalf("expanded %s offset = %d, want %d\ncollapsed:\n%s\nexpanded:\n%s", key, gotOffsets[key], want, stripANSI(collapsed), stripANSI(expanded))
		}
	}

	taskLine := renderedPlainLineContaining(t, expanded, "Widest status")
	chip := render.PlainTaskStatusChip(domain.LifecycleInProgress)
	if strings.Contains(taskLine, chip) {
		t.Fatalf("expanded Task card should visually blank widest Status chip\n%s", taskLine)
	}
	task, ok := state.TaskByID(taskID)
	if !ok {
		t.Fatalf("task #%d missing", taskID)
	}
	assertTextAt(t, taskLine, strconv.Itoa(task.Importance), wantOffsets["Imp"])
	assertTextAt(t, taskLine, strconv.Itoa(int(task.EffectiveUrgency(clock.Now()))), wantOffsets["Urg"])
	assertTextAt(t, taskLine, strconv.Itoa(task.Complexity), wantOffsets["Cmp"])
	assertTextAt(t, taskLine, plainDueTime(task.DueDate, clock.Now()), wantOffsets["Due in"])
	assertTextAt(t, taskLine, render.PlainPointsComposite(task), wantOffsets["Pts"])
	assertTextAt(t, taskLine, "-", wantOffsets["Wager"])

	if idx, ok := m.overviewInspectorFieldIndex(goalID, taskID, taskInspectorState, clock.Now()); ok {
		m.taskSel = idx
	} else {
		t.Fatal("missing State row")
	}
	m.setTaskStateEditorExpanded(taskID, true)
	armed := m.renderOverviewTable(goalID, m.overviewRows(goalID, clock.Now()), -1)
	armedOffsets := overviewMetricOffsets(t, armed)
	for key, want := range wantOffsets {
		if armedOffsets[key] != want {
			t.Fatalf("armed State switch %s offset = %d, want %d\n%s", key, armedOffsets[key], want, stripANSI(armed))
		}
	}
	stateLine := renderedPlainLineContaining(t, armed, "State")
	if !strings.Contains(stateLine, "[In Progress] - [Done] [Abandon]") {
		t.Fatalf("armed State row should free-overflow inline\n%s", stateLine)
	}
}

func TestOverviewAccordionExpandCollapseCursorBehaviour(t *testing.T) {
	clock := domain.NewFakeClock(time.Date(2026, 6, 29, 9, 0, 0, 0, time.UTC))
	state := stateWithGoals(t, "Get fit")
	goal := state.ListGoals()[0]
	project, err := state.AddProject(goal.ID, "Release", "Career", clock)
	if err != nil {
		t.Fatal(err)
	}
	deadline, _ := domain.AnchorDeadline(clock.Now(), 3, nil)
	if _, err := state.AddTask(project.ID, "Project task",
		domain.TaskDrivers{Importance: 4, Complexity: 2}, deadline, clock); err != nil {
		t.Fatal(err)
	}

	m := sizedClockWH(t, state, clock, 90, 40, func() error { return nil })
	m = special(m, tea.KeyEnter) // Goal workspace, General expanded by default

	view := m.View()
	if strings.Index(view, "General") > strings.Index(view, "Release") {
		t.Errorf("General project should be pinned first\n%s", view)
	}
	if strings.Contains(view, "Project task") {
		t.Errorf("non-General Project should start collapsed\n%s", view)
	}

	m = special(m, tea.KeyEnter) // collapse General
	m = key(m, "j")              // move to Release
	m = special(m, tea.KeyEnter) // expand Release
	if !strings.Contains(m.View(), "Project task") {
		t.Fatalf("expanding Release should reveal its Task\n%s", m.View())
	}

	m = key(m, "j")              // move to Project task row
	m = special(m, tea.KeyEnter) // open Task Inspector inline
	if m.depth() != 2 {
		t.Fatalf("enter on a visible Task row should stay in workspace, depth = %d", m.depth())
	}
	if !strings.Contains(m.View(), "Project task") || !strings.Contains(m.View(), "Exact due date") {
		t.Errorf("Task Inspector did not open for the selected Task\n%s", m.View())
	}
}

func TestOverviewInlineProjectCreateCommitsFromName(t *testing.T) {
	clock := domain.NewFakeClock(time.Date(2026, 6, 29, 9, 0, 0, 0, time.UTC))
	state := stateWithGoals(t, "Get fit")
	saved := 0

	m := sizedClockWH(t, state, clock, 90, 40, func() error { saved++; return nil })
	m = special(m, tea.KeyEnter) // Goal workspace
	m = key(m, "n")
	if m.inputMode != inputProject || m.projectInput == nil {
		t.Fatalf("n did not open inline Project capture")
	}
	if !strings.Contains(m.View(), "Name:") || !strings.Contains(m.View(), "Category:") {
		t.Fatalf("draft Project tile did not render both fields\n%s", m.View())
	}
	goalID := state.ListGoals()[0].ID
	table := m.renderOverviewTable(goalID, m.overviewRows(goalID, clock.Now()), m.taskSel)
	header := renderedPlainLineContaining(t, table, "Project / Task")
	draft := renderedPlainLineContaining(t, table, "Name:")
	assertOffset(t, draft, "Category:", requiredIndex(t, header, "Category"))
	assertTextAt(t, draft, "0", requiredIndex(t, header, "Pts"))
	assertTextAt(t, draft, "0", requiredIndex(t, header, "Wager"))
	assertOffset(t, draft, render.ProgressBar(0), requiredIndex(t, header, "Progress"))

	m = key(m, "Release")
	m = special(m, tea.KeyEnter)
	if saved != 1 {
		t.Fatalf("committing Project saved %d times, want 1", saved)
	}
	projects := state.ListProjects(state.ListGoals()[0].ID)
	if len(projects) != 2 {
		t.Fatalf("projects = %+v, want General plus Release", projects)
	}
	project := projects[1]
	if project.Name != "Release" || project.Category != "" {
		t.Fatalf("created project = %+v, want Release with no Category", project)
	}
	if row, ok := selectedOverviewRow(m.overviewRows(project.GoalID, clock.Now()), m.taskSel); !ok || row.project.ID != project.ID {
		t.Fatalf("cursor did not land on new Project, row=%+v ok=%v", row, ok)
	}
}

func TestOverviewInlineProjectCreateCommitsWithCategory(t *testing.T) {
	clock := domain.NewFakeClock(time.Date(2026, 6, 29, 9, 0, 0, 0, time.UTC))
	state := stateWithGoals(t, "Get fit")
	saved := 0

	m := sizedClockWH(t, state, clock, 90, 40, func() error { saved++; return nil })
	m = special(m, tea.KeyEnter)
	m = key(m, "n")
	m = key(m, "Release")
	m = special(m, tea.KeyTab)
	if m.projectInput == nil || m.projectInput.field != projectCreateCategory {
		t.Fatalf("Tab did not focus Category")
	}
	m = key(m, "Career")
	m = special(m, tea.KeyEnter)

	if saved != 1 {
		t.Fatalf("committing Project saved %d times, want 1", saved)
	}
	projects := state.ListProjects(state.ListGoals()[0].ID)
	project := projects[1]
	if project.Name != "Release" || project.Category != "Career" {
		t.Fatalf("created project = %+v, want Release/Career", project)
	}
	if !strings.Contains(m.View(), "[Career]") {
		t.Fatalf("committed Category chip did not render\n%s", m.View())
	}
}

func TestOverviewInlineProjectCreateCancelAndEmptyRefusal(t *testing.T) {
	clock := domain.NewFakeClock(time.Date(2026, 6, 29, 9, 0, 0, 0, time.UTC))
	state := stateWithGoals(t, "Get fit")
	saved := 0

	m := sizedClockWH(t, state, clock, 90, 40, func() error { saved++; return nil })
	m = special(m, tea.KeyEnter)
	m = key(m, "n")
	m = special(m, tea.KeyEnter)
	if m.inputMode != inputProject || m.projectInput == nil || m.projectInput.err == "" {
		t.Fatalf("empty Project name should be refused in capture")
	}
	if saved != 0 || len(state.ListProjects(state.ListGoals()[0].ID)) != 1 {
		t.Fatalf("empty submit mutated state or saved: saves=%d projects=%+v", saved, state.ListProjects(state.ListGoals()[0].ID))
	}

	m = key(m, "Temporary")
	m = special(m, tea.KeyEsc)
	if m.inputMode != inputNone || m.projectInput != nil {
		t.Fatalf("Esc did not cancel inline Project capture")
	}
	if saved != 0 || len(state.ListProjects(state.ListGoals()[0].ID)) != 1 {
		t.Fatalf("cancel mutated state or saved: saves=%d projects=%+v", saved, state.ListProjects(state.ListGoals()[0].ID))
	}
	if strings.Contains(m.View(), "Temporary") {
		t.Fatalf("cancelled draft Project still rendered\n%s", m.View())
	}
}

func TestOverviewProjectRemovalGuards(t *testing.T) {
	clock := domain.NewFakeClock(time.Date(2026, 6, 29, 9, 0, 0, 0, time.UTC))
	state := stateWithGoals(t, "Get fit")
	goal := state.ListGoals()[0]
	project, err := state.AddProject(goal.ID, "Release", "", clock)
	if err != nil {
		t.Fatal(err)
	}
	deadline, _ := domain.AnchorDeadline(clock.Now(), 3, nil)
	if _, err := state.AddTask(project.ID, "Open task",
		domain.TaskDrivers{Importance: 3, Complexity: 2}, deadline, clock); err != nil {
		t.Fatal(err)
	}
	saved := 0

	m := sizedClockWH(t, state, clock, 90, 40, func() error { saved++; return nil })
	m = special(m, tea.KeyEnter)
	m = key(m, "x")
	if saved != 0 || !strings.Contains(m.notice, domain.ErrGeneralProject.Error()) {
		t.Fatalf("General removal should be refused without saving, saves=%d notice=%q", saved, m.notice)
	}
	if _, ok := state.GeneralProjectForGoal(goal.ID); !ok {
		t.Fatalf("General Project was removed")
	}

	m = key(m, "j")
	m = key(m, "x")
	if saved != 0 || !strings.Contains(m.notice, domain.ErrProjectHasOpenTasks.Error()) {
		t.Fatalf("open-task Project removal should be refused without saving, saves=%d notice=%q", saved, m.notice)
	}
	if _, ok := state.ProjectByID(project.ID); !ok {
		t.Fatalf("Project with open Tasks was removed")
	}
}

func TestOverviewProjectRemovalDeletesClosedTasksAndAutosaves(t *testing.T) {
	clock := domain.NewFakeClock(time.Date(2026, 6, 29, 9, 0, 0, 0, time.UTC))
	state := stateWithGoals(t, "Get fit")
	goal := state.ListGoals()[0]
	project, err := state.AddProject(goal.ID, "Release", "", clock)
	if err != nil {
		t.Fatal(err)
	}
	deadline, _ := domain.AnchorDeadline(clock.Now(), 3, nil)
	task, err := state.AddTask(project.ID, "Closed task",
		domain.TaskDrivers{Importance: 3, Complexity: 2}, deadline, clock)
	if err != nil {
		t.Fatal(err)
	}
	taskID := task.ID
	if err := state.StartTask(task.ID, clock); err != nil {
		t.Fatal(err)
	}
	if err := state.FinishTask(task.ID, clock); err != nil {
		t.Fatal(err)
	}
	saved := 0

	m := sizedClockWH(t, state, clock, 90, 40, func() error { saved++; return nil })
	m = special(m, tea.KeyEnter)
	m = key(m, "j")
	m = key(m, "x")

	if saved != 1 {
		t.Fatalf("successful Project removal saved %d times, want 1", saved)
	}
	if _, ok := state.ProjectByID(project.ID); ok {
		t.Fatalf("Project was not removed")
	}
	for _, got := range state.ListTasks() {
		if got.ID == taskID || got.ProjectID == project.ID {
			t.Fatalf("closed Task under removed Project survived: %+v", got)
		}
	}
	if strings.Contains(m.View(), "Release") || strings.Contains(m.View(), "Closed task") {
		t.Fatalf("removed Project or closed Task still rendered\n%s", m.View())
	}
}

func TestGlobalMatrixCollisionGrouping(t *testing.T) {
	clock := domain.NewFakeClock(time.Date(2026, 6, 29, 9, 0, 0, 0, time.UTC))
	state := stateWithGoals(t, "Get fit")
	addTask(t, state, "Crowded one",
		domain.TaskDrivers{Importance: 5, Complexity: 3}, clock)
	addTask(t, state, "Crowded two",
		domain.TaskDrivers{Importance: 5, Complexity: 3}, clock)

	m := sizedClockWH(t, state, clock, 90, 40, func() error { return nil })
	view := key(m, "2").View() // the global Matrix tab

	if strings.Contains(view, "(1+)") {
		t.Errorf("two-point exact collision should split on global graph\n%s", view)
	}
	for _, want := range []string{"(1)", "(2)"} {
		if !strings.Contains(view, want) {
			t.Errorf("global graph missing split marker %q\n%s", want, view)
		}
	}
	for _, want := range []string{"#1 Crowded one", "#2 Crowded two"} {
		if !strings.Contains(view, want) {
			t.Errorf("global graph legend missing %q\n%s", want, view)
		}
	}
}

// TestWagerBadgeShownInLists covers an active Wager being badged in list views: it
// shows in the Goal screen list and disappears once the Task is finished (settled).
func TestWagerBadgeShownInLists(t *testing.T) {
	clock := domain.NewFakeClock(time.Date(2026, 6, 29, 9, 0, 0, 0, time.UTC))
	state := stateWithGoals(t, "Get fit")
	id := addTask(t, state, "Staked task",
		domain.TaskDrivers{Importance: 3, Complexity: 3}, clock)
	state.Balance = domain.Balance{Available: 50}
	if _, err := state.PlaceTimeWager(id, 10, time.Hour, clock); err != nil {
		t.Fatal(err)
	}

	m := sizedClock(t, state, clock, func() error { return nil })
	m = special(m, tea.KeyEnter) // drill into the Goal
	if !strings.Contains(m.View(), "⚑") {
		t.Errorf("active wager not badged in the Goal list\n%s", m.View())
	}
}

// TestReviewTabShowsSummarySections covers the Review tab rendering the three
// framed panes (Completed / Daily Quota / Wagers settled) with the Weekly Gain
// header, and friendly "(none)" placeholders when nothing has happened in the
// trailing window.
func TestReviewTabShowsSummarySections(t *testing.T) {
	clock := domain.NewFakeClock(time.Date(2026, 6, 29, 9, 0, 0, 0, time.UTC))
	m := sizedClockWH(t, stateWithGoals(t, "Get fit"), clock, 80, 40, func() error { return nil })

	view := key(m, "3").View() // jump to the Review tab

	for _, want := range []string{
		"Weekly Review", "Weekly Gain: 0",
		"Completed", "Daily Quota", "Wagers settled", "(none)",
	} {
		if !strings.Contains(view, want) {
			t.Errorf("Review tab missing %q\n%s", want, view)
		}
	}
}

func TestReviewTabShowsDailyQuotaLedger(t *testing.T) {
	clock := domain.NewFakeClock(time.Date(2026, 6, 29, 12, 0, 0, 0, time.UTC))
	state := stateWithGoals(t, "Get fit")
	state.QuotaDayLog = []domain.QuotaDayRecord{
		{Date: time.Date(2026, 6, 23, 0, 0, 0, 0, time.UTC), Met: true},
		{Date: time.Date(2026, 6, 24, 0, 0, 0, 0, time.UTC), Met: false, Penalty: 25},
		{Date: time.Date(2026, 6, 25, 0, 0, 0, 0, time.UTC), Met: false},
	}
	// A wide, tall window so the Daily Quota table (top-right) shows all seven days
	// and its full `Date | Quota Met | Exceeded by` columns without clipping.
	m := sizedClockWH(t, state, clock, 110, 44, func() error { return nil })

	view := stripANSI(key(m, "3").View())

	for _, want := range []string{
		"Daily Quota",
		"Date", "Quota Met", "Exceeded by",
		"Tue 23.06", "met",
		"Wed 24.06", "missed -25",
		"Thu 25.06", "missed",
		"Mon 29.06", "--",
	} {
		if !strings.Contains(view, want) {
			t.Errorf("Review quota ledger missing %q\n%s", want, view)
		}
	}
}

// TestReviewTabReportsFinishedTaskWithoutSaving covers the Review tab listing a
// Task finished inside the window (with its earned Points) while being purely
// read-only: entering and scrolling it never runs the save seam.
func TestReviewTabReportsFinishedTaskWithoutSaving(t *testing.T) {
	clock := domain.NewFakeClock(time.Date(2026, 6, 29, 9, 0, 0, 0, time.UTC))
	state := stateWithGoals(t, "Get fit")
	id := addTask(t, state, "Did the thing",
		domain.TaskDrivers{Importance: 3, Complexity: 3}, clock)
	if err := state.StartTask(id, clock); err != nil {
		t.Fatal(err)
	}
	if err := state.FinishTask(id, clock); err != nil {
		t.Fatal(err)
	}

	saved := false
	// A wide window so the whole finished-Task row fits the Completed pane (the
	// re-homed Issue-016 row is long; Issue 085 gives it fixed columns).
	m := sizedClockWH(t, state, clock, 140, 24, func() error { saved = true; return nil })

	m = key(m, "3") // enter the Review tab
	m = key(m, "j") // scroll down
	m = special(m, tea.KeyDown)
	view := m.View()

	if !strings.Contains(view, "Did the thing") {
		t.Errorf("Review tab missing the finished Task\n%s", view)
	}
	if !strings.Contains(stripANSI(view), "16 [9 +7]") {
		t.Errorf("Review tab missing the gold/green points composite\n%s", view)
	}
	if saved {
		t.Error("the read-only Review tab ran the save seam")
	}
}

// TestReviewCompletedRowFormatting covers the Completed pane's final per-row
// formatting: the gold/green `total [base +bonus]` composite, a base-only gold
// cell for a late finish (no bonus), the muted DD.MM date, no `#id` prefix, and
// newest-first ordering.
func TestReviewCompletedRowFormatting(t *testing.T) {
	clock := domain.NewFakeClock(time.Date(2026, 6, 29, 9, 0, 0, 0, time.UTC))
	m := sizedClockWH(t, stateWithGoals(t, "Get fit"), clock, 120, 30, func() error { return nil })

	r := domain.WeeklyReview{
		FinishedTasks: []domain.ReviewedTask{
			{ID: 7, Title: "Older on time", Points: 5, Bonus: 3,
				FinishedAt: time.Date(2026, 6, 24, 8, 0, 0, 0, time.UTC)},
			{ID: 8, Title: "Newer late", Points: 10, Bonus: 0,
				FinishedAt: time.Date(2026, 6, 28, 8, 0, 0, 0, time.UTC)},
		},
	}
	content := stripANSI(m.reviewCompletedContent(r))

	for _, want := range []string{"24.06", "28.06", "8 [5 +3]", "Older on time", "Newer late"} {
		if !strings.Contains(content, want) {
			t.Errorf("Completed row missing %q\n%s", want, content)
		}
	}
	if strings.Contains(content, "#7") || strings.Contains(content, "#8") {
		t.Errorf("Completed rows should drop the #id prefix\n%s", content)
	}
	// The late finish shows base only (10) with no bonus brackets on its line.
	lines := strings.Split(content, "\n")
	if len(lines) != 2 {
		t.Fatalf("want 2 completed rows, got %d\n%s", len(lines), content)
	}
	if !strings.Contains(lines[0], "Newer late") {
		t.Errorf("newest-first ordering broken: first row = %q", lines[0])
	}
	if strings.Contains(lines[0], "[") {
		t.Errorf("late finish should show base only, no [base +bonus]: %q", lines[0])
	}
}

// TestReviewQuotaTableCells covers the Daily Quota table's Met-cell states and the
// mode-aware Exceeded-by cell: points overshoot, task-count overshoot, a missed
// day (em dash), a no-record day, and a pre-overshoot record (Target 0).
func TestReviewQuotaTableCells(t *testing.T) {
	withANSI256(t)
	clock := domain.NewFakeClock(time.Date(2026, 6, 29, 9, 0, 0, 0, time.UTC))
	m := sizedClockWH(t, stateWithGoals(t, "Get fit"), clock, 120, 30, func() error { return nil })

	day := func(d int) time.Time { return time.Date(2026, 6, d, 0, 0, 0, 0, time.UTC) }
	r := domain.WeeklyReview{QuotaDays: []domain.ReviewedQuotaDay{
		{Date: day(23), HasRecord: true, Met: true, Progress: 120, Target: 100, Mode: domain.QuotaModePoints},
		{Date: day(24), HasRecord: true, Met: true, Progress: 5, Target: 2, Mode: domain.QuotaModeTaskCount},
		{Date: day(25), HasRecord: true, Met: false, PenaltyDebited: 25, Target: 100, Mode: domain.QuotaModePoints},
		{Date: day(26), HasRecord: false},
		{Date: day(27), HasRecord: true, Met: true, Target: 0}, // pre-ADR-0025 record
	}}
	content := stripANSI(m.reviewQuotaContent(r))

	for _, want := range []string{
		"Date", "Quota Met", "Exceeded by",
		"+20 pts",   // points-mode overshoot
		"+3 tasks",  // task-count-mode overshoot
		"missed -25", // penalty appended
		"—",          // missed day has no overshoot
		"--",         // no-record and pre-overshoot both render --
	} {
		if !strings.Contains(content, want) {
			t.Errorf("Quota table missing %q\n%s", want, content)
		}
	}

	// The met/missed cells carry the green/red signal tones.
	styled := m.reviewQuotaContent(r)
	if !strings.Contains(styled, "38;5;"+string(render.SignalTone(1))) {
		t.Error("met/overshoot cells should be green")
	}
	if !strings.Contains(styled, "38;5;"+string(render.SignalTone(5))) {
		t.Error("missed cell should be red")
	}
}

// TestReviewWagerRowFormatting covers the Wagers settled pane: signed net points
// coloured green on a win and red on a loss, all settled wagers shown (losses
// included), newest-first, and no aggregate line.
func TestReviewWagerRowFormatting(t *testing.T) {
	withANSI256(t)
	clock := domain.NewFakeClock(time.Date(2026, 6, 29, 9, 0, 0, 0, time.UTC))
	m := sizedClockWH(t, stateWithGoals(t, "Get fit"), clock, 120, 30, func() error { return nil })

	r := domain.WeeklyReview{WagersSettled: []domain.ReviewedWager{
		{TaskID: 1, TaskTitle: "Old win", Outcome: domain.WagerWon, NetPoints: 20,
			ResolvedAt: time.Date(2026, 6, 25, 8, 0, 0, 0, time.UTC)},
		{TaskID: 2, TaskTitle: "New loss", Outcome: domain.WagerLost, NetPoints: -7,
			ResolvedAt: time.Date(2026, 6, 28, 8, 0, 0, 0, time.UTC)},
	}}
	content := stripANSI(m.reviewWagersContent(r))

	for _, want := range []string{"Old win", "+20", "New loss", "-7"} {
		if !strings.Contains(content, want) {
			t.Errorf("Wager rows missing %q\n%s", want, content)
		}
	}
	if strings.Contains(content, "net") || strings.Contains(content, "won ") || strings.Contains(content, "stake") {
		t.Errorf("Wager pane should drop the aggregate/stake line\n%s", content)
	}
	lines := strings.Split(content, "\n")
	if len(lines) != 2 || !strings.Contains(lines[0], "New loss") {
		t.Errorf("wagers should be newest-first with no summary line\n%s", content)
	}

	styled := m.reviewWagersContent(r)
	if !strings.Contains(styled, "38;5;"+string(render.SignalTone(1))) {
		t.Error("winning wager net should be green")
	}
	if !strings.Contains(styled, "38;5;"+string(render.SignalTone(5))) {
		t.Error("losing wager net should be red")
	}
}

// reviewWithFinishedTasks seeds n Tasks finished inside the trailing window, so the
// Completed pane has enough rows to overflow (and thus scroll) at test sizes.
func reviewWithFinishedTasks(t *testing.T, clock domain.Clock, n int) *domain.State {
	t.Helper()
	state := stateWithGoals(t, "Get fit")
	for i := 0; i < n; i++ {
		id := addTask(t, state, fmt.Sprintf("Task %d", i),
			domain.TaskDrivers{Importance: 3, Complexity: 3}, clock)
		if err := state.StartTask(id, clock); err != nil {
			t.Fatal(err)
		}
		if err := state.FinishTask(id, clock); err != nil {
			t.Fatal(err)
		}
	}
	return state
}

// TestReviewDefaultFocusIsCompletedOnEntry covers the Review tab always opening with
// the Completed pane focused, even after focus was moved on a previous visit.
func TestReviewDefaultFocusIsCompletedOnEntry(t *testing.T) {
	clock := domain.NewFakeClock(time.Date(2026, 6, 29, 9, 0, 0, 0, time.UTC))
	m := sizedClockWH(t, stateWithGoals(t, "Get fit"), clock, 80, 40, func() error { return nil })

	m = key(m, "3")
	if m.reviewFocus != reviewPaneCompleted {
		t.Fatalf("default review focus = %d, want Completed (%d)", m.reviewFocus, reviewPaneCompleted)
	}

	m = special(m, tea.KeyTab) // move focus away, leave, and re-enter
	m = key(m, "1")            // back to Goals
	m = key(m, "3")            // re-enter Review
	if m.reviewFocus != reviewPaneCompleted {
		t.Fatalf("review focus on re-entry = %d, want Completed", m.reviewFocus)
	}
}

// TestReviewFocusCyclesBothDirectionsWithWrap covers Tab/Shift+Tab, h/l, and the
// left/right arrows all moving pane focus in reading order with wrap.
func TestReviewFocusCyclesBothDirectionsWithWrap(t *testing.T) {
	clock := domain.NewFakeClock(time.Date(2026, 6, 29, 9, 0, 0, 0, time.UTC))
	m := sizedClockWH(t, stateWithGoals(t, "Get fit"), clock, 80, 40, func() error { return nil })
	m = key(m, "3")

	forward := func(step model, want int, how string) model {
		if step.reviewFocus != want {
			t.Fatalf("after %s focus = %d, want %d", how, step.reviewFocus, want)
		}
		return step
	}

	// Tab walks Completed -> Quota -> Wagers -> Completed (wrap).
	m = forward(special(m, tea.KeyTab), reviewPaneQuota, "tab")
	m = forward(special(m, tea.KeyTab), reviewPaneWagers, "tab")
	m = forward(special(m, tea.KeyTab), reviewPaneCompleted, "tab wrap")
	// Shift+Tab wraps backward to Wagers.
	m = forward(special(m, tea.KeyShiftTab), reviewPaneWagers, "shift+tab wrap")
	// l advances (wrapping Wagers -> Completed); h retreats.
	m = forward(key(m, "l"), reviewPaneCompleted, "l wrap")
	m = forward(key(m, "h"), reviewPaneWagers, "h wrap")
	// Arrow keys mirror h/l.
	m = forward(special(m, tea.KeyRight), reviewPaneCompleted, "right wrap")
	forward(special(m, tea.KeyLeft), reviewPaneWagers, "left wrap")
}

// TestReviewFocusedScrollMovesOnlyFocusedPane covers j/k scrolling only the focused
// pane and never the others.
func TestReviewFocusedScrollMovesOnlyFocusedPane(t *testing.T) {
	clock := domain.NewFakeClock(time.Date(2026, 6, 29, 9, 0, 0, 0, time.UTC))
	state := reviewWithFinishedTasks(t, clock, 24)
	m := sizedClockWH(t, state, clock, 80, 24, func() error { return nil })

	m = key(m, "3") // Review, Completed focused
	m = key(m, "j")
	m = key(m, "j")

	if m.reviewPanes[reviewPaneCompleted].YOffset == 0 {
		t.Fatal("focused Completed pane did not scroll on j")
	}
	if off := m.reviewPanes[reviewPaneQuota].YOffset; off != 0 {
		t.Fatalf("scroll leaked into Quota pane: YOffset = %d", off)
	}
	if off := m.reviewPanes[reviewPaneWagers].YOffset; off != 0 {
		t.Fatalf("scroll leaked into Wagers pane: YOffset = %d", off)
	}

	// Focus Quota, scroll it, and confirm Completed's offset is untouched.
	completedOffset := m.reviewPanes[reviewPaneCompleted].YOffset
	m = special(m, tea.KeyTab) // -> Quota
	m = key(m, "j")
	if m.reviewPanes[reviewPaneCompleted].YOffset != completedOffset {
		t.Fatal("scrolling Quota disturbed the Completed pane offset")
	}
}

// TestReviewFocusKeysDoNotSwitchTopLevelTab covers the Review tab owning Tab/h/l so
// they move pane focus rather than leaking into top-level tab switching, while the
// numeric tab keys still switch tabs.
func TestReviewFocusKeysDoNotSwitchTopLevelTab(t *testing.T) {
	clock := domain.NewFakeClock(time.Date(2026, 6, 29, 9, 0, 0, 0, time.UTC))
	m := sizedClockWH(t, stateWithGoals(t, "Get fit"), clock, 80, 40, func() error { return nil })
	m = key(m, "3")

	m = special(m, tea.KeyTab)
	if m.active != tabReview {
		t.Fatalf("Tab leaked to top-level switch: active = %v, want Review", m.active)
	}
	if m.reviewFocus != reviewPaneQuota {
		t.Fatalf("Tab did not move pane focus: focus = %d", m.reviewFocus)
	}
	m = key(m, "l")
	if m.active != tabReview {
		t.Fatalf("l leaked to top-level switch: active = %v", m.active)
	}

	// The numeric tab-switch keys still work.
	if got := key(m, "2").active; got != tabMatrix {
		t.Fatalf("2 should switch to Matrix, got %v", got)
	}
	if got := key(m, "1").active; got != tabGoals {
		t.Fatalf("1 should switch to Goals, got %v", got)
	}
}

// TestReviewHeaderShowsWeeklyGain covers the window earning figure rendering on the
// heading row (right of Weekly Review) in the success-green earning tone.
func TestReviewHeaderShowsWeeklyGain(t *testing.T) {
	withANSI256(t)
	clock := domain.NewFakeClock(time.Date(2026, 6, 29, 9, 0, 0, 0, time.UTC))
	state := reviewWithFinishedTasks(t, clock, 1) // I3/C3 pays 9 base + 7 bonus = 16
	m := sizedClockWH(t, state, clock, 80, 40, func() error { return nil })

	raw := key(m, "3").View()
	line := renderedLineContaining(t, raw, "Weekly Gain")
	if !strings.Contains(stripANSI(line), "Weekly Gain: 16") {
		t.Fatalf("header missing Weekly Gain: 16\n%s", stripANSI(line))
	}
	if !strings.Contains(stripANSI(line), "Weekly Review") {
		t.Fatalf("Weekly Gain not on the heading row with Weekly Review\n%s", stripANSI(line))
	}
	if !strings.Contains(line, "38;5;"+string(render.SignalTone(1))) {
		t.Fatalf("Weekly Gain not in the success-green tone %s\n%q", render.SignalTone(1), line)
	}
}

// TestReviewNarrowWidthStacksThreePanes covers the narrow-width fallback: the three
// panes stack vertically full width while keeping independent focus + scroll.
func TestReviewNarrowWidthStacksThreePanes(t *testing.T) {
	clock := domain.NewFakeClock(time.Date(2026, 6, 29, 9, 0, 0, 0, time.UTC))
	m := sizedClockWH(t, stateWithGoals(t, "Get fit"), clock, 34, 44, func() error { return nil })
	m = key(m, "3")

	if geom := m.reviewGeometry(); !geom.stacked {
		t.Fatalf("expected stacked layout at narrow width, got two-column")
	}

	view := stripANSI(m.View())
	for _, want := range []string{"Completed", "Daily Quota", "Wagers settled"} {
		if !strings.Contains(view, want) {
			t.Errorf("narrow Review missing pane %q\n%s", want, view)
		}
	}

	// Focus still cycles the same three panes on the single stacked axis.
	m = special(m, tea.KeyTab)
	if m.reviewFocus != reviewPaneQuota {
		t.Fatalf("narrow focus after Tab = %d, want Quota", m.reviewFocus)
	}
}

// openWagerForm opens the first Task's detail and presses `w` to open the
// placement form.
func openWagerForm(m model) model {
	m = openFirstTask(m)
	row, ok := selectedOverviewRow(m.overviewRows(m.stack[len(m.stack)-1].goalID, m.clock.Now()), m.taskSel)
	if ok && row.kind == overviewTaskRow {
		m.wager = &wagerForm{taskID: row.task.ID}
	}
	return m
}

// placeTimeWager walks the form: choose Time (the default), stake, and a duration.
func placeTimeWager(m model, stake, within string) model {
	m = special(m, tea.KeyEnter) // kind: Time (cursor starts on it)
	m = key(m, stake)
	m = special(m, tea.KeyEnter)
	m = key(m, within)
	return special(m, tea.KeyEnter) // submit
}

// TestWagerTimePlacementReservesEscrowAndSaves covers the happy path for a Time
// wager form: the stake is reserved into escrow, the status-bar balance and the
// Task badge update, and the placement autosaves.
func TestWagerTimePlacementReservesEscrowAndSaves(t *testing.T) {
	clock := domain.NewFakeClock(time.Date(2026, 6, 29, 9, 0, 0, 0, time.UTC))
	saved := false
	state := stateWithGoals(t, "Get fit")
	id := addTask(t, state, "Staked task",
		domain.TaskDrivers{Importance: 3, Complexity: 3}, clock)
	state.Balance = domain.Balance{Available: 50}

	m := sizedClock(t, state, clock, func() error { saved = true; return nil })
	m = openWagerForm(m)
	if m.wager == nil {
		t.Fatal("test setup did not open the placement form")
	}
	m = placeTimeWager(m, "10", "30m")

	if m.wager != nil {
		t.Fatal("a successful placement should close the form")
	}
	if !saved {
		t.Error("placing a wager did not autosave")
	}
	if got := state.Balance; got.Available != 40 || got.Escrowed != 10 {
		t.Errorf("escrow not reserved: balance = %+v, want 40 available / 10 escrowed", got)
	}
	task, _ := state.TaskByID(id)
	if task.Wager == nil || task.Wager.Kind != domain.WagerTime || task.Wager.Stake != 10 {
		t.Errorf("time wager not placed: %+v", task.Wager)
	}
	view := m.View()
	if !strings.Contains(view, "10 escrowed") {
		t.Errorf("status bar balance not updated\n%s", view)
	}
	// Confirm the Overview Task row is badged for its active wager.
	if !strings.Contains(m.View(), "⚑") {
		t.Errorf("active wager not badged after placement\n%s", m.View())
	}
}

// TestWagerDatePlacement covers placing a Date wager through the form.
func TestWagerDatePlacement(t *testing.T) {
	clock := domain.NewFakeClock(time.Date(2026, 6, 29, 9, 0, 0, 0, time.UTC))
	state := stateWithGoals(t, "Get fit")
	id := addTask(t, state, "Dated bet",
		domain.TaskDrivers{Importance: 3, Complexity: 3}, clock)
	state.Balance = domain.Balance{Available: 50}

	m := sizedClock(t, state, clock, func() error { return nil })
	m = openWagerForm(m)
	m = key(m, "j")              // move cursor to Date
	m = special(m, tea.KeyEnter) // choose Date
	m = key(m, "12")
	m = special(m, tea.KeyEnter)
	m = special(m, tea.KeyEnter) // submit

	if m.wager != nil {
		t.Fatal("a successful placement should close the form")
	}
	task, _ := state.TaskByID(id)
	if task.Wager == nil || task.Wager.Kind != domain.WagerDate || task.Wager.Stake != 12 {
		t.Errorf("date wager not placed: %+v", task.Wager)
	}
	if task.Wager.Deadline == nil || task.Wager.Deadline.Hour() != 23 || task.Wager.Deadline.Minute() != 59 {
		t.Errorf("date wager did not keep the seeded deadline time: %+v", task.Wager.Deadline)
	}
	if got := state.Balance; got.Available != 38 || got.Escrowed != 12 {
		t.Errorf("escrow not reserved: balance = %+v", got)
	}
}

func TestInspectorWagerRowPlacesDateWagerWithDeadlineSeed(t *testing.T) {
	clock := domain.NewFakeClock(time.Date(2026, 7, 1, 10, 0, 0, 0, time.UTC))
	saved := 0
	state := stateWithGoals(t, "Get fit")
	id := addTask(t, state, "Dated bet",
		domain.TaskDrivers{Importance: 3, Complexity: 3}, clock)
	state.Balance = domain.Balance{Available: 50}
	seed := time.Date(2026, 7, 2, 18, 45, 0, 0, time.UTC)
	forceTaskDeadline(t, state, id, seed)

	m := openFirstTask(sizedClockWH(t, state, clock, 120, 40, func() error { saved++; return nil }))
	m = selectWagerRowFromTaskRow(m)
	if view := stripANSI(m.View()); !strings.Contains(view, "Wager") || !strings.Contains(view, "set wager") {
		t.Fatalf("Inspector Wager row did not offer placement\n%s", view)
	}

	m = special(m, tea.KeyEnter)
	if m.wager == nil || m.wager.taskID != id {
		t.Fatalf("Inspector Wager row did not open placement: %+v", m.wager)
	}
	m = key(m, "j")              // Date
	m = special(m, tea.KeyEnter) // choose Date
	m = key(m, "7")
	m = special(m, tea.KeyEnter)
	if m.wager == nil || m.wager.step != wagerStepTarget {
		t.Fatalf("Date wager did not reach target step: %+v", m.wager)
	}
	if got, want := m.wager.dateYear, 2026; got != want {
		t.Fatalf("Date wager year seed = %d, want %d", got, want)
	}
	if got, want := m.wager.target, "02-07 18:45"; got != want {
		t.Fatalf("Date wager target seed = %q, want %q", got, want)
	}
	if line := stripANSI(m.renderWager()); !strings.Contains(line, "2026") || !strings.Contains(line, "02-07 18:45") {
		t.Fatalf("Date wager target template did not render the seed\n%s", line)
	}

	for m.wager != nil && m.wager.target != "" {
		m = special(m, tea.KeyBackspace)
	}
	m = key(m, "02-07")
	m = special(m, tea.KeyEnter)

	if m.wager != nil {
		t.Fatal("a successful Inspector placement should close the form")
	}
	if saved != 1 {
		t.Fatalf("Inspector wager placement should autosave once, saw %d", saved)
	}
	task, _ := state.TaskByID(id)
	if task.Wager == nil || task.Wager.Kind != domain.WagerDate || task.Wager.Stake != 7 {
		t.Fatalf("date wager not placed from Inspector: %+v", task.Wager)
	}
	if task.Wager.Deadline == nil || !task.Wager.Deadline.Equal(seed) {
		t.Fatalf("date wager deadline = %v, want %v", task.Wager.Deadline, seed)
	}
	view := stripANSI(m.View())
	for _, want := range []string{"7 points", "Thu 02-07-2026 18:45"} {
		if !strings.Contains(view, want) {
			t.Fatalf("Inspector active wager display missing %q\n%s", want, view)
		}
	}
}

func TestInspectorWagerRowTimeCountdownPauseResume(t *testing.T) {
	clock := domain.NewFakeClock(time.Date(2026, 7, 1, 10, 0, 0, 0, time.UTC))
	saved := 0
	state := stateWithGoals(t, "Get fit")
	goalID := state.ListGoals()[0].ID
	id := addTask(t, state, "Timed bet",
		domain.TaskDrivers{Importance: 3, Complexity: 3}, clock)
	state.Balance = domain.Balance{Available: 50}
	if _, err := state.PlaceTimeWager(id, 10, time.Hour, clock); err != nil {
		t.Fatal(err)
	}

	m := openFirstTask(sizedClockWH(t, state, clock, 120, 40, func() error { saved++; return nil }))
	m = startSelectedTaskFromInspector(m)
	if idx, ok := m.overviewInspectorFieldIndex(goalID, id, taskInspectorState, clock.Now()); ok {
		m.taskSel = idx
	}
	if hint := stripANSI(m.renderHint(120)); strings.Contains(hint, "pause") || strings.Contains(hint, "resume") {
		t.Fatalf("State row should not offer pause/resume: %s", hint)
	}
	if idx, ok := m.overviewInspectorFieldIndex(goalID, id, taskInspectorWager, clock.Now()); ok {
		m.taskSel = idx
	} else {
		t.Fatal("missing Wager row")
	}
	if view := stripANSI(m.View()); !strings.Contains(view, "[1h 0m 0s left]") {
		t.Fatalf("running Time wager should show full countdown\n%s", view)
	}
	if hint := stripANSI(m.renderHint(120)); !strings.Contains(hint, "enter: pause") {
		t.Fatalf("Wager row should offer pause while running: %s", hint)
	}

	clock.Advance(30 * time.Second)
	if view := stripANSI(m.View()); !strings.Contains(view, "[59m 30s left]") {
		t.Fatalf("countdown did not tick down\n%s", view)
	}

	m = special(m, tea.KeyEnter) // pause from Wager row
	task, _ := state.TaskByID(id)
	if task.IsRunning() {
		t.Fatal("Wager row pause left the Task running")
	}
	if saved < 2 {
		t.Fatalf("start and pause should autosave, saw %d", saved)
	}
	clock.Advance(2 * time.Minute)
	if view := stripANSI(m.View()); !strings.Contains(view, "[59m 30s left]") {
		t.Fatalf("paused countdown should freeze\n%s", view)
	}
	if hint := stripANSI(m.renderHint(120)); !strings.Contains(hint, "enter: resume") {
		t.Fatalf("Wager row should offer resume while paused: %s", hint)
	}

	m = special(m, tea.KeyEnter) // resume from Wager row
	task, _ = state.TaskByID(id)
	if !task.IsRunning() {
		t.Fatal("Wager row resume did not restart timing")
	}
	clock.Advance(30 * time.Second)
	if view := stripANSI(m.View()); !strings.Contains(view, "[59m 0s left]") {
		t.Fatalf("resumed countdown did not continue\n%s", view)
	}
}

// TestWagerRejectsInsufficientFundsInline covers the insufficient-available
// rejection: it is shown inline, the form stays open, and no points move.
func TestWagerRejectsInsufficientFundsInline(t *testing.T) {
	clock := domain.NewFakeClock(time.Date(2026, 6, 29, 9, 0, 0, 0, time.UTC))
	saved := false
	state := stateWithGoals(t, "Get fit")
	id := addTask(t, state, "Task",
		domain.TaskDrivers{Importance: 3, Complexity: 3}, clock)
	state.Balance = domain.Balance{Available: 5}

	m := sizedClock(t, state, clock, func() error { saved = true; return nil })
	m = openWagerForm(m)
	m = placeTimeWager(m, "10", "30m") // stake exceeds available

	if m.wager == nil {
		t.Fatal("an insufficient-funds rejection should keep the form open")
	}
	if !strings.Contains(m.View(), "not enough available points") {
		t.Errorf("insufficient-funds error not shown inline\n%s", m.View())
	}
	if saved {
		t.Error("a rejected placement must not save")
	}
	if got := state.Balance; got.Available != 5 || got.Escrowed != 0 {
		t.Errorf("a rejected placement moved points: %+v", got)
	}
	if task, _ := state.TaskByID(id); task.Wager != nil {
		t.Errorf("a rejected placement attached a wager: %+v", task.Wager)
	}
}

// TestWagerRejectsExistingWagerInline covers the one-active-wager rule surfacing
// inline when a second wager is attempted on a Task that already has one.
func TestWagerRejectsExistingWagerInline(t *testing.T) {
	clock := domain.NewFakeClock(time.Date(2026, 6, 29, 9, 0, 0, 0, time.UTC))
	state := stateWithGoals(t, "Get fit")
	id := addTask(t, state, "Task",
		domain.TaskDrivers{Importance: 3, Complexity: 3}, clock)
	state.Balance = domain.Balance{Available: 50}
	if _, err := state.PlaceTimeWager(id, 10, time.Hour, clock); err != nil {
		t.Fatal(err)
	}

	m := sizedClock(t, state, clock, func() error { return nil })
	m = openWagerForm(m)
	m = placeTimeWager(m, "5", "30m")

	if m.wager == nil {
		t.Fatal("an existing-wager rejection should keep the form open")
	}
	if !strings.Contains(m.View(), "already has an active wager") {
		t.Errorf("existing-wager error not shown inline\n%s", m.View())
	}
	// The original wager is untouched; only its 10 stays escrowed.
	if got := state.Balance; got.Escrowed != 10 {
		t.Errorf("a rejected second placement disturbed escrow: %+v", got)
	}
}

// TestWagerRejectsClosedTaskInline covers placing on a finished Task: the domain
// rejects it inline and no points move.
func TestWagerRejectsClosedTaskInline(t *testing.T) {
	clock := domain.NewFakeClock(time.Date(2026, 6, 29, 9, 0, 0, 0, time.UTC))
	state := stateWithGoals(t, "Get fit")
	id := addTask(t, state, "Task",
		domain.TaskDrivers{Importance: 3, Complexity: 3}, clock)
	state.Balance = domain.Balance{Available: 50}
	if err := state.StartTask(id, clock); err != nil {
		t.Fatal(err)
	}
	if err := state.FinishTask(id, clock); err != nil {
		t.Fatal(err)
	}

	m := sizedClock(t, state, clock, func() error { return nil })
	m = openWagerForm(m)
	m = placeTimeWager(m, "5", "30m")

	if m.wager == nil {
		t.Fatal("a closed-task rejection should keep the form open")
	}
	if !strings.Contains(m.View(), "cannot wager on a finished or abandoned task") {
		t.Errorf("closed-task error not shown inline\n%s", m.View())
	}
	if task, _ := state.TaskByID(id); task.Wager != nil {
		t.Error("a rejected placement attached a wager to a closed Task")
	}
}

// TestWagerRejectsInvalidInputInline covers parse-level rejections: a non-numeric
// stake blocks at the stake step, and a malformed duration blocks at the target
// step — each shown inline with nothing placed.
func TestWagerRejectsInvalidInputInline(t *testing.T) {
	clock := domain.NewFakeClock(time.Date(2026, 6, 29, 9, 0, 0, 0, time.UTC))
	state := stateWithGoals(t, "Get fit")
	id := addTask(t, state, "Task",
		domain.TaskDrivers{Importance: 3, Complexity: 3}, clock)
	state.Balance = domain.Balance{Available: 50}

	m := sizedClock(t, state, clock, func() error { return nil })
	m = openWagerForm(m)
	m = special(m, tea.KeyEnter) // choose Time
	m = key(m, "lots")           // non-numeric stake
	m = special(m, tea.KeyEnter)
	if m.wager.step != wagerStepStake {
		t.Error("a non-numeric stake should block on the stake step")
	}
	if !strings.Contains(m.View(), "stake must be a whole number") {
		t.Errorf("stake parse error not shown inline\n%s", m.View())
	}

	// Correct the stake (clear "lots"), then give a malformed duration.
	m = special(m, tea.KeyBackspace)
	m = special(m, tea.KeyBackspace)
	m = special(m, tea.KeyBackspace)
	m = special(m, tea.KeyBackspace)
	m = key(m, "5")
	m = special(m, tea.KeyEnter) // advance to target
	m = key(m, "soon")
	m = special(m, tea.KeyEnter)
	if m.wager == nil || m.wager.step != wagerStepTarget {
		t.Error("a malformed duration should keep the form on the target step")
	}
	if !strings.Contains(m.View(), "duration must be like") {
		t.Errorf("duration parse error not shown inline\n%s", m.View())
	}
	if task, _ := state.TaskByID(id); task.Wager != nil {
		t.Error("invalid input still placed a wager")
	}
}

// TestWagerEscCancelsAndStepsBack covers Esc on the kind step cancelling the form,
// and Esc on a later step walking back without losing the form.
func TestWagerEscCancelsAndStepsBack(t *testing.T) {
	clock := domain.NewFakeClock(time.Date(2026, 6, 29, 9, 0, 0, 0, time.UTC))
	state := stateWithGoals(t, "Get fit")
	addTask(t, state, "Task",
		domain.TaskDrivers{Importance: 3, Complexity: 3}, clock)
	state.Balance = domain.Balance{Available: 50}

	m := sizedClock(t, state, clock, func() error { return nil })
	m = openWagerForm(m)
	m = special(m, tea.KeyEnter) // to stake step
	m = special(m, tea.KeyEsc)   // back to kind step
	if m.wager == nil || m.wager.step != wagerStepKind {
		t.Fatalf("Esc on the stake step should step back to the kind picker")
	}
	m = special(m, tea.KeyEsc) // cancel from the kind step
	if m.wager != nil {
		t.Error("Esc on the kind step should cancel the form")
	}
}

// TestWorkspaceNestedTabsSwitchAndEscPops covers the per-goal workspace shell
// (Issue 027): drilling into a Goal opens on Overview; the nested strip switches
// via 1/2/3, Tab, and h/l to Create and Analytics (navigable placeholders); and
// Esc pops the workspace back to the Goals home table.
func TestWorkspaceNestedTabsSwitchAndEscPops(t *testing.T) {
	clock := domain.NewFakeClock(time.Date(2026, 6, 29, 9, 0, 0, 0, time.UTC))
	state := stateWithGoals(t, "Get fit")
	addTask(t, state, "A task", domain.TaskDrivers{Importance: 3, Complexity: 3}, clock)

	m := sizedClock(t, state, clock, func() error { return nil })
	m = special(m, tea.KeyEnter) // drill into the Goal workspace
	if m.wsTab != wsOverview {
		t.Fatalf("a Goal should open on Overview, got %v", m.wsTab)
	}
	// The nested strip is the visible chrome (Overview · Create · Board · Analytics).
	for _, want := range []string{"Overview", "Create", "Board", "Analytics"} {
		if !strings.Contains(m.View(), want) {
			t.Errorf("nested workspace strip missing %q\n%s", want, m.View())
		}
	}

	m = key(m, "2") // Create (digits switch from Overview)
	if m.wsTab != wsCreate {
		t.Fatalf("key 2 did not switch to Create, got %v", m.wsTab)
	}
	if !strings.Contains(m.View(), "Open tasks") {
		t.Errorf("Create tab missing its open-task pane\n%s", m.View())
	}

	// On the Create tab the typed flow owns the keyboard, so Tab (not a digit) is
	// how you leave it; Tab now advances Create -> Board.
	nxt, _ := m.Update(tea.KeyMsg{Type: tea.KeyTab})
	m = nxt.(model)
	if m.wsTab != wsBoard {
		t.Fatalf("Tab from Create did not reach Board, got %v", m.wsTab)
	}
	if !strings.Contains(m.View(), "To-Do") || !strings.Contains(m.View(), "In-Progress") {
		t.Errorf("Board tab missing its columns\n%s", m.View())
	}

	// Board -> Analytics with another Tab.
	nxtA, _ := m.Update(tea.KeyMsg{Type: tea.KeyTab})
	m = nxtA.(model)
	if m.wsTab != wsAnalytics {
		t.Fatalf("Tab from Board did not reach Analytics, got %v", m.wsTab)
	}
	if !strings.Contains(stripANSI(m.View()), "Total ") || !strings.Contains(m.View(), "Eisenhower Matrix") {
		t.Errorf("Analytics tab missing its matrix-first regions\n%s", m.View())
	}

	nextFromAnalytics, _ := m.Update(tea.KeyMsg{Type: tea.KeyTab}) // wrap forward Analytics -> Overview
	m = nextFromAnalytics.(model)
	if m.wsTab != wsOverview {
		t.Errorf("Tab did not cycle Analytics -> Overview, got %v", m.wsTab)
	}
	if got := key(m, "h").wsTab; got != wsAnalytics { // wrap backward Overview -> Analytics
		t.Errorf("h did not cycle Overview -> Analytics, got %v", got)
	}
	fwd, _ := m.Update(tea.KeyMsg{Type: tea.KeyTab})
	if fwd.(model).wsTab != wsCreate {
		t.Errorf("Tab did not advance Overview -> Create, got %v", fwd.(model).wsTab)
	}
	back, _ := m.Update(tea.KeyMsg{Type: tea.KeyShiftTab})
	if back.(model).wsTab != wsAnalytics {
		t.Errorf("Shift+Tab did not retreat Overview -> Analytics, got %v", back.(model).wsTab)
	}

	// While in the workspace, the top-level tabs are not the visible chrome.
	if strings.Contains(m.View(), "Matrix") || strings.Contains(m.View(), "Review") {
		t.Errorf("top-level tabs should be hidden inside a Goal workspace\n%s", m.View())
	}

	m = special(m, tea.KeyEsc) // pop back to the Goals home table
	if m.depth() != 1 {
		t.Fatalf("Esc did not pop the workspace, depth = %d", m.depth())
	}
	if !strings.Contains(m.View(), "Date Created") || !strings.Contains(m.View(), "Matrix") {
		t.Errorf("Esc did not return to the Goals home table\n%s", m.View())
	}
}

func TestAnalyticsTabRendersGoalMatrixProgressAndTotals(t *testing.T) {
	clock := domain.NewFakeClock(time.Date(2026, 6, 29, 9, 0, 0, 0, time.UTC))
	saved := 0
	state := stateWithGoals(t, "Get fit")
	d := domain.TaskDrivers{Importance: 4, Complexity: 2}

	doneID := addTask(t, state, "Done task", d, clock)
	if err := state.StartTask(doneID, clock); err != nil {
		t.Fatal(err)
	}
	if err := state.FinishTask(doneID, clock); err != nil {
		t.Fatal(err)
	}
	addTask(t, state, "Open task", d, clock)
	inProgressID := addTask(t, state, "Active task", d, clock)
	if err := state.StartTask(inProgressID, clock); err != nil {
		t.Fatal(err)
	}
	abandonedID := addTask(t, state, "Abandoned task", d, clock)
	if err := state.AbandonTask(abandonedID, clock); err != nil {
		t.Fatal(err)
	}

	m := sizedClock(t, state, clock, func() error { saved++; return nil })
	m = special(m, tea.KeyEnter) // drill into the Goal workspace
	m = key(m, "4")              // Analytics (fourth workspace tab, after Board)
	raw := m.View()
	view := stripANSI(raw)

	// 1 Done + 2 Open; Abandoned excluded -> total 3 and rounded progress 33%.
	for _, want := range []string{
		"Eisenhower Matrix", "Legend:", "33%",
		"Completed 1  Open 2  Total 3",
		"Open task", "Active task",
	} {
		if !strings.Contains(view, want) {
			t.Errorf("Analytics view missing %q\n%s", want, view)
		}
	}
	if strings.Contains(view, "Totals") {
		t.Errorf("Analytics should no longer render a Totals section heading\n%s", view)
	}
	if strings.Contains(view, "Abandoned task") {
		t.Errorf("Analytics matrix should exclude abandoned tasks\n%s", view)
	}
	if line := renderedPlainLineContaining(t, view, "Get fit"); !strings.Contains(line, "#1") || !strings.Contains(line, "33%") {
		t.Fatalf("Analytics header should carry Goal title, id, and right-side progress: %q", line)
	}
	if progressLabelLine(view) {
		t.Fatalf("Analytics should not render a standalone Progress label\n%s", view)
	}
	progressLine := renderedPlainLineContaining(t, view, "33%")
	if !strings.Contains(progressLine, "█") || !strings.Contains(progressLine, "░") {
		t.Fatalf("Analytics progress should use a neutral block bar, got %q", progressLine)
	}
	if strings.Contains(progressLine, "[") || strings.Contains(progressLine, "-") {
		t.Fatalf("Analytics progress should not use the old bracket/dash bar, got %q", progressLine)
	}
	if line := renderedPlainLineContaining(t, view, "Importance"); !strings.Contains(line, "Legend:") {
		t.Fatalf("Analytics matrix should render graph and locked legend side-by-side\n%s", view)
	}
	// Completion strip sits below the header line and above the matrix.
	if !(strings.Index(view, "Get fit") < strings.Index(view, "Completed 1") &&
		strings.Index(view, "Completed 1") < strings.Index(view, "Eisenhower Matrix")) {
		t.Fatalf("completion strip should render below the header and above the matrix\n%s", view)
	}
	// The strip sits on its own line directly under the progress bar (no blank gap).
	stripLine := renderedPlainLineContaining(t, view, "Completed 1")
	if strings.Contains(stripLine, "33%") {
		t.Fatalf("completion strip should be on its own line under the progress bar, got %q", stripLine)
	}
	if trimmed := strings.TrimRight(stripLine, " "); !strings.HasSuffix(trimmed, "Total 3") {
		t.Fatalf("completion strip should be right-aligned to the progress edge, got %q", stripLine)
	}
	// Values carry their required tones; labels stay muted.
	for tone, value := range map[render.ANSI256]string{
		render.TaskStatusStyle(domain.LifecycleDone).Foreground:       "1",
		render.TaskStatusStyle(domain.LifecycleInProgress).Foreground: "2",
		render.FieldTone(render.FieldToneCount):                       "3",
	} {
		if styled := colorStyle(tone).Render(value); !strings.Contains(raw, styled) {
			t.Fatalf("completion strip value %q missing tone %s\n%s", value, tone, raw)
		}
	}
	if saved != 0 {
		t.Fatalf("rendering Analytics should not autosave, saved %d times", saved)
	}
}

func progressLabelLine(view string) bool {
	for _, line := range strings.Split(view, "\n") {
		if strings.TrimSpace(line) == "Progress" {
			return true
		}
	}
	return false
}

func TestAnalyticsTabProgressBarIsZeroForEmptyGoal(t *testing.T) {
	clock := domain.NewFakeClock(time.Date(2026, 6, 29, 9, 0, 0, 0, time.UTC))
	state := stateWithGoals(t, "Empty goal")

	m := sizedClock(t, state, clock, func() error { return nil })
	m = special(m, tea.KeyEnter) // drill into the Goal workspace
	m = key(m, "4")              // Analytics (fourth workspace tab, after Board)
	view := stripANSI(m.View())

	for _, want := range []string{
		"░░░░░░░░░░░░░░░░░░░░░░░░ 0%",
		"Completed 0  Open 0  Total 0",
	} {
		if !strings.Contains(view, want) {
			t.Errorf("empty Analytics view missing %q\n%s", want, view)
		}
	}
	if strings.Contains(view, "Totals") {
		t.Errorf("empty Analytics should no longer render a Totals heading\n%s", view)
	}
}

func TestAnalyticsTabDoesNotRenderOrAppendNotes(t *testing.T) {
	clock := domain.NewFakeClock(time.Date(2026, 6, 29, 9, 0, 0, 0, time.UTC))
	saved := 0
	state := stateWithGoals(t, "Get fit")
	goalID := state.ListGoals()[0].ID
	if _, err := state.AddNote(goalID, "first note", clock); err != nil {
		t.Fatal(err)
	}
	clock.Advance(time.Hour)
	if _, err := state.AddNote(goalID, "second note", clock); err != nil {
		t.Fatal(err)
	}
	before := state.GoalNotesNewestFirst(goalID)

	m := sizedClock(t, state, clock, func() error { saved++; return nil })
	m = special(m, tea.KeyEnter) // drill into the Goal workspace
	m = key(m, "4")              // Analytics (fourth workspace tab, after Board)
	m = key(m, "  useful context  ")
	m = special(m, tea.KeyEnter)
	view := stripANSI(m.View())

	notes := state.GoalNotesNewestFirst(goalID)
	if fmt.Sprint(notes) != fmt.Sprint(before) {
		t.Fatalf("Analytics key input mutated persisted Notes: before=%+v after=%+v", before, notes)
	}
	if saved != 0 {
		t.Fatalf("Analytics note typing should not autosave, saved %d times", saved)
	}
	for _, removed := range []string{"Notes", "2026-06-29 10:00", "second note", "2026-06-29 09:00", "first note", "Add note:", "useful context"} {
		if strings.Contains(view, removed) {
			t.Fatalf("Analytics should not render Notes UI/content %q\n%s", removed, view)
		}
	}
}

func TestAnalyticsMatrixLayoutTargetAndMinimumSizes(t *testing.T) {
	clock := domain.NewFakeClock(time.Date(2026, 6, 29, 9, 0, 0, 0, time.UTC))
	state := stateWithGoals(t, "Get fit")
	addTask(t, state, "Target task", domain.TaskDrivers{Importance: 3, Complexity: 3}, clock)

	target := sizedClockWH(t, state, clock, 80, 38, func() error { return nil })
	size, legendWidth, sideBySide := analyticsMatrixGraphLayout(target.innerBodyWidth(), 20)
	if !sideBySide {
		t.Fatal("80x38 Analytics should use side-by-side graph and legend")
	}
	if size.Width >= matrix.DefaultWidth {
		t.Fatalf("80x38 Analytics graph width = %d, want narrower than old %d-column canvas", size.Width, matrix.DefaultWidth)
	}
	if legendWidth < matrixLegendMinWidth {
		t.Fatalf("Analytics legend width = %d, want at least %d", legendWidth, matrixLegendMinWidth)
	}
	target = special(target, tea.KeyEnter)
	target = key(target, "4") // Analytics (fourth workspace tab, after Board)
	if line := renderedPlainLineContaining(t, stripANSI(target.View()), "Importance"); !strings.Contains(line, "Legend:") {
		t.Fatalf("target Analytics did not render side-by-side matrix\n%s", target.View())
	}

	minimum := sizedClockWH(t, state, clock, 80, 24, func() error { return nil })
	minimum = special(minimum, tea.KeyEnter)
	minimum = key(minimum, "4") // Analytics (fourth workspace tab, after Board)
	minView := minimum.View()
	for _, want := range []string{"Get fit", "Eisenhower Matrix", "Importance", "Legend:", "Target task"} {
		if !strings.Contains(minView, want) {
			t.Errorf("80x24 Analytics missing %q\n%s", want, minView)
		}
	}
	if !strings.Contains(stripANSI(minView), "Completed 0  Open 1  Total 1") {
		t.Errorf("80x24 Analytics missing completion strip\n%s", minView)
	}
}

// TestOverviewGatedLifecycleFromRow covers the inline, state-gated lifecycle
// actions on the selected Overview row (Issue 027): a To Do cannot be finished
// directly (the key is ignored), but Start then Finish works, awards points, and
// autosaves — there is no rule-breaking completion path.
func TestOverviewGatedLifecycleFromRow(t *testing.T) {
	clock := domain.NewFakeClock(time.Date(2026, 6, 29, 9, 0, 0, 0, time.UTC))
	saved := 0
	state := stateWithGoals(t, "Get fit")
	id := addTask(t, state, "Buy running shoes",
		domain.TaskDrivers{Importance: 4, Complexity: 2}, clock)

	m := sizedClock(t, state, clock, func() error { saved++; return nil })
	m = special(m, tea.KeyEnter) // drill into the Goal workspace (Overview)
	m = key(m, "j")              // select the first Task row under General

	// Finishing a To Do directly is refused by the gate: it stays To Do.
	m = key(m, "f")
	if got, _ := state.TaskByID(id); got.State != domain.LifecycleToDo {
		t.Fatalf("finishing a To Do from the row should be ignored, state = %s", got.State.Label())
	}
	if state.Balance.Available != 0 {
		t.Errorf("a refused finish awarded points: %+v", state.Balance)
	}
	saved = 0

	// Start from the Inspector State editor: it begins timing and arms the live ticker.
	m = startSelectedTaskFromInspector(m)
	if running, ok := m.runningTask(); !ok || running.ID != id {
		t.Fatalf("Inspector State editor did not start the Task: %+v ok=%v", running, ok)
	}
	if !m.ticking {
		t.Error("starting from the row did not arm the ticker")
	}

	// Finish from the row: Done, Base Points (4×2=8) plus the on-time bonus (the
	// addTask deadline is 3 days out, finished immediately) → 13, autosaved.
	clock.Advance(time.Minute)
	m = special(m, tea.KeyEnter)
	if line := renderedPlainLineContaining(t, m.View(), "State"); !strings.Contains(line, "[In Progress] - [Done] [Abandon]") {
		t.Fatalf("In Progress State row did not render inline transition chips\n%s", line)
	}
	m = special(m, tea.KeyEnter)
	if got, _ := state.TaskByID(id); got.State != domain.LifecycleDone {
		t.Fatalf("Inspector State editor did not finish the Task, state = %s", got.State.Label())
	}
	if state.Balance.Available != 13 {
		t.Errorf("finishing did not award base + on-time bonus points: %+v", state.Balance)
	}
	if saved < 2 {
		t.Errorf("start and finish should each autosave, saw %d", saved)
	}
}

func TestInspectorStateEditorAbandonsAsSecondOption(t *testing.T) {
	clock := domain.NewFakeClock(time.Date(2026, 6, 29, 9, 0, 0, 0, time.UTC))
	saved := 0
	state := stateWithGoals(t, "Get fit")
	id := addTask(t, state, "Buy running shoes",
		domain.TaskDrivers{Importance: 4, Complexity: 2}, clock)

	m := openFirstTask(sizedClock(t, state, clock, func() error { saved++; return nil }))
	m = selectStateRowFromTaskRow(m)
	m = special(m, tea.KeyEnter)
	if !m.isTaskStateEditorExpanded(id) {
		t.Fatal("Enter should arm the State switch")
	}
	if line := renderedPlainLineContaining(t, m.View(), "State"); !strings.Contains(line, "[To Do] - [In Progress] [Abandon]") {
		t.Fatalf("State row did not render inline transition chips\n%s", line)
	}
	m = special(m, tea.KeyEsc)
	if got, _ := state.TaskByID(id); got.State != domain.LifecycleToDo {
		t.Fatalf("Esc changed state to %s", got.State.Label())
	}
	if m.isTaskStateEditorExpanded(id) {
		t.Fatal("Esc should disarm the State switch")
	}

	m = applyStateTransition(m, 1)
	if got, _ := state.TaskByID(id); got.State != domain.LifecycleAbandoned {
		t.Fatalf("Abandon option changed state to %s", got.State.Label())
	}
	if saved != 1 {
		t.Fatalf("abandon should autosave once, saw %d", saved)
	}
}

func TestInspectorTitleEditorRenamesAndAutosaves(t *testing.T) {
	clock := domain.NewFakeClock(time.Date(2026, 6, 29, 9, 0, 0, 0, time.UTC))
	saved := 0
	state := stateWithGoals(t, "Get fit")
	id := addTask(t, state, "Buy running shoes",
		domain.TaskDrivers{Importance: 4, Complexity: 2}, clock)

	m := openFirstTask(sizedClockWH(t, state, clock, 110, 40, func() error { saved++; return nil }))
	m = selectTitleRowFromTaskRow(m)
	m = special(m, tea.KeyEnter)
	if m.titleEditor == nil || m.titleEditor.value != "Buy running shoes" {
		t.Fatalf("Title editor did not prefill current title: %+v", m.titleEditor)
	}
	if line := renderedPlainLineContaining(t, m.renderOverviewTable(state.ListGoals()[0].ID, m.overviewRows(state.ListGoals()[0].ID, clock.Now()), m.taskSel), "Title"); !strings.Contains(line, "Buy running shoes|") {
		t.Fatalf("Title row did not fold out the prefilled editor\n%s", line)
	}

	m = clearTaskTitleEditor(m)
	m = key(m, "Run intervals")
	m = special(m, tea.KeyEnter)

	got, _ := state.TaskByID(id)
	if got.Title != "Run intervals" {
		t.Fatalf("Task title = %q, want renamed", got.Title)
	}
	if saved != 1 {
		t.Fatalf("renaming should autosave once, saw %d", saved)
	}
	if m.titleEditor != nil {
		t.Fatal("committing should close the Title editor")
	}
	view := stripANSI(m.View())
	if !strings.Contains(view, "Run intervals") || strings.Contains(view, "Buy running shoes") {
		t.Fatalf("Overview did not update to renamed title\n%s", view)
	}
}

func TestInspectorTitleEditorEscCancelsWithoutSaving(t *testing.T) {
	clock := domain.NewFakeClock(time.Date(2026, 6, 29, 9, 0, 0, 0, time.UTC))
	saved := 0
	state := stateWithGoals(t, "Get fit")
	id := addTask(t, state, "Buy running shoes",
		domain.TaskDrivers{Importance: 4, Complexity: 2}, clock)

	m := openFirstTask(sizedClockWH(t, state, clock, 110, 40, func() error { saved++; return nil }))
	m = selectTitleRowFromTaskRow(m)
	m = special(m, tea.KeyEnter)
	m = key(m, " draft")
	m = special(m, tea.KeyEsc)

	got, _ := state.TaskByID(id)
	if got.Title != "Buy running shoes" {
		t.Fatalf("Esc changed title to %q", got.Title)
	}
	if saved != 0 {
		t.Fatalf("Esc should not save, saw %d saves", saved)
	}
	if m.titleEditor != nil {
		t.Fatal("Esc should close the Title editor")
	}
	if strings.Contains(stripANSI(m.View()), "draft") {
		t.Fatalf("cancelled draft title still rendered\n%s", m.View())
	}
}

func TestInspectorTitleEditorRejectsEmptyWithoutSaving(t *testing.T) {
	clock := domain.NewFakeClock(time.Date(2026, 6, 29, 9, 0, 0, 0, time.UTC))
	saved := 0
	state := stateWithGoals(t, "Get fit")
	id := addTask(t, state, "Buy running shoes",
		domain.TaskDrivers{Importance: 4, Complexity: 2}, clock)

	m := openFirstTask(sizedClockWH(t, state, clock, 110, 40, func() error { saved++; return nil }))
	m = selectTitleRowFromTaskRow(m)
	m = special(m, tea.KeyEnter)
	m = clearTaskTitleEditor(m)
	m = key(m, "   ")
	m = special(m, tea.KeyEnter)

	got, _ := state.TaskByID(id)
	if got.Title != "Buy running shoes" {
		t.Fatalf("empty submit changed title to %q", got.Title)
	}
	if saved != 0 {
		t.Fatalf("empty submit should not save, saw %d saves", saved)
	}
	if m.titleEditor == nil || m.titleEditor.err == "" {
		t.Fatalf("empty submit should keep editor open with inline error: %+v", m.titleEditor)
	}
	if !strings.Contains(stripANSI(m.View()), "Task title required.") {
		t.Fatalf("empty-title error not rendered inline\n%s", m.View())
	}
}

func TestInspectorDeadlineEditorAppliesDefaultTimeAndAutosaves(t *testing.T) {
	clock := domain.NewFakeClock(time.Date(2026, 7, 1, 10, 0, 0, 0, time.UTC))
	saved := 0
	state := stateWithGoals(t, "Get fit")
	id := addTask(t, state, "Buy running shoes",
		domain.TaskDrivers{Importance: 4, Complexity: 2}, clock)

	m := openFirstTask(sizedClockWH(t, state, clock, 120, 40, func() error { saved++; return nil }))
	m = selectDueRowFromTaskRow(m)
	m = special(m, tea.KeyEnter)
	if m.deadlineEditor == nil || m.deadlineEditor.year != 2026 {
		t.Fatalf("Deadline editor did not open with prefilled year: %+v", m.deadlineEditor)
	}
	if line := renderedPlainLineContaining(t, m.renderOverviewTable(state.ListGoals()[0].ID, m.overviewRows(state.ListGoals()[0].ID, clock.Now()), m.taskSel), "Exact due date"); !strings.Contains(line, "2026 |") {
		t.Fatalf("Deadline row did not fold out the year-prefilled editor\n%s", line)
	}

	m = key(m, "02-07")
	m = special(m, tea.KeyEnter)

	got, _ := state.TaskByID(id)
	want := time.Date(2026, 7, 2, 23, 59, 0, 0, time.UTC)
	if got.DueDate == nil || !got.DueDate.Equal(want) {
		t.Fatalf("Task deadline = %v, want %v", got.DueDate, want)
	}
	if !got.DeadlineRevised {
		t.Fatal("deadline edit did not consume the one revision")
	}
	if saved != 1 {
		t.Fatalf("deadline edit should autosave once, saw %d", saved)
	}
	if m.deadlineEditor != nil {
		t.Fatal("committing should close the Deadline editor")
	}
	if !strings.Contains(stripANSI(m.View()), "Thu 02-07-2026 23:59") {
		t.Fatalf("Exact due date display did not update\n%s", m.View())
	}

	m = special(m, tea.KeyEnter)
	if m.deadlineEditor != nil {
		t.Fatal("a revised deadline should be locked against a second edit")
	}
	if !strings.Contains(stripANSI(m.View()), "locked: already revised") {
		t.Fatalf("revised deadline lock reason not rendered\n%s", m.View())
	}
}

func TestInspectorDeadlineEditorRejectsPastAndHorizonInline(t *testing.T) {
	for _, tc := range []struct {
		name  string
		input string
		want  string
	}{
		{name: "past", input: "01-07 09:59", want: "past"},
		{name: "beyond horizon", input: "09-07", want: "Planning Horizon"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			clock := domain.NewFakeClock(time.Date(2026, 7, 1, 10, 0, 0, 0, time.UTC))
			saved := 0
			state := stateWithGoals(t, "Get fit")
			id := addTask(t, state, "Buy running shoes",
				domain.TaskDrivers{Importance: 4, Complexity: 2}, clock)
			before := *state.Tasks[0].DueDate

			m := openFirstTask(sizedClockWH(t, state, clock, 120, 40, func() error { saved++; return nil }))
			m = selectDueRowFromTaskRow(m)
			m = special(m, tea.KeyEnter)
			m = key(m, tc.input)
			m = special(m, tea.KeyEnter)

			got, _ := state.TaskByID(id)
			if got.DueDate == nil || !got.DueDate.Equal(before) {
				t.Fatalf("rejected deadline changed task to %v", got.DueDate)
			}
			if got.DeadlineRevised {
				t.Fatal("rejected deadline consumed the revision")
			}
			if saved != 0 {
				t.Fatalf("rejected deadline should not save, saw %d", saved)
			}
			if m.deadlineEditor == nil || !strings.Contains(m.deadlineEditor.err, tc.want) {
				t.Fatalf("deadline editor err = %+v, want %q", m.deadlineEditor, tc.want)
			}
			if !strings.Contains(stripANSI(m.View()), tc.want) {
				t.Fatalf("deadline error not rendered inline\n%s", m.View())
			}
		})
	}
}

func TestInspectorDeadlineEditorLockedConditions(t *testing.T) {
	clock := domain.NewFakeClock(time.Date(2026, 7, 1, 10, 0, 0, 0, time.UTC))
	cases := []struct {
		name string
		lock func(*testing.T, *domain.State, int)
		want string
	}{
		{
			name: "not to do",
			lock: func(t *testing.T, state *domain.State, id int) {
				t.Helper()
				if err := state.StartTask(id, clock); err != nil {
					t.Fatal(err)
				}
			},
			want: "locked: task is In Progress",
		},
		{
			name: "wager placed",
			lock: func(t *testing.T, state *domain.State, id int) {
				t.Helper()
				state.Balance = domain.Balance{Available: 50}
				if _, err := state.PlaceTimeWager(id, 10, time.Hour, clock); err != nil {
					t.Fatal(err)
				}
			},
			want: "locked: Wager placed",
		},
		{
			name: "already revised",
			lock: func(t *testing.T, state *domain.State, id int) {
				t.Helper()
				due := time.Date(2026, 7, 2, 23, 59, 0, 0, time.UTC)
				if err := state.SetTaskDueDate(id, &due, clock); err != nil {
					t.Fatal(err)
				}
			},
			want: "locked: already revised",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			state := stateWithGoals(t, "Get fit")
			id := addTask(t, state, "Buy running shoes",
				domain.TaskDrivers{Importance: 4, Complexity: 2}, clock)
			tc.lock(t, state, id)

			m := openFirstTask(sizedClockWH(t, state, clock, 120, 40, func() error { return nil }))
			m = selectDueRowFromTaskRow(m)
			if !strings.Contains(stripANSI(m.View()), tc.want) {
				t.Fatalf("lock reason not rendered\n%s", m.View())
			}
			m = special(m, tea.KeyEnter)
			if m.deadlineEditor != nil {
				t.Fatalf("locked deadline opened an editor: %+v", m.deadlineEditor)
			}
		})
	}
}

func TestOverviewRowBlocksSecondTimeWagerTask(t *testing.T) {
	clock := domain.NewFakeClock(time.Date(2026, 6, 29, 9, 0, 0, 0, time.UTC))
	state := stateWithGoals(t, "Get fit")
	goalID := state.ListGoals()[0].ID
	// Equal drivers and deadlines keep both rows in the same quadrant, so the stable
	// urgent-first order is their insertion order: "First" then "Second".
	firstID := addTask(t, state, "First", domain.TaskDrivers{Importance: 3, Complexity: 3}, clock)
	secondID := addTask(t, state, "Second", domain.TaskDrivers{Importance: 3, Complexity: 3}, clock)
	state.Balance = domain.Balance{Available: 100}
	if _, err := state.PlaceTimeWager(firstID, 10, time.Hour, clock); err != nil {
		t.Fatal(err)
	}
	if _, err := state.PlaceTimeWager(secondID, 10, time.Hour, clock); err != nil {
		t.Fatal(err)
	}

	m := sizedClock(t, state, clock, func() error { return nil })
	m = special(m, tea.KeyEnter) // workspace Overview
	m = key(m, "j")              // select "First"
	m = startSelectedTaskFromInspector(m)
	m.taskSel = m.overviewTaskIndex(goalID, secondID, clock.Now())
	m = startSelectedTaskFromInspector(m)

	first, _ := state.TaskByID(firstID)
	second, _ := state.TaskByID(secondID)
	if !first.IsRunning() {
		t.Fatal("first Time-wagered Task should keep running")
	}
	if second.State != domain.LifecycleToDo || second.IsRunning() {
		t.Fatalf("second Time-wagered Task should be blocked, got state=%s running=%v", second.State.Label(), second.IsRunning())
	}
	if !strings.Contains(stripANSI(m.View()), "running time wager") {
		t.Fatalf("blocked start should show a notice\n%s", m.View())
	}

	if idx, ok := m.overviewInspectorFieldIndex(goalID, firstID, taskInspectorWager, clock.Now()); ok {
		m.taskSel = idx
	} else {
		t.Fatal("missing first Wager row")
	}
	m = special(m, tea.KeyEnter) // pause the first Time wager
	first, _ = state.TaskByID(firstID)
	if first.IsRunning() || first.State != domain.LifecycleInProgress {
		t.Fatalf("first Time-wagered Task should be paused In Progress, state=%s running=%v", first.State.Label(), first.IsRunning())
	}
	if idx, ok := m.overviewInspectorFieldIndex(goalID, secondID, taskInspectorState, clock.Now()); ok {
		m.taskSel = idx
	} else {
		t.Fatal("missing second State row")
	}
	m = applyStateTransition(m, 0)
	second, _ = state.TaskByID(secondID)
	if second.State != domain.LifecycleToDo || second.IsRunning() {
		t.Fatalf("paused Time-wager slot should still block second start, got state=%s running=%v", second.State.Label(), second.IsRunning())
	}
}

// TestOverviewSortsDoneToBottom covers the urgent-first ordering placing Done rows
// last regardless of their computed quadrant (Issue 027).
func TestOverviewSortsDoneToBottom(t *testing.T) {
	clock := domain.NewFakeClock(time.Date(2026, 6, 29, 9, 0, 0, 0, time.UTC))
	state := stateWithGoals(t, "Get fit")
	// A high-urgency Task that, once Done, must still sort below an open low one.
	doneID := addTask(t, state, "Done urgent",
		domain.TaskDrivers{Importance: 5, Complexity: 3}, clock)
	due := clock.Now()
	if err := state.SetTaskDueDate(doneID, &due, clock); err != nil {
		t.Fatal(err)
	}
	openID := addTask(t, state, "Open later",
		domain.TaskDrivers{Importance: 1, Complexity: 1}, clock)
	laterDue, _ := domain.AnchorDeadline(clock.Now(), 7, nil)
	if err := state.SetTaskDueDate(openID, &laterDue, clock); err != nil {
		t.Fatal(err)
	}
	if err := state.StartTask(doneID, clock); err != nil {
		t.Fatal(err)
	}
	if err := state.FinishTask(doneID, clock); err != nil {
		t.Fatal(err)
	}

	m := sizedClockWH(t, state, clock, 90, 40, func() error { return nil })
	view := special(m, tea.KeyEnter).View()

	if strings.Index(view, "Open later") > strings.Index(view, "Done urgent") {
		t.Errorf("a Done Task should sort below an open one\n%s", view)
	}
}

func TestQuitRunsCappedSave(t *testing.T) {
	saved := false
	m := sized(t, stateWithGoals(t, "Get fit"), func() error { saved = true; return nil })

	next, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("q")})
	if !saved {
		t.Error("quitting did not run the save seam")
	}
	if cmd == nil {
		t.Error("quitting returned no command (expected tea.Quit)")
	}
	if next.(model).saveErr != nil {
		t.Errorf("unexpected save error: %v", next.(model).saveErr)
	}
}
