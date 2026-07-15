package domain

import (
	"errors"
	"testing"
	"time"
)

// wagerState builds a State with one Goal, one Task, and a seeded available
// balance so there is something to stake. It returns the State and the Task id.
func wagerState(t *testing.T, clock Clock, available int) (*State, int) {
	t.Helper()
	s, id := newTaskState(t, clock)
	credited, err := s.Balance.Credit(available)
	if err != nil {
		t.Fatalf("seed balance: %v", err)
	}
	s.Balance = credited
	return s, id
}

// Placing a wager reserves the stake from available into escrow, conserving the
// total. The reservation is what makes the stake unspendable while the bet is open.
func TestPlaceWagerReservesStake(t *testing.T) {
	clock := NewFakeClock(now)
	s, id := wagerState(t, clock, 100)

	w, err := s.PlaceTimeWager(id, 30, time.Hour, clock)
	if err != nil {
		t.Fatalf("PlaceTimeWager: %v", err)
	}
	if w.Outcome != WagerPending {
		t.Fatalf("placed wager outcome = %s, want pending", w.Outcome.Label())
	}
	if s.Balance.Available != 70 || s.Balance.Escrowed != 30 {
		t.Fatalf("balance after placement = %+v, want available 70 / escrowed 30", s.Balance)
	}
	if s.Balance.Total() != 100 {
		t.Fatalf("placement changed total to %d, want conserved 100", s.Balance.Total())
	}
}

// Placement is rejected — with no points moved — for a second active wager,
// insufficient available points, an invalid stake, and a closed Task.
func TestPlaceWagerRejections(t *testing.T) {
	t.Run("second active wager", func(t *testing.T) {
		clock := NewFakeClock(now)
		s, id := wagerState(t, clock, 100)
		if _, err := s.PlaceTimeWager(id, 30, time.Hour, clock); err != nil {
			t.Fatalf("first PlaceTimeWager: %v", err)
		}
		before := s.Balance
		if _, err := s.PlaceTimeWager(id, 10, time.Hour, clock); !errors.Is(err, ErrWagerAlreadyActive) {
			t.Fatalf("second wager err = %v, want ErrWagerAlreadyActive", err)
		}
		if s.Balance != before {
			t.Fatalf("rejected placement moved points: %+v, want %+v", s.Balance, before)
		}
	})

	t.Run("insufficient available", func(t *testing.T) {
		clock := NewFakeClock(now)
		s, id := wagerState(t, clock, 20)
		before := s.Balance
		if _, err := s.PlaceTimeWager(id, 21, time.Hour, clock); !errors.Is(err, ErrInsufficientAvailable) {
			t.Fatalf("over-stake err = %v, want ErrInsufficientAvailable", err)
		}
		if s.Balance != before {
			t.Fatalf("rejected placement moved points: %+v, want %+v", s.Balance, before)
		}
		if s.Tasks[0].Wager != nil {
			t.Fatal("rejected placement attached a wager")
		}
	})

	t.Run("invalid stake", func(t *testing.T) {
		clock := NewFakeClock(now)
		s, id := wagerState(t, clock, 100)
		if _, err := s.PlaceTimeWager(id, 0, time.Hour, clock); !errors.Is(err, ErrInvalidStake) {
			t.Fatalf("zero-stake err = %v, want ErrInvalidStake", err)
		}
	})

	t.Run("closed task", func(t *testing.T) {
		clock := NewFakeClock(now)
		s, id := wagerState(t, clock, 100)
		_ = s.StartTask(id, clock)
		_ = s.FinishTask(id, clock)
		if _, err := s.PlaceTimeWager(id, 10, time.Hour, clock); !errors.Is(err, ErrTaskClosed) {
			t.Fatalf("wager on Done task err = %v, want ErrTaskClosed", err)
		}
	})

	t.Run("date deadline in the past", func(t *testing.T) {
		clock := NewFakeClock(now)
		s, id := wagerState(t, clock, 100)
		past := now.Add(-time.Hour)
		if _, err := s.PlaceDateWager(id, 10, past, clock); !errors.Is(err, ErrWagerDeadlinePast) {
			t.Fatalf("past-deadline err = %v, want ErrWagerDeadlinePast", err)
		}
	})
}

