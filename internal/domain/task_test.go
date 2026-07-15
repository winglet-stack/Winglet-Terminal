package domain

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
)

// deadlineIn anchors a Scheduled Deadline days out from the clock, for tests that
// need a valid in-horizon deadline but do not otherwise care about its exact value.
func deadlineIn(c Clock, days int) time.Time {
	d, err := AnchorDeadline(c.Now(), days, nil)
	if err != nil {
		panic(err)
	}
	return d
}

// Base Points = Importance × Complexity (ADR-0010); no urgency term, no rounding.
func TestBasePointsFormula(t *testing.T) {
	if got := BasePoints(5, 3); got != 15 {
		t.Fatalf("BasePoints(Imp 5, Cplx 3) = %d, want 15", got)
	}
	if got := BasePoints(1, 1); got != 1 {
		t.Fatalf("BasePoints(1,1) = %d, want 1", got)
	}
	if got := BasePoints(2, 4); got != 8 {
		t.Fatalf("BasePoints(2,4) = %d, want 8", got)
	}
}

// Legacy pre-overhaul Tasks carry the old four drivers and no Importance/Complexity.
// On decode they migrate: Importance from the rounded average of goal-alignment and
// impact, Complexity from Effort, and frozen Base Points recomputed (ADR-0010).
func TestLegacyTaskMigratesOnDecode(t *testing.T) {
	const legacy = `{
		"id": 7, "goalID": 2, "title": "Legacy task",
		"costOfDelay": 4, "goalAlignment": 5, "impact": 3, "effort": 4,
		"points": 99
	}`
	var got Task
	if err := json.Unmarshal([]byte(legacy), &got); err != nil {
		t.Fatalf("decode legacy task: %v", err)
	}
	if got.Importance != 4 { // round((5+3)/2) = 4
		t.Errorf("migrated Importance = %d, want 4", got.Importance)
	}
	if got.Complexity != 4 { // from Effort
		t.Errorf("migrated Complexity = %d, want 4", got.Complexity)
	}
	if got.Points != 16 { // recomputed Importance × Complexity = 4×4, not the stale 99
		t.Errorf("migrated Base Points = %d, want 16", got.Points)
	}
	// Identity fields are preserved.
	if got.ID != 7 || got.Title != "Legacy task" {
		t.Errorf("identity not preserved: %+v", got)
	}
}

// Current-format Tasks decode unchanged — drivers are read as-is and the frozen
// Points are never silently recomputed (which would later clobber an awarded bonus).
func TestCurrentTaskDecodesWithoutRecompute(t *testing.T) {
	const current = `{"id": 1, "title": "Now", "importance": 2, "complexity": 5, "points": 999}`
	var got Task
	if err := json.Unmarshal([]byte(current), &got); err != nil {
		t.Fatalf("decode current task: %v", err)
	}
	if got.Importance != 2 || got.Complexity != 5 {
		t.Errorf("drivers = (%d,%d), want (2,5)", got.Importance, got.Complexity)
	}
	if got.Points != 999 {
		t.Errorf("Points = %d, want 999 (left untouched, not recomputed)", got.Points)
	}
}

func TestDeadlineRevisedPersistsAndLegacyDefaultsFalse(t *testing.T) {
	const legacy = `{"id":1,"title":"Legacy"}`
	var legacyTask Task
	if err := json.Unmarshal([]byte(legacy), &legacyTask); err != nil {
		t.Fatalf("decode legacy task: %v", err)
	}
	if legacyTask.DeadlineRevised {
		t.Fatal("legacy task without deadlineRevised should decode false")
	}

	encoded, err := json.Marshal(Task{ID: 2, Title: "Current", DeadlineRevised: true})
	if err != nil {
		t.Fatalf("marshal task: %v", err)
	}
	if !strings.Contains(string(encoded), `"deadlineRevised":true`) {
		t.Fatalf("deadlineRevised was not persisted: %s", encoded)
	}
}

