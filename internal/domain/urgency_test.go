package domain

import (
	"math"
	"testing"
	"time"
)

// now is a fixed reference instant (noon, to prove time-of-day never tips a
// calendar-day boundary) used across the urgency and horizon tests.
var now = time.Date(2026, 6, 29, 12, 0, 0, 0, time.UTC)

func dueOn(year int, month time.Month, day int) *time.Time {
	d := time.Date(year, month, day, 0, 0, 0, 0, time.UTC)
	return &d
}

// dueIn returns a Scheduled Deadline an exact fractional number of days from now,
// so urgency-ramp tests can pin the days-of-runway precisely (unlike AnchorDeadline,
// which snaps to end-of-day).
func dueIn(days float64) *time.Time {
	d := now.Add(time.Duration(days * float64(24*time.Hour)))
	return &d
}

const urgEps = 1e-9

// TestTriggerDays pins the complexity → trigger-day table (ADR-0009).
func TestTriggerDays(t *testing.T) {
	cases := map[int]float64{1: 1, 2: 1, 3: 2, 4: 2, 5: 3}
	for complexity, want := range cases {
		if got := triggerDays(complexity); got != want {
			t.Errorf("triggerDays(%d) = %v, want %v", complexity, got, want)
		}
	}
}

// TestEffectiveUrgencyCrossesHighAtTriggerDay covers each complexity's trigger day:
// urgency is exactly the 3.0 "high" threshold when the runway equals the trigger.
func TestEffectiveUrgencyCrossesHighAtTriggerDay(t *testing.T) {
	cases := []struct {
		complexity int
		trigger    float64
	}{
		{1, 1}, {2, 1}, {3, 2}, {4, 2}, {5, 3},
	}
	for _, c := range cases {
		task := Task{Complexity: c.complexity, DueDate: dueIn(c.trigger)}
		got := task.EffectiveUrgency(now)
		if math.Abs(got-urgencyHigh) > urgEps {
			t.Errorf("complexity %d at %v days: urgency = %v, want %v",
				c.complexity, c.trigger, got, urgencyHigh)
		}
		// One hair inside the trigger is above the threshold (high); one hair
		// outside is below it (low) — the crossing is exactly at the trigger.
		inside := Task{Complexity: c.complexity, DueDate: dueIn(c.trigger - 0.01)}
		if u := inside.EffectiveUrgency(now); u <= urgencyHigh {
			t.Errorf("complexity %d just inside trigger: urgency = %v, want > %v", c.complexity, u, urgencyHigh)
		}
		outside := Task{Complexity: c.complexity, DueDate: dueIn(c.trigger + 0.01)}
		if u := outside.EffectiveUrgency(now); u >= urgencyHigh {
			t.Errorf("complexity %d just outside trigger: urgency = %v, want < %v", c.complexity, u, urgencyHigh)
		}
	}
}

// TestEffectiveUrgencyPeaksAtAndPastDeadline: urgency = 5 at the deadline and stays
// 5 once overdue.
func TestEffectiveUrgencyPeaksAtAndPastDeadline(t *testing.T) {
	for _, days := range []float64{0, -0.5, -3} {
		task := Task{Complexity: 3, DueDate: dueIn(days)}
		if got := task.EffectiveUrgency(now); got != urgencyPeak {
			t.Errorf("%v days left: urgency = %v, want %v", days, got, urgencyPeak)
		}
	}
}

// TestEffectiveUrgencyFloorsAtFarEnd: at the 7-day end of the horizon urgency floors
// toward 1, for any complexity.
func TestEffectiveUrgencyFloorsAtFarEnd(t *testing.T) {
	for _, complexity := range []int{1, 3, 5} {
		task := Task{Complexity: complexity, DueDate: dueIn(float64(MaxHorizonDays))}
		if got := task.EffectiveUrgency(now); got != urgencyFloor {
			t.Errorf("7 days out (complexity %d): urgency = %v, want %v", complexity, got, urgencyFloor)
		}
	}
}

// TestEffectiveUrgencyHasNoDeadlineFloors: a Task without a Deadline (defensive
// only) floors to 1 rather than crashing.
func TestEffectiveUrgencyHasNoDeadlineFloors(t *testing.T) {
	task := Task{Complexity: 5, DueDate: nil}
	if got := task.EffectiveUrgency(now); got != urgencyFloor {
		t.Fatalf("no-deadline urgency = %v, want %v", got, urgencyFloor)
	}
}

// TestEffectiveUrgencyDriftsAsClockAdvances: a fixed Deadline grows more urgent as
// the clock advances, with no re-scoring and no cost-of-delay term.
func TestEffectiveUrgencyDriftsAsClockAdvances(t *testing.T) {
	// Complexity 5 → trigger 3 days. Fixed deadline 5 days out: between the trigger
	// and the 7-day end → urgency 3 − 2·((5−3)/(7−3)) = 2.0 (low).
	due := now.Add(5 * 24 * time.Hour)
	task := Task{Complexity: 5, DueDate: &due}
	if got := task.EffectiveUrgency(now); math.Abs(got-2.0) > urgEps {
		t.Fatalf("5 days out = %v, want 2.0", got)
	}
	// Two days later the same deadline is 3 days out = the trigger → 3.0 (now high),
	// purely because the clock moved.
	later := now.Add(2 * 24 * time.Hour)
	if got := task.EffectiveUrgency(later); math.Abs(got-urgencyHigh) > urgEps {
		t.Fatalf("3 days out after drift = %v, want %v", got, urgencyHigh)
	}
}

