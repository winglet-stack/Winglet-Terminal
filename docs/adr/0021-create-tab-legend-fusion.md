# 0021 - Create tab legend fusion

Status: Accepted
Date: 2026-07-02

## Context

Matrix legend v3 works for the global Matrix and per-goal Analytics surfaces,
where the graph owns the page and the side or stacked legend can take real
space. The Create tab is different: it is a three-column working surface. The
right matrix column is narrow, and the center Open tasks table is already the
user's task-by-task companion while creating.

Keeping a separate Create legend duplicates information, clips awkwardly, and
squeezes the graph. At the same time, the previous Open tasks table spent space
on Points, which is less useful during creation than knowing how each open Task
maps to the mini-matrix.

## Decision

Create opts out of the separate Matrix legend v3 pane. Its mini-matrix renders
the graph only, using the same frame, quadrant palette, marker projection, and
cluster rules as the global Matrix and Analytics.

Create carries matrix identity in two places instead:

- The Open tasks table renders a leading quadrant flag, Status chip, Name,
  standard `TimeLeft` Due In, and Mk. Mk is the graph marker label `(n)` or the
  grouped `(n+)`, derived from the same matrix projection and grouping outcome as
  the graph.
- The graph margin uses flag-led corner labels: `█ Do`, `█ Schedule`,
  `█ Delegate`, and `█ Drop`.

Global Matrix and Analytics keep legend v3 unchanged: separate `Legend:` pane,
compact whole-hour Due In, pinned quadrant key, and the existing bare graph
corner labels.

## Consequences

- Create gets the full right column for its graph.
- Points leave the Create Open tasks table; the table becomes the per-Task
  identity legend for the Create mini-matrix.
- Create Open tasks uses standard `render.TimeLeft` plus `render.DueTone`, not
  compact legend Due In.
- The matrix engine exposes a presentation option for flag-led corners and a
  marker-label lookup so companion UI can stay in sync with graph grouping
  without changing clustering rules.
