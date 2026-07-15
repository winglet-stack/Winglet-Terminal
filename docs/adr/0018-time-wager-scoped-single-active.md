# 0018 - Time-wager-scoped single-active rule

Status: Accepted
Date: 2026-07-01
Revises: ADR-0007

## Context

ADR-0007 made the TUI enforce one active Task globally by auto-pausing any
running Task before starting another. That kept elapsed time from being
double-counted, but it also made ordinary no-wager work and Date-wagered work
mutually exclusive even when the user's real constraint was only the integrity of
Time wagers.

Time wagers are different from no-wager and Date-wager Tasks because their wager
outcome is judged against Elapsed Time. Allowing two active Time-wagered Tasks at
once would let one wall-clock minute count toward two wager budgets.

## Decision

- Starting a Task no longer auto-pauses other running Tasks.
- No-wager and Date-wagered Tasks may run concurrently.
- A Task with an active Time wager cannot enter In Progress while another Task
  with an active Time wager is already In Progress. A paused Time-wagered Task
  still occupies that single Time-wager slot until it is finished, abandoned, or
  otherwise settled.
- Pause and Resume for Time-wagered Tasks are exposed on the Task Inspector's
  Wager row, where the remaining Time-wager budget is visible.
- The ticker remains a presentation concern: it repaints live elapsed-time and
  wager-budget displays without writing domain state or saving.

## Consequences

- Elapsed Time remains available for multiple concurrent Tasks, but only one
  active Time wager can consume elapsed-time budget at a time.
- Starting ordinary or Date-wagered work no longer disrupts a running Task.
- A paused Time wager is an explicit commitment, not a free slot; the user must
  resume and finish it or abandon/settle it before starting another Time wager.
- The scoped invariant stays outside the domain mutators. The domain exposes pure
  helpers for identifying an occupied Time-wager slot and calculating remaining
  Time-wager budget; the TUI decides when to block and how to show the notice.
