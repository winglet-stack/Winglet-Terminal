package domain

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"
)

// Task creation errors. Each is a sentinel so callers can match with errors.Is.
var (
	// ErrEmptyTaskTitle is returned when a Task is created without a meaningful
	// title (blank or whitespace-only).
	ErrEmptyTaskTitle = errors.New("task title must not be empty")
	// ErrGoalNotFound is returned when a Task is attached to a Goal id that does
	// not exist. Goals cannot be invented inline while adding a Task (CONTEXT.md).
	ErrGoalNotFound = errors.New("goal not found")
	// ErrDriverOutOfRange is returned when a Likert driver is outside 1–5.
	ErrDriverOutOfRange = errors.New("driver must be between 1 and 5")
	// ErrTaskNotFound is returned when an operation references a Task id that does
	// not exist (e.g. editing a Due Date).
	ErrTaskNotFound = errors.New("task not found")
	// ErrDeadlineOutOfHorizon is returned when a Scheduled Deadline would fall
	// outside the hard Planning Horizon (anchored more than MaxHorizonDays out, or
	// in the past at creation). Work beyond the window is not yet a Task (ADR-0011).
	ErrDeadlineOutOfHorizon = errors.New("deadline must fall within the 0–7 day Planning Horizon")
	// ErrDeadlineAlreadyRevised is returned when a Task's one allowed post-creation
	// Scheduled Deadline re-anchor has already been used (ADR-0013).
	ErrDeadlineAlreadyRevised = errors.New("deadline has already been revised")
)

// MaxHorizonDays is the hard Planning-Horizon bound (ADR-0011): a Scheduled
// Deadline may be anchored 0..MaxHorizonDays days out (0 == today). Beyond it a
// Task cannot be created at all.
const MaxHorizonDays = 7

// DailyLoadSoftLimit is the per-Goal, per-calendar-day load that triggers a
// warning during Task creation. It is deliberately soft: creation still succeeds
// above this count (CONTEXT.md).
const DailyLoadSoftLimit = 7

// TimeOfDay is an optional wall-clock time for a Scheduled Deadline. Absent one,
// the deadline snaps to the end of its day (see AnchorDeadline).
type TimeOfDay struct {
	Hour   int
	Minute int
}

// AnchorDeadline turns a relative "due in N days" choice into the absolute instant
// it denotes, anchored to now (ADR-0011). days must be 0..MaxHorizonDays. When tod
// is nil the deadline snaps to the end of that calendar day (23:59); otherwise it
// uses that time-of-day. Day arithmetic goes through time.Date so it is correct
// across daylight-saving transitions (a calendar day is not always 24h), and the
// result is in now's location. The relative form is the only thing the UI shows;
// this concrete instant is what makes time-left count down on its own.
func AnchorDeadline(now time.Time, days int, tod *TimeOfDay) (time.Time, error) {
	if days < 0 || days > MaxHorizonDays {
		return time.Time{}, fmt.Errorf("%w: got %d days", ErrDeadlineOutOfHorizon, days)
	}
	hour, minute := 23, 59
	if tod != nil {
		if tod.Hour < 0 || tod.Hour > 23 || tod.Minute < 0 || tod.Minute > 59 {
			return time.Time{}, fmt.Errorf("time of day must be 00:00–23:59, got %02d:%02d", tod.Hour, tod.Minute)
		}
		hour, minute = tod.Hour, tod.Minute
	}
	loc := now.Location()
	return time.Date(now.Year(), now.Month(), now.Day()+days, hour, minute, 0, 0, loc), nil
}

