# 0026 — Review Trends board: dual-mode shell and candle semantics

Status: Accepted; chart half **superseded by ADR-0028** (Trends Overhaul)
Date: 2026-07-03
Implementation Date: 2026-07-04 (Issues 086-091)
Superseded in part by: ADR-0028 (Issues 092–107) — candlesticks, pan/zoom,
inspect cursor, count-up reveal, and the numeric fallback table are removed; the
full-body chart is replaced by the four-frame dashboard. The dual-mode Review
shell (`t` toggle), read-only invariant, `Earned*` naming, and Weekly Gain
trailing-seven-day lens are retained.

## Context

The Weekly Review tab (Issues 083–085, ADR-0025) ships a read-only **Lists**
layout: three scroll panes over a trailing-seven-day window with a
window-scoped **Weekly Gain** header figure. Users still lack a view of
**earning rhythm over history** — gross Task payouts and completion volume by
calendar day or ISO week.

The Review Trends Board product grilling (2026-07-03) adds a **Trends** mode
(toggled with `t`) occupying the full Review body below the unchanged header.
Trends is read-only, global, and uses the same gross payout metric as Weekly
Gain and Points Earned (Base + On-Time Bonus only — no Wager net or quota
penalties).

## Decision

### Dual-mode Review shell

- The Review tab has two modes: **Lists** (default) and **Trends**.
- **`t`** toggles Lists ↔ Trends. Review **always opens on Lists**; Trends UI
  state (granularity, pan, zoom, cursor, chart mode) is **not persisted**.
- The header row stays: `Weekly Review` + trailing-seven-day dates +
  **Weekly Gain** (green). Trends adds a mode suffix
  `[Trends · Daily|Weekly · Combined|Candles]`; Lists may show a width-fit tease
  `· t for trends`.
- **Weekly Gain remains the trailing-seven-day lens** — independent of Trends
  pan/zoom position.
- Trends never calls save or mutates domain state (same invariant as Issue 016).
- No schema bump for v1.

### Candle OHLC semantics

All candles describe **gross points earned within the bucket** (delta view, not
lifetime balance). Open is always `0` in v1.

**Daily buckets** (finishes ordered by `FinishedAt` within the day):

| Field | Value |
|-------|--------|
| Open | `0` |
| Close | Total gross points that day |
| High | Maximum running cumulative sum as finishes occur |
| Low | `0` |

**Weekly buckets** (ISO calendar week Mon–Sun, local TZ):

| Field | Value |
|-------|--------|
| Open | `0` |
| Close | Total gross points that week |
| High | Best day's total points within the week |
| Low | Worst day's total; **`0` if any calendar day in the week earned zero** |

**Zero-earn buckets:** doji — Open = Close = 0, muted, no fill.

Domain types use neutral **`Earned*`** naming; **Trends** is UI vocabulary only
(see `CONTEXT.md`).

## Alternatives considered

- **Separate top-level tab for history charts.** Rejected: Trends is an extension
  of the weekly ritual, not a new navigation spine.
- **Persist Trends pan/zoom across sessions.** Rejected: Review opens fresh on
  Lists; avoids stale UI state beside the executable.
- **Net wallet / wager overlay on the chart.** Rejected for v1: would blur the
  gross payout rhythm Weekly Gain already represents.
- **ISO week via `time.ISOWeek()` week numbers.** Rejected for bucket identity:
  explicit Monday-start calendar dates on `quotaDate` are test-stable and align
  with daily quota calendar-day rules.

## Consequences

Historical record for Issues 086–091 (chart half **superseded by ADR-0028**;
rendering stance **superseded by ADR-0027**):

- `internal/domain/earned_series.go` originally owned bucket aggregation;
  `weekly_review.go` stays Lists-only.
- `internal/tui/review_trends.go` originally owned the full-body chart, pan/zoom,
  inspect cursor, and entrance-reveal snapshot fields (all removed in 092–107).
- Render chart primitives originally lived in `internal/render/chart.go` without
  Trends product naming (OHLC helpers removed; grid helpers remain for custom aux).
- Implementation details (dual y-scale, animation easing, file splits) live in
  `Reference/Review-Trends-Board/ImplementationPlan.md`, not this ADR.

**Current shipped surface:** ADR-0028 (four-frame dashboard, `TrendsConfig`,
removed candle/pan-zoom/reveal/fallback) and ADR-0027 (termui headless
Buffer→ANSI seam). Retained from this ADR: dual-mode Review shell via `t`,
read-only invariant, neutral `Earned*` naming, Weekly Gain trailing-seven-day lens.
