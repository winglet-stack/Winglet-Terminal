# 0023 - In-Review as a board-only state, not a lifecycle state

Status: Accepted
Date: 2026-07-03

## Context

The Task Board (kanban) introduces an "In-Review" column: a quality-check
"freeze" between In-Progress and Done where the user assesses whether a Task is
actually finished. The obvious implementation is a fifth `Lifecycle` value
(`To Do → In Progress → Review → Done`). But the feature is explicitly scoped so
that In-Review is *only* meaningful on the board — it must be invisible in
Overview, Matrix, Analytics, Weekly Review, and the CLI, where the Task should
still read as In Progress. A new enum value would leak a fifth Status chip into
every surface, bump the schema semantics for all lifecycle code, and force a
"Review" concept onto surfaces that have no use for it. It would also collide in
the codebase with the existing top-level **Weekly Review** tab.

## Decision

- In-Review is **not** a `Lifecycle` value. A Task in In-Review keeps
  `State == LifecycleInProgress`. In-Review is a **persisted boolean marker**
  (`InReview`) layered on top of the In Progress state, so it survives across
  sessions but is invisible to every surface except the board.
- **Entering In-Review** (board move In-Progress → In-Review) sets `InReview` and
  **pauses** the Task (closes any open work interval), so `InReview ⇒ not
  running` is an invariant.
- **Accept** (board move In-Review → Done) is an ordinary `FinishTask`: it awards
  Points, the On-Time Bonus, quota credit, and settles any Wager, then clears
  `InReview`.
- **Reject** (board move In-Review → To-Do) is the **only backward transition in
  the app**. It returns the Task to a clean To-Do, **forfeits any active Wager as
  a loss**, **wipes accumulated Elapsed Time / work intervals**, and clears
  `InReview`. This mirrors Abandon's wager treatment so backtracking cannot be
  used to dodge a losing wager.
- **Soft un-park:** resuming a parked In-Review Task from the Inspector's Wager
  row returns it to plain In-Progress, **keeping** its Wager and Elapsed Time,
  and clears `InReview`. So there are two asymmetric backward paths: hard reject
  (loses wager + time) and soft resume (loses nothing).
- The In-Review **gate is board-local**: the board routes In-Progress → In-Review
  → Done, but the Overview Inspector keeps its direct In-Progress → Done finish.
  A Task finished from the Inspector reaches the board's Done column having never
  passed through In-Review.
- Any transition **out of In Progress** (Finish, Abandon, reject-to-To-Do) clears
  `InReview`, so a stale marker never rides along on a Done or Abandoned Task.

## Consequences

- Schema gains one nullable/default-false `InReview` field; existing Tasks decode
  as not-in-review. No lifecycle test needs to learn a fifth state.
- The board derives its columns from `(State, InReview)`: To-Do =
  `LifecycleToDo`; In-Progress = `InProgress && !InReview`; In-Review =
  `InProgress && InReview`; Done = `LifecycleDone`. Abandoned Tasks appear in no
  column.
- "In-Review" and "Weekly Review" share the word *Review* by surface only; code
  identifiers stay distinct (`InReview` marker vs the weekly-review package).
- Because In-Review is a marker, not a state, the "no direct finish" rule on the
  board is a **presentation constraint**, not a domain guarantee — domain code
  still allows In-Progress → Done directly (used by the Inspector).
