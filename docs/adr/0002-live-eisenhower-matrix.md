# 0002 — Live Eisenhower matrix via computed deadline proximity

Status: Superseded by ADR-0009
Date: 2026-06-28

## Context

The Eisenhower matrix plots Tasks by Urgency × Importance. If every driver were
frozen at creation, the matrix would be a snapshot that goes stale: a task due
in three weeks and a task due tomorrow could sit in the same quadrant forever
until manually re-scored. Real strategic practice treats urgency as
time-dependent.

## Decision

Urgency is **hybrid**:

- **Cost of delay** is a static Likert driver (answered once).
- **Deadline proximity** is **computed from the Task's Due Date and recalculated
  on every view/render**, not stored as a fixed score. Absent a Due Date it
  defaults to its floor (1).

Importance stays fully static. Consequently the Eisenhower matrix is **live**:
tasks migrate across quadrants as their Due Dates approach, with no user action.

## Alternatives considered

- **Fully static scores.** Simplest and most predictable, but the matrix goes
  stale and demands manual re-scoring. Rejected — undercuts the "strategic,
  time-aware" value proposition.
- **Fully dynamic (also escalate cost-of-delay over time).** More "alive" but
  harder to reason about and predict; two drifting drivers obscure why a task
  moved. Rejected for now.

## Consequences

- A Task's *stored* Urgency is partial; its *effective* Urgency is derived at
  read time from stored cost-of-delay + computed deadline proximity. Code must
  treat effective Urgency as a function of (task, current date), not a field.
- The matrix and any sorted-by-urgency views are pure functions of stored data +
  the current date; they need recomputation on each render.
- Determinism is preserved: given a task and a date, the score is fixed and
  testable (inject the clock in tests).
- The exact due-date → proximity mapping (date windows → 1–5) is a separate,
  reversible detail, not fixed by this ADR.