func TestAddTaskFreezesPointsAndStampsTime(t *testing.T) {
	s := NewState()
	g, err := s.AddGoal("Get fit", RealClock{})
	if err != nil {
		t.Fatalf("AddGoal: %v", err)
	}
	created := time.Date(2026, 6, 28, 9, 0, 0, 0, time.UTC)
	clock := NewFakeClock(created)

	// Drivers: Importance 5, Complexity 3 → Base Points 15.
	task, err := s.AddTask(g.ID, "Buy running shoes",
		TaskDrivers{Importance: 5, Complexity: 3}, deadlineIn(clock, 3), clock)
	if err != nil {
		t.Fatalf("AddTask: %v", err)
	}
	if task.Points != 15 {
		t.Fatalf("frozen points = %d, want 15", task.Points)
	}
	if task.RunwayDays != 3 {
		t.Fatalf("runway days = %d, want 3", task.RunwayDays)
	}
	if !task.CreatedAt.Equal(created) {
		t.Fatalf("CreatedAt = %v, want %v", task.CreatedAt, created)
	}
	gotGoal, ok := s.GoalForTask(task)
	if !ok || gotGoal.ID != g.ID {
		t.Fatalf("GoalForTask = (%+v, %v), want goal #%d", gotGoal, ok, g.ID)
	}

	// Points are stored, not recomputed: advancing the clock and reading the
	// stored task changes nothing.
	clock.Advance(72 * time.Hour)
	if s.ListTasks()[0].Points != 15 {
		t.Fatal("stored points must not change after creation")
	}
}

func TestAddTaskAssignsUniqueIDs(t *testing.T) {
	s := NewState()
	g, _ := s.AddGoal("Goal", RealClock{})
	d := TaskDrivers{Importance: 3, Complexity: 3}

	a, err := s.AddTask(g.ID, "A", d, deadlineIn(RealClock{}, 3), RealClock{})
	if err != nil {
		t.Fatalf("AddTask A: %v", err)
	}
	b, err := s.AddTask(g.ID, "B", d, deadlineIn(RealClock{}, 3), RealClock{})
	if err != nil {
		t.Fatalf("AddTask B: %v", err)
	}
	if a.ID == b.ID || a.ID < 1 || b.ID < 1 {
		t.Fatalf("ids not unique/positive: %d, %d", a.ID, b.ID)
	}
}

func TestAddTaskRequiresExistingProject(t *testing.T) {
	s := NewState()
	d := TaskDrivers{Importance: 3, Complexity: 3}

	_, err := s.AddTask(999, "Orphan", d, deadlineIn(RealClock{}, 3), RealClock{})
	if !errors.Is(err, ErrProjectNotFound) {
		t.Fatalf("err = %v, want ErrProjectNotFound", err)
	}
	if len(s.ListTasks()) != 0 {
		t.Fatal("rejected task must not be stored")
	}
}

func TestAddTaskTrimsAndRejectsEmptyTitle(t *testing.T) {
	s := NewState()
	g, _ := s.AddGoal("Goal", RealClock{})
	d := TaskDrivers{Importance: 3, Complexity: 3}

	if _, err := s.AddTask(g.ID, "   ", d, deadlineIn(RealClock{}, 3), RealClock{}); !errors.Is(err, ErrEmptyTaskTitle) {
		t.Fatalf("blank title err = %v, want ErrEmptyTaskTitle", err)
	}

	task, err := s.AddTask(g.ID, "  Stretch  ", d, deadlineIn(RealClock{}, 3), RealClock{})
	if err != nil {
		t.Fatalf("AddTask: %v", err)
	}
	if task.Title != "Stretch" {
		t.Fatalf("Title = %q, want trimmed %q", task.Title, "Stretch")
	}
}

func TestSetTaskTitleTrimsAndRejectsEmpty(t *testing.T) {
	s := NewState()
	g, _ := s.AddGoal("Goal", RealClock{})
	clock := NewFakeClock(time.Date(2026, 6, 29, 9, 0, 0, 0, time.UTC))
	task, err := s.AddTask(g.ID, "Original", TaskDrivers{Importance: 3, Complexity: 3}, deadlineIn(clock, 3), clock)
	if err != nil {
		t.Fatalf("AddTask: %v", err)
	}

	if err := s.SetTaskTitle(task.ID, "  Revised  "); err != nil {
		t.Fatalf("SetTaskTitle: %v", err)
	}
	if got := s.ListTasks()[0].Title; got != "Revised" {
		t.Fatalf("title = %q, want trimmed Revised", got)
	}
	if err := s.SetTaskTitle(task.ID, "   "); !errors.Is(err, ErrEmptyTaskTitle) {
		t.Fatalf("blank title err = %v, want ErrEmptyTaskTitle", err)
	}
	if got := s.ListTasks()[0].Title; got != "Revised" {
		t.Fatalf("rejected blank title changed task title to %q", got)
	}
}

