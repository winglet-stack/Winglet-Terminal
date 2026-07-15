# 0029 — Trends chart QA corrections (supersedes parts of ADR-0028)

Status: Accepted
Date: 2026-07-05
Feature: Trends Overhaul V2 — visual QA pass (`Reference/TrendsOverhaulV2/ChartOverhaulRequirements.md`)
Related: ADR-0027 (termui headless renderer), ADR-0028 (four-frame dashboard)
Supersedes (in part): ADR-0028 (merged completion bars; retired quota-deviation aux widget; legacy gauge name)

## Context

A visual QA run of the shipped four-frame dashboard (cascade 092–107, ADR-0028)
found four defects (`ChartOverhaulRequirements.md`):

1. The completion-count bars are drawn into the **same plot buffer** as the gold
   line (`drawCountBars` then `plot.Draw` over it), so on active days the blue
   pillars **swamp and obscure** both the Daily and Weekly curves.
2. The diverging quota-deviation aux widget reads as broken / uninformative.
3. The **project-mix Stacked Bar** has **no legend** — coloured segments cannot be
   mapped to projects, and the two bars are not labeled last/this week.
4. The legacy aux option renders horizontal gauges, not a ring chart — it is
   **mislabeled**.

These are presentation defects downstream of ADR-0028; the dashboard's shape
(four frames, two live curves, right-column toggle, honest momentum/prediction,
schema v7) is unchanged.

## Decision

**1 — Separate the line and bar into side-by-side panels.** Within each timeframe
band, the line chart takes the left **60% width** and a **separate** completion-count
bar chart takes the right **40% width**. The two-band vertical identity is kept
(Daily = top band, Weekly = bottom band); the split is **horizontal, within** each
band. One bordered frame per band, with a single faint (`│`, grey 238) vertical
divider between line and bar. This reverses ADR-0028's merged line/count-bar
panel.

Considered and rejected: a **vertical** stack (line above bar sharing one x-axis)
and a **centered-mirror** (line up / bars down around a shared axis). Both are
tighter on rows, but they collapse the Daily-top / Weekly-bottom identity into a
four-band column; the horizontal split preserves it.

**2 — Coarsen the daily bar; keep the line fine.** The narrow bar panel cannot
show 48 separated bars, so the **daily bar folds to 6 buckets (4-hourly)**; the
weekly bar stays at **7 day-bars**. The **line** keeps its fine resolution (48
intraday / 14 weekly stamps). The fold is render-side; no domain/schema change.

**3 — Add axis reference to both panels.** The **line** gains a hand-rolled
reference grid: a dynamic-peak y-scale with adaptive 3–5 faint dotted point-level
rules and vertical timestamp gridlines, all drawn **behind** the curve, momentum,
and prediction (which always win the cell). Built on the `render` grid, **not**
termui `ShowAxes`, for control over faint colour, label format, and draw order.
The **bar** panel labels each non-zero bar with its **exact integer count** (the
number is the scale — no y-axis margin) plus compact x-ticks (`00 04 08 12 16 20`
/ `M T W T F S S`); each timeframe normalizes to its own max.

**4 — Remove the diverging quota-deviation widget entirely.** Its render helper,
domain read and types, fallback constant, and tests are deleted. Quota-deviation
information still lives in the Weekly Review **Lists → Daily Quota** pane, so
nothing is lost from the app. The aux menu drops from four widgets to three, and
the default selection becomes the **Stacked Bar**.

**5 — Rename the legacy gauge label to "Progress Bars."** A pure label change on the aux menu
string and the docs; the gauge widget is unchanged. "Progress Bars" reads true to
the underlying `Progress = Done ÷ (Done+Open)` metric and avoids overloading the
lifecycle **Status** vocabulary (Status chip) already in the glossary.

**6 — Give the Stacked Bar a legend.** A right-side vertical legend maps each
Category-hued swatch to its project name (top-5 + grey "Other"), in stack order,
with `Last` / `This` labels under the two bars. Adaptive fallback: legend below
the bars when too narrow, swatches-only when too short — never unlabeled segments.

## Consequences

- **No schema change** — stays **v7**; `TrendsConfig` (Momentum / Prediction /
  Weekly shape) is untouched; the removed quota-deviation widget was derived,
  never persisted.
- ADR-0028's merged line/count-bar layout, quota-deviation aux widget, and legacy
  gauge name are **superseded** here; its dashboard shape, honesty invariants,
  and data reframe stand.
- ADR-0027's headless-termui seam is unchanged, but its note about a hand-rolled
  diverging quota-deviation renderer is now moot — that widget is deleted.
- The gold line reads against a legible grid instead of a wall of pillars; the bar
  becomes an independently-scaled, labeled panel.

## Alternatives considered

- **Vertical stack (line above bar, one shared x-axis)** / **centered mirror (line
  up, bars down).** Rejected: both flatten the Daily-top / Weekly-bottom identity.
- **Fix the quota-deviation widget in place.** Rejected: the signal duplicates the Lists Daily
  Quota pane and QA revoked the widget.
- **Keep the old gauge label.** Rejected: it implied a ring chart and misleads.
- **A left y-axis on the bar panel (chart-consistent with the line).** Rejected:
  the counts are small integers; per-bar numbers are clearer and cheaper on width.
