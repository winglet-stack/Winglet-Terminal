package domain

import (
	"math"
	"sort"
	"time"
)

// Urgency ramp constants (ADR-0009; tunable). Urgency stays on the 1–5 axis so
// the Eisenhower quadrants and the 1–100 Matrix Coordinate are unchanged.
const (
	urgencyPeak  = 5.0 // at or past the Scheduled Deadline
	urgencyHigh  = 3.0 // the "high" threshold, reached exactly at the trigger day
	urgencyFloor = 1.0 // the far (MaxHorizonDays) end of the horizon
)

// triggerDays is the days-of-runway at which a Task of the given Complexity crosses
// into "high" urgency (ADR-0009). More complex ⇒ earlier trigger (more runway):
// complexity 1–2 → 1 day, 3–4 → 2 days, 5 → 3 days. The table is tunable.
func triggerDays(complexity int) float64 {
	switch {
	case complexity >= 5:
		return 3
	case complexity >= 3:
		return 2
	default:
		return 1
	}
}

// DaysUntil is the whole-calendar-day count from now to due (DST-safe), negative
// once the deadline has passed. It is exported so the presentation layer can render
// the relative "due in N days" form from the same day math the urgency model and
// the horizon use (ADR-0011), keeping one source of truth for the count-down.
func DaysUntil(due, now time.Time) int { return daysUntilDue(due, now) }

// daysUntilDue is the whole-calendar-day difference from now to due, measured in
// the Due Date's location so a time-of-day never tips a boundary. It is negative
// once the Due Date has passed (overdue). Rounding the hour difference keeps it
// correct across daylight-saving transitions, where a calendar day is not 24h.
func daysUntilDue(due, now time.Time) int {
	loc := due.Location()
	d := time.Date(due.Year(), due.Month(), due.Day(), 0, 0, 0, 0, loc)
	n := now.In(loc)
	nMidnight := time.Date(n.Year(), n.Month(), n.Day(), 0, 0, 0, 0, loc)
	return int(math.Round(d.Sub(nMidnight).Hours() / 24))
}

// EffectiveUrgency is a Task's live Urgency axis, fully computed from its Scheduled
// Deadline, its Complexity, and now (ADR-0009) — never a stored value and with no
// cost-of-delay term. It is recomputed on every read and drifts upward as the
// Deadline nears, with no user action; it never changes the frozen Points.
//
// The ramp is piecewise-linear, pivoting on the Complexity's trigger day (the
// days-of-runway at which the Task crosses into "high"). Measuring runway as the
// fractional days left, it reaches urgencyPeak (5) at or past the Deadline, the
// urgencyHigh threshold (3) exactly at the trigger day, and floors toward
// urgencyFloor (1) at the far (MaxHorizonDays) end. A Task with no Deadline
// (defensive only — every Task has one) floors to 1. The result ranges 1.0–5.0.
func (t Task) EffectiveUrgency(now time.Time) float64 {
	if t.DueDate == nil {
		return urgencyFloor
	}
	daysLeft := t.DueDate.Sub(now).Hours() / 24
	if daysLeft <= 0 {
		return urgencyPeak
	}
	trigger := triggerDays(t.Complexity)
	horizon := float64(MaxHorizonDays)

	var u float64
	switch {
	case daysLeft <= trigger:
		// Peak at the Deadline down to the high threshold at the trigger day.
		u = urgencyPeak - (urgencyPeak-urgencyHigh)*(daysLeft/trigger)
	case daysLeft >= horizon:
		u = urgencyFloor
	default:
		// High threshold at the trigger day down to the floor at the far end.
		u = urgencyHigh - (urgencyHigh-urgencyFloor)*((daysLeft-trigger)/(horizon-trigger))
	}
	return clampUrgency(u)
}

// clampUrgency pins a computed ramp value into the 1.0–5.0 axis band.
func clampUrgency(u float64) float64 {
	switch {
	case u < urgencyFloor:
		return urgencyFloor
	case u > urgencyPeak:
		return urgencyPeak
	default:
		return u
	}
}

// Horizon is a Planning-Horizon bucket: a view-only grouping of Tasks by their
// Scheduled Deadline (Requirements §8, CONTEXT.md). Because the horizon is hard
// and every deadline falls within 0–7 days (ADR-0011), grouping reduces to just
// Overdue plus the in-horizon remainder — the old "Later" and "No date" buckets
// are gone. It is not a cycle: Tasks never expire or reset (post-MVP).
type Horizon int

const (
	HorizonOverdue  Horizon = iota // Scheduled Deadline already passed.
	HorizonThisWeek                // Due within the horizon (today through 7 days out).
)

// Label is the human-readable name of a Planning-Horizon bucket.
func (h Horizon) Label() string {
	switch h {
	case HorizonOverdue:
		return "Overdue"
	default:
		return "This week"
	}
}

// horizonOf classifies a Task into its Planning-Horizon bucket purely from its
// Scheduled Deadline at read time: overdue, else in-horizon. Every Task carries an
// in-horizon deadline (AddTask and MigrateDeadlinesIntoHorizon guarantee it), so a
// defensively nil or out-of-range deadline simply folds into the in-horizon bucket
// rather than a removed Later/No-date one.
func horizonOf(t Task, now time.Time) Horizon {
	if t.DueDate != nil && daysUntilDue(*t.DueDate, now) < 0 {
		return HorizonOverdue
	}
	return HorizonThisWeek
}

// TaskBucket is one Planning-Horizon group: its Horizon and the Tasks in it,
// already ordered most-pressing first.
type TaskBucket struct {
	Horizon Horizon
	Tasks   []Task
}

// PlanningHorizon groups the Tasks into the Planning-Horizon buckets (Overdue /
// This week) purely from their Scheduled Deadlines at the given time, and within
// each bucket orders them by effective urgency, then importance, most pressing
// first (Requirements §8). With the hard 0–7 day horizon there are only these two
// buckets — no "Later"/"No date" (ADR-0011); both are returned in fixed order,
// empty ones included so the order is stable. The returned Tasks are copies.
func (s *State) PlanningHorizon(now time.Time) []TaskBucket {
	buckets := []TaskBucket{
		{Horizon: HorizonOverdue},
		{Horizon: HorizonThisWeek},
	}
	for _, t := range s.Tasks {
		h := horizonOf(t, now)
		buckets[h].Tasks = append(buckets[h].Tasks, t)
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