func TestAddTaskRejectsOutOfRangeDrivers(t *testing.T) {
	s := NewState()
	g, _ := s.AddGoal("Goal", RealClock{})
	bad := []TaskDrivers{
		{Importance: 0, Complexity: 3},
		{Importance: 6, Complexity: 3},
		{Importance: 3, Complexity: 0},
		{Importance: 3, Complexity: 6},
	}
	for i, d := range bad {
		if _, err := s.AddTask(g.ID, "T", d, deadlineIn(RealClock{}, 3), RealClock{}); !errors.Is(err, ErrDriverOutOfRange) {
			t.Fatalf("case %d err = %v, want ErrDriverOutOfRange", i, err)
		}
	}
	if len(s.ListTasks()) != 0 {
		t.Fatal("rejected tasks must not be stored")
	}
}

func TestDeadlineSingleRevisionRule(t *testing.T) {
	s := NewState()
	g, _ := s.AddGoal("Goal", RealClock{})
	clock := NewFakeClock(time.Date(2026, 6, 29, 9, 0, 0, 0, time.UTC))
	task, err := s.AddTask(g.ID, "Task", TaskDrivers{Importance: 3, Complexity: 3}, deadlineIn(clock, 3), clock)
	if err != nil {
		t.Fatalf("AddTask: %v", err)
	}
	if task.DeadlineRevised {
		t.Fatal("AddTask must not consume the one deadline revision")
	}

	first := deadlineIn(clock, 2)
	if err := s.SetTaskDueDate(task.ID, &first, clock); err != nil {
		t.Fatalf("first SetTaskDueDate: %v", err)
	}
	got, _ := s.TaskByID(task.ID)
	if !got.DeadlineRevised {
		t.Fatal("first deadline revision did not set DeadlineRevised")
	}
	if got.DueDate == nil || !got.DueDate.Equal(first) {
		t.Fatalf("first deadline not stored: %v", got.DueDate)
	}

	second := deadlineIn(clock, 4)
	if err := s.SetTaskDueDate(task.ID, &second, clock); !errors.Is(err, ErrDeadlineAlreadyRevised) {
		t.Fatalf("second SetTaskDueDate err = %v, want ErrDeadlineAlreadyRevised", err)
	}
	got, _ = s.TaskByID(task.ID)
	if got.DueDate == nil || !got.DueDate.Equal(first) {
		t.Fatalf("second revision changed deadline to %v, want %v", got.DueDate, first)
	}
}

func TestSetTaskDueDateStillEnforcesHorizon(t *testing.T) {
	s := NewState()
	g, _ := s.AddGoal("Goal", RealClock{})
	clock := NewFakeClock(time.Date(2026, 6, 29, 9, 0, 0, 0, time.UTC))
	task, err := s.AddTask(g.ID, "Task", TaskDrivers{Importance: 3, Complexity: 3}, deadlineIn(clock, 3), clock)
	if err != nil {
		t.Fatalf("AddTask: %v", err)
	}
	before := *task.DueDate

	beyond := clock.Now().AddDate(0, 0, 8)
	if err := s.SetTaskDueDate(task.ID, &beyond, clock); !errors.Is(err, ErrDeadlineOutOfHorizon) {
		t.Fatalf("beyond-horizon err = %v, want ErrDeadlineOutOfHorizon", err)
	}
	got, _ := s.TaskByID(task.ID)
	if got.DeadlineRevised {
		t.Fatal("rejected beyond-horizon deadline consumed the revision")
	}
	if got.DueDate == nil || !got.DueDate.Equal(before) {
		t.Fatalf("rejected beyond-horizon deadline changed task to %v", got.DueDate)
	}
}

func TestSetTaskDueDateRejectsPastInstant(t *testing.T) {
	s := NewState()
	g, _ := s.AddGoal("Goal", RealClock{})
	clock := NewFakeClock(time.Date(2026, 7, 1, 10, 0, 0, 0, time.UTC))
	task, err := s.AddTask(g.ID, "Task", TaskDrivers{Importance: 3, Complexity: 3}, deadlineIn(clock, 3), clock)
	if err != nil {
		t.Fatalf("AddTask: %v", err)
	}
	before := *task.DueDate

	past := time.Date(2026, 7, 1, 9, 59, 0, 0, time.UTC)
	if err := s.SetTaskDueDate(task.ID, &past, clock); !errors.Is(err, ErrDeadlineOutOfHorizon) {
		t.Fatalf("past deadline err = %v, want ErrDeadlineOutOfHorizon", err)
	}
	got, _ := s.TaskByID(task.ID)
	if got.DeadlineRevised {
		t.Fatal("rejected past deadline consumed the revision")
	}
	if got.DueDate == nil || !got.DueDate.Equal(before) {
		t.Fatalf("rejected past deadline changed task to %v", got.DueDate)
	}
}

