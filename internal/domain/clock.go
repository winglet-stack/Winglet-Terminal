package domain

import "time"

// Clock is the single source of "now" for the domain. No domain code calls
// time.Now() directly; it receives a Clock instead (ADR-0003). This keeps the
// computed-urgency model (ADR-0002) and wager expiry deterministic and testable.
type Clock interface {
	Now() time.Time
}

// RealClock is the production Clock backed by the system time.
type RealClock struct{}

// Now returns the current system time.
func (RealClock) Now() time.Time { return time.Now() }

// FakeClock is a controllable Clock for tests. It holds a fixed time that the
// test can advance or reset, so time-dependent logic runs deterministically.
type FakeClock struct {
	now time.Time
}

// NewFakeClock returns a FakeClock pinned to t.
func NewFakeClock(t time.Time) *FakeClock {
	return &FakeClock{now: t}
}

// Now returns the FakeClock's current fixed time.
func (c *FakeClock) Now() time.Time { return c.now }

// Advance moves the FakeClock forward by d.
func (c *FakeClock) Advance(d time.Duration) { c.now = c.now.Add(d) }

// Set repositions the FakeClock to an absolute time t.
func (c *FakeClock) Set(t time.Time) { c.now = t }
