# 0020 — Goals home horizontal layout with square logo viewport

Status: Accepted
Date: 2026-07-01

## Context

Issue 059 replaced the Goals tab Saturn cover art with new ASCII logo artwork while
preserving **vertical** brand chrome: the logo sat **above** a **centered** Goal
table and folded vertically when the terminal was short or many Goals needed rows.

The Goal Tab Layout grilling session (`Reference/Goal Tab Layout/`) asks to
**maximize home-screen art display** and **reuse horizontal space** freed by a
**left-bound** Goal listing that aligns with the per-goal Overview project table.
The vertical stack competes for rows with the table and caps the logo at twelve
lines even on tall terminals.

## Decision

- **Goals tab root uses a horizontal split.** Left pane: `"Goals"` heading, Goal
  table, and new-Goal capture when active. Right pane: ASCII logo brand chrome.
  First-run onboarding uses the same split (welcome + input left; logo right when
  space allows).
- **Left pane width is the Goal table's natural rendered width** (header + widest
  row). A **2-column gutter** separates panes. The right pane receives all
  remaining inner body width.
- **Goals home content is left-bound**, not center-padded. Drop `centerBlock`
  on the Goal list. Table rows use the same 2-space leading indent as the Overview
  project table.
- **Logo renders in a square viewport**, not a full-width rectangle:
  `side = min(rightPaneWidth, innerBodyHeight, artLineCount, artMaxLineWidth)`.
  Center-crop the art into the square; top-align with the left pane heading;
  horizontally center the square in the right pane. Keep static,
  non-interactive chrome. Each emblem cell carries its own truecolor foreground
  (sampled from the reference pixel art); the pane is not uniformly muted.
- **Drop the twelve-row vertical cap** and **decouple logo visibility from Goal
  row count**. Tall Goal lists no longer fold the logo away vertically.
- **List-primary fallback:** when `side < 12`, hide the logo and give the Goal
  list full body width. No revert to the old vertical stack at minimum terminal
  size.
- **No Goal-list scrolling** in this cascade — overflow clips as today.

Terminal targets inherit the Main Tab Overhaul: design **80×38**, minimum
**80×24**, comfort **90×40**.

## Alternatives considered

- **Keep vertical stack, widen logo horizontally.** Rejected: still competes for
  vertical rows with the table and does not left-bind the listing.
- **Fixed left-pane width cap.** Rejected: the grilled intent is to give the logo
  all space the natural-width table allows.
- **Rectangular right pane (full height × full pane width).** Rejected: grilled
  intent requires a **square** art viewport.
- **Vertical stack fallback at 80×24.** Rejected: two layout modes increase
  maintenance; list-primary hide is sufficient.
- **Goal-list scrolling when many Goals.** Deferred: out of scope for this
  layout slice.

## Consequences

- Supersedes Issue 059's *placement* of brand chrome (above centered table) while
  keeping the same embedded ASCII artwork.
- `internal/tui/nav.go` owns the split layout and square logo renderer; Goals
  home tests rewrite vertical-fold assertions.
- Drilled-in workspace tabs (Overview / Create / Analytics), Matrix, and Review
  are unchanged.
- Goal table columns, selection, drill-in, and creation behaviour are unchanged.
