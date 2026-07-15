# 0009 — Urgency is fully computed from deadline and complexity

Status: Accepted (supersedes ADR-0002)
Date: 2026-06-29

## Context

ADR-0002 made Urgency a hybrid: a static `cost-of-delay` Likert driver answered
at creation, averaged with a computed `deadline-proximity`. The Functionality
Overhaul has two goals that conflict with that design: (1) make task creation
much shorter — "value assignment is too long" — and (2) let task *size* drive how
soon a task should feel pressing ("more complex tasks need more time, so they get
urgent earlier"). Cost-of-delay was a subjective question that neither goal wants
to keep.

Every Task now has a **mandatory** Scheduled Deadline within the 0–7 day horizon
(ADR-0011), so time-left is always available — there is no dateless Task for
which a manual urgency driver would be needed as a fallback.

## Decision

Urgency is **fully computed** from `(Scheduled Deadline, Complexity, now)` and is
never a user input. Cost of delay is removed from the Questionnaire.

- **Complexity sets the trigger** — the days-of-runway at which the Task crosses
  into "high" urgency. More complex ⇒ earlier trigger. Initial table (tunable):
  complexity 1–2 → 1 day, 3–4 → 2 days, 5 → 3 days.
- **Graded ramp** — Urgency stays on the 1–5 axis (so the Eisenhower quadrants
  and the 1–100 Matrix Coordinate are unchanged). It reaches the "high"
  threshold (3.0) exactly at the trigger day, climbs to 5 at or past the
  Deadline, and floors toward 1 near the far (7-day) end. The exact ramp shape
  (piecewise-linear pivoting on the trigger day) is a tunable detail.

Urgency therefore drifts upward as the Deadline nears, with no user action, just
as under ADR-0002 — but the static driver is gone and Complexity now shifts
*where* the curve crosses "high".

## Alternatives considered

- **Keep the hybrid (cost-of-delay + proximity).** Preserves a subjective urgency
  lever, but keeps a question the overhaul wants to cut and ignores task size.
  Rejected.
- **Additive complexity bump** (urgency = proximity + flat complexity offset).
  Simpler, but it inflates *every* far-off complex task rather than making it
  trigger *earlier*; it doesn't model "needs more runway". Rejected.
- **Binary urgent/not-urgent at the trigger.** Matches the mental model but loses
  within-quadrant ordering and 1–100 coordinate gradation. Rejected in favour of
  the graded ramp.

## Consequences

- A Task's *effective* Urgency is a pure function of stored Deadline + Complexity
  + current time; code recomputes it on every render (as ADR-0002 already
  required) and must never read it as a stored field.
- The Questionnaire drops from four driver questions to two (Importance,
  Complexity) — the core ease-of-use win.
- Complexity now does double duty (urgency trigger *and* Points scaler); the two
  uses must not be conflated.
- The trigger table and ramp constants are tunable, not fixed by this ADR.
