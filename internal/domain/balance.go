package domain

import (
	"errors"
	"fmt"
)

// Balance operation errors. Each is a sentinel so callers (and tests) can match
// the exact reason an operation was rejected with errors.Is.
var (
	// ErrNegativeAmount is returned when a Balance operation is given a negative
	// amount. Points only ever move in non-negative quantities.
	ErrNegativeAmount = errors.New("amount must not be negative")
	// ErrInsufficientAvailable is returned by Reserve when the available pool
	// cannot cover the requested amount: you can never escrow points you do not
	// have (ADR-0005). This is the over-reserve rejection.
	ErrInsufficientAvailable = errors.New("not enough available points")
	// ErrInsufficientEscrow is returned by Release or Forfeit when the escrow pool
	// is smaller than the requested amount.
	ErrInsufficientEscrow = errors.New("not enough escrowed points")
	// ErrEscrowOpen is returned by ResetAvailable when open Wagers still have
	// escrowed points. Resetting spendable points is only allowed when escrow is
	// empty, so active stakes cannot be erased.
	ErrEscrowOpen = errors.New("cannot reset available points while escrow is open")
)

// Balance is the user's Points split into two pools (ADR-0005): the **available**
// pool, which can be spent or staked, and the **escrowed** pool, reserved against
// an open Wager and so unspendable until it resolves. Total points = available +
// escrowed.
//
// It is a small value type with pure operations: each returns a new Balance and
// never mutates the receiver, so a rejected operation leaves the caller's Balance
// untouched. The invariant — neither pool ever goes negative — is enforced by
// rejecting any operation that would breach it.
type Balance struct {
	Available int `json:"available"`
	Escrowed  int `json:"escrowed"`
}

// Total is the user's whole Points holding across both pools.
func (b Balance) Total() int { return b.Available + b.Escrowed }

// IsZero reports whether both pools are empty (the fresh-state default). Used to
// detect a never-written Balance during legacy migration (State.UnmarshalJSON).
func (b Balance) IsZero() bool { return b == Balance{} }

// Credit adds freshly earned points to the available pool — what finishing a Task
// does with its frozen reward (ADR-0004), and what returns the equal payout on a
// won Wager. n must be non-negative (ErrNegativeAmount).
func (b Balance) Credit(n int) (Balance, error) {
	if n < 0 {
		return b, fmt.Errorf("%w: %d", ErrNegativeAmount, n)
	}
	b.Available += n
	return b, nil
}

// Reserve moves n points from available into escrow — what placing a Wager does
// with its stake (ADR-0005). It is rejected if n is negative (ErrNegativeAmount)
// or exceeds the available pool (ErrInsufficientAvailable); on rejection the
// Balance is returned unchanged so nothing is half-applied.
func (b Balance) Reserve(n int) (Balance, error) {
	if n < 0 {
		return b, fmt.Errorf("%w: %d", ErrNegativeAmount, n)
	}
	if n > b.Available {
		return b, fmt.Errorf("%w: need %d, have %d available", ErrInsufficientAvailable, n, b.Available)
	}
	b.Available -= n
	b.Escrowed += n
	return b, nil
}

// Release moves n points from escrow back to available — what returns a stake when
// a Wager is won, and what refunds a reservation. It is rejected if n is negative
// (ErrNegativeAmount) or exceeds the escrow pool (ErrInsufficientEscrow); on
// rejection the Balance is returned unchanged.
func (b Balance) Release(n int) (Balance, error) {
	if n < 0 {
		return b, fmt.Errorf("%w: %d", ErrNegativeAmount, n)
	}
	if n > b.Escrowed {
		return b, fmt.Errorf("%w: need %d, have %d escrowed", ErrInsufficientEscrow, n, b.Escrowed)
	}
	b.Escrowed -= n
	b.Available += n
	return b, nil
}

// Forfeit removes n points from escrow entirely — what losing a Wager does to the
// stake, dropping it from the total (ADR-0005). It is rejected if n is negative
// (ErrNegativeAmount) or exceeds the escrow pool (ErrInsufficientEscrow); on
// rejection the Balance is returned unchanged.
func (b Balance) Forfeit(n int) (Balance, error) {
	if n < 0 {
		return b, fmt.Errorf("%w: %d", ErrNegativeAmount, n)
	}
	if n > b.Escrowed {
		return b, fmt.Errorf("%w: need %d, have %d escrowed", ErrInsufficientEscrow, n, b.Escrowed)
	}
	b.Escrowed -= n
	return b, nil
}

// ResetAvailable zeroes the spendable Balance pool. It is blocked while any
// points are escrowed against open Wagers; PointsEarned is a lifetime gross tally
// and is intentionally unaffected.
func (s *State) ResetAvailable() error {
	if s.Balance.Escrowed > 0 {
		return fmt.Errorf("%w: %d escrowed", ErrEscrowOpen, s.Balance.Escrowed)
	}
	s.Balance.Available = 0
	return nil
}
