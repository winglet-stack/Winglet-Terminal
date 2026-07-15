package domain

import (
	"errors"
	"testing"
	"time"
)

// EnterReview parks a running In Progress Task: it sets the marker and pauses the
// Task (banking the open interval, clearing RunningSince), keeping the invariant
// InReview ⇒ not running. The Task stays In Progress on every non-board surface.
func TestEnterReviewSetsMarkerAndPauses(t *testing.T) {
	clock := NewFakeClock(now)
	s, id := newTaskState(t, clock)

	if err := s.StartTask(id, clock); err != nil {
		t.Fatalf("StartTask: %v", err)
	}
	clock.Advance(20 * time.Minute)
	if err := s.EnterReview(id, clock); err != nil {
		t.Fatalf("EnterReview: %v", err)
	}

	task, _ := s.TaskByID(id)
	if !task.InReview {
		t.Fatal("EnterReview did not set the InReview marker")
	}
	if task.State != LifecycleInProgress {
		t.Fatalf("state after EnterReview = %s, want In Progress", task.State.Label())
	}
	if task.RunningSince != nil {
		t.Fatal("EnterReview left the Task running; want paused (InReview ⇒ not running)")
	}
	// The open interval was banked, and Elapsed stays put while parked.
	if got := task.Elapsed(clock.Now()); got != 20*time.Minute {
		t.Fatalf("Elapsed after EnterReview = %v, want banked 20m", got)
	}
	clock.Advance(time.Hour)
	task, _ = s.TaskByID(id)
	if got := task.Elapsed(clock.Now()); got != 20*time.Minute {
		t.Fatalf("Elapsed while parked = %v, want frozen 20m", got)
	}
}

// EnterReview is rejected for a Task that is not In Progress, and for one already
// In-Review (idempotent guard), each with ErrTaskNotReviewable; an unknown id
// yields ErrTaskNotFound.
func TestEnterReviewRejections(t *testing.T) {
	t.Run("not in progress", func(t *testing.T) {
		clock := NewFakeClock(now)
		s, id := newTaskState(t, clock) // To Do
		if err := s.EnterReview(id, clock); !errors.Is(err, ErrTaskNotReviewable) {
			t.Fatalf("EnterReview(ToDo) = %v, want ErrTaskNotReviewable", err)
		}
	})
	t.Run("already in review", func(t *testing.T) {
		clock := NewFakeClock(now)
		s, id := newTaskState(t, clock)
		_ = s.StartTask(id, clock)
		if err := s.EnterReview(id, clock); err != nil {
			t.Fatalf("first EnterReview: %v", err)
		}
		if err := s.EnterReview(id, clock); !errors.Is(err, ErrTaskNotReviewable) {
			t.Fatalf("second EnterReview = %v, want ErrTaskNotReviewable", err)
		}
	})
	t.Run("unknown id", func(t *testing.T) {
		clock := NewFakeClock(now)
		s, _ := newTaskState(t, clock)
		if err := s.EnterReview(999, clock); !errors.Is(err, ErrTaskNotFound) {
			t.Fatalf("EnterReview(unknown) = %v, want ErrTaskNotFound", err)
		}
	})
}

// RejectReview is the only backward transition: it forfeits an active Wager as a
// loss (like Abandon), wipes accumulated Elapsed Time, returns the Task to a clean
// To Do, and clears the marker.
func TestRejectReviewForfeitsWagerAndWipesElapsed(t *testing.T) {
	clock := NewFakeClock(now)
	s, id := wagerState(t, clock, 100)

	_ = s.StartTask(id, clock)
	clock.Advance(15 * time.Minute)
	if _, err := s.PlaceTimeWager(id, 30, time.Hour, clock); err != nil {
		t.Fatalf("PlaceTimeWager: %v", err)
	}
	// available 70 / escrowed 30 now.
	clock.Advance(15 * time.Minute)
	if err := s.EnterReview(id, clock); err != nil {
		t.Fatalf("EnterReview: %v", err)
	}

	if err := s.RejectReview(id, clock); err != nil {
		t.Fatalf("RejectReview: %v", err)
	}

	task, _ := s.TaskByID(id)
	if task.State != LifecycleToDo {
		t.Fatalf("state after RejectReview = %s, want To Do", task.State.Label())
	}
	if task.InReview {
		t.Fatal("RejectReview left the InReview marker set")
	}
	if task.WorkIntervals != nil || task.RunningSince != nil {
		t.Fatalf("RejectReview did not wipe Elapsed: intervals=%v runningSince=%v", task.WorkIntervals, task.RunningSince)
	}
	if got := task.Elapsed(clock.Now()); got != 0 {
		t.Fatalf("Elapsed after RejectReview = %v, want 0 (wiped)", got)
	}
	// The stake was forfeited from the total, exactly like Abandon (net −stake).
	if task.Wager == nil || task.Wager.Outcome != WagerLost {
		t.Fatalf("wager outcome = %v, want lost", task.Wager)
	}
	if s.Balance.Available != 70 || s.Balance.Escrowed != 0 {
		t.Fatalf("balance after RejectReview = %+v, want available 70 / escrowed 0", s.Balance)
	}
	if s.Balance.Total() != 70 {
		t.Fatalf("total after RejectReview = %d, want 70 (stake forfeited)", s.Balance.Total())
	}
}

