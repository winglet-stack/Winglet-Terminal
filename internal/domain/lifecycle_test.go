package domain

import (
	"errors"
	"testing"
	"time"
)

// newTaskState builds a State with one Goal and one Task, returning the State and
// the Task's id. Drivers are fixed; tests that care about points pass their own.
func newTaskState(t *testing.T, clock Clock) (*State, int) {
	t.Helper()
	return newTaskStateWith(t, clock, TaskDrivers{Importance: 5, Complexity: 3}, 7)
}

func newTaskStateWith(t *testing.T, clock Clock, drivers TaskDrivers, runwayDays int) (*State, int) {
	t.Helper()
	s := NewState()
	g, err := s.AddGoal("Get fit", RealClock{})
	if err != nil {
		t.Fatalf("AddGoal: %v", err)
	}
	deadline, err := AnchorDeadline(clock.Now(), runwayDays, nil)
	if err != nil {
		t.Fatalf("AnchorDeadline: %v", err)
	}
	task, err := s.AddTask(g.ID, "Buy running shoes",
		drivers, deadline, clock)
	if err != nil {
		t.Fatalf("AddTask: %v", err)
	}
	return s, task.ID
}

func TestNewTaskStartsAsToDo(t *testing.T) {
	clock := NewFakeClock(now)
	s, id := newTaskState(t, clock)
	task, _ := s.TaskByID(id)
	if task.State != LifecycleToDo {
		t.Fatalf("new task state = %s, want To Do", task.State.Label())
	}
}

// Each illegal transition is rejected with its specific sentinel — the state
// machine never silently advances.
func TestIllegalTransitionsRejected(t *testing.T) {
	t.Run("finish a To Do", func(t *testing.T) {
		clock := NewFakeClock(now)
		s, id := newTaskState(t, clock)
		if err := s.FinishTask(id, clock); !errors.Is(err, ErrTaskNotInProgress) {
			t.Fatalf("FinishTask(ToDo) = %v, want ErrTaskNotInProgress", err)
		}
	})
	t.Run("pause a To Do", func(t *testing.T) {
		clock := NewFakeClock(now)
		s, id := newTaskState(t, clock)
		if err := s.PauseTask(id, clock); !errors.Is(err, ErrTaskNotRunning) {
			t.Fatalf("PauseTask(ToDo) = %v, want ErrTaskNotRunning", err)
		}
	})
	t.Run("resume a To Do", func(t *testing.T) {
		clock := NewFakeClock(now)
		s, id := newTaskState(t, clock)
		if err := s.ResumeTask(id, clock); !errors.Is(err, ErrTaskNotPaused) {
			t.Fatalf("ResumeTask(ToDo) = %v, want ErrTaskNotPaused", err)
		}
	})
	t.Run("start an In Progress", func(t *testing.T) {
		clock := NewFakeClock(now)
		s, id := newTaskState(t, clock)
		if err := s.StartTask(id, clock); err != nil {
			t.Fatalf("StartTask: %v", err)
		}
		if err := s.StartTask(id, clock); !errors.Is(err, ErrTaskNotStartable) {
			t.Fatalf("StartTask(InProgress) = %v, want ErrTaskNotStartable", err)
		}
	})
	t.Run("resume a running task", func(t *testing.T) {
		clock := NewFakeClock(now)
		s, id := newTaskState(t, clock)
		_ = s.StartTask(id, clock)
		if err := s.ResumeTask(id, clock); !errors.Is(err, ErrTaskNotPaused) {
			t.Fatalf("ResumeTask(running) = %v, want ErrTaskNotPaused", err)
		}
	})
	t.Run("resume a Done", func(t *testing.T) {
		clock := NewFakeClock(now)
		s, id := newTaskState(t, clock)
		_ = s.StartTask(id, clock)
		clock.Advance(time.Minute)
		_ = s.FinishTask(id, clock)
		if err := s.ResumeTask(id, clock); !errors.Is(err, ErrTaskNotPaused) {
			t.Fatalf("ResumeTask(Done) = %v, want ErrTaskNotPaused", err)
		}
	})
	t.Run("abandon a Done", func(t *testing.T) {
		clock := NewFakeClock(now)
		s, id := newTaskState(t, clock)
		_ = s.StartTask(id, clock)
		_ = s.FinishTask(id, clock)
		if err := s.AbandonTask(id, clock); !errors.Is(err, ErrTaskNotAbandonable) {
			t.Fatalf("AbandonTask(Done) = %v, want ErrTaskNotAbandonable", err)
		}
	})
	t.Run("unknown id", func(t *testing.T) {
		clock := NewFakeClock(now)
		s, _ := newTaskState(t, clock)
		if err := s.StartTask(999, clock); !errors.Is(err, ErrTaskNotFound) {
			t.Fatalf("StartTask(unknown) = %v, want ErrTaskNotFound", err)
		}
	})
}