func TestListTasksReturnsCopyInOrder(t *testing.T) {
	s := NewState()
	g, _ := s.AddGoal("Goal", RealClock{})
	d := TaskDrivers{Importance: 3, Complexity: 3}
	for _, title := range []string{"One", "Two", "Three"} {
		if _, err := s.AddTask(g.ID, title, d, deadlineIn(RealClock{}, 3), RealClock{}); err != nil {
			t.Fatalf("AddTask(%q): %v", title, err)
		}
	}

	got := s.ListTasks()
	if got[0].Title != "One" || got[2].Title != "Three" {
		t.Fatalf("order not preserved: %+v", got)
	}
	got[0].Title = "Tampered"
	if s.ListTasks()[0].Title != "One" {
		t.Fatal("mutating ListTasks result leaked into State")
	}
}

func TestDailyLoadCountsOpenTasksPerGoalAndDueDay(t *testing.T) {
	clock := NewFakeClock(time.Date(2026, 6, 29, 9, 0, 0, 0, time.UTC))
	s := NewState()
	goal, _ := s.AddGoal("Get fit", RealClock{})
	otherGoal, _ := s.AddGoal("Ship", RealClock{})
	drivers := TaskDrivers{Importance: 3, Complexity: 3}
	target := deadlineIn(clock, 3)
	otherDay := deadlineIn(clock, 4)

	for i := 0; i < 6; i++ {
		if _, err := s.AddTask(goal.ID, fmt.Sprintf("Same day %d", i), drivers, target, clock); err != nil {
			t.Fatalf("AddTask same day %d: %v", i, err)
		}
	}
	if got := s.DailyLoad(goal.ID, target); got != 6 {
		t.Fatalf("DailyLoad after six open tasks = %d, want 6", got)
	}

	if _, err := s.AddTask(otherGoal.ID, "Other goal", drivers, target, clock); err != nil {
		t.Fatalf("AddTask other goal: %v", err)
	}
	if _, err := s.AddTask(goal.ID, "Other day", drivers, otherDay, clock); err != nil {
		t.Fatalf("AddTask other day: %v", err)
	}
	if got := s.DailyLoad(goal.ID, target); got != 6 {
		t.Fatalf("DailyLoad should ignore other goals/days, got %d", got)
	}

	seventh, err := s.AddTask(goal.ID, "Seventh", drivers, target, clock)
	if err != nil {
		t.Fatalf("AddTask seventh: %v", err)
	}
	if err := s.StartTask(seventh.ID, clock); err != nil {
		t.Fatalf("StartTask seventh: %v", err)
	}
	if got := s.DailyLoad(goal.ID, target); got != 7 {
		t.Fatalf("DailyLoad should count In Progress tasks, got %d", got)
	}

	done, err := s.AddTask(goal.ID, "Done", drivers, target, clock)
	if err != nil {
		t.Fatalf("AddTask done: %v", err)
	}
	if err := s.StartTask(done.ID, clock); err != nil {
		t.Fatalf("StartTask done: %v", err)
	}
	if err := s.FinishTask(done.ID, clock); err != nil {
		t.Fatalf("FinishTask done: %v", err)
	}
	abandoned, err := s.AddTask(goal.ID, "Abandoned", drivers, target, clock)
	if err != nil {
		t.Fatalf("AddTask abandoned: %v", err)
	}
	if err := s.AbandonTask(abandoned.ID, clock); err != nil {
		t.Fatalf("AbandonTask: %v", err)
	}
	if got := s.DailyLoad(goal.ID, target); got != 7 {
		t.Fatalf("DailyLoad should ignore Done and Abandoned tasks, got %d", got)
	}
}

func TestAnchorDeadlineDefaultsToEndOfDay(t *testing.T) {
	base := time.Date(2026, 6, 29, 9, 15, 0, 0, time.UTC)
	// "due in 0 days" with no time snaps to 23:59 of today.
	got, err := AnchorDeadline(base, 0, nil)
	if err != nil {
		t.Fatalf("AnchorDeadline: %v", err)
	}
	want := time.Date(2026, 6, 29, 23, 59, 0, 0, time.UTC)
	if !got.Equal(want) {
		t.Fatalf("0-day default = %v, want end-of-day %v", got, want)
	}

	// "due in 7 days" lands on the far edge of the horizon, still 23:59.
	got, err = AnchorDeadline(base, 7, nil)
	if err != nil {
		t.Fatalf("AnchorDeadline 7: %v", err)
	}
	want = time.Date(2026, 7, 6, 23, 59, 0, 0, time.UTC)
	if !got.Equal(want) {
		t.Fatalf("7-day anchor = %v, want %v", got, want)
	}
}