// Task is the unit of work the user actually does (CONTEXT.md). It attaches to a
// Goal and carries the two static drivers (Importance, Complexity), and a Point
// value frozen at creation. Due date, lifecycle, time tracking, and wagers are
// later slices and are left zero-valued here.
type Task struct {
	ID        int    `json:"id"`
	ProjectID int    `json:"projectID"`
	Title     string `json:"title"`

	legacyGoalID int `json:"-"`

	// Static drivers, 1–5, set once via the Questionnaire (ADR-0009, ADR-0010).
	// Importance is the Eisenhower importance axis (a single Likert input, no
	// longer an average of goal-alignment + impact). Complexity (formerly Effort)
	// does double duty: it scales Base Points and sets the urgency trigger — more
	// complex Tasks cross into "high" urgency with more days of runway left. Urgency
	// itself is not stored; it is computed from the Deadline and Complexity at read
	// time (EffectiveUrgency). Cost of delay is gone.
	Importance int `json:"importance"`
	Complexity int `json:"complexity"`

	// DueDate is the Task's Scheduled Deadline: the absolute instant by which it
	// should be finished (CONTEXT.md). It is **mandatory** and anchored at creation
	// from a relative "due in N days" choice within the hard 0–7 day Planning
	// Horizon (ADR-0011); the UI only ever shows the relative form. It feeds the
	// computed deadline-proximity component of effective urgency at read time
	// (ADR-0002) but never the frozen Points. The field stays a pointer for
	// backward-compatible decoding of legacy data; AddTask always sets it and
	// MigrateDeadlinesIntoHorizon backfills any legacy nil, so it is non-nil in
	// practice. The "no deadline" option is gone.
	DueDate *time.Time `json:"dueDate,omitempty"`

	// DeadlineRevised records whether the one allowed post-creation re-anchor of
	// the Scheduled Deadline has been used (ADR-0013). Legacy Tasks decode false.
	DeadlineRevised bool `json:"deadlineRevised"`

	// Points is the frozen Base Points computed once at creation, Importance ×
	// Complexity (ADR-0010). Urgency is deliberately absent so the reward cannot be
	// farmed via the Deadline. It is never recomputed even though effective urgency
	// drifts later. The completion-time On-Time Bonus is paid on top of this.
	Points int `json:"points"`

	// RunwayDays is the originally chosen runway: the whole days from creation to the
	// Scheduled Deadline, frozen at creation (daysUntilDue(deadline, createdAt)). It
	// is persisted so the On-Time Bonus stays stable as the clock drifts and even if
	// the Deadline is later edited — the bonus is always judged against the *chosen*
	// runway, never a current value (ADR-0010). Legacy Tasks lacking it are backfilled
	// on decode from CreatedAt→DueDate.
	RunwayDays int `json:"runwayDays"`

	// OnTimeBonus is the On-Time Bonus actually awarded when the Task moved to Done on
	// or before its Scheduled Deadline (ADR-0010): an additional, unstaked reward on
	// top of the frozen Base Points, scaled by how tight-yet-adequate RunwayDays was.
	// Frozen at finish (recording the paid amount rather than recomputing it) so
	// detail and the Weekly Review show a stable value. Zero when the deadline was
	// missed or the Task is not yet Done.
	OnTimeBonus int `json:"onTimeBonus,omitempty"`

	// State is the Task's lifecycle state (lifecycle.go). The zero value is
	// LifecycleToDo, so a freshly created or legacy-decoded Task is To Do.
	State Lifecycle `json:"state"`
	// WorkIntervals are the closed spans of active work; their summed duration is
	// the Task's Elapsed Time. Always closed — the open "running" span lives in
	// RunningSince and is never persisted open (crash safety, Requirements §6).
	WorkIntervals []WorkInterval `json:"workIntervals,omitempty"`
	// RunningSince marks an open work interval: when non-nil the Task is actively
	// timing since this instant. It is capped into a closed interval before every
	// save (State.CapOpenIntervals), so it is nil on disk.
	RunningSince *time.Time `json:"runningSince,omitempty"`
	// FinishedAt is when the Task moved to Done; nil until then.
	FinishedAt *time.Time `json:"finishedAt,omitempty"`

	// InReview marks a Task parked in the board's In-Review "freeze" (ADR-0023).
	// It is only meaningful on the Task Board; everywhere else the Task reads as
	// In Progress. Invariant: InReview is only ever true while State ==
	// LifecycleInProgress AND the Task is paused (RunningSince == nil).
	InReview bool `json:"inReview,omitempty"`

	// Wager is the optional even-money stake on this Task's outcome (ADR-0005). At
	// most one is active at a time; it is settled on finish, auto-lost when a date
	// wager's deadline passes unfinished, or forfeited on abandon (wager.go). Nil
	// when no Wager has ever been placed.
	Wager *Wager `json:"wager,omitempty"`

	CreatedAt time.Time `json:"createdAt"`
}

// TaskDrivers carries the two Likert answers needed to create a Task: Importance
// and Complexity. Each is a 1–5 score (typically produced by ParseLikert). AddTask
// validates the range.
type TaskDrivers struct {
	Importance int
	Complexity int
}

