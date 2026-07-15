# 0017 - Inspector deadline edits use a prefilled absolute-date template

Status: Accepted (amends ADR-0011)
Date: 2026-07-01

## Context

ADR-0011 made deadline creation relative: the user enters "due in N days" inside
the hard 0-7 day Planning Horizon, and the app anchors that to a concrete
Scheduled Deadline. That is still the right creation modality because it keeps
new work framed as execution-window commitment rather than calendar planning.

The Task Inspector now supports in-place edits for existing Task fields. For a
deadline revision, editing by relative offset is awkward because the user is
correcting an already anchored instant. The Inspector already shows the exact
deadline, so the edit should let the user target a specific nearby calendar day
without reopening the Create flow.

## Decision

Deadline creation remains relative and Horizon-bound as ADR-0011 defines it.

Post-creation deadline edits in the Task Inspector use an absolute prefilled-date
template instead: the UI displays an uneditable year prefix, and the user types
`DD-MM` with an optional `HH:MM`. If time is omitted, the deadline defaults to
23:59 on that date.

The parsed instant is still validated against the same hard 0-7 day Planning
Horizon and must not be in the past. A valid edit is applied through
`SetTaskDueDate`, preserving ADR-0013's one-revision guard.

The Inspector only offers the editor while the Task is To Do, carries no Wager,
and has not already used its one deadline revision. Otherwise the row is
read-only and shows a lock reason.

## Consequences

- Creation and editing intentionally use different input modalities: relative
  for new commitments, exact date template for correcting an existing anchored
  commitment.
- The hard horizon remains the invariant. Absolute editing is not a way to plan
  beyond the execution window.
- The reusable parser lives in `internal/render` so later date-template surfaces
  can share the same validation behavior.
