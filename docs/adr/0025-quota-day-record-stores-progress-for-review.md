# 0025 — Quota-day record stores progress/target for Weekly Review overshoot

Status: Accepted
Date: 2026-07-03

## Context

The persisted `QuotaDayRecord` (ADR-0022) stored only `Date`, `Met`, and
`Penalty` — everything the quota *economy* needs to settle a past day. The Weekly
Review overhaul introduces a **Daily Quota table** with an **"Exceeded by"**
column (overshoot on met days). Overshoot is `Progress − Target`, and neither
value survived on a past day: `Progress`/`Target` live only on the current day's
in-flight `DailyQuotaDay`. The overshoot unit also depends on the day's quota
**mode** (points vs task-count), which could differ day to day.

## Decision

Extend `QuotaDayRecord` with `Progress`, `Target`, and `Mode`, captured at the
moment a day is evaluated. Weekly Review renders a mode-aware, signed overshoot
(`+N pts` / `+N tasks`, `—` when not met). Schema version bumps; the migration is
additive. Records written before the change cannot be backfilled and render `--`
in the overshoot column; because the review window is a rolling 7 days, the table
fully populates within a week of shipping.

We store the raw `Progress`/`Target`/`Mode` rather than a precomputed difference
so the record stays truthful and reusable if the presentation changes later.

## Alternatives considered

- **Drop "Exceeded by."** Rejected: the overhaul specifies the column; the data
  cost is small and additive.
- **Reinterpret the third column as penalty-only.** Rejected: changes the column's
  meaning from overshoot to penalty; penalty already rides in the "Quota Met" cell.
- **Store a precomputed `ExceededBy` int.** Rejected: lossy — loses the underlying
  progress/target and the mode needed to unit-label it.

## Consequences

- Schema bump + additive migration; pre-migration days degrade to `--`.
- The quota-day evaluation path must snapshot `Progress`, `Target`, and `Mode`
  alongside `Met`/`Penalty`.
