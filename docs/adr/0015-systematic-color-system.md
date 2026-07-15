# 0015 — Systematic color system: hue = identity, reserved signaling band

Status: Accepted
Date: 2026-06-30

## Context

The Menu Overhaul asks for "extensive color coding" so the TUI is "as easy as
possible" to scan: *"Different categories should be color coded (all colors),
different goals different colors, different types of fields different tones,
projects different colour than tasks."* Taken literally — every Goal, Project,
Category, Task, and field its own saturated colour — that produces the templated
rainbow that `/design-taste-frontend` (mandatory project-wide per the review)
exists to prevent: colour stops meaning anything when everything is coloured.

The codebase today uses a handful of ad-hoc ANSI-256 codes (`63`, `231`, `214`,
…) with no shared system. The overhaul also surfaces a new, naturally colour-able
signal: **Urgency** is a computed 1–5 value that climbs on its own as a deadline
nears, and **Importance** is a static 1–5 — both are exactly what a green→red
ramp is for.

The question this ADR settles is the *organizing principle* of colour — what hue
means and what tone means — so that "all colours" becomes a system, not noise.

## Decision

Colour is split into **four independent channels**, each colouring a *different*
element so they never compete on the same glyph:

- **Identity hue → names.** A curated 256-colour **identity palette** that
  deliberately **excludes the green/yellow/red signaling band**. Each Goal gets a
  hue by creation order (cycling when exhausted). Each Task gets a **distinct
  tint within its Goal's hue family** — so a Task reads as both "this Goal" and
  "a specific task", without a fighting rainbow. Each Category gets its own hue
  from the same palette, rendered as a chip in the Category column only.
- **Signaling gradient → Importance & Urgency (app-wide).** A linear green →
  yellow → red ramp over the 1–5 scale (1 = green, 5 = red), applied identically
  everywhere. Because this is the *reserved* band, a red cell always means "high"
  — never "this happens to be a red goal". Urgency's cell drifts toward red on its
  own as the deadline approaches.
- **Depth falloff → grouping labels.** Hierarchy depth is shown by a white → grey
  brightness falloff: Goal level brightest, Project lighter-grey, Task grey — a
  separate channel from identity hue.
- **Field-type tones → remaining metrics.** Fixed semantic tones: Points = gold,
  Due-in = neutral amber (not a second gradient), Wager = orange, plain counts =
  grey.

Three guardrails: the **selection cursor** uses a hue-independent inverse/bright
treatment so it is never lost inside a coloured row; **closed Tasks**
(Done/Abandoned) desaturate to grey regardless of identity hue; the system stays
in **ANSI-256** for terminal portability rather than assuming truecolor.

## Alternatives considered

- **Per-entity distinct colours (the literal review reading).** Delivers "all
  colours" but is the rainbow-slop the design skill warns against, and cannot stay
  harmonious as data grows. Rejected — colour must encode meaning, not just vary.
- **Semantic-only colour, identity by layout.** Reserve colour strictly for
  state/meaning and show identity through indentation and weight. Restrained and
  timeless, but under-delivers on the explicit "different goals/categories
  different colours". Rejected.
- **Truecolor gradients.** Smoother ramps, but not portable across terminals and
  inconsistent with the existing 256-colour code. Rejected for a curated 256
  palette.

## Consequences

- A shared palette/ramp module lands in `internal/render`; the scattered ad-hoc
  colour codes are replaced by named, semantic styles.
- Hue assignment is deterministic (creation/first-seen order), so colours are
  stable across runs and do not reshuffle when data changes.
- The textual **EH Eval** quadrant leaves the Task row: the Importance and Urgency
  gradient cells now carry the Eisenhower position more compactly and in colour;
  the full quadrant view remains on the Analytics/Matrix surfaces.
- "All colours" is honoured as a *system* (identity hues span the non-signaling
  palette) rather than a saturation free-for-all; readability and the "red = high"
  contract are preserved as the palette grows.

## Amendment (2026-07-01) — transition chips signal action, not state

The inline state switch on the Inspector State row flips out **transition chips**
for the legal lifecycle moves. These chips colour the *action*, not the
destination *state*, so they intentionally diverge from the per-state Status
palette above:

- The forward transition keeps its destination-state colour (In Progress yellow,
  Done green).
- **Abandon renders red** — a destructive-action warning — even though the
  resulting **Abandoned state chip stays grey** (faint `244`) everywhere else.

This is a deliberate, scoped exception to "one systematic colour per state": red
here marks *doing something irreversible*, consistent with red = "high-stakes"
rather than red = "high urgency". It applies only to transition chips; Status
chips (card and State row) are unaffected.

## Amendment (2026-07-01) — Eisenhower quadrant palette as a scoped semantic channel

The Eisenhower Matrix surfaces (global Matrix, per-goal Analytics matrix, Create
mini-matrix) classify each Task into one of four quadrants — **Do / Schedule /
Delegate / Drop**. This is a *fifth*, deliberately **scoped** colour channel,
distinct from both the identity-hue channel and the urgency signaling ramp:

- Do → `196` (red), Schedule → `39` (blue), Delegate → `252` (light grey),
  Drop → `240` (dark grey).
- It is **single-sourced** in `internal/matrix` (`QuadrantTone` and the graph
  style table). The graph plot markers, graph axis corner labels, the legend
  leading `█` flags, and the pinned legend key all read those codes — the TUI
  package never re-declares a quadrant palette.

The overlap with the signaling band is intentional and bounded: Do reuses the
"high stakes" red, but it appears **only** on Matrix quadrant glyphs (markers,
axis labels, legend flags, key), never on urgency/importance cells or Due In
countdowns. So "red = high" is preserved in the signaling lane while the matrix
reads its quadrant identity in the same family. On matrix legend rows the
quadrant colour is carried by a **one-cell leading flag**, not a full-row
background wash, so it never fights the title or the (signaling-toned) Due In.
