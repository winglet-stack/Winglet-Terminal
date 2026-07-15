# 0028 — Trends dashboard overhaul (supersedes the chart half of ADR-0026)

Status: Accepted
Date: 2026-07-05
Feature: Trends Overhaul (PRD `Reference/Trends-Overhaul/Trends-Overhaul-PRD.md`)
Related: ADR-0027 (termui headless Buffer→ANSI rendering seam)
Supersedes (in part): ADR-0026 (candles, pan/zoom/inspect, multi-window series,
count-up reveal, numeric fallback)
Superseded in part by: ADR-0029 (line/bar separation, retired quota-deviation
aux widget, Progress Bars label, Stacked Bar legend)

## Context

ADR-0026 shipped Trends as a single full-body chart of daily/weekly **buckets**
you pan/zoom across, with candlesticks, an inspect cursor, an entrance count-up,
and a cramped numeric fallback. Subsequent design work (`RevisedChartRequirements.md`
+ TUI mockup, grilled 2026-07-05) concluded that format was wrong. The valuable
view is **two live curves** — today's intraday shape and this week's trajectory —
plus a compact panel of secondary metrics.

## Decision

Replace the Trends body with a **four-frame dashboard**, still a mode of Review
toggled with `t`; **Lists mode unchanged**.

### Layout (TUI reference authoritative)

Daily line chart **top-left**, Weekly line chart **bottom-left** (the prose's
"weekly bottom-right" was an error), **Toggle Menu top-right**, **Alternating
Display bottom-right**. Left column always shows both charts; `↑`/`↓` move a
Toggle-Menu highlight and the selected aux widget renders live below.
Responsiveness R1: proportional flex; below a hard minimum drop the right column,
keep the two charts.

### Data reframe

- **Daily** = today's 24h intraday, **48 half-hour slots** (+ live update on
  completion), **cumulative** points, midnight reset; ADR-0029 separates the
  task-count bars into their own labeled side panel.
- **Weekly** = this ISO week, **14 stamps** (midday + EOD × 7), **cumulative
  week-to-date** (default). A persisted setting flips it to **per-day reset**.

### Honesty-critical decisions

- **Momentum noise** (default ON): a "market" texture that is **cosmetic-only**
  (applied to interpolated segments between real anchors; anchors stay exact and
  the line returns to them), **deterministic** (slot-seeded, no per-frame
  re-randomization), and **capped-proportional** to recent earning volatility. It
  never alters any numeric value — preserving the honest-scoring invariant
  (ADR-0001).
- **Prediction overlay** (independent toggle): a forecast extension from now → the
  active timeframe's close, deterministic trailing-rate, rendered dashed/faint in a
  **non-gold** hue and **labeled "prediction"** so it never reads as earned points.

### Aux widgets

- **Stacked Bar** — 2 bars (last/this week), stacked by project, top-5 + "Other",
  Category identity hue, with ADR-0029's project legend and Last/This labels.
- **Progress Bars** — four labeled **gauges** (not rings), top-4 goals by non-abandoned
  Task count, each = `Progress = Done ÷ (Done+Open)`, goal identity hue.
- **Rolling Log** — earning-event feed (completions + quota-met + penalty),
  ~20-event seed + live append.

### Settings & persistence

- A Trends-local `s` sub-panel toggles **Momentum noise / Prediction / Weekly
  shape**. These are **preferences → persisted** in `TrendsConfig` on `State`
  ⇒ **schema v7**. The ephemeral toggle-menu highlight is not persisted.

### Removed

Candlesticks (`EarnedCandle`, OHLC domain + render + `c`), pan (`←/→`), zoom
(`[`/`]` + window tables), inspect cursor (`h`/`l`), the multi-window bucket
series, the Issue-090 count-up reveal (50ms tick + snapshot), and the numeric
fallback table. The neutral `EarnedSeries` daily/weekly aggregation is **kept and
extended** with new read-only reads (intraday, week-stamps, per-project weekly
counts, top-4 goal progress, event feed).

### Kept invariants

Read-only (no save/mutate); dual-mode Review shell via `t`; slim Review header
with Weekly Gain as the trailing-7-day lens; live update on the existing ~1s tick.

## Alternatives considered

- **Keep candlesticks / pan-zoom alongside the dashboard.** Rejected: the user
  explicitly revoked them; they contradict the two-live-curves reframe.
- **Weekly line at intraday resolution (168 samples).** Rejected: unreadable in a
  terminal frame; 14 stamps chosen.
- **True hollow ring charts ×4.** Rejected: illegible at square-frame size; four
  gauges chosen.
- **Momentum noise on the real data / per-frame random.** Rejected: violates the
  honest-scoring ethos and determinism; cosmetic-only + deterministic instead.
- **Global Settings screen now.** Deferred: no such surface exists; Trends-local
  `s` sub-panel keeps scope contained. Work Time Frames (which would want a
  settings home) is split into its own workstream.

## Consequences

- Schema bumps to **v7** (`TrendsConfig`); additive v6→v7 backfill (defaults:
  noise ON, prediction OFF, weekly cumulative).
- ADR-0026 remains the record for the *shipped* board's history; its candle /
  pan-zoom / reveal / fallback decisions are **superseded** here.
- Work Time Frames is **out of scope**; charts consume it optionally when it later
  exists (noise idle space, prediction runway), with a graceful no-op when unset.
- Mechanical specifics (noise formula, prediction window, R1 cell math, termui
  rendering limits, quota-met timestamp) are deferred to the implementation
  grilling and `Reference/Trends-Overhaul/ImplementationPlan.md`, not this ADR.