// RejectReview is rejected for a Task that is not in review (ErrTaskNotInReview);
// an unknown id yields ErrTaskNotFound.
func TestRejectReviewRejections(t *testing.T) {
	t.Run("not in review", func(t *testing.T) {
		clock := NewFakeClock(now)
		s, id := newTaskState(t, clock)
		_ = s.StartTask(id, clock) // In Progress, not parked
		if err := s.RejectReview(id, clock); !errors.Is(err, ErrTaskNotInReview) {
			t.Fatalf("RejectReview(InProgress) = %v, want ErrTaskNotInReview", err)
		}
	})
	t.Run("unknown id", func(t *testing.T) {
		clock := NewFakeClock(now)
		s, _ := newTaskState(t, clock)
		if err := s.RejectReview(999, clock); !errors.Is(err, ErrTaskNotFound) {
			t.Fatalf("RejectReview(unknown) = %v, want ErrTaskNotFound", err)
		}
	})
}

// The board accept move is an ordinary FinishTask: finishing an In-Review Task
// awards points/bonus/quota, settles the wager, and clears the marker so the Done
// Task carries no stale marker.
func TestFinishFromInReviewClearsMarkerAndAwards(t *testing.T) {
	clock := NewFakeClock(now)
	// Complexity 5 / runway 3 earns base 25 + full bonus 25.
	s, id := newTaskStateWith(t, clock, TaskDrivers{Importance: 5, Complexity: 5}, 3)

	_ = s.StartTask(id, clock)
	clock.Advance(20 * time.Minute)
	if err := s.EnterReview(id, clock); err != nil {
		t.Fatalf("EnterReview: %v", err)
	}
	if err := s.FinishTask(id, clock); err != nil {
		t.Fatalf("FinishTask(InReview): %v", err)
	}

	task, _ := s.TaskByID(id)
	if task.State != LifecycleDone {
		t.Fatalf("state = %s, want Done", task.State.Label())
	}
	if task.InReview {
		t.Fatal("Done Task still carries the InReview marker")
	}
	if task.Points != 25 || task.OnTimeBonus != 25 {
		t.Fatalf("points/bonus = %d/%d, want 25/25", task.Points, task.OnTimeBonus)
	}
	if s.Balance.Available != 50 {
		t.Fatalf("available = %d, want base+bonus 50", s.Balance.Available)
	}
	if s.PointsEarned != 50 {
		t.Fatalf("PointsEarned = %d, want 50", s.PointsEarned)
	}
}

// Abandoning an In-Review Task clears the marker so no stale marker rides along
// on the Abandoned Task.
func TestAbandonFromInReviewClearsMarker(t *testing.T) {
	clock := NewFakeClock(now)
	s, id := newTaskState(t, clock)

	_ = s.StartTask(id, clock)
	clock.Advance(5 * time.Minute)
	if err := s.EnterReview(id, clock); err != nil {
		t.Fatalf("EnterReview: %v", err)
	}
	if err := s.AbandonTask(id, clock); err != nil {
		t.Fatalf("AbandonTask(InReview): %v", err)
	}

	task, _ := s.TaskByID(id)
	if task.State != LifecycleAbandoned {
		t.Fatalf("state = %s, want Abandoned", task.State.Label())
	}
	if task.InReview {
		t.Fatal("Abandoned Task still carries the InReview marker")
	}
}

// ResumeTask is the soft un-park: resuming a parked In-Review Task clears the
// marker, keeps the Wager and all banked WorkIntervals, and opens a fresh
// interval. It is the loss-free backward path (contrast RejectReview).
func TestResumeFromInReviewSoftUnpark(t *testing.T) {
	clock := NewFakeClock(now)
	s, id := wagerState(t, clock, 100)

	_ = s.StartTask(id, clock)
	clock.Advance(20 * time.Minute)
	if _, err := s.PlaceTimeWager(id, 30, time.Hour, clock); err != nil {
		t.Fatalf("PlaceTimeWager: %v", err)
	}
	if err := s.EnterReview(id, clock); err != nil {
		t.Fatalf("EnterReview: %v", err)
	}

	if err := s.ResumeTask(id, clock); err != nil {
		t.Fatalf("ResumeTask(InReview): %v", err)
	}

	task, _ := s.TaskByID(id)
	if task.InReview {
		t.Fatal("Resume did not clear the InReview marker")
	}
	if task.State != LifecycleInProgress {
		t.Fatalf("state = %s, want In Progress", task.State.Label())
	}
	if task.RunningSince == nil {
		t.Fatal("Resume did not open a fresh interval")
	}
	// Wager kept (still active), escrow intact — nothing forfeited.
	if task.Wager == nil || !task.Wager.IsActive() {
		t.Fatalf("wager = %v, want kept active", task.Wager)
	}
	if s.Balance.Available != 70 || s.Balance.Escrowed != 30 {
		t.Fatalf("balance = %+v, want available 70 / escrowed 30 (kept)", s.Balance)
	}
	// The 20m banked before parking is still there and keeps accruing.
	clock.Advance(10 * time.Minute)
	task, _ = s.TaskByID(id)
	if got := task.Elapsed(clock.Now()); got != 30*time.Minute {
		t.Fatalf("Elapsed after soft un-park = %v, want banked 20m + 10m", got)
	}
}

// BoardColumn maps each lifecycle/marker combination to its board column
// (ADR-0023), with Abandoned in no column.
func TestBoardColumnMapping(t *testing.T) {
	cases := []struct {
		name string
		task Task
		want BoardColumn
	}{
		{"to do", Task{State: LifecycleToDo}, BoardToDo},
		{"in progress", Task{State: LifecycleInProgress}, BoardInProgress},
		{"in review", Task{State: LifecycleInProgress, InReview: true}, BoardInReview},
		{"done", Task{State: LifecycleDone}, BoardDone},
		{"abandoned", Task{State: LifecycleAbandoned}, BoardNone},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := c.task.BoardColumn(); got != c.want {
				t.Fatalf("BoardColumn(%s) = %d, want %d", c.name, got, c.want)
			}
		})
	}
}
