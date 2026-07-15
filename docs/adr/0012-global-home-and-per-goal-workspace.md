# 0012 — Global home + per-goal workspace: Goal table you drill into

Status: Accepted
Date: 2026-06-29

## Context

ADR-0008 set the navigation spine: the app keeps three top-level tabs
(`Goals · Matrix · Review`), the Goals tab is a Goal **list** you drill into, and
selecting a Goal opens a single flat **Goal screen** holding that Goal's Tasks,
its per-goal matrix overlay, and its wagers. That was enough to ship the core
loop, but the UI Overhaul (an early UI layout draft, "Winglet
Console") asks for more inside a Goal: a structured **Overview** table of all the
Goal's Tasks, a redesigned chat-style **Create** flow, and an **Analytics** tab
(matrix + progress + notes). A single flat screen cannot hold those three
surfaces without becoming a scroll-soup, and the QA pass also asked the **Main
Screen** itself to stop being a bare list and become a Goal **table** carrying
per-Goal metrics (Task Count, Date Created, Progress).

The question this ADR settles is *how the navigation is shaped* now that a Goal
needs room for several surfaces — without re-opening ADR-0008's separate, still-good
decision about *what the matrix means*.

## Decision

- **The three top-level tabs stay, and stay whole-life.** `Goals · Matrix ·
  Review` remain the spine. The global **Matrix** ("what do I do right now") and
  the **Weekly Review** ("the trailing 7 days") remain top-level precisely because
  those are whole-life questions, not per-goal ones — scoping them to a single
  Goal would defeat the cross-Goal triage that is their reason to exist.
- **The Goals tab body becomes a Goal table you drill into.** The Main Screen is
  a table with one row per Goal carrying **Name, Task Count, Date Created, and
  Progress** (render-time projections — see `CONTEXT.md`, Progress). A selection
  cursor and `Enter` still drive drill-in.
- **Drilling into a Goal opens a per-goal tabbed workspace.** Inside a Goal the
  user gets a nested `Overview / Create / Analytics` workspace (built in later
  slices), instead of one flat screen. This is where the Goal's Task table, the
  chat-style creation flow, and the per-goal matrix + progress + notes live.
- **This revises ADR-0008's *layout*, not its matrix philosophy.** ADR-0008's
  flat Goal screen is superseded by the Goal table + per-goal workspace. But
  ADR-0008's matrix decision is **kept intact**: the Eisenhower matrix stays
  **canonically global**, with a **per-goal overlay** that is the identical axes,
  thresholds, and classification merely filtered to one Goal's Tasks — a
  render-time filter, never a second scoring path. The overlay simply moves into
  the per-goal workspace's Analytics surface.

## Alternatives considered

- **Keep ADR-0008's flat Goal screen and bolt the new surfaces on.** Minimal
  churn, but the Overview table, the chat-style Create flow, and the Analytics
  matrix/notes cannot coexist on one screen without heavy scrolling and modal
  state. Rejected: the overhaul explicitly wants three distinct per-goal surfaces.
- **Make Matrix / Review per-goal too (drop the global tabs).** Tidy symmetry —
  everything lives under a Goal — but it destroys the whole-life triage the global
  matrix and the trailing-7-day review exist to provide. Rejected; those stay
  top-level.
- **Promote the per-goal workspace to its own top-level tab set.** Would blur the
  drill-in model and make "which Goal am I in" ambient rather than explicit.
  Rejected in favor of a clear Goal-table → workspace drill-in.

## Consequences

- The Main Screen reads as a dashboard (per-Goal metrics at a glance) and still
  drills in, matching the mockup.
- A Goal gets room for Overview / Create / Analytics without crowding, delivered
  incrementally in later slices (027+); this slice lands only the Goal table and
  the `Goal.CreatedAt` + Progress/Task-Count projections it needs.
- The matrix keeps exactly one canonical meaning (global) and one scoped
  projection (per-goal overlay), so nothing about scoring changes — only where the
  overlay is shown.
- `Enter` on a Goal row continues to open the existing flat Goal screen until the
  per-goal workspace replaces it (027), so the spine is never left broken between
  slices.
