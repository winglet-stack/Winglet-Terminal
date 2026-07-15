package domain

import (
	"errors"
	"testing"
	"time"
)

func TestAddGoalAssignsTitleAndUniqueIDs(t *testing.T) {
	s := NewState()

	a, err := s.AddGoal("Get fit", RealClock{})
	if err != nil {
		t.Fatalf("AddGoal: %v", err)
	}
	if a.Title != "Get fit" {
		t.Fatalf("Title = %q, want %q", a.Title, "Get fit")
	}

	b, err := s.AddGoal("Learn Go", RealClock{})
	if err != nil {
		t.Fatalf("AddGoal: %v", err)
	}

	if a.ID == b.ID {
		t.Fatalf("ids not unique: both %d", a.ID)
	}
	if a.ID < 1 || b.ID < 1 {
		t.Fatalf("ids must be positive, got %d and %d", a.ID, b.ID)
	}
}

func TestAddGoalTrimsAndRejectsEmptyTitle(t *testing.T) {
	s := NewState()

	if _, err := s.AddGoal("   ", RealClock{}); !errors.Is(err, ErrEmptyGoalTitle) {
		t.Fatalf("blank title err = %v, want ErrEmptyGoalTitle", err)
	}
	if got := len(s.ListGoals()); got != 0 {
		t.Fatalf("rejected goal must not be stored, have %d goals", got)
	}

	g, err := s.AddGoal("  Save money  ", RealClock{})
	if err != nil {
		t.Fatalf("AddGoal: %v", err)
	}
	if g.Title != "Save money" {
		t.Fatalf("Title = %q, want trimmed %q", g.Title, "Save money")
	}
}

func TestListGoalsKeepsInsertionOrder(t *testing.T) {
	s := NewState()
	titles := []string{"First", "Second", "Third"}
	for _, ti := range titles {
		if _, err := s.AddGoal(ti, RealClock{}); err != nil {
			t.Fatalf("AddGoal(%q): %v", ti, err)
		}
	}

	got := s.ListGoals()
	if len(got) != len(titles) {
		t.Fatalf("listed %d goals, want %d", len(got), len(titles))
	}
	for i, ti := range titles {
		if got[i].Title != ti {
			t.Fatalf("goal[%d].Title = %q, want %q", i, got[i].Title, ti)
		}
	}
}

// ListGoals returns a copy: mutating the result must not corrupt the State.
func TestListGoalsReturnsCopy(t *testing.T) {
	s := NewState()
	if _, err := s.AddGoal("Original", RealClock{}); err != nil {
		t.Fatalf("AddGoal: %v", err)
	}

	got := s.ListGoals()
	got[0].Title = "Tampered"

	if s.ListGoals()[0].Title != "Original" {
		t.Fatal("mutating ListGoals result leaked into State")
	}
}

func TestAddNoteTrimsAppendsAndStampsEntry(t *testing.T) {
	at := time.Date(2026, 6, 29, 11, 30, 0, 0, time.UTC)
	clock := NewFakeClock(at)
	s := NewState()
	g, err := s.AddGoal("Get fit", clock)
	if err != nil {
		t.Fatalf("AddGoal: %v", err)
	}

	note, err := s.AddNote(g.ID, "  Felt strong today  ", clock)
	if err != nil {
		t.Fatalf("AddNote: %v", err)
	}
	if note.Text != "Felt strong today" {
		t.Fatalf("note text = %q, want trimmed", note.Text)
	}
	if !note.At.Equal(at) {
		t.Fatalf("note At = %v, want %v", note.At, at)
	}

	got := s.ListGoals()[0].Notes
	if len(got) != 1 {
		t.Fatalf("stored %d notes, want 1", len(got))
	}
	if got[0] != note {
		t.Fatalf("stored note = %+v, want %+v", got[0], note)
	}
}

func TestAddNoteRejectsEmptyText(t *testing.T) {
	s := NewState()
	g, err := s.AddGoal("Get fit", RealClock{})
	if err != nil {
		t.Fatalf("AddGoal: %v", err)
	}

	if _, err := s.AddNote(g.ID, "   ", RealClock{}); !errors.Is(err, ErrEmptyNote) {
		t.Fatalf("blank note err = %v, want ErrEmptyNote", err)
	}
	if got := len(s.ListGoals()[0].Notes); got != 0 {
		t.Fatalf("rejected note must not be stored, have %d notes", got)
	}
}