// Elapsed Time sums multiple start/pause cycles and excludes the paused gaps and
// the calendar time before the first start.
func TestElapsedSumsActiveIntervalsExcludingGaps(t *testing.T) {
	clock := NewFakeClock(now)
	s, id := newTaskState(t, clock)

	clock.Advance(2 * time.Hour) // idle before starting — must not count.
	if err := s.StartTask(id, clock); err != nil {
		t.Fatalf("StartTask: %v", err)
	}
	clock.Advance(30 * time.Minute) // active
	if err := s.PauseTask(id, clock); err != nil {
		t.Fatalf("PauseTask: %v", err)
	}
	clock.Advance(10 * time.Minute) // paused gap — must not count.
	if err := s.ResumeTask(id, clock); err != nil {
		t.Fatalf("ResumeTask: %v", err)
	}
	clock.Advance(20 * time.Minute) // active

	task, _ := s.TaskByID(id)
	// 30m active + (open) 20m active = 50m; the 2h idle and 10m pause excluded.
	if got := task.Elapsed(clock.Now()); got != 50*time.Minute {
		t.Fatalf("Elapsed = %v, want 50m", got)
	}

	if err := s.PauseTask(id, clock); err != nil {
		t.Fatalf("PauseTask: %v", err)
	}
	clock.Advance(time.Hour) // paused — Elapsed must stay put.
	task, _ = s.TaskByID(id)
	if got := task.Elapsed(clock.Now()); got != 50*time.Minute {
		t.Fatalf("Elapsed after pause+advance = %v, want 50m", got)
	}
}

// An interval left open is capped at save time, so Elapsed is bounded on reload
// no matter how far the clock later advances (crash/exit safety).
func TestCapOpenIntervalsBoundsElapsed(t *testing.T) {
	clock := NewFakeClock(now)
	s, id := newTaskState(t, clock)
	if err := s.StartTask(id, clock); err != nil {
		t.Fatalf("StartTask: %v", err)
	}
	clock.Advance(time.Hour)

	s.CapOpenIntervals(clock.Now()) // simulate save-at-exit.

	task, _ := s.TaskByID(id)
	if task.RunningSince != nil {
		t.Fatal("CapOpenIntervals left an open interval")
	}
	if task.State != LifecycleInProgress {
		t.Fatalf("state after cap = %s, want In Progress (paused)", task.State.Label())
	}
	if got := task.Elapsed(clock.Now()); got != time.Hour {
		t.Fatalf("Elapsed at cap = %v, want 1h", got)
	}
	clock.Advance(5 * time.Hour) // a forgotten timer would inflate here.
	task, _ = s.TaskByID(id)
	if got := task.Elapsed(clock.Now()); got != time.Hour {
		t.Fatalf("Elapsed after cap+advance = %v, want bounded 1h", got)
	}
}

// Finishing awards the frozen points to the tally exactly once; re-finishing is
// impossible, so the tally cannot be inflated by repeated finishes.
func TestFinishAwardsFrozenPointsOnce(t *testing.T) {
	clock := NewFakeClock(now)
	s, id := newTaskState(t, clock)
	task, _ := s.TaskByID(id)
	want := task.Points
	if want <= 0 {
		t.Fatalf("test task has no points to award (%d)", want)
	}

	if err := s.StartTask(id, clock); err != nil {
		t.Fatalf("StartTask: %v", err)
	}
	clock.Advance(15 * time.Minute)
	if err := s.FinishTask(id, clock); err != nil {
		t.Fatalf("FinishTask: %v", err)
	}
	if s.Balance.Available != want || s.Balance.Escrowed != 0 {
		t.Fatalf("balance after finish = %+v, want available %d / escrowed 0", s.Balance, want)
	}
	task, _ = s.TaskByID(id)
	if task.OnTimeBonus != 0 {
		t.Fatalf("7-day runway bonus = %d, want 0", task.OnTimeBonus)
	}
	if task.State != LifecycleDone {
		t.Fatalf("state after finish = %s, want Done", task.State.Label())
	}
	if task.FinishedAt == nil {
		t.Fatal("FinishedAt not stamped on finish")
	}

	if err := s.FinishTask(id, clock); !errors.Is(err, ErrTaskNotInProgress) {
		t.Fatalf("re-finish = %v, want ErrTaskNotInProgress", err)
	}
	if s.Balance.Total() != want {
		t.Fatalf("tally after re-finish = %d, want unchanged %d", s.Balance.Total(), want)
	}
}

