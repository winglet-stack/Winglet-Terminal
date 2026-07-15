# 0005 — Wager mechanics: even-money, escrowed, auto-loss

Status: Accepted
Date: 2026-06-28

## Context

The user can stake Points on a Task's outcome — finishing under a wagered time,
or before a date — and gains or loses Points accordingly. Left unspecified, this
mechanic has several failure modes: double-spending the same points across bets,
stakes frozen forever on tasks never finished, and ambiguous outcomes when a
deadline passes or a task is abandoned.

## Decision

- **Payout: even money (1:1).** Win → net +stake; lose → net −stake.
- **Escrow:** the stake is reserved from the available balance the instant the
  Wager is placed, so it cannot be staked or spent elsewhere.
- **Time wager** resolves when the Task is finished: win if actual elapsed time
  is under the wagered duration, else loss.
- **Date wager** wins if the Task is finished before the date; **auto-loses** the
  moment the date passes while the Task is unfinished.
- **Abandoning or deleting** a Task with an open Wager forfeits the stake (loss).
- **One active Wager per Task.**

## Alternatives considered

- **Resolve only on finish (no auto-loss, no reservation).** Simpler, but stakes
  can sit frozen indefinitely and there is no real downside pressure. Rejected.
- **No reservation (deduct only on loss).** Lets the user over-commit points
  they don't have across multiple bets. Rejected — breaks the points economy.
- **Risk-scaled payouts.** Deferred (see ADR-0004 family); even money first.

## Consequences

- The points balance splits into *available* vs *escrowed*; the app must track
  both and prevent staking escrowed points.
- Date wagers require a time-based check (on launch / on view) to settle expired
  bets — pairs naturally with the injected clock (ADR-0003).
- "Finish" and "abandon" must be well-defined Task lifecycle transitions, since
  wager resolution hangs off them.
- A Time wager depends on a precise definition of "actual elapsed time" — see
  the Task lifecycle decisions.