func TestGoalNotesNewestFirst(t *testing.T) {
	clock := NewFakeClock(time.Date(2026, 6, 29, 9, 0, 0, 0, time.UTC))
	s := NewState()
	g, err := s.AddGoal("Get fit", clock)
	if err != nil {
		t.Fatalf("AddGoal: %v", err)
	}
	if _, err := s.AddNote(g.ID, "first", clock); err != nil {
		t.Fatal(err)
	}
	clock.Advance(time.Hour)
	if _, err := s.AddNote(g.ID, "second", clock); err != nil {
		t.Fatal(err)
	}
	clock.Advance(time.Hour)
	if _, err := s.AddNote(g.ID, "third", clock); err != nil {
		t.Fatal(err)
	}

	got := s.GoalNotesNewestFirst(g.ID)
	if len(got) != 3 {
		t.Fatalf("listed %d notes, want 3", len(got))
	}
	for i, want := range []string{"third", "second", "first"} {
		if got[i].Text != want {
			t.Fatalf("note[%d] = %q, want %q", i, got[i].Text, want)
		}
	}
	got[0].Text = "tampered"
	if s.ListGoals()[0].Notes[2].Text != "third" {
		t.Fatal("mutating newest-first result leaked into State")
	}
}

// AddGoal stamps the creation time from the injected clock so the Main Screen's
// Date Created column is deterministic and testable.
func TestAddGoalStampsCreatedAtFromClock(t *testing.T) {
	created := time.Date(2026, 6, 25, 10, 0, 0, 0, time.UTC)
	s := NewState()

	g, err := s.AddGoal("Get fit", NewFakeClock(created))
	if err != nil {
		t.Fatalf("AddGoal: %v", err)
	}
	if !g.CreatedAt.Equal(created) {
		t.Fatalf("CreatedAt = %v, want %v", g.CreatedAt, created)
	}
}

// Progress and Task Count exclude Abandoned Tasks from both the numerator and the
// denominator (CONTEXT.md), and Progress is rounded to a whole percent.
func TestGoalCompletionPercentAndTaskCountExcludeAbandoned(t *testing.T) {
	clock := NewFakeClock(time.Date(2026, 6, 29, 9, 0, 0, 0, time.UTC))
	s := NewState()
	g, err := s.AddGoal("Get fit", clock)
	if err != nil {
		t.Fatalf("AddGoal: %v", err)
	}
	d := TaskDrivers{Importance: 3, Complexity: 3}

	// 1 Done + 2 Open (To Do) + 1 Abandoned: the Abandoned Task drops out of both
	// parts, leaving 3 non-abandoned with 1 Done -> round(1/3*100) = 33%.
	done, err := s.AddTask(g.ID, "Done", d, deadlineIn(clock, 3), clock)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddTask(g.ID, "Open A", d, deadlineIn(clock, 3), clock); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddTask(g.ID, "Open B", d, deadlineIn(clock, 3), clock); err != nil {
		t.Fatal(err)
	}
	gone, err := s.AddTask(g.ID, "Abandoned", d, deadlineIn(clock, 3), clock)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.StartTask(done.ID, clock); err != nil {
		t.Fatal(err)
	}
	if err := s.FinishTask(done.ID, clock); err != nil {
		t.Fatal(err)
	}
	if err := s.AbandonTask(gone.ID, clock); err != nil {
		t.Fatal(err)
	}

	if got := s.GoalTaskCount(g.ID); got != 3 {
		t.Errorf("GoalTaskCount = %d, want 3 (Abandoned excluded)", got)
	}
	if got := s.GoalCompletionPercent(g.ID); got != 33 {
		t.Errorf("GoalCompletionPercent = %d, want 33 (1 Done of 3 non-abandoned, rounded)", got)
	}
}

// A Goal with no non-abandoned Tasks reads 0% / count 0 rather than dividing by
// zero (CONTEXT.md).
func TestGoalCompletionPercentZeroWhenNoTasks(t *testing.T) {
	s := NewState()
	g, err := s.AddGoal("Empty", RealClock{})
	if err != nil {
		t.Fatalf("AddGoal: %v", err)
	}
	if got := s.GoalTaskCount(g.ID); got != 0 {
		t.Errorf("GoalTaskCount = %d, want 0", got)
	}
	if got := s.GoalCompletionPercent(g.ID); got != 0 {
		t.Errorf("GoalCompletionPercent = %d, want 0", got)
	}
}
