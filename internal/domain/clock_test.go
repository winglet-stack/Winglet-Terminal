package domain

import (
	"testing"
	"time"
)

func TestFakeClockReportsSetTime(t *testing.T) {
	start := time.Date(2026, time.June, 28, 9, 0, 0, 0, time.UTC)
	clk := NewFakeClock(start)

	if got := clk.Now(); !got.Equal(start) {
		t.Fatalf("Now() = %v, want %v", got, start)
	}
}

func TestFakeClockAdvanceAndSet(t *testing.T) {
	start := time.Date(2026, time.June, 28, 9, 0, 0, 0, time.UTC)
	clk := NewFakeClock(start)

	clk.Advance(90 * time.Minute)
	want := start.Add(90 * time.Minute)
	if got := clk.Now(); !got.Equal(want) {
		t.Fatalf("after Advance: Now() = %v, want %v", got, want)
	}

	reset := time.Date(2030, time.January, 1, 0, 0, 0, 0, time.UTC)
	clk.Set(reset)
	if got := clk.Now(); !got.Equal(reset) {
		t.Fatalf("after Set: Now() = %v, want %v", got, reset)
	}
}

// FakeClock must satisfy the Clock interface so domain code can depend on the
// interface and receive the fake in tests.
func TestFakeClockSatisfiesClock(t *testing.T) {
	var _ Clock = NewFakeClock(time.Now())
	var _ Clock = RealClock{}
}
