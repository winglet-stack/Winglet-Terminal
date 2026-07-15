package domain

import (
	"testing"
	"time"
)

// taskWith builds a Task directly (bypassing AddTask) so a test can pin its
// Importance, Complexity, and Deadline for quadrant classification. Urgency is
// computed from the Deadline + Complexity (ADR-0009).
func taskWith(importance, complexity int, due *time.Time) Task {
	return Task{
		Importance: importance,
		Complexity: complexity,
		DueDate:    due,
	}
}

func TestQuadrantOfAllFour(t *testing.T) {
	// Urgency is computed from the Deadline + Complexity. A deadline at "now" (0 days
	// left) peaks urgency to 5 (high); no deadline floors it to 1 (low). Importance is
	// the single 1–5 driver.
	atNow := dueIn(0)
	cases := []struct {
		name string
		task Task
		want Quadrant
	}{
		{"high U + high I → Do", taskWith(5, 5, atNow), QuadrantDo},
		{"low U + high I → Schedule", taskWith(5, 5, nil), QuadrantSchedule},
		{"high U + low I → Delegate", taskWith(1, 5, atNow), QuadrantDelegate},
		{"low U + low I → Drop", taskWith(1, 5, nil), QuadrantDrop},
	}
	for _, c := range cases {
		if got := QuadrantOf(c.task, now); got != c.want {
			t.Errorf("%s: QuadrantOf = %q, want %q", c.name, got.Label(), c.want.Label())
		}
	}
}

func TestQuadrantBoundaryIsHighAtThreshold(t *testing.T) {
	// Importance exactly 3 must count as HIGH (≥ 3.0), not low. No deadline → urgency
	// 1.0 (low). High I + low U → Schedule, proving 3 lands on the high side.
	atThreshold := taskWith(3, 3, nil)
	if got := QuadrantOf(atThreshold, now); got != QuadrantSchedule {
		t.Fatalf("importance 3 should be high: got %q, want Schedule", got.Label())
	}

	// Just below threshold: importance 2 is LOW → Drop.
	below := taskWith(2, 3, nil)
	if got := QuadrantOf(below, now); got != QuadrantDrop {
		t.Fatalf("importance 2 should be low: got %q, want Drop", got.Label())
	}

	// Urgency exactly 3.0: complexity 5 (trigger 3) with the deadline exactly 3 days
	// out hits the high threshold. With low importance that is Delegate, proving the
	// urgency axis also treats 3.0 as high.
	urgentAtThreshold := taskWith(1, 5, dueIn(3))
	if got := QuadrantOf(urgentAtThreshold, now); got != QuadrantDelegate {
		t.Fatalf("urgency 3.0 should be high: got %q, want Delegate", got.Label())
	}
}

func TestQuadrantMigratesScheduleToDoAsClockAdvances(t *testing.T) {
	// High importance (5). Complexity 1 → trigger 1 day. With a fixed deadline 6 days
	// out the runway is well past the trigger → urgency low → Schedule.
	due := now.Add(6 * 24 * time.Hour)
	task := Task{Importance: 5, Complexity: 1, DueDate: &due}
	if got := QuadrantOf(task, now); got != QuadrantSchedule {
		t.Fatalf("before deadline nears: got %q, want Schedule", got.Label())
	}

	// Advance until the deadline is one day out (= the trigger): urgency reaches 3.0
	// (now high) → the same Task migrates Schedule → Do, with no re-scoring.
	later := now.Add(5 * 24 * time.Hour)
	if got := QuadrantOf(task, later); got != QuadrantDo {
		t.Fatalf("as deadline crosses boundary: got %q, want Do", got.Label())
	}
}

func TestMatrixGroupsAndOrders(t *testing.T) {
	s := NewState()
	// Build Tasks directly so each carries an exact deadline (3 days out) and the
	// urgency ramp is pinned: complexity 5 (trigger 3) → urgency 3.0 (high); complexity
	// 1 (trigger 1) → urgency 2.33 (low).
	due := dueIn(3)
	add := func(title string, importance, complexity int) {
		s.Tasks = append(s.Tasks, Task{Title: title, Importance: importance, Complexity: complexity, DueDate: due})
	}
	add("do-high", 5, 5)  // urgency 3.0, importance 5 → Do
	add("do-low", 3, 5)   // urgency 3.0, importance 3 → Do (equal urgency, importance tie-break)
	add("schedule", 5, 1) // urgency 2.33, importance 5 → Schedule
	add("delegate", 1, 5) // urgency 3.0, importance 1 → Delegate
	add("drop", 1, 1)     // urgency 2.33, importance 1 → Drop

	buckets := s.Matrix(now)
	if len(buckets) != 4 {
		t.Fatalf("got %d quadrants, want 4", len(buckets))
	}

	want := []struct {
		quadrant Quadrant
		titles   []string
	}{
		{QuadrantDo, []string{"do-high", "do-low"}}, // equal urgency → higher importance first
		{QuadrantSchedule, []string{"schedule"}},
		{QuadrantDelegate, []string{"delegate"}},
		{QuadrantDrop, []string{"drop"}},
	}
	total := 0
	for i, w := range want {
		b := buckets[i]
		if b.Quadrant != w.quadrant {
			t.Fatalf("quadrant %d = %q, want %q", i, b.Quadrant.Label(), w.quadrant.Label())
		}
		if len(b.Tasks) != len(w.titles) {
			t.Fatalf("quadrant %q: got %d tasks, want %d", b.Quadrant.Label(), len(b.Tasks), len(w.titles))
		}
		for j, title := range w.titles {
			if b.Tasks[j].Title != title {
				t.Fatalf("quadrant %q pos %d = %q, want %q", b.Quadrant.Label(), j, b.Tasks[j].Title, title)
			}
		}
		total += len(b.Tasks)
	}
	// Every task lands in exactly one quadrant.
	if total != 5 {
		t.Fatalf("matrix holds %d tasks, want 5 (each in exactly one quadrant)", total)
	}
}