// BasePoints computes a Task's frozen Base Points from its creation-time drivers
// (ADR-0010): Importance × Complexity. There is no Urgency term, so the reward
// cannot be farmed by picking a tight Deadline. Both inputs are the 1–5 estimates.
// Pure function; the result, once stored on a Task, is never recomputed.
func BasePoints(importance, complexity int) int {
	return importance * complexity
}

// OnTimeBonusPoints computes the magnitude of the On-Time Bonus (ADR-0010) for a
// Task finished on time, from its frozen Base Points, its creation-time Complexity,
// and the originally chosen runway. It rewards a tight-yet-adequate deadline:
//
//	tightness = clamp((MaxHorizonDays − runwayDays) / (MaxHorizonDays − floor), 0..1)
//	bonus     = round(basePoints × tightness)
//
// where floor is the Complexity's urgency-trigger day. Tightness peaks (1) when the
// chosen runway sits at the floor — the tightest realistic runway — and tapers to 0
// at a full MaxHorizonDays runway, so the bonus reaches at most +100% of Base Points.
// This is the bonus *size*; the on-time eligibility check lives in OnTimeBonusFor.
// Pure function of frozen, creation-time inputs, so it never drifts with the clock.
func OnTimeBonusPoints(basePoints, complexity, runwayDays int) int {
	floor := int(triggerDays(complexity))
	span := MaxHorizonDays - floor
	if span <= 0 {
		// Defensive: the trigger floor is always < MaxHorizonDays, so this is
		// unreachable; treat a degenerate span as a full-tightness award.
		return basePoints
	}
	tightness := float64(MaxHorizonDays-runwayDays) / float64(span)
	switch {
	case tightness < 0:
		tightness = 0
	case tightness > 1:
		tightness = 1
	}
	return int(math.Round(float64(basePoints) * tightness))
}

// OnTimeBonusFor is the On-Time Bonus this Task earns if finished at finishedAt: the
// tightness-scaled reward (OnTimeBonusPoints) when finished on or before the
// Scheduled Deadline, or 0 when the deadline was missed (or, defensively, absent).
// A missed deadline therefore pays nothing, so over-promising an impossible deadline
// is self-defeating rather than rewarded (ADR-0010). It reads only frozen,
// creation-time values (Points, Complexity, RunwayDays) plus the finish instant, so
// it is stable however far the clock has moved past creation.
func (t Task) OnTimeBonusFor(finishedAt time.Time) int {
	if t.DueDate == nil || finishedAt.After(*t.DueDate) {
		return 0
	}
	return OnTimeBonusPoints(t.Points, t.Complexity, t.RunwayDays)
}

// AddTask creates a Task under an existing Goal from the questionnaire drivers,
// freezes its point value, stamps createdAt from the injected clock, appends it,
// and returns it. The title is trimmed.
//
// Validation (nothing is stored on failure): the title must be non-empty
// (ErrEmptyTaskTitle), the goal must exist (ErrGoalNotFound), and every driver
// must be 1–5 (ErrDriverOutOfRange).
//
// Scoring for this slice: Base Points = Importance × Complexity, frozen here
// (ADR-0010). Urgency is not stored and not part of Points — it is computed from
// the Deadline and Complexity at read time (EffectiveUrgency, ADR-0009).
//
// The deadline is mandatory (ADR-0011): it must be an absolute instant inside the
// hard Planning Horizon — anchored 0..MaxHorizonDays days out (callers build it
// with AnchorDeadline) — otherwise the Task is rejected with ErrDeadlineOutOfHorizon
// and nothing is stored. Ids come from a persisted monotonic counter, so they stay
// unique across runs and are never reused.
func (s *State) AddTask(projectID int, title string, d TaskDrivers, deadline time.Time, clock Clock) (Task, error) {
	title = strings.TrimSpace(title)
	if title == "" {
		return Task{}, ErrEmptyTaskTitle
	}
	if _, ok := s.ProjectByID(projectID); !ok {
		return Task{}, fmt.Errorf("%w: #%d", ErrProjectNotFound, projectID)
	}
	for _, v := range []int{d.Importance, d.Complexity} {
		if v < 1 || v > 5 {
			return Task{}, fmt.Errorf("%w: got %d", ErrDriverOutOfRange, v)
		}
	}
	now := clock.Now()
	runway := daysUntilDue(deadline, now)
	if runway < 0 || runway > MaxHorizonDays {
		return Task{}, fmt.Errorf("%w: anchored %d days out", ErrDeadlineOutOfHorizon, runway)
	}

	// Legacy state decoded before this field existed has NextTaskID == 0; treat
	// that as "start at 1" so the first id is never the zero value.
	if s.NextTaskID < 1 {
		s.NextTaskID = 1
	}

	dd := deadline

	t := Task{
		ID:         s.NextTaskID,
		ProjectID:  projectID,
		Title:      title,
		Importance: d.Importance,
		Complexity: d.Complexity,
		DueDate:    &dd,
		Points:     BasePoints(d.Importance, d.Complexity),
		// Freeze the chosen runway so the On-Time Bonus is judged against the
		// originally picked deadline tightness, never a later-drifted value (ADR-0010).
		RunwayDays: runway,
		CreatedAt:  now,
	}
	s.NextTaskID++
	s.Tasks = append(s.Tasks, t)
	return t, nil
}