// A time wager won: finishing under the wagered duration releases the stake and
// credits an equal amount (net +stake), on top of the Task's frozen points.
func TestTimeWagerWinSettlesNetPlusStake(t *testing.T) {
	clock := NewFakeClock(now)
	s, id := wagerState(t, clock, 100)
	task, _ := s.TaskByID(id)
	points := task.Points

	if _, err := s.PlaceTimeWager(id, 30, time.Hour, clock); err != nil {
		t.Fatalf("PlaceTimeWager: %v", err)
	}
	_ = s.StartTask(id, clock)
	clock.Advance(20 * time.Minute) // under the 1h wager → win
	if err := s.FinishTask(id, clock); err != nil {
		t.Fatalf("FinishTask: %v", err)
	}

	// 100 seed + points (finish) + 30 (net wager win). Escrow back to zero.
	wantTotal := 100 + points + 30
	if s.Balance.Total() != wantTotal {
		t.Fatalf("total after win = %d, want %d", s.Balance.Total(), wantTotal)
	}
	if s.Balance.Escrowed != 0 {
		t.Fatalf("escrow after win = %d, want 0", s.Balance.Escrowed)
	}
	task, _ = s.TaskByID(id)
	if task.Wager.Outcome != WagerWon {
		t.Fatalf("wager outcome = %s, want won", task.Wager.Outcome.Label())
	}
	if task.Wager.ResolvedAt == nil {
		t.Fatal("won wager has no ResolvedAt")
	}
}

// Equal elapsed time still wins; only an overrun loses.
func TestTimeWagerFinishBoundary(t *testing.T) {
	for _, tc := range []struct {
		name     string
		finishAt time.Duration
		want     WagerOutcome
	}{
		{name: "equal wins", finishAt: time.Hour, want: WagerWon},
		{name: "overrun loses", finishAt: time.Hour + time.Nanosecond, want: WagerLost},
	} {
		t.Run(tc.name, func(t *testing.T) {
			clock := NewFakeClock(now)
			s, id := wagerState(t, clock, 100)
			if _, err := s.PlaceTimeWager(id, 30, time.Hour, clock); err != nil {
				t.Fatalf("PlaceTimeWager: %v", err)
			}
			_ = s.StartTask(id, clock)
			clock.Set(now.Add(tc.finishAt))
			if err := s.FinishTask(id, clock); err != nil {
				t.Fatalf("FinishTask: %v", err)
			}
			task, _ := s.TaskByID(id)
			if task.Wager.Outcome != tc.want {
				t.Fatalf("time wager outcome = %s, want %s", task.Wager.Outcome.Label(), tc.want.Label())
			}
		})
	}
}

func TestTimeWagerBudgetRemainingFreezesOnPause(t *testing.T) {
	clock := NewFakeClock(now)
	s, id := wagerState(t, clock, 100)
	if _, err := s.PlaceTimeWager(id, 30, time.Hour, clock); err != nil {
		t.Fatalf("PlaceTimeWager: %v", err)
	}
	_ = s.StartTask(id, clock)
	clock.Advance(20 * time.Minute)
	task, _ := s.TaskByID(id)
	if got, ok := task.Wager.TimeBudgetRemaining(task, clock.Now()); !ok || got != 40*time.Minute {
		t.Fatalf("running budget remaining = %v ok=%v, want 40m true", got, ok)
	}
	_ = s.PauseTask(id, clock)
	clock.Advance(time.Hour)
	task, _ = s.TaskByID(id)
	if got, ok := task.Wager.TimeBudgetRemaining(task, clock.Now()); !ok || got != 40*time.Minute {
		t.Fatalf("paused budget remaining = %v ok=%v, want frozen 40m true", got, ok)
	}
	_ = s.ResumeTask(id, clock)
	clock.Advance(10 * time.Minute)
	task, _ = s.TaskByID(id)
	if got, ok := task.Wager.TimeBudgetRemaining(task, clock.Now()); !ok || got != 30*time.Minute {
		t.Fatalf("resumed budget remaining = %v ok=%v, want 30m true", got, ok)
	}
}

func TestInProgressTimeWagerTaskIncludesPausedAndExcludesDateWagers(t *testing.T) {
	clock := NewFakeClock(now)
	s := NewState()
	g, err := s.AddGoal("Goal", clock)
	if err != nil {
		t.Fatal(err)
	}
	project, ok := s.GeneralProjectForGoal(g.ID)
	if !ok {
		t.Fatal("missing General project")
	}
	deadline := now.Add(24 * time.Hour)
	add := func(title string) int {
		t.Helper()
		task, err := s.AddTask(project.ID, title, TaskDrivers{Importance: 3, Complexity: 3}, deadline, clock)
		if err != nil {
			t.Fatal(err)
		}
		return task.ID
	}
	timeID := add("time")
	dateID := add("date")
	s.Balance = Balance{Available: 100}
	_, _ = s.PlaceTimeWager(timeID, 10, time.Hour, clock)
	_, _ = s.PlaceDateWager(dateID, 10, now.Add(time.Hour), clock)
	_ = s.StartTask(timeID, clock)
	_ = s.PauseTask(timeID, clock)
	_ = s.StartTask(dateID, clock)

	got, ok := s.InProgressTimeWagerTask(0)
	if !ok || got.ID != timeID {
		t.Fatalf("InProgressTimeWagerTask = #%d ok=%v, want paused time wager #%d", got.ID, ok, timeID)
	}
	if _, ok := s.InProgressTimeWagerTask(timeID); ok {
		t.Fatal("excluding the only Time-wagered Task should find no occupied slot")
	}
}

