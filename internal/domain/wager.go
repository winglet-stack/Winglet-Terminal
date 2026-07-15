package domain

import (
	"errors"
	"fmt"
	"time"
)

// Wager placement/resolution errors. Each is a sentinel so callers (and tests)
// can match the exact rejection reason with errors.Is.
var (
	// ErrInvalidStake is returned when a Wager is placed with a non-positive stake;
	// there is nothing to bet.
	ErrInvalidStake = errors.New("wager stake must be at least 1")
	// ErrTaskClosed is returned when a Wager is placed on a Task that is already
	// Done or Abandoned — its outcome is settled, so there is nothing to bet on.
	ErrTaskClosed = errors.New("cannot wager on a finished or abandoned task")
	// ErrWagerAlreadyActive is returned when a Task already has an unresolved Wager:
	// at most one active Wager per Task (ADR-0005).
	ErrWagerAlreadyActive = errors.New("task already has an active wager")
	// ErrInvalidWagerDuration is returned when a time Wager is placed with a
	// non-positive wagered duration.
	ErrInvalidWagerDuration = errors.New("wagered duration must be positive")
	// ErrWagerDeadlinePast is returned when a date Wager is placed with a deadline
	// that is not in the future: it would auto-lose immediately.
	ErrWagerDeadlinePast = errors.New("wager deadline must be in the future")
)

// WagerKind distinguishes the two ways a Wager is judged (CONTEXT.md, ADR-0005).
type WagerKind int

const (
	// WagerTime wins if the Task's Elapsed Time is under the wagered duration when
	// it is finished.
	WagerTime WagerKind = iota
	// WagerDate wins if the Task is finished before the wagered deadline; it
	// auto-loses the moment that deadline passes while the Task is unfinished.
	WagerDate
)

// Label is the human-readable name of a WagerKind.
func (k WagerKind) Label() string {
	switch k {
	case WagerTime:
		return "time"
	case WagerDate:
		return "date"
	default:
		return "unknown"
	}
}

// WagerOutcome is a Wager's settlement state. A Wager is *active* while Pending;
// Won/Lost are terminal.
type WagerOutcome int

const (
	WagerPending WagerOutcome = iota // Placed, not yet resolved.
	WagerWon                         // Resolved in the user's favour (net +stake).
	WagerLost                        // Resolved against the user (net −stake).
)

// Label is the human-readable name of a WagerOutcome.
func (o WagerOutcome) Label() string {
	switch o {
	case WagerPending:
		return "pending"
	case WagerWon:
		return "won"
	case WagerLost:
		return "lost"
	default:
		return "unknown"
	}
}

// Wager is an even-money (1:1) stake of Points on a Task's outcome (ADR-0005). At
// most one is active per Task. The stake is reserved from the available pool into
// escrow when the Wager is placed (Balance.Reserve); on a win the stake is
// released back and an equal amount credited (net +stake), on a loss it is
// forfeited from the total (net −stake).
type Wager struct {
	Kind  WagerKind `json:"kind"`
	Stake int       `json:"stake"`
	// Duration is the wagered maximum Elapsed Time, used only by a time Wager.
	Duration time.Duration `json:"duration,omitempty"`
	// Deadline is the finish-before instant, used only by a date Wager.
	Deadline *time.Time `json:"deadline,omitempty"`

	Outcome    WagerOutcome `json:"outcome"`
	PlacedAt   time.Time    `json:"placedAt"`
	ResolvedAt *time.Time   `json:"resolvedAt,omitempty"`
}

// IsActive reports whether the Wager is still unresolved (Pending). Only an active
// Wager blocks a second placement, settles on finish, or auto-loses on expiry.
func (w *Wager) IsActive() bool { return w.Outcome == WagerPending }

// won judges an active Wager against the Task at the given moment: a time Wager
// wins when Elapsed Time is at or under the wagered duration; a date Wager wins
// when the finish moment is before or exactly at the deadline. Pure read.
func (w *Wager) won(t Task, now time.Time) bool {
	switch w.Kind {
	case WagerTime:
		return t.Elapsed(now) <= w.Duration
	case WagerDate:
		return w.Deadline != nil && !now.After(*w.Deadline)
	default:
		return false
	}
}

// TimeBudgetRemaining returns an active Time wager's remaining elapsed-time
// budget for t at now. The bool is false for nil, settled, or non-Time wagers.
func (w *Wager) TimeBudgetRemaining(t Task, now time.Time) (time.Duration, bool) {
	if w == nil || !w.IsActive() || w.Kind != WagerTime {
		return 0, false
	}
	return w.Duration - t.Elapsed(now), true
}

// InProgressTimeWagerTask returns an In Progress Task carrying an active Time
// wager, excluding exceptID. Paused Time-wagered Tasks still count because they
// occupy the one Time-wager slot until finished or abandoned.
func (s *State) InProgressTimeWagerTask(exceptID int) (Task, bool) {
	for _, t := range s.Tasks {
		if t.ID == exceptID || t.State != LifecycleInProgress {
			continue
		}
		if t.Wager != nil && t.Wager.IsActive() && t.Wager.Kind == WagerTime {
			return t, true
		}
	}
	return Task{}, false
}