// SetTaskTitle edits an existing Task's title through the same rule used at
// creation: trim whitespace and reject an empty result. Scoring fields remain
// unchanged.
func (s *State) SetTaskTitle(taskID int, title string) error {
	title = strings.TrimSpace(title)
	if title == "" {
		return ErrEmptyTaskTitle
	}
	for i := range s.Tasks {
		if s.Tasks[i].ID == taskID {
			s.Tasks[i].Title = title
			return nil
		}
	}
	return fmt.Errorf("%w: #%d", ErrTaskNotFound, taskID)
}

// UnmarshalJSON decodes a persisted Task and migrates pre-overhaul data on the way
// in (Issue 023). Legacy Tasks carry the old four drivers — costOfDelay,
// goalAlignment, impact, effort — and no Importance/Complexity. When the new keys
// are absent, Importance is derived from the old importance drivers (rounded
// average of goal-alignment and impact), Complexity is taken from the old Effort,
// and the frozen Base Points are recomputed from Importance × Complexity (ADR-0010)
// so old files load without crashing into an undefined scoring state. Current data
// (with importance/complexity present) is decoded unchanged, so a Task's frozen
// Points are never silently rewritten on load.
func (t *Task) UnmarshalJSON(data []byte) error {
	type alias Task // shares the field tags but not this UnmarshalJSON (no recursion)
	// RunwayDays is decoded through a pointer here (shadowing the alias's int field,
	// which is one level deeper and so ignored by encoding/json) so a genuine 0
	// ("due today") is distinguishable from the field being absent in legacy data.
	aux := struct {
		*alias
		RunwayDays    *int `json:"runwayDays"`
		GoalID        int  `json:"goalID"`
		CostOfDelay   int  `json:"costOfDelay"`
		GoalAlignment int  `json:"goalAlignment"`
		Impact        int  `json:"impact"`
		Effort        int  `json:"effort"`
	}{alias: (*alias)(t)}
	if err := json.Unmarshal(data, &aux); err != nil {
		return err
	}
	t.legacyGoalID = aux.GoalID
	if t.Importance == 0 && t.Complexity == 0 {
		t.Importance = clampDriver(int(math.Round(float64(aux.GoalAlignment+aux.Impact) / 2)))
		t.Complexity = clampDriver(aux.Effort)
		t.Points = BasePoints(t.Importance, t.Complexity)
	}
	// Backfill the frozen runway for pre-bonus data (ADR-0010): when the key is
	// present use it verbatim, otherwise derive the chosen runway from the Task's own
	// creation→deadline span so an old Task still earns a sensible bonus. A legacy
	// Task with no deadline yet leaves it 0; MigrateDeadlinesIntoHorizon sets it when
	// it anchors that Task's deadline.
	if aux.RunwayDays != nil {
		t.RunwayDays = *aux.RunwayDays
	} else if t.DueDate != nil && !t.CreatedAt.IsZero() {
		t.RunwayDays = daysUntilDue(*t.DueDate, t.CreatedAt)
	}
	return nil
}