func TestTimeWagerLossForfeitsStake(t *testing.T) {
	clock := NewFakeClock(now)
	s, id := wagerState(t, clock, 100)
	task, _ := s.TaskByID(id)
	points := task.Points

	if _, err := s.PlaceTimeWager(id, 30, 10*time.Minute, clock); err != nil {
		t.Fatalf("PlaceTimeWager: %v", err)
	}
	_ = s.StartTask(id, clock)
	clock.Advance(15 * time.Minute) // over the 10m wager → loss
	if err := s.FinishTask(id, clock); err != nil {
		t.Fatalf("FinishTask: %v", err)
	}

	// 100 seed − 30 (forfeit) + points (finish). Escrow back to zero.
	wantTotal := 100 - 30 + points
	if s.Balance.Total() != wantTotal {
		t.Fatalf("total after loss = %d, want %d", s.Balance.Total(), wantTotal)
	}
	if s.Balance.Escrowed != 0 {
		t.Fatalf("escrow after loss = %d, want 0", s.Balance.Escrowed)
	}
	task, _ = s.TaskByID(id)
	if task.Wager.Outcome != WagerLost {
		t.Fatalf("wager outcome = %s, want lost", task.Wager.Outcome.Label())
	}
}

// A date wager won: finishing before the deadline nets +stake.
func TestDateWagerWinOnEarlyFinish(t *testing.T) {
	clock := NewFakeClock(now)
	s, id := wagerState(t, clock, 100)
	task, _ := s.TaskByID(id)
	points := task.Points
	deadline := now.Add(48 * time.Hour)

	if _, err := s.PlaceDateWager(id, 25, deadline, clock); err != nil {
		t.Fatalf("PlaceDateWager: %v", err)
	}
	_ = s.StartTask(id, clock)
	clock.Advance(2 * time.Hour) // well before the deadline → win
	if err := s.FinishTask(id, clock); err != nil {
		t.Fatalf("FinishTask: %v", err)
	}

	if want := 100 + points + 25; s.Balance.Total() != want {
		t.Fatalf("total after date win = %d, want %d", s.Balance.Total(), want)
	}
	if s.Balance.Escrowed != 0 {
		t.Fatalf("escrow after date win = %d, want 0", s.Balance.Escrowed)
	}
	task, _ = s.TaskByID(id)
	if task.Wager.Outcome != WagerWon {
		t.Fatalf("date wager outcome = %s, want won", task.Wager.Outcome.Label())
	}
}

func TestDateWagerFinishBoundary(t *testing.T) {
	for _, tc := range []struct {
		name     string
		finishAt time.Duration
		want     WagerOutcome
		wantNet  int
	}{
		{name: "before", finishAt: 30 * time.Minute, want: WagerWon, wantNet: 25},
		{name: "exactly equal", finishAt: time.Hour, want: WagerWon, wantNet: 25},
		{name: "after", finishAt: time.Hour + time.Nanosecond, want: WagerLost, wantNet: -25},
	} {
		t.Run(tc.name, func(t *testing.T) {
			clock := NewFakeClock(now)
			s, id := wagerState(t, clock, 100)
			task, _ := s.TaskByID(id)
			points := task.Points
			deadline := now.Add(time.Hour)

			if _, err := s.PlaceDateWager(id, 25, deadline, clock); err != nil {
				t.Fatalf("PlaceDateWager: %v", err)
			}
			_ = s.StartTask(id, clock)
			clock.Set(now.Add(tc.finishAt))
			if err := s.FinishTask(id, clock); err != nil {
				t.Fatalf("FinishTask: %v", err)
			}

			if want := 100 + points + tc.wantNet; s.Balance.Total() != want {
				t.Fatalf("total after date settlement = %d, want %d", s.Balance.Total(), want)
			}
			if s.Balance.Escrowed != 0 {
				t.Fatalf("escrow after date settlement = %d, want 0", s.Balance.Escrowed)
			}
			task, _ = s.TaskByID(id)
			if task.Wager.Outcome != tc.want {
				t.Fatalf("date wager outcome = %s, want %s", task.Wager.Outcome.Label(), tc.want.Label())
			}
		})
	}
}

