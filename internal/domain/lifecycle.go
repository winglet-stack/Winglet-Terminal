package domain

import (
	"errors"
	"fmt"
	"time"
)

// Lifecycle transition errors. Each is a sentinel so callers (and tests) can
// match the exact illegal transition with errors.Is and surface a clear message.
var (
	// ErrTaskNotStartable is returned by StartTask when the Task is not in To Do
	// (only a fresh Task can be started).
	ErrTaskNotStartable = errors.New("task can only be started from To Do")
	// ErrTaskNotRunning is returned by PauseTask when the Task has no open work
	// interval to pause (it is not currently timing).
	ErrTaskNotRunning = errors.New("task is not currently running")
	// ErrTaskNotPaused is returned by ResumeTask when the Task is not a paused
	// In Progress task (e.g. resuming a To Do, a running, or a Done Task).
	ErrTaskNotPaused = errors.New("task is not paused")
	// ErrTaskNotInProgress is returned by FinishTask when the Task is not In
	// Progress (e.g. finishing a To Do or re-finishing a Done Task).
	ErrTaskNotInProgress = errors.New("task is not in progress")
	// ErrTaskNotAbandonable is returned by AbandonTask when the Task is already
	// terminal (Done or Abandoned) and so cannot be abandoned.
	ErrTaskNotAbandonable = errors.New("task is already finished or abandoned")
	// ErrTaskNotReviewable is returned by EnterReview when the Task cannot enter
	// In-Review: it is not In Progress, or it is already In-Review (ADR-0023).
	ErrTaskNotReviewable = errors.New("task cannot enter review")
	// ErrTaskNotInReview is returned by RejectReview when the Task is not parked in
	// In-Review, so there is nothing to reject back to To Do (ADR-0023).
	ErrTaskNotInReview = errors.New("task is not in review")
)

// Lifecycle is a Task's state in its life: To Do → In Progress → Done, plus
// Abandoned (CONTEXT.md). Within In Progress a Task is either running (an open
// work interval is accumulating Elapsed Time) or paused. The zero value is
// LifecycleToDo, so a Task decoded before this field existed defaults to To Do.
type Lifecycle int

const (
	LifecycleToDo       Lifecycle = iota // Created, not yet started.
	LifecycleInProgress                  // Started; may be running or paused.
	LifecycleDone                        // Finished; points awarded.
	LifecycleAbandoned                   // Given up; no points.
)

// Label is the human-readable name of a Lifecycle state.
func (l Lifecycle) Label() string {
	switch l {
	case LifecycleToDo:
		return "To Do"
	case LifecycleInProgress:
		return "In Progress"
	case LifecycleDone:
		return "Done"
	case LifecycleAbandoned:
		return "Abandoned"
	default:
		return "Unknown"
	}
}

// WorkInterval is one closed span of active work on a Task (start→pause or
// resume→finish). Both ends are always set: an interval is appended only when it
// is closed, so the persisted list never contains an open-ended span (the open
// "running" state lives in Task.RunningSince instead). Elapsed Time is the sum
// of these intervals' durations (CONTEXT.md).
type WorkInterval struct {
	Start time.Time `json:"start"`
	End   time.Time `json:"end"`
}

// Duration is the active time captured by this interval.
func (w WorkInterval) Duration() time.Duration { return w.End.Sub(w.Start) }

// IsRunning reports whether the Task is actively timing — In Progress with an
// open interval whose accumulated time is still growing with the clock.
func (t Task) IsRunning() bool { return t.RunningSince != nil }

// Elapsed is the Task's Elapsed Time at the given moment: the sum of its closed
// work intervals plus, if it is currently running, the open span from
// RunningSince to now (CONTEXT.md). It is active time only — paused gaps and
// calendar time between sessions never count. Pure function of (task, now); a
// now earlier than RunningSince (clock skew) contributes nothing rather than a
// negative span.
func (t Task) Elapsed(now time.Time) time.Duration {
	var total time.Duration
	for _, w := range t.WorkIntervals {
		total += w.Duration()
	}
	if t.RunningSince != nil {
		if d := now.Sub(*t.RunningSince); d > 0 {
			total += d
		}
	}
	return total
}

// StartTask begins work on a To Do Task: it moves the Task to In Progress and
// opens a work interval at the clock's now. Only a To Do Task can be started
// (ErrTaskNotStartable); an unknown id yields ErrTaskNotFound.
func (s *State) StartTask(id int, clock Clock) error {
	i, err := s.taskIndex(id)
	if err != nil {
		return err
	}
	if s.Tasks[i].State != LifecycleToDo {
		return fmt.Errorf("%w: task #%d is %s", ErrTaskNotStartable, id, s.Tasks[i].State.Label())
	}
	now := clock.Now()
	s.Tasks[i].State = LifecycleInProgress
	s.Tasks[i].RunningSince = &now
	return nil
}