// Finishing a paused Task still works and awards points (In Progress covers both
// running and paused).
func TestFinishFromPausedAwardsPoints(t *testing.T) {
	clock := NewFakeClock(now)
	s, id := newTaskState(t, clock)
	task, _ := s.TaskByID(id)
	want := task.Points

	_ = s.StartTask(id, clock)
	clock.Advance(10 * time.Minute)
	_ = s.PauseTask(id, clock)
	if err := s.FinishTask(id, clock); err != nil {
		t.Fatalf("FinishTask(paused): %v", err)
	}
	if s.Balance.Total() != want {
		t.Fatalf("tally = %d, want %d", s.Balance.Total(), want)
	}
	task, _ = s.TaskByID(id)
	if task.OnTimeBonus != 0 {
		t.Fatalf("7-day runway bonus = %d, want 0", task.OnTimeBonus)
	}
	if got := task.Elapsed(clock.Now()); got != 10*time.Minute {
		t.Fatalf("Elapsed = %v, want 10m", got)
	}
}

func TestFinishOnTimeAwardsMaximumBonusAtTriggerRunway(t *testing.T) {
	clock := NewFakeClock(now)
	// Complexity 5 has a trigger floor of 3 days. At the floor, bonus = base.
	s, id := newTaskStateWith(t, clock, TaskDrivers{Importance: 5, Complexity: 5}, 3)
	task, _ := s.TaskByID(id)

	_ = s.StartTask(id, clock)
	clock.Advance(30 * time.Minute)
	if err := s.FinishTask(id, clock); err != nil {
		t.Fatalf("FinishTask: %v", err)
	}

	task, _ = s.TaskByID(id)
	if task.Points != 25 || task.OnTimeBonus != 25 {
		t.Fatalf("points/bonus = %d/%d, want 25/25", task.Points, task.OnTimeBonus)
	}
	if got := s.Balance.Available; got != 50 {
		t.Fatalf("available = %d, want base+bonus 50", got)
	}
}

func TestFinishIncrementsPointsEarnedOnceWithBaseAndBonus(t *testing.T) {
	clock := NewFakeClock(now)
	s, id := newTaskStateWith(t, clock, TaskDrivers{Importance: 5, Complexity: 5}, 3)

	_ = s.StartTask(id, clock)
	clock.Advance(30 * time.Minute)
	if err := s.FinishTask(id, clock); err != nil {
		t.Fatalf("FinishTask: %v", err)
	}
	if s.PointsEarned != 50 {
		t.Fatalf("PointsEarned after finish = %d, want base+bonus 50", s.PointsEarned)
	}
	if s.Balance.Available != 50 || s.Balance.Escrowed != 0 {
		t.Fatalf("Balance after finish = %+v, want available 50 / escrowed 0", s.Balance)
	}

	if err := s.FinishTask(id, clock); !errors.Is(err, ErrTaskNotInProgress) {
		t.Fatalf("re-finish = %v, want ErrTaskNotInProgress", err)
	}
	if s.PointsEarned != 50 {
		t.Fatalf("PointsEarned after rejected re-finish = %d, want unchanged 50", s.PointsEarned)
	}
	if s.Balance.Available != 50 || s.Balance.Escrowed != 0 {
		t.Fatalf("Balance after rejected re-finish = %+v, want unchanged", s.Balance)
	}
}