// PlaceTimeWager stakes points on finishing a Task in under `within` of Elapsed
// Time. See placeWager for the placement rules.
func (s *State) PlaceTimeWager(taskID, stake int, within time.Duration, clock Clock) (Wager, error) {
	return s.placeWager(taskID, Wager{Kind: WagerTime, Stake: stake, Duration: within}, clock)
}

// PlaceDateWager stakes points on finishing a Task before `deadline`. See
// placeWager for the placement rules.
func (s *State) PlaceDateWager(taskID, stake int, deadline time.Time, clock Clock) (Wager, error) {
	d := deadline
	return s.placeWager(taskID, Wager{Kind: WagerDate, Stake: stake, Deadline: &d}, clock)
}

// placeWager validates and attaches a Wager to a Task, reserving its stake from
// the available pool into escrow (ADR-0005). It is rejected — with nothing
// mutated — when the Task is unknown (ErrTaskNotFound), already Done/Abandoned
// (ErrTaskClosed), already carrying an active Wager (ErrWagerAlreadyActive), the
// stake is non-positive (ErrInvalidStake), the kind-specific target is invalid
// (ErrInvalidWagerDuration / ErrWagerDeadlinePast), or the available pool cannot
// cover the stake (ErrInsufficientAvailable). The reservation happens last, so a
// rejected placement never moves points.
func (s *State) placeWager(taskID int, w Wager, clock Clock) (Wager, error) {
	i, err := s.taskIndex(taskID)
	if err != nil {
		return Wager{}, err
	}
	now := clock.Now()

	switch s.Tasks[i].State {
	case LifecycleDone, LifecycleAbandoned:
		return Wager{}, fmt.Errorf("%w: task #%d is %s", ErrTaskClosed, taskID, s.Tasks[i].State.Label())
	}
	if s.Tasks[i].Wager != nil && s.Tasks[i].Wager.IsActive() {
		return Wager{}, fmt.Errorf("%w: task #%d", ErrWagerAlreadyActive, taskID)
	}
	if w.Stake < 1 {
		return Wager{}, fmt.Errorf("%w: got %d", ErrInvalidStake, w.Stake)
	}
	switch w.Kind {
	case WagerTime:
		if w.Duration <= 0 {
			return Wager{}, fmt.Errorf("%w: got %s", ErrInvalidWagerDuration, w.Duration)
		}
	case WagerDate:
		if w.Deadline == nil || !w.Deadline.After(now) {
			return Wager{}, fmt.Errorf("%w", ErrWagerDeadlinePast)
		}
	}

	reserved, err := s.Balance.Reserve(w.Stake)
	if err != nil {
		return Wager{}, err
	}
	s.Balance = reserved

	w.Outcome = WagerPending
	w.PlacedAt = now
	s.Tasks[i].Wager = &w
	return w, nil
}

// settleWager resolves the active Wager on Tasks[i] as a win or a loss, moving the
// escrowed stake accordingly: a win releases the stake back to available and
// credits an equal amount (net +stake); a loss forfeits the stake from the total
// (net −stake). It stamps ResolvedAt and is a no-op if there is no active Wager.
// Because the stake was escrowed at placement and never touched since, the balance
// moves cannot fail; errors are checked defensively to keep the economy honest.
func (s *State) settleWager(i int, now time.Time, won bool) error {
	w := s.Tasks[i].Wager
	if w == nil || !w.IsActive() {
		return nil
	}
	if won {
		released, err := s.Balance.Release(w.Stake)
		if err != nil {
			return err
		}
		credited, err := released.Credit(w.Stake)
		if err != nil {
			return err
		}
		s.Balance = credited
		w.Outcome = WagerWon
	} else {
		forfeited, err := s.Balance.Forfeit(w.Stake)
		if err != nil {
			return err
		}
		s.Balance = forfeited
		w.Outcome = WagerLost
	}
	w.ResolvedAt = &now
	return nil
}

// ResolveExpiredWagers auto-loses every active date Wager whose deadline has
// passed while its Task is still unfinished (ADR-0005), using the injected clock.
// It is meant to run on app launch (and could run on every view): it settles bets
// that the passage of time has decided even though the user never finished the
// Task. Returns the number of Wagers resolved, so the caller knows whether to
// persist. A time Wager is never auto-resolved — it waits for finish.
func (s *State) ResolveExpiredWagers(now time.Time) int {
	resolved := 0
	for i := range s.Tasks {
		w := s.Tasks[i].Wager
		if w == nil || !w.IsActive() || w.Kind != WagerDate {
			continue
		}
		// An active Wager implies the Task is not Done (finishing settles it), so
		// reaching the deadline unfinished is a loss.
		if w.Deadline != nil && !w.Deadline.After(now) {
			_ = s.settleWager(i, now, false)
			resolved++
		}
	}
	return resolved
}
