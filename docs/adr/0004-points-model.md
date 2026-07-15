# 0004 — Points reward strategic work and lock at creation

Status: Accepted (revised by ADR-0010)
Date: 2026-06-28

## Context

Every Task is assigned a calculated Point value the user earns on completion.
The formula encodes which behavior the app rewards. Two risks: (1) rewarding
urgency farms firefighting, contradicting the strategic-planning premise; (2)
because effective Urgency drifts over time (ADR-0002), a recomputed reward would
be a moving target that pays users for letting tasks become urgent.

## Decision

- **Formula leans on Importance:** `points = (Importance×2 + Urgency) × Effort`,
  where Effort is a 1–5 estimate set at creation. Importance is double-weighted;
  Urgency contributes less; Effort scales the whole.
- **The value is locked at creation** from creation-time Urgency, Importance,
  and Effort, and never recomputed. The matrix's live (drifting) Urgency is used
  only for prioritization views, never for the reward.

## Alternatives considered

- **Urgency × Importance (equal), no effort.** Simpler, but rewards urgent
  busywork as much as strategic work and ignores difficulty. Rejected.
- **Effort/difficulty-driven points.** Rewards grind regardless of strategic
  value; invites busywork. Rejected.
- **Recompute points at completion using drifted urgency.** Reward unknown until
  done and explicitly pays users for procrastinating until tasks turn urgent.
  Rejected.

## Consequences

- Users see a fixed "this is worth N points" at creation — a stable target for
  Wagers and motivation.
- Effective Urgency (matrix) and creation-time Urgency (points) are two distinct
  uses of urgency; code must not conflate them.
- The exact coefficients (×2 weight, effort scaling) are tunable constants, not
  fixed by this ADR.
