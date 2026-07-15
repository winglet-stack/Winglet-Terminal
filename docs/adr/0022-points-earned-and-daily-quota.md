# 0022 — Points Earned tally and Daily Quota economy

Status: Accepted (implemented through Issue 075 domain slice)
Date: 2026-07-02
Implementation Date: 2026-07-02

## Context

Winglet Terminal ships a global **Points Balance** (Available + Escrowed) used for
Wager escrow and spendable points (ADR-0005). Users lack a lifetime “scoreboard”
number distinct from spendable balance, and there is no daily rhythm layer beyond
the per-Goal **Daily Load** soft warning.

The Feature Points and Quota grilling session (`Reference/FeaturePointsandQuota/`)
resolved a dual-tally economy plus an opt-in global **Daily Quota** with post-quota
multiplier and optional miss penalties.

## Decision

### Dual tally

- **Points Earned** — monotonic lifetime gross from Task payouts (Base Points +
  On-Time Bonus on each Done). Wager stakes/releases/forfeits and quota penalties
  do not reduce Points Earned.
- **Points Balance** — existing Available + Escrowed pools. **Reset Points**
  zeroes Available only and is blocked while Escrowed > 0.

Migration (schema v4): backfill Points Earned as the sum of `Points +
OnTimeBonus` across all Done Tasks (not from current Balance).

### Daily Quota (global, opt-in)

- One quota for the whole app; user picks **Points mode** (progress = gross Task
  payout credited on finish) or **Task-count mode** (progress = Done Tasks today).
- Until configured, quota logic is off. **Disable Quota** returns to off state.
- Target ≥ 1; penalty ≥ 0 (`0` = none).
- Calendar day = local system midnight. Progress hard-resets each day; settings
  persist.
- **Quota met:** subsequent Tasks finished the same day earn **2× Base Points**
  (On-Time Bonus unchanged). Multiplier credits Points Earned and Available.
- **Quota missed:** on first app interaction after day rollover, debit penalty from
  Available (capped at current Available). Lazy evaluation — no background job.
- **Mid-day edits:** keep today’s progress; re-evaluate whether quota is met;
  penalty amount changes apply at the next rollover only.
- **Multi-day absence:** when the app reopens, process each unobserved calendar
  day in order; days without recorded progress count as missed when quota was
  enabled.

### Goals home UI

- Gold **Points Earned** on the tab bar (top-right), every screen. Status bar
  keeps Balance.
- Quota hub occupies the Goals home right pane (logo stays off). Cramped widths
  stack the hub below the Goal table.
- On Goals home root, `h`/`l`/arrow keys move focus between Goal list and quota
  hub; top-level tab cycling uses `Tab`/`Shift+Tab` and `1`/`2`/`3`.

## Alternatives considered

- **Single tally (Balance only).** Rejected: Wagers and penalties make Balance a
  poor lifetime scoreboard; Reset would be ambiguous with escrow.
- **Per-Goal quota.** Rejected: grilled intent is one app-wide daily rhythm;
  Daily Load already covers per-Goal deadline stacking.
- **Retroactive multiplier.** Rejected: “additional Tasks” means post-quota only.
- **h/l tab cycling on Goals home.** Rejected: pane focus matches split layout;
  tabs move to Tab/number keys on this screen.

## Consequences

- Schema v4 adds Points Earned, Daily Quota settings, day state, and a small
  quota-day log for Weekly Review.
- `FinishTask` becomes the integration point for Earned credit, quota progress,
  and post-quota multiplier.
- Weekly Review gains a per-day hit/miss ledger for the trailing seven days.
