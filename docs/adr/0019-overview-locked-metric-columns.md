# 0019 - Overview locked metric columns

Status: Accepted
Date: 2026-07-01

## Context

The Overview table mixes two different row types:

- Project and Task rows, which form the scan grid and carry the shared metric
  columns: Category/Status, Importance, Urgency, Complexity, Due in, Points,
  Wager, and Progress.
- Task Inspector rows, inline editor rows, and the inline State switch flip-out,
  which are nested detail text under one Task.

Before this decision, every visible row contributed to the shared column-width
calculation. Expanding a Task Inspector or opening an editor could widen the
first or second column, which pushed every metric column sideways even though the
Project and Task rows had not changed.

## Decision

Overview metric column widths are computed from Project rows and Task rows only.
Task Inspector detail/editor rows and inline State switch content are excluded
from the width math.

Detail/editor rows render as free indented text beneath their Task. They may
soft-overflow past the locked table width and must not be truncated. Inline
editors start at their value position and grow rightward into the reserved space
instead of clamping themselves to a metric column.

## Rationale

The metric grid is the Overview's scanning contract. Expanding or editing a Task
must reveal detail without moving Category/Status, Imp, Urg, Cmp, Due in, Pts,
Wager, or Progress.

The resulting soft-overflow can look like an accidental layout bug. It is not.
Re-including detail/editor rows in the width calculation would make long detail
text look tidier locally, but it would silently reintroduce the more harmful
grid reflow this ADR forbids.

## Consequences

- Project and Task rows define the locked Overview width and all metric offsets.
- Inspector detail/editor rows and inline State switch content can exceed that
  width when their values are long.
- Future module tiles, selection bands, or visual retunes must use the locked
  Project/Task width as the right edge and must not make detail rows influence
  metric column sizing.
- When a Task Inspector is expanded, the Task's Status chip is carried down into
  the Inspector State row and its Category/Status cell on the card renders blank
  (single-instance state). That cell **must keep its reserved chip width** in the
  column calc — the blanking is visual only. Otherwise expanding a Task whose chip
  was the widest in the column would shrink Category/Status and shift every metric
  column left, reintroducing the exact expand-driven reflow this ADR forbids.
