# 0016 — Due-in adopts the signaling ramp (amends ADR-0015)

Status: Accepted
Date: 2026-06-30
Amends: ADR-0015

## Context

ADR-0015 split colour into four independent channels and, to keep the reserved
green→red **signaling band** meaningful, fixed the **Due-in** field to a neutral
amber — explicitly *"not a second gradient"* — so it would not duplicate the
**Urgency** column's ramp.

A subsequent QA refinement run (Reference/Refinement Run) found the worded,
day-granular Due-in form ("due in N days") hard to scan and asked for two
changes that pull directly against that decision:

1. Due-in (and the Project tile's "most urgent") render as a counting-down
   **HH:MM** time (`Dd HH:MM` over 24h, collapsing to `HH:MM` inside the final
   day; overdue shows `+` and counts up).
2. That time is **colour-coded** green→yellow→orange→red by deadline proximity,
   green inside tolerance, orange past a "hardline", red once the deadline is
   missed.

The colour in (2) is derived from the **same `EffectiveUrgency` value** the
numeric Urg column already shows (green <2, yellow 2–3, orange ≥3 with the onset
at the Complexity trigger day, red once overdue). So Due-in's colour is not a
*new* signal competing with Urgency — it is the reserved band applied to a second
*view* of the one urgency value.

## Decision

The signaling ramp **may colour the Due-in time** (in the task table, the Project
tile's most-urgent cell, and the task detail view) as the urgency view. This
amends ADR-0015's "Due-in = neutral amber (not a second gradient)" clause:
Due-in is no longer neutral amber; it carries the urgency-derived ramp.

Guardrails preserved:

- The ramp colouring Due-in is **the same `EffectiveUrgency` signal** as the Urg
  column, not an independent gradient — the "one signal, one meaning" intent of
  ADR-0015 holds. The numeric **Urg column is kept**; the redundancy (number +
  colored time) is accepted as deliberate.
- All other ADR-0015 channels are unchanged: identity hue → names, depth falloff
  → grouping labels, field-type tones → the remaining metrics (Points = gold,
  Wager = orange, plain counts = grey).
- **Progress** stays in the neutral/grey metric lane: its bar takes contrast from
  **brightness** (bright fill, dark track), never from the signaling band or an
  identity hue, so "green" is never spent on completion.

## Alternatives considered

- **Keep ADR-0015 as-is, leave Due-in neutral amber.** Honours the original
  no-second-gradient rule but rejects the QA finding that the neutral, worded
  form is hard to scan. Rejected — the refinement is explicit.
- **Drop the numeric Urg column, make the coloured Due-in the sole urgency
  surface.** Removes the redundancy entirely and frees a column, but is a larger
  change beyond the refinement's scope and loses the precise numeric cue used
  alongside the matrix. Rejected for now (revisit if the redundancy grates).

## Consequences

- A new `render` helper formats the counting-down HH:MM time and exposes the
  urgency-band tone, replacing the worded `RelativeDeadline` everywhere it drives
  a live countdown. Wager **dates** keep their absolute `DD.MM.YYYY` form (a
  different concept, not a countdown).
- The signaling ramp now appears on two glyphs per task row (Urg number, Due-in
  time). This is intentional and documented here so a future reader does not read
  it as an ADR-0015 violation.