// A date wager auto-loses the moment its deadline passes while the Task is
// unfinished — resolved by ResolveExpiredWagers on the next launch/view, not by
// any user action. The stake is forfeited.
func TestDateWagerAutoLossWhenDeadlinePasses(t *testing.T) {
	clock := NewFakeClock(now)
	s, id := wagerState(t, clock, 100)
	deadline := now.Add(24 * time.Hour)

	if _, err := s.PlaceDateWager(id, 40, deadline, clock); err != nil {
		t.Fatalf("PlaceDateWager: %v", err)
	}
	_ = s.StartTask(id, clock)

	// Before the deadline nothing auto-resolves.
	clock.Advance(23 * time.Hour)
	if n := s.ResolveExpiredWagers(clock.Now()); n != 0 {
		t.Fatalf("resolved %d wagers before deadline, want 0", n)
	}
	if s.Balance.Escrowed != 40 {
		t.Fatalf("escrow before deadline = %d, want 40 (still held)", s.Balance.Escrowed)
	}

	// At the deadline instant, unfinished -> auto-loss.
	clock.Set(deadline)
	if n := s.ResolveExpiredWagers(clock.Now()); n != 1 {
		t.Fatalf("resolved %d wagers at deadline, want 1", n)
	}
	if s.Balance.Total() != 60 || s.Balance.Escrowed != 0 {
		t.Fatalf("balance after auto-loss = %+v, want total 60 / escrowed 0", s.Balance)
	}
	task, _ := s.TaskByID(id)
	if task.Wager.Outcome != WagerLost {
		t.Fatalf("auto-resolved outcome = %s, want lost", task.Wager.Outcome.Label())
	}

	// Idempotent: a second sweep resolves nothing more.
	if n := s.ResolveExpiredWagers(clock.Now()); n != 0 {
		t.Fatalf("second sweep resolved %d, want 0", n)
	}
}

// Abandoning a Task with an active wager forfeits the stake (a loss), regardless
// of kind, and awards no task points.
func TestAbandonForfeitsActiveWager(t *testing.T) {
	clock := NewFakeClock(now)
	s, id := wagerState(t, clock, 100)

	if _, err := s.PlaceTimeWager(id, 35, time.Hour, clock); err != nil {
		t.Fatalf("PlaceTimeWager: %v", err)
	}
	_ = s.StartTask(id, clock)
	clock.Advance(5 * time.Minute)
	if err := s.AbandonTask(id, clock); err != nil {
		t.Fatalf("AbandonTask: %v", err)
	}

	if s.Balance.Total() != 65 || s.Balance.Escrowed != 0 {
		t.Fatalf("balance after abandon = %+v, want total 65 / escrowed 0", s.Balance)
	}
	task, _ := s.TaskByID(id)
	if task.State != LifecycleAbandoned {
		t.Fatalf("state = %s, want Abandoned", task.State.Label())
	}
	if task.Wager.Outcome != WagerLost {
		t.Fatalf("wager outcome = %s, want lost", task.Wager.Outcome.Label())
	}
}

// Even-money math reconciles exactly across a win and a loss, and balances never
// go negative: a win returns +stake, a loss costs −stake, with the escrow fully
// unwound either way.
func TestWagerPayoutReconciles(t *testing.T) {
	clock := NewFakeClock(now)

	// Loss path on a no-points-needed reconciliation: stake fully accounted.
	s, id := wagerState(t, clock, 50)
	_, _ = s.PlaceTimeWager(id, 50, time.Minute, clock) // stake all available
	if s.Balance.Available != 0 || s.Balance.Escrowed != 50 {
		t.Fatalf("after staking everything = %+v, want available 0 / escrowed 50", s.Balance)
	}
	_ = s.StartTask(id, clock)
	clock.Advance(2 * time.Minute) // over 1m → loss
	_ = s.FinishTask(id, clock)
	task, _ := s.TaskByID(id)
	// Lost the 50 stake; only the task's frozen points remain.
	if want := task.Points; s.Balance.Total() != want {
		t.Fatalf("total after all-in loss = %d, want %d (points only)", s.Balance.Total(), want)
	}
	if s.Balance.Available < 0 || s.Balance.Escrowed < 0 {
		t.Fatalf("balance went negative: %+v", s.Balance)
	}
}

// A date wager finished exactly at the deadline is a win.
func TestDateWagerFinishAtDeadlineWins(t *testing.T) {
	clock := NewFakeClock(now)
	s, id := wagerState(t, clock, 100)
	deadline := now.Add(time.Hour)

	if _, err := s.PlaceDateWager(id, 20, deadline, clock); err != nil {
		t.Fatalf("PlaceDateWager: %v", err)
	}
	_ = s.StartTask(id, clock)
	clock.Set(deadline)
	if err := s.FinishTask(id, clock); err != nil {
		t.Fatalf("FinishTask: %v", err)
	}
	task, _ := s.TaskByID(id)
	if task.Wager.Outcome != WagerWon {
		t.Fatalf("finish-at-deadline outcome = %s, want won", task.Wager.Outcome.Label())
	}
}