func TestFinishOnTimeWithSevenDayRunwayAwardsNoBonus(t *testing.T) {
	clock := NewFakeClock(now)
	s, id := newTaskStateWith(t, clock, TaskDrivers{Importance: 5, Complexity: 5}, 7)

	_ = s.StartTask(id, clock)
	clock.Advance(30 * time.Minute)
	if err := s.FinishTask(id, clock); err != nil {
		t.Fatalf("FinishTask: %v", err)
	}

	task, _ := s.TaskByID(id)
	if task.Points != 25 || task.OnTimeBonus != 0 {
		t.Fatalf("points/bonus = %d/%d, want 25/0", task.Points, task.OnTimeBonus)
	}
	if got := s.Balance.Available; got != 25 {
		t.Fatalf("available = %d, want base only 25", got)
	}
}

func TestFinishOnTimeBonusUsesOriginalRunwayNotCurrentDaysLeft(t *testing.T) {
	clock := NewFakeClock(now)
	// Complexity 3 has floor 2. Runway 4 gives tightness (7-4)/(7-2) = 0.6,
	// so base 15 earns round(15*0.6) = 9. Finishing with only 2 days left must
	// not recompute from the current clock and inflate the bonus to 15.
	s, id := newTaskStateWith(t, clock, TaskDrivers{Importance: 5, Complexity: 3}, 4)

	_ = s.StartTask(id, clock)
	clock.Advance(48 * time.Hour)
	if err := s.FinishTask(id, clock); err != nil {
		t.Fatalf("FinishTask: %v", err)
	}

	task, _ := s.TaskByID(id)
	if task.Points != 15 || task.OnTimeBonus != 9 {
		t.Fatalf("points/bonus = %d/%d, want 15/9", task.Points, task.OnTimeBonus)
	}
	if got := s.Balance.Available; got != 24 {
		t.Fatalf("available = %d, want base+mid bonus 24", got)
	}
}

func TestFinishAfterDeadlineAwardsNoBonus(t *testing.T) {
	clock := NewFakeClock(now)
	s, id := newTaskStateWith(t, clock, TaskDrivers{Importance: 5, Complexity: 5}, 3)
	task, _ := s.TaskByID(id)
	if task.DueDate == nil {
		t.Fatal("test task has no deadline")
	}

	_ = s.StartTask(id, clock)
	clock.Set(task.DueDate.Add(time.Minute))
	if err := s.FinishTask(id, clock); err != nil {
		t.Fatalf("FinishTask: %v", err)
	}

	task, _ = s.TaskByID(id)
	if task.Points != 25 || task.OnTimeBonus != 0 {
		t.Fatalf("points/bonus = %d/%d, want 25/0 after missed deadline", task.Points, task.OnTimeBonus)
	}
	if got := s.Balance.Available; got != 25 {
		t.Fatalf("available = %d, want base only 25", got)
	}
}

// Abandoning awards no points and works from both To Do and In Progress; an open
// interval is closed so abandoned Elapsed Time is bounded.
func TestAbandonForfeitsNoPoints(t *testing.T) {
	t.Run("from To Do", func(t *testing.T) {
		clock := NewFakeClock(now)
		s, id := newTaskState(t, clock)
		if err := s.AbandonTask(id, clock); err != nil {
			t.Fatalf("AbandonTask(ToDo): %v", err)
		}
		task, _ := s.TaskByID(id)
		if task.State != LifecycleAbandoned {
			t.Fatalf("state = %s, want Abandoned", task.State.Label())
		}
		if s.Balance.Total() != 0 {
			t.Fatalf("tally = %d, want 0 after abandon", s.Balance.Total())
		}
	})
	t.Run("from In Progress closes the open interval", func(t *testing.T) {
		clock := NewFakeClock(now)
		s, id := newTaskState(t, clock)
		_ = s.StartTask(id, clock)
		clock.Advance(5 * time.Minute)
		if err := s.AbandonTask(id, clock); err != nil {
			t.Fatalf("AbandonTask(InProgress): %v", err)
		}
		task, _ := s.TaskByID(id)
		if task.RunningSince != nil {
			t.Fatal("abandon left an open interval")
		}
		clock.Advance(time.Hour)
		task, _ = s.TaskByID(id)
		if got := task.Elapsed(clock.Now()); got != 5*time.Minute {
			t.Fatalf("abandoned Elapsed = %v, want bounded 5m", got)
		}
		if s.Balance.Total() != 0 {
			t.Fatalf("tally = %d, want 0", s.Balance.Total())
		}
	})
}
