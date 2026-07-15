# 0008 — Goal-centric navigation: drill-in spine, deferred column board

Status: Accepted
Date: 2026-06-29

## Context

An early design sketch proposes two layouts that cannot both be the primary
view: *"Goals are within their own list. Selecting it opens another screen"*
(one Goal at a time, drill-in) and *"Goal would resemble the root of a work tree
each, each getting a separate color and column space"* (all Goals at once, a
side-by-side colored board). The TUI shell (ADR-0006) needs one spine.

Two of the things the user explicitly wants — a **per-goal Eisenhower overlay**
and **per-goal wager visibility** — need more room than a skinny board column can
give, so a drill-in Goal screen is required *regardless* of whether a board exists.

## Decision

- **The navigation spine is a Goal list you drill into.** The app opens to the
  Goal list (or onboarding on first run). Selecting a Goal opens its own **Goal
  screen** holding that Goal's Tasks, its per-goal matrix overlay, and its wagers.
  Navigation is a drill-in stack: Goal list → Goal screen → Task detail, with
  `Esc` popping back up.
- **Three top-level tabs:** `Goals · Matrix · Review`. The Goals tab is the spine;
  Matrix and Review are whole-life views.
- **The Eisenhower matrix is canonically global**, answering "what do I do right
  now" across all Goals. Inside a Goal screen it also appears **scoped to that
  Goal** as a *per-goal overlay* — the identical classification, just filtered
  (a render-time filter, never a second scoring path). See `CONTEXT.md`.
- **The colored multi-column "work-tree" board is deferred** to a post-shell
  fast-follow. It is pure presentation over the same data and the drill-in Goal
  screen stands in for it meanwhile.

## Alternatives considered

- **Column board as the home screen.** Delivers the striking "roots of a work
  tree" image and cross-Goal glance, but degrades past ~4–5 Goals and in narrow
  terminals, and still needs the drill-in Goal screen underneath for the overlay
  and wagers — so it builds *both*. Rejected as the first spine; kept as a
  deferred view.
- **Per-goal matrix only (no global).** Matches the doc's "overlay" line but loses
  the cross-Goal triage that is the matrix's whole reason to exist, inviting local
  optimization. Rejected in favor of "global canonical + per-goal overlay".

## Consequences

- One uncluttered screen per Goal; scales to many Goals; maps to the doc's own
  "selecting opens another screen".
- The board can be added later without disturbing the spine — it reads the same
  `State`.
- The matrix has one canonical meaning (global) and one scoped projection
  (per-goal), never a divergent computation.
