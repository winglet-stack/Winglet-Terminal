# 0007 — Single active Task: UI-enforced focus and live timer

Status: Accepted (revised by ADR-0018)
Date: 2026-06-29

Revision note: ADR-0018 narrows this global UI rule. The current application no
longer auto-pauses every other running Task; single-active enforcement applies
only to In Progress Tasks with active Time wagers.

## Context

The lifecycle domain (Issue 006) lets any `ToDo` Task be started independently:
`State.StartTask` only checks that *that* Task is `ToDo` — it does **not** check
whether another Task is already running. Each Task carries its own
`RunningSince`, and `CapOpenIntervals` closes *all* open intervals on exit. So the
model permits several Tasks to be `InProgress` with open work intervals at once.

The persistent TUI (ADR-0006) introduces a live stopwatch and an always-visible
status bar. That forces a decision the CLI never had to make: when the user starts
a second Task while one is already running, what happens?

## Decision

- **At most one running Task at a time, enforced in the UI.** Starting a Task
  while another is running first calls `PauseTask` on the running one, then
  `StartTask` on the new one — two existing domain calls, no new rule. There is
  never more than one open work interval.
- **The status bar shows the one active Task and one live timer**, or `idle` when
  nothing runs. This is the single source of "what am I doing right now", matching
  the product's "what do I do *now*" ethos.
- **The timer ticks once per second only while a Task is active** (`tea.Tick`),
  recomputing elapsed from `RunningSince` and repainting just the timer cell. The
  tick performs **no domain writes** and triggers **no save** — the interval is
  closed (and persisted) only on pause/finish/quit, exactly as today. When idle,
  the ticker stops so nothing repaints for nothing.

## Alternatives considered

- **Allow multiple concurrent timers (the domain's raw behavior).** Lets wall-
  clock double-count: 30 real minutes across 3 running Tasks credits 90
  task-minutes, corrupting the Elapsed-Time-vs-Effort signal and any Time Wager.
  Rejected.
- **Enforce single-active in the domain.** Would make the invariant unconditional,
  but bakes a UI policy into the pure core and complicates the already-shipped
  lifecycle tests for no portability gain. Kept as a UI policy instead.

## Consequences

- Elapsed Time stays honest: you cannot accidentally leave several timers running.
- "Pause everything / I stepped away" is simply pausing the single active Task.
- The status-bar timer is unambiguous and cheap (one repainted cell per second,
  no persistence churn).
- If single-active is ever relaxed, the change is localized to the TUI's
  start handler; the domain already supports the looser behavior.
