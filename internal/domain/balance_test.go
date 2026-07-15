package domain

import (
	"encoding/json"
	"errors"
	"testing"
)

// Credit adds earned points to available (and so to the total); escrow is
// untouched.
func TestCreditAddsToAvailable(t *testing.T) {
	b, err := Balance{}.Credit(50)
	if err != nil {
		t.Fatalf("Credit: %v", err)
	}
	if b.Available != 50 || b.Escrowed != 0 || b.Total() != 50 {
		t.Fatalf("after Credit(50) = %+v (total %d), want available 50 / escrowed 0", b, b.Total())
	}
}

// Reserve moves points available → escrow, conserving the total; a won/refunded
// stake comes back with Release available ← escrow.
func TestReserveAndReleaseMovePointsConservingTotal(t *testing.T) {
	start := Balance{Available: 100}

	reserved, err := start.Reserve(40)
	if err != nil {
		t.Fatalf("Reserve: %v", err)
	}
	if reserved.Available != 60 || reserved.Escrowed != 40 {
		t.Fatalf("after Reserve(40) = %+v, want available 60 / escrowed 40", reserved)
	}
	if reserved.Total() != start.Total() {
		t.Fatalf("Reserve changed total: %d → %d", start.Total(), reserved.Total())
	}

	released, err := reserved.Release(40)
	if err != nil {
		t.Fatalf("Release: %v", err)
	}
	if released != start {
		t.Fatalf("Release did not restore the start balance: %+v, want %+v", released, start)
	}
}

// Forfeit removes points from escrow entirely, reducing the total — the loss side
// of a Wager.
func TestForfeitRemovesEscrowFromTotal(t *testing.T) {
	b := Balance{Available: 60, Escrowed: 40}
	after, err := b.Forfeit(40)
	if err != nil {
		t.Fatalf("Forfeit: %v", err)
	}
	if after.Available != 60 || after.Escrowed != 0 {
		t.Fatalf("after Forfeit(40) = %+v, want available 60 / escrowed 0", after)
	}
	if after.Total() != 60 {
		t.Fatalf("Forfeit total = %d, want 60 (40 removed)", after.Total())
	}
}

// You can never escrow points you do not have: over-reserving is rejected and the
// balance is left exactly as it was (no half-applied move, never negative).
func TestReserveRejectsOverAvailable(t *testing.T) {
	b := Balance{Available: 10}
	got, err := b.Reserve(11)
	if !errors.Is(err, ErrInsufficientAvailable) {
		t.Fatalf("Reserve(11) over available err = %v, want ErrInsufficientAvailable", err)
	}
	if got != b {
		t.Fatalf("rejected Reserve mutated balance: %+v, want unchanged %+v", got, b)
	}
}

// Release and Forfeit cannot take more than is escrowed; the balance is unchanged
// on rejection, so neither pool can be driven negative.
func TestReleaseAndForfeitRejectOverEscrow(t *testing.T) {
	b := Balance{Available: 5, Escrowed: 3}

	if got, err := b.Release(4); !errors.Is(err, ErrInsufficientEscrow) {
		t.Fatalf("Release(4) over escrow err = %v, want ErrInsufficientEscrow", err)
	} else if got != b {
		t.Fatalf("rejected Release mutated balance: %+v, want %+v", got, b)
	}

	if got, err := b.Forfeit(4); !errors.Is(err, ErrInsufficientEscrow) {
		t.Fatalf("Forfeit(4) over escrow err = %v, want ErrInsufficientEscrow", err)
	} else if got != b {
		t.Fatalf("rejected Forfeit mutated balance: %+v, want %+v", got, b)
	}
}

// Negative amounts are nonsensical for a points economy and are rejected by every
// operation, leaving the balance untouched.
func TestOperationsRejectNegativeAmounts(t *testing.T) {
	b := Balance{Available: 10, Escrowed: 10}
	ops := map[string]func(int) (Balance, error){
		"Credit":  b.Credit,
		"Reserve": b.Reserve,
		"Release": b.Release,
		"Forfeit": b.Forfeit,
	}
	for name, op := range ops {
		got, err := op(-1)
		if !errors.Is(err, ErrNegativeAmount) {
			t.Fatalf("%s(-1) err = %v, want ErrNegativeAmount", name, err)
		}
		if got != b {
			t.Fatalf("%s(-1) mutated balance: %+v, want %+v", name, got, b)
		}
	}
}

// IsZero distinguishes a fresh (never-written) balance from one carrying points,
// the signal State.UnmarshalJSON uses to decide whether to migrate a legacy tally.
func TestIsZero(t *testing.T) {
	if !(Balance{}).IsZero() {
		t.Fatal("zero-value Balance.IsZero() = false, want true")
	}
	if (Balance{Available: 1}).IsZero() {
		t.Fatal("Balance{Available:1}.IsZero() = true, want false")
	}
	if (Balance{Escrowed: 1}).IsZero() {
		t.Fatal("Balance{Escrowed:1}.IsZero() = true, want false")
	}
}