func TestAnchorDeadlineUsesGivenTime(t *testing.T) {
	base := time.Date(2026, 6, 29, 9, 15, 0, 0, time.UTC)
	got, err := AnchorDeadline(base, 2, &TimeOfDay{Hour: 14, Minute: 30})
	if err != nil {
		t.Fatalf("AnchorDeadline: %v", err)
	}
	want := time.Date(2026, 7, 1, 14, 30, 0, 0, time.UTC)
	if !got.Equal(want) {
		t.Fatalf("anchored time = %v, want %v", got, want)
	}
}

func TestAnchorDeadlineRejectsBeyondHorizon(t *testing.T) {
	base := time.Date(2026, 6, 29, 9, 0, 0, 0, time.UTC)
	for _, days := range []int{-1, 8, 30} {
		if _, err := AnchorDeadline(base, days, nil); !errors.Is(err, ErrDeadlineOutOfHorizon) {
			t.Fatalf("AnchorDeadline(%d days) err = %v, want ErrDeadlineOutOfHorizon", days, err)
		}
	}
}

func TestAddTaskRejectsDeadlineBeyondHorizon(t *testing.T) {
	s := NewState()
	g, _ := s.AddGoal("Goal", RealClock{})
	clock := NewFakeClock(time.Date(2026, 6, 29, 9, 0, 0, 0, time.UTC))
	d := TaskDrivers{Importance: 3, Complexity: 3}

	// A deadline 8 days out is beyond the hard horizon — rejected, nothing stored.
	beyond := clock.Now().AddDate(0, 0, 8)
	if _, err := s.AddTask(g.ID, "Too far", d, beyond, clock); !errors.Is(err, ErrDeadlineOutOfHorizon) {
		t.Fatalf("err = %v, want ErrDeadlineOutOfHorizon", err)
	}
	if len(s.ListTasks()) != 0 {
		t.Fatal("rejected task must not be stored")
	}

	// A deadline anchored inside the horizon is accepted and stored on the Task.
	in, err := AnchorDeadline(clock.Now(), 3, nil)
	if err != nil {
		t.Fatalf("AnchorDeadline: %v", err)
	}
	task, err := s.AddTask(g.ID, "In range", d, in, clock)
	if err != nil {
		t.Fatalf("AddTask: %v", err)
	}
	if task.DueDate == nil || !task.DueDate.Equal(in) {
		t.Fatalf("stored deadline = %v, want %v", task.DueDate, in)
	}
}

func TestMigrateDeadlinesIntoHorizon(t *testing.T) {
	nowT := time.Date(2026, 6, 29, 12, 0, 0, 0, time.UTC)
	farFuture := nowT.AddDate(0, 0, 30)
	overdue := nowT.AddDate(0, 0, -2)
	inRange := nowT.AddDate(0, 0, 3)

	s := NewState()
	// Legacy data straight onto the slice (bypassing AddTask's validation), with a
	// nil deadline, a far-future one, an overdue one, and an in-range one.
	s.Tasks = []Task{
		{ID: 1, Title: "dateless", DueDate: nil},
		{ID: 2, Title: "far", DueDate: &farFuture},
		{ID: 3, Title: "overdue", DueDate: &overdue},
		{ID: 4, Title: "fine", DueDate: &inRange},
	}

	changed := s.MigrateDeadlinesIntoHorizon(nowT)
	if changed != 2 {
		t.Fatalf("migrated %d tasks, want 2 (the nil and the far-future)", changed)
	}

	wantDay7, _ := AnchorDeadline(nowT, MaxHorizonDays, nil)
	if d := s.Tasks[0].DueDate; d == nil || !d.Equal(wantDay7) {
		t.Fatalf("dateless task = %v, want %v", d, wantDay7)
	}
	if d := s.Tasks[1].DueDate; d == nil || !d.Equal(wantDay7) {
		t.Fatalf("far-future task = %v, want clamped %v", d, wantDay7)
	}
	if d := s.Tasks[2].DueDate; d == nil || !d.Equal(overdue) {
		t.Fatalf("overdue task = %v, want left as-is %v", d, overdue)
	}
	if d := s.Tasks[3].DueDate; d == nil || !d.Equal(inRange) {
		t.Fatalf("in-range task = %v, want untouched %v", d, inRange)
	}

	// Idempotent: a second pass with the same clock changes nothing.
	if again := s.MigrateDeadlinesIntoHorizon(nowT); again != 0 {
		t.Fatalf("second migration changed %d, want 0", again)
	}
}