// PauseTask pauses a running Task, closing its open work interval at now so the
// active time so far is banked and Elapsed Time stops growing. The Task stays In
// Progress and can be resumed. Only a running Task can be paused
// (ErrTaskNotRunning); an unknown id yields ErrTaskNotFound.
func (s *State) PauseTask(id int, clock Clock) error {
	i, err := s.taskIndex(id)
	if err != nil {
		return err
	}
	if s.Tasks[i].State != LifecycleInProgress || s.Tasks[i].RunningSince == nil {
		return fmt.Errorf("%w: task #%d", ErrTaskNotRunning, id)
	}
	s.closeInterval(i, clock.Now())
	return nil
}

// ResumeTask resumes a paused In Progress Task, opening a fresh work interval at
// now. Only a paused In Progress Task can be resumed (ErrTaskNotPaused — this is
// what rejects resuming a To Do, a running, or a Done Task); an unknown id
// yields ErrTaskNotFound.
//
// Resuming is also the board's soft un-park (ADR-0023): a parked In-Review Task
// is In Progress and paused, so resuming clears its InReview marker and returns
// it to plain In Progress while keeping its Wager and banked Elapsed Time. This
// is the only loss-free backward path (contrast RejectReview, which forfeits).
func (s *State) ResumeTask(id int, clock Clock) error {
	i, err := s.taskIndex(id)
	if err != nil {
		return err
	}
	if s.Tasks[i].State != LifecycleInProgress || s.Tasks[i].RunningSince != nil {
		return fmt.Errorf("%w: task #%d is %s", ErrTaskNotPaused, id, s.Tasks[i].State.Label())
	}
	now := clock.Now()
	s.Tasks[i].RunningSince = &now
	s.Tasks[i].InReview = false
	return nil
}

// EnterReview parks an In Progress Task in the board's In-Review "freeze"
// (ADR-0023): the board move In-Progress → In-Review. It requires an In Progress
// Task that is not already In-Review (ErrTaskNotReviewable otherwise); an unknown
// id yields ErrTaskNotFound. It sets the InReview marker and pauses the Task by
// closing any open work interval at now, banking Elapsed Time — this is what keeps
// the InReview ⇒ not running invariant. In-Review is not a Lifecycle value: the
// Task stays LifecycleInProgress and reads as In Progress on every surface except
// the board.
func (s *State) EnterReview(id int, clock Clock) error {
	i, err := s.taskIndex(id)
	if err != nil {
		return err
	}
	if s.Tasks[i].State != LifecycleInProgress || s.Tasks[i].InReview {
		return fmt.Errorf("%w: task #%d is %s", ErrTaskNotReviewable, id, s.Tasks[i].State.Label())
	}
	s.closeInterval(i, clock.Now())
	s.Tasks[i].InReview = true
	return nil
}

// RejectReview resets an In-Review Task to a clean To Do (ADR-0023): the board
// move In-Review → To-Do, and the only backward transition in the app. It
// requires an In-Review Task (ErrTaskNotInReview otherwise); an unknown id yields
// ErrTaskNotFound. Backtracking has a deliberate cost, mirroring Abandon: any
// active Wager is forfeited as a loss (settleWager … won=false), and the Task's
// accumulated Elapsed Time is wiped (WorkIntervals and RunningSince cleared). The
// Task returns to LifecycleToDo with InReview cleared.
func (s *State) RejectReview(id int, clock Clock) error {
	i, err := s.taskIndex(id)
	if err != nil {
		return err
	}
	if !s.Tasks[i].InReview {
		return fmt.Errorf("%w: task #%d", ErrTaskNotInReview, id)
	}
	now := clock.Now()
	// Forfeit an active Wager as a loss, exactly as Abandon does, so backtracking
	// cannot be used to dodge a losing bet (ADR-0005).
	if w := s.Tasks[i].Wager; w != nil && w.IsActive() {
		if err := s.settleWager(i, now, false); err != nil {
			return err
		}
	}
	s.Tasks[i].WorkIntervals = nil
	s.Tasks[i].RunningSince = nil
	s.Tasks[i].State = LifecycleToDo
	s.Tasks[i].InReview = false
	return nil
}