// A pre-v2 file carried a single "pointsTally"; it must load as available = old
// total, escrowed = 0, while v2 data with an explicit balance is taken verbatim.
func TestStateUnmarshalMigratesLegacyTally(t *testing.T) {
	t.Run("legacy tally migrates to available", func(t *testing.T) {
		var s State
		if err := json.Unmarshal([]byte(`{"version":1,"pointsTally":42}`), &s); err != nil {
			t.Fatalf("Unmarshal legacy: %v", err)
		}
		if s.Balance.Available != 42 || s.Balance.Escrowed != 0 {
			t.Fatalf("migrated balance = %+v, want available 42 / escrowed 0", s.Balance)
		}
	})

	t.Run("v2 balance is taken as-is", func(t *testing.T) {
		var s State
		if err := json.Unmarshal([]byte(`{"version":2,"balance":{"available":70,"escrowed":30}}`), &s); err != nil {
			t.Fatalf("Unmarshal v2: %v", err)
		}
		if s.Balance.Available != 70 || s.Balance.Escrowed != 30 {
			t.Fatalf("decoded balance = %+v, want available 70 / escrowed 30", s.Balance)
		}
	})
}

func TestStateUnmarshalBackfillsPointsEarnedFromDoneTasks(t *testing.T) {
	var s State
	data := []byte(`{
  "version": 3,
  "balance": {"available": 999, "escrowed": 10},
  "tasks": [
    {"id": 1, "title": "done base", "importance": 5, "complexity": 4, "state": 2, "points": 20},
    {"id": 2, "title": "done composite", "importance": 5, "complexity": 5, "state": 2, "points": 25, "onTimeBonus": 12},
    {"id": 3, "title": "open", "importance": 5, "complexity": 4, "state": 0, "points": 20, "onTimeBonus": 40},
    {"id": 4, "title": "abandoned", "importance": 5, "complexity": 4, "state": 3, "points": 20, "onTimeBonus": 50}
  ]
}`)
	if err := json.Unmarshal(data, &s); err != nil {
		t.Fatalf("Unmarshal v3: %v", err)
	}
	if s.Version != SchemaVersion {
		t.Fatalf("version = %d, want %d", s.Version, SchemaVersion)
	}
	if s.PointsEarned != 57 {
		t.Fatalf("PointsEarned = %d, want done task gross 57", s.PointsEarned)
	}
	if s.Balance.Available != 999 || s.Balance.Escrowed != 10 {
		t.Fatalf("Balance = %+v, want original available 999 / escrowed 10", s.Balance)
	}
}

func TestNewStateSeedsDefaultTrendsConfig(t *testing.T) {
	s := NewState()
	if s.Version != SchemaVersion {
		t.Fatalf("Version = %d, want %d", s.Version, SchemaVersion)
	}
	if s.TrendsConfig != DefaultTrendsConfig() {
		t.Fatalf("TrendsConfig = %+v, want default %+v", s.TrendsConfig, DefaultTrendsConfig())
	}
}

func TestStateUnmarshalMigratesTrendsConfigByVersion(t *testing.T) {
	t.Run("v6 missing config defaults", func(t *testing.T) {
		var s State
		if err := json.Unmarshal([]byte(`{"version":6}`), &s); err != nil {
			t.Fatalf("Unmarshal v6: %v", err)
		}
		if s.Version != SchemaVersion {
			t.Fatalf("Version = %d, want %d", s.Version, SchemaVersion)
		}
		if s.TrendsConfig != DefaultTrendsConfig() {
			t.Fatalf("TrendsConfig = %+v, want default %+v", s.TrendsConfig, DefaultTrendsConfig())
		}
	})

	t.Run("v7 explicit false survives", func(t *testing.T) {
		var s State
		data := []byte(`{
  "version": 7,
  "trendsConfig": {
    "momentumNoise": false,
    "prediction": false,
    "weeklyCumulative": false
  }
}`)
		if err := json.Unmarshal(data, &s); err != nil {
			t.Fatalf("Unmarshal v7: %v", err)
		}
		if s.TrendsConfig != (TrendsConfig{}) {
			t.Fatalf("TrendsConfig = %+v, want explicit all-false", s.TrendsConfig)
		}
	})
}

func TestResetAvailable(t *testing.T) {
	t.Run("zeroes available when escrow empty", func(t *testing.T) {
		s := NewState()
		s.PointsEarned = 100
		s.Balance = Balance{Available: 75}
		if err := s.ResetAvailable(); err != nil {
			t.Fatalf("ResetAvailable: %v", err)
		}
		if s.Balance.Available != 0 || s.Balance.Escrowed != 0 {
			t.Fatalf("Balance after reset = %+v, want zero available and escrow", s.Balance)
		}
		if s.PointsEarned != 100 {
			t.Fatalf("PointsEarned = %d, want unchanged 100", s.PointsEarned)
		}
	})

	t.Run("blocked while escrow open", func(t *testing.T) {
		s := NewState()
		s.Balance = Balance{Available: 75, Escrowed: 25}
		if err := s.ResetAvailable(); !errors.Is(err, ErrEscrowOpen) {
			t.Fatalf("ResetAvailable with escrow = %v, want ErrEscrowOpen", err)
		}
		if s.Balance.Available != 75 || s.Balance.Escrowed != 25 {
			t.Fatalf("blocked reset mutated Balance: %+v", s.Balance)
		}
	})
}