// clampDriver pins a possibly-missing or out-of-range legacy driver into the valid
// 1–5 band so migrated Tasks always carry sane drivers (a wholly absent legacy
// field decodes to 0 and floors to 1).
func clampDriver(v int) int {
	switch {
	case v < 1:
		return 1
	case v > 5:
		return 5
	default:
		return v
	}
}

// MigrateDeadlinesIntoHorizon brings legacy persisted Tasks into the hard Planning
// Horizon on load (ADR-0011): a Task with no deadline, or one anchored more than
// MaxHorizonDays out, is reassigned a deadline at the far end of the horizon (day
// MaxHorizonDays, end of day) so the app never reads pre-overhaul data into an
// undefined urgency/bonus state. Already-overdue and in-range deadlines are left
// untouched. It returns the number of Tasks changed so the caller can persist the
// repair exactly when something moved.
func (s *State) MigrateDeadlinesIntoHorizon(now time.Time) int {
	changed := 0
	for i := range s.Tasks {
		due := s.Tasks[i].DueDate
		if due != nil && daysUntilDue(*due, now) <= MaxHorizonDays {
			continue
		}
		anchored, err := AnchorDeadline(now, MaxHorizonDays, nil)
		if err != nil {
			continue // unreachable: MaxHorizonDays is always in range
		}
		s.Tasks[i].DueDate = &anchored
		// The repaired deadline sits at the far end of the horizon, so its chosen
		// runway is MaxHorizonDays — the loosest, zero-tightness case. Recording it
		// keeps a migrated legacy Task from claiming a spurious On-Time Bonus.
		s.Tasks[i].RunwayDays = MaxHorizonDays
		changed++
	}
	return changed
}

// SetTaskDueDate re-anchors an existing Task's Scheduled Deadline. A Task gets at
// most one post-creation revision: AddTask's initial deadline does not consume it,
// the first SetTaskDueDate succeeds and flips DeadlineRevised, and later calls are
// refused without changing anything (ADR-0013). The deadline remains mandatory and
// must still land inside the hard 0-7 day Planning Horizon relative to clock.
//
// A copy of the value is stored so the caller cannot mutate the Task's date
// through the pointer afterwards.
func (s *State) SetTaskDueDate(taskID int, due *time.Time, clock Clock) error {
	for i := range s.Tasks {
		if s.Tasks[i].ID == taskID {
			if due == nil {
				return ErrDeadlineOutOfHorizon
			}
			if s.Tasks[i].DeadlineRevised {
				return fmt.Errorf("%w: task #%d", ErrDeadlineAlreadyRevised, taskID)
			}
			now := clock.Now()
			if due.Before(now) {
				return fmt.Errorf("%w: deadline is in the past", ErrDeadlineOutOfHorizon)
			}
			runway := daysUntilDue(*due, now)
			if runway < 0 || runway > MaxHorizonDays {
				return fmt.Errorf("%w: anchored %d days out", ErrDeadlineOutOfHorizon, runway)
			}
			d := *due
			s.Tasks[i].DueDate = &d
			s.Tasks[i].DeadlineRevised = true
			return nil
		}
	}
	return fmt.Errorf("%w: #%d", ErrTaskNotFound, taskID)
}

// ListTasks returns the Tasks in their stable insertion order, as a copy so
// callers cannot mutate the State's slice through the result.
func (s *State) ListTasks() []Task {
	out := make([]Task, len(s.Tasks))
	copy(out, s.Tasks)
	return out
}

// DailyLoad counts open Tasks for one Goal that share the same Scheduled-Deadline
// calendar day. It powers the soft creation warning only; it never blocks AddTask.
// Done and Abandoned Tasks are closed work and do not contribute.
func (s *State) DailyLoad(goalID int, deadline time.Time) int {
	count := 0
	for _, t := range s.tasksForGoal(goalID) {
		if t.DueDate == nil {
			continue
		}
		if t.State != LifecycleToDo && t.State != LifecycleInProgress {
			continue
		}
		if sameCalendarDay(*t.DueDate, deadline) {
			count++
		}
	}
	return count
}

func sameCalendarDay(a, b time.Time) bool {
	a = a.In(b.Location())
	return a.Year() == b.Year() && a.Month() == b.Month() && a.Day() == b.Day()
}

// hasGoal reports whether a Goal with the given id exists.
func (s *State) hasGoal(id int) bool {
	for _, g := range s.Goals {
		if g.ID == id {
			return true
		}
	}
	return false
}
