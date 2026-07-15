package domain

import (
	"sort"
	"time"
)

// axisHighThreshold is the value at or above which an Eisenhower axis counts as
// "high" (Requirements §3): urgency or importance ≥ 3.0 is high, below is low.
const axisHighThreshold = 3.0

// Quadrant is one cell of the Eisenhower matrix, derived from a Task's effective
// Urgency × Importance (CONTEXT.md, Requirements §3). It is a view-only
// classification: never stored, always recomputed, so a Task migrates quadrants
// as its effective urgency drifts with the clock (ADR-0002).
type Quadrant int

const (
	QuadrantDo       Quadrant = iota // High Urgency + High Importance.
	QuadrantSchedule                 // Low Urgency + High Importance.
	QuadrantDelegate                 // High Urgency + Low Importance.
	QuadrantDrop                     // Low Urgency + Low Importance.
)

// Label is the human-readable name of an Eisenhower quadrant.
func (q Quadrant) Label() string {
	switch q {
	case QuadrantDo:
		return "Do"
	case QuadrantSchedule:
		return "Schedule"
	case QuadrantDelegate:
		return "Delegate"
	default:
		return "Drop"
	}
}

// QuadrantOf classifies a Task into its Eisenhower quadrant from its effective
// Urgency (live, recomputed from the Due Date at the given time) and its static
// Importance (Requirements §3, ADR-0002). An axis is "high" when its value is
// ≥ 3.0. It is a pure function of (task, now) and never persisted — as the clock
// crosses a Due Date boundary the same Task can move (e.g. Schedule → Do).
func QuadrantOf(t Task, now time.Time) Quadrant {
	highU := t.EffectiveUrgency(now) >= axisHighThreshold
	highI := float64(t.Importance) >= axisHighThreshold
	switch {
	case highU && highI:
		return QuadrantDo
	case !highU && highI:
		return QuadrantSchedule
	case highU && !highI:
		return QuadrantDelegate
	default:
		return QuadrantDrop
	}
}

// QuadrantBucket is one Eisenhower quadrant and the Tasks classified into it,
// already ordered most-pressing first.
type QuadrantBucket struct {
	Quadrant Quadrant
	Tasks    []Task
}

// Matrix groups the Tasks into the four Eisenhower quadrants from their effective
// Urgency × Importance at the given time, and within each quadrant orders them by
// effective urgency, then importance, most pressing first (Requirements §3, §9).
// The four quadrants are returned in fixed order (Do, Schedule, Delegate, Drop);
// empty ones are included so the order is stable. The classification is purely
// derived and never persisted — Tasks migrate as the clock advances (ADR-0002).
// The returned Tasks are copies.
func (s *State) Matrix(now time.Time) []QuadrantBucket {
	buckets := []QuadrantBucket{
		{Quadrant: QuadrantDo},
		{Quadrant: QuadrantSchedule},
		{Quadrant: QuadrantDelegate},
		{Quadrant: QuadrantDrop},
	}
	for _, t := range s.Tasks {
		q := QuadrantOf(t, now)
		buckets[q].Tasks = append(buckets[q].Tasks, t)
	}
	for i := range buckets {
		ts := buckets[i].Tasks
		sort.SliceStable(ts, func(a, b int) bool {
			ua, ub := ts[a].EffectiveUrgency(now), ts[b].EffectiveUrgency(now)
			if ua != ub {
				return ua > ub
			}
			return ts[a].Importance > ts[b].Importance
		})
	}
	return buckets
}