// FinishTask completes an In Progress Task: it closes any open interval at now,
// moves the Task to Done, stamps FinishedAt, and awards the Task's frozen Points
// to the running tally exactly once (ADR-0004), plus an On-Time Bonus when it is
// finished on or before its Scheduled Deadline (ADR-0010). Only an In Progress Task
// can be finished (ErrTaskNotInProgress) — this both rejects finishing a To Do and
// makes re-finishing a Done Task impossible, so points (and the bonus) are never
// awarded twice. An unknown id yields ErrTaskNotFound.
func (s *State) FinishTask(id int, clock Clock) error {
	i, err := s.taskIndex(id)
	if err != nil {
		return err
	}
	if s.Tasks[i].State != LifecycleInProgress {
		return fmt.Errorf("%w: task #%d is %s", ErrTaskNotInProgress, id, s.Tasks[i].State.Label())
	}
	now := clock.Now()
	quotaMetBeforeFinish := s.quotaMetBeforeFinish(now)
	s.closeInterval(i, now)
	s.Tasks[i].State = LifecycleDone
	s.Tasks[i].FinishedAt = &now
	// Accept from the board is an ordinary FinishTask; clear the In-Review marker
	// so a Done Task never carries a stale board marker (ADR-0023).
	s.Tasks[i].InReview = false
	// Award the frozen Points to the available pool exactly once (ADR-0004). The
	// frozen value is always positive, so Credit cannot fail; the error is checked
	// defensively to keep the points economy honest.
	credited, err := s.Balance.Credit(s.Tasks[i].Points)
	if err != nil {
		return err
	}
	s.Balance = credited
	grossEarned := s.Tasks[i].Points
	// On-Time Bonus (ADR-0010): an additional, unstaked reward paid on top of the
	// Base Points when the Task is finished on or before its Scheduled Deadline,
	// scaled by how tight-yet-adequate the originally chosen runway was. A missed
	// deadline yields 0. Computed from frozen creation-time values, so it cannot be
	// gamed by the finish moment, and recorded on the Task so it is shown stably.
	if bonus := s.Tasks[i].OnTimeBonusFor(now); bonus > 0 {
		credited, err = s.Balance.Credit(bonus)
		if err != nil {
			return err
		}
		s.Balance = credited
		s.Tasks[i].OnTimeBonus = bonus
		grossEarned += bonus
	}
	s.PointsEarned += grossEarned
	if quotaMetBeforeFinish {
		credited, err = s.Balance.Credit(s.Tasks[i].Points)
		if err != nil {
			return err
		}
		s.Balance = credited
		s.PointsEarned += s.Tasks[i].Points
	}
	s.applyQuotaFinish(grossEarned)
	// Settle any active Wager against the just-finished Task: a time wager wins if
	// the now-banked Elapsed Time is under the wagered duration; a date wager wins
	// if finished before its deadline (ADR-0005). The interval was closed above, so
	// Elapsed(now) is final.
	if w := s.Tasks[i].Wager; w != nil && w.IsActive() {
		if err := s.settleWager(i, now, w.won(s.Tasks[i], now)); err != nil {
			return err
		}
	}
	return nil
}

// AbandonTask gives up on a To Do or In Progress Task: it closes any open
// interval at now and moves the Task to Abandoned. No Points are awarded.
// Already-terminal Tasks (Done or Abandoned) cannot be abandoned
// (ErrTaskNotAbandonable); an unknown id yields ErrTaskNotFound. An active Wager
// is forfeited as a loss (ADR-0005).
func (s *State) AbandonTask(id int, clock Clock) error {
	i, err := s.taskIndex(id)
	if err != nil {
		return err
	}
	switch s.Tasks[i].State {
	case LifecycleToDo, LifecycleInProgress:
		// abandonable
	default:
		return fmt.Errorf("%w: task #%d is %s", ErrTaskNotAbandonable, id, s.Tasks[i].State.Label())
	}
	now := clock.Now()
	s.closeInterval(i, now)
	s.Tasks[i].State = LifecycleAbandoned
	// Clear the In-Review marker so an Abandoned Task never carries a stale board
	// marker (ADR-0023).
	s.Tasks[i].InReview = false
	// Giving up forfeits an open Wager: the escrowed stake is lost (ADR-0005).
	if w := s.Tasks[i].Wager; w != nil && w.IsActive() {
		if err := s.settleWager(i, now, false); err != nil {
			return err
		}
	}
	return nil
}

// CapOpenIntervals closes every Task's open work interval at now and clears its
// running marker, so no open-ended timing is ever persisted (crash/exit safety,
// CONTEXT.md & Requirements §6). Callers invoke it immediately before saving:
// because the data file is written at exit, a forgotten running timer is banked
// at the last-save time and cannot inflate Elapsed Time on reload. A capped Task
// stays In Progress (paused) and can be resumed in a later session. Pure logic
// over the injected now; idempotent for Tasks with nothing open.
func (s *State) CapOpenIntervals(now time.Time) {
	for i := range s.Tasks {
		if s.Tasks[i].RunningSince != nil {
			s.closeInterval(i, now)
		}
	}
}

// closeInterval banks the open span of Tasks[i] as a closed WorkInterval and
// clears the running marker. A zero- or negative-length span (now at or before
// RunningSince) is dropped rather than stored, keeping the interval list clean.
// Safe to call when nothing is open: it is then a no-op.
func (s *State) closeInterval(i int, now time.Time) {
	start := s.Tasks[i].RunningSince
	if start == nil {
		return
	}
	if now.After(*start) {
		s.Tasks[i].WorkIntervals = append(s.Tasks[i].WorkIntervals, WorkInterval{Start: *start, End: now})
	}
	s.Tasks[i].RunningSince = nil
}

// taskIndex returns the index of the Task with the given id, or ErrTaskNotFound.
func (s *State) taskIndex(id int) (int, error) {
	for i := range s.Tasks {
		if s.Tasks[i].ID == id {
			return i, nil
		}
	}
	return 0, fmt.Errorf("%w: #%d", ErrTaskNotFound, id)
}

// TaskByID returns a copy of the Task with the given id and whether it was found,
// so callers can read a single Task's state without mutating the store's slice.
func (s *State) TaskByID(id int) (Task, bool) {
	for _, t := range s.Tasks {
		if t.ID == id {
			return t, true
		}
	}
	return Task{}, false
}