func TestFrozenPointsUnchangedByDueDateAndClock(t *testing.T) {
	s := NewState()
	g, _ := s.AddGoal("Ship", RealClock{})
	clock := NewFakeClock(now)
	// Importance 5, Complexity 3 → Base Points 15.
	task, err := s.AddTask(g.ID, "Write report",
		TaskDrivers{Importance: 5, Complexity: 3}, deadlineIn(clock, 1), clock)
	if err != nil {
		t.Fatalf("AddTask: %v", err)
	}
	if task.Points != 15 {
		t.Fatalf("frozen points = %d, want 15", task.Points)
	}

	// Re-anchoring the deadline and advancing the clock far past it must never move
	// the frozen points.
	rescheduled := deadlineIn(clock, 5)
	if err := s.SetTaskDueDate(task.ID, &rescheduled, clock); err != nil {
		t.Fatalf("SetTaskDueDate: %v", err)
	}
	clock.Advance(100 * 24 * time.Hour)
	if got := s.ListTasks()[0].Points; got != 15 {
		t.Fatalf("points drifted to %d after deadline/clock change, want 15", got)
	}
}

func TestSetTaskDueDateUnknownTask(t *testing.T) {
	s := NewState()
	due := now
	if err := s.SetTaskDueDate(999, &due, NewFakeClock(now)); err == nil {
		t.Fatal("expected ErrTaskNotFound for unknown task")
	}
}

func TestSetTaskDueDateStoresCopy(t *testing.T) {
	s := NewState()
	g, _ := s.AddGoal("Ship", RealClock{})
	clock := NewFakeClock(now)
	task, _ := s.AddTask(g.ID, "T",
		TaskDrivers{Importance: 3, Complexity: 3}, deadlineIn(clock, 0), clock)
	due := now
	if err := s.SetTaskDueDate(task.ID, &due, clock); err != nil {
		t.Fatalf("SetTaskDueDate: %v", err)
	}
	due = due.AddDate(1, 0, 0) // mutate caller's variable
	if got := s.ListTasks()[0].DueDate; got == nil || !got.Equal(now) {
		t.Fatalf("stored Due Date aliased caller's pointer: %v", got)
	}
}

func TestPlanningHorizonBucketsAndOrder(t *testing.T) {
	s := NewState()
	g, _ := s.AddGoal("Ship", RealClock{})
	clock := NewFakeClock(now)
	add := func(title string, complexity, days int) {
		due, err := AnchorDeadline(clock.Now(), days, nil)
		if err != nil {
			t.Fatalf("AnchorDeadline(%q): %v", title, err)
		}
		if _, err := s.AddTask(g.ID, title,
			TaskDrivers{Importance: 3, Complexity: complexity}, due, clock); err != nil {
			t.Fatalf("AddTask(%q): %v", title, err)
		}
	}

	// All anchored inside the horizon. "soon" is due today; the others four days out.
	// Urgency now comes from the deadline + complexity, so a more complex Task (earlier
	// trigger) is more urgent at the same deadline.
	add("soon", 3, 0)      // due today → after the clock advances a day, Overdue
	add("week-high", 5, 4) // 4 days out, trigger 3 → higher urgency
	add("week-low", 1, 4)  // 4 days out, trigger 1 → lower urgency

	// Advance one day so the day-0 deadline has passed: it falls into Overdue while
	// the four-day ones stay in horizon. With every deadline in 0–7 days there are
	// only the Overdue and This-week buckets — no Later/No-date.
	clock.Advance(24 * time.Hour)
	at := clock.Now()
	buckets := s.PlanningHorizon(at)
	if len(buckets) != 2 {
		t.Fatalf("got %d buckets, want 2 (Overdue, This week)", len(buckets))
	}

	want := []struct {
		horizon Horizon
		titles  []string
	}{
		{HorizonOverdue, []string{"soon"}},
		{HorizonThisWeek, []string{"week-high", "week-low"}}, // higher effective urgency first
	}
	for i, w := range want {
		b := buckets[i]
		if b.Horizon != w.horizon {
			t.Fatalf("bucket %d horizon = %q, want %q", i, b.Horizon.Label(), w.horizon.Label())
		}
		if len(b.Tasks) != len(w.titles) {
			t.Fatalf("bucket %q: got %d tasks, want %d", b.Horizon.Label(), len(b.Tasks), len(w.titles))
		}
		for j, title := range w.titles {
			if b.Tasks[j].Title != title {
				t.Fatalf("bucket %q pos %d = %q, want %q", b.Horizon.Label(), j, b.Tasks[j].Title, title)
			}
		}
	}
}
