# 0024 - Board owns a column palette distinct from Status chips

Status: Accepted
Date: 2026-07-03

## Context

The Task Board color-codes its four columns To-Do = blue, In-Progress = orange,
In-Review = yellow, Done = green. This conflicts with ADR-0015, which
single-sources the Status-chip palette where **In Progress is yellow**. On the
board, In-Progress and In-Review cannot both be yellow, so something must give.
Changing In-Progress to orange *globally* would rewrite ADR-0015 across every
surface (Overview chips, transition chips) and clash with the Due-In urgency
ramp, which already uses orange as a "getting urgent" signal.

## Decision

The board owns a **separate, single-sourced column palette** (blue / orange /
yellow / green), analogous to how `internal/matrix` owns a quadrant palette
(Do red / Schedule blue / Delegate grey / Drop grey) that is deliberately
distinct from the Status-chip palette. Board **column identity** is treated as a
different semantic channel from lifecycle **Status chips**:

- On the board, In-Progress cards/column render **orange**; In-Review renders
  **yellow**.
- Off the board, ADR-0015 is untouched: In-Progress Status chips stay **yellow**
  everywhere else.
- The Eisenhower quadrant flag on each board card reuses the existing
  `internal/matrix` quadrant palette, not the column palette — the two are
  orthogonal (column = board position, flag = Eisenhower quadrant).

## Consequences

- In-Progress is intentionally shown in two colors depending on surface (yellow
  as a Status chip, orange as a board column). This is a channel distinction, not
  an inconsistency, and is the reason a future reader must not "unify" them.
- The board palette is defined once and consumed by column separators, card
  tints, and the flip-out transition affordances, keeping the board internally
  consistent without touching ADR-0015.
