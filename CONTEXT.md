# Winglet Terminal — Context

A console-based, portable task management and planning tool grounded in
strategic-planning principles. This document is the glossary (ubiquitous
language) and target product vocabulary.

**Implementation status** is not tracked here. See `docs/SHIPPED.md` for what
is shipped; see `README.md` for an overview and setup, and `docs/adr/` for design rationale.

## Application shell (shipped)

The Bubble Tea TUI is the primary interface (`tui.Run` from `main.go` when stdin
is interactive). A scriptable CLI subcommand layer remains for non-TTY use.

**Top-level tabs:** Goals (home) · Matrix (global Eisenhower) · Review (Lists by
default, Trends via `t`).

The **Goals home** screen splits horizontally: a left-bound Goal listing and,
when space allows, a right-hand **logo pane** — static brand chrome (a colored
ASCII emblem) that is decorative, non-interactive, and hidden when the terminal
is too cramped for a readable square viewport. First-run onboarding uses the same
split.

**Per-goal workspace** (drill into a Goal from the home table):

| Tab | Purpose |
|-----|---------|
| Overview | Projects accordion; locked Project/Task metric grid with inline project create/remove and editable Task Inspector |
| Create | Project picker → two-question questionnaire → relative deadline (0–7 days), with a companion **Create Open Tasks** table and mini-matrix (see Eisenhower Matrix) |
| Board | Project-scoped Task Board: To-Do / In-Progress / In-Review / Done columns with inline transition chips |
| Analytics | Per-goal matrix overlay, header progress bar, and a compact right-aligned completion strip (Completed / Open / Total) |

Task Inspector (from Overview): Enter on a Task expands an inline third-tier
panel with State, Title, exact due date, Wager, and Elapsed rows. State, Title,
Deadline, and Wager are edited in place from their Inspector rows; the old
row-level lifecycle quick-keys are gone. Enter on the State row flips the legal
transitions out **inline** to the right of the current chip (`[to-do] -
[in-progress] [abandon]`) rather than dropping option rows beneath it; left/right
move the highlight (wrapping), Enter applies, up/down or Esc disarm. Expanding a
Task also relocates its Status chip off the Task card into the State row, so the
state is shown in exactly one place at a time (see Task Lifecycle). The exact due date is absolute and
single-line (for example `Wed 02-07-2026 23:59`); Elapsed appears only after the
Task has been started.

The Overview grid is a stable scan surface: Category/Status, Imp, Urg, Cmp,
Due in, Pts, Wager, and Progress keep fixed horizontal positions when a Task is
expanded or edited. Inspector detail and editor content renders as free indented
text beneath the Task; long values may soft-overflow and are not truncated.
Expanded and selected Tasks read as inset module tiles, with depth shown by
left-stepped indentation. Selection is non-destructive: existing colours remain
visible and selecting a row does not reflow the grid.

**Persistence:** JSON schema v7 beside the executable. Tasks reference Projects;
every Goal owns at least one Project (**General**, auto-created, non-removable).
The schema includes the persisted `InReview` board marker (added v5), each
quota-day record's `Progress`/`Target`/`Mode` snapshot for the Weekly Review
overshoot column (added v6), and the persisted `TrendsConfig` Trends preferences
(added v7).

## Code packages (for navigation)

| Package | Role |
|---------|------|
| `internal/domain/` | Business logic — Goals, Projects, Tasks, scoring, lifecycle, wagers |
| `internal/storage/` | Atomic JSON load/save |
| `internal/render/` | Shared strings and colour: `TimeLeft`, `DueTone`, `ProgressBar`, exact dates, date-template parsing, identity/status/wager/points hues |
| `internal/matrix/` | Coordinate-graph rendering (presentation only) |
| `internal/tui/` | Bubble Tea UI split by surface (`workspace.go`, `create.go`, `analytics.go`, …) |

Domain code must stay UI-agnostic (ADR-0003). Due-in display uses `TimeLeft` +
urgency-derived `DueTone` across TUI surfaces (ADR-0016); CLI uses worded
`RelativeDeadline` without colour.

## Glossary

### Goal
A long-lived strategic outcome the user is working toward (e.g. "Get fit").
The top of the planning hierarchy. Projects serve Goals; Tasks ladder up to
Goals through their Project. A Goal gives a Task its *strategic weight* — the
answer to "why does this matter".

A Goal owns one or more Projects (Goal → Project → Task). Its strategic
grouping is the Goal itself; orthogonal to that, a Goal may span several
**Categories** (see Category) — the distinct theme tags of its Projects.

Goals are **user-created** (defined at setup, extendable later). A Task must
attach to an already-existing Goal — Goals cannot be invented inline while
adding a Task. This keeps the strategic layer deliberate.

### Project
A **mandatory** bounded body of work that advances a Goal (e.g. "Run a 5k"),
the middle layer of the planning hierarchy (Goal → Project → Task). Every Goal
owns at least one Project: a **"General"** Project is created automatically with
the Goal and serves as the default home for any Task not filed under a more
specific Project. A Task therefore always belongs to exactly one Goal *and*
exactly one Project within it. Progress and aggregate metrics roll up from Tasks
to their Project, and from Projects to the Goal.

A user creates a Project by giving just a **name** (and an optional Category —
see Category). A Project carries no concrete values of its own; instead it
displays **aggregates** computed from its Tasks, all reading zero / empty until
Tasks exist:
- **Most-urgent deadline** — the Scheduled Deadline of the Project's
  highest-Urgency open Task (urgency-ranked, not the chronologically soonest).
- **Total Points** — the sum of frozen Base Points across the Project's
  non-abandoned Tasks (committed strategic weight).
- **Active Wagers** — the count of the Project's open Tasks that currently carry
  a live, unsettled Wager (the same population the task Wager column badges).
- **Progress** — see Progress, scoped to the Project.
- **Category** — the optional tag (see Category).

Average Importance and Average Complexity were previously surfaced as Project
aggregates; they are no longer computed or displayed (the user has no need to see
the mean of those drivers).

A Project is **removable** only when it holds no open Tasks (To Do / In
Progress) — i.e. it is empty or everything in it is Done/Abandoned. Removal
deletes the Project together with its closed Tasks. The **"General"** Project is
never removable, as it is every Task's default home.

### Category
An **optional** cross-cutting theme tag set on a **Project** at creation (e.g.
"Health", "Career") — the only place it is ever set. It is orthogonal to the
Goal hierarchy: two Projects under different Goals may share a Category. Category
drives **color coding** — every distinct Category gets its own color — and rolls
up: a Goal displays the distinct set of its Projects' Categories.

Category is *not* a Task property. A Task's grouping label is its **Project
name**, not a Category. In the Overview's unified Project/Task grid, the shared
column position shows Category chips for Project rows and colour-coded Status
chips for Task rows; this is layout reuse only, not a data-model merge. Category
remains Project-only, with an aggregated Categories set at the Goal layer. There
is no separate per-Task or per-Goal category input.

_Avoid_: tagging a Task directly with a Category; treating the Goal as "the
category" (superseded — the Goal is the strategic grouping, Category is an
orthogonal Project tag).

### Task
The unit of work the user commits to doing inside the Planning Horizon (e.g.
"Buy running shoes"). Belongs to exactly one Goal *and* exactly one Project
within it (defaulting to that Goal's "General" Project). Carries a title, an
Eisenhower score (Urgency, Importance), Complexity, a Scheduled Deadline, a
lifecycle, a frozen Point value, and optionally a Wager. In tables a Task's
trailing grouping column shows its **Project** name (color-matched to that
Project), never a Category.

In the Overview, a Task can expand into the inline **Task Inspector**: a third
accordion tier that replaces the old separate Task detail screen. The inspector
shows the Scheduled Deadline as an exact absolute date/time string and is the
single manipulation path for State, Title, Deadline, and Wager changes.
Inspector detail and editor rows are free indented text: they may soft-overflow
when long and are never truncated. Expanding or selecting a Task presents it as
an inset module tile while preserving the Task's metric colours and column
positions.

### Task Lifecycle
States: **To Do → In Progress → Done**, plus **Abandoned**. Lifecycle transitions
are made through the Inspector's State row: To Do can move to In Progress or
Abandoned, and In Progress can move to Done or Abandoned. Finishing moves it to
Done and settles any Wager; abandoning moves it to Abandoned and forfeits any
open Wager. Pause/Resume are exposed only on the Wager row for an active
Time-wagered Task. In the Overview shared Category/Status column, Task rows
render the lifecycle state as a colour-coded **Status chip**: To Do blue, In
Progress yellow, Done green, and Abandoned grey.

The Status chip is shown **once**: on the Task card while the Task is folded, and
relocated into the Inspector's State row while the Task is expanded (the card's
cell then renders blank but keeps its reserved width, so metric columns never
shift — ADR-0019). Lifecycle transitions are chosen from **transition chips**
that flip out inline from the State row when armed. Transition chips use an
**action palette** distinct from the Status-chip palette: the forward transition
takes its destination-state colour (In Progress yellow, Done green) but **Abandon
is red**, signalling a destructive action even though the Abandoned *state* chip
is grey.

### Task Board
A per-**Project** workspace view that arranges that Project's Tasks into four
columns by their board position — **To-Do, In-Progress, In-Review, Done** — as a
peer tab in the per-goal workspace (Overview · Create · Board · Analytics). It is
**project-scoped**: it shows one Project's Tasks at a time, with an in-board
switcher to move between the Goal's Projects (there is no global, cross-Goal
board). The Board is a *presentation* of existing Task state and lifecycle — it
introduces no new scoring, hierarchy, or persisted lifecycle state of its own,
with the single exception of **In-Review** (below). Tasks render minimally on the
Board (title plus board-position); the only interaction is advancing a Task's
board position.

_Avoid_: "global kanban" (out of scope — the Board is always Project-scoped).

### In-Review
A **Board-only quality-check freeze** on an In-Progress Task — "is this actually
done?". It is **not** a distinct Task Lifecycle state: a Task in In-Review remains
**In Progress** everywhere outside the Board (Overview, Matrix, Analytics, Weekly
Review), where In-Review is invisible. It is a persisted marker layered on the In
Progress state, so it survives across sessions. Entering In-Review **freezes**
the Task (its timing pauses). From In-Review a Task may advance to **Done** or be
**reset to To-Do**. That reset is the **only backward move in the entire app**: it
returns the Task to a clean To-Do, **forfeiting any active Wager as a loss** and
**clearing accumulated Elapsed Time** — the deliberate cost of backtracking.
Distinct from **Weekly Review** (the top-level trailing-7-day summary tab), which
shares the word "Review" but is an unrelated concept.

### Elapsed Time
The sum of a Task's **active work intervals** (start→pause / resume→finish), not
wall-clock from first start to finish. Calendar gaps and pauses do not count.
This is the value a Time Wager is judged against, and the actual-vs-estimated
counterpart to Effort. An active Time-wagered Task shows a live remaining-budget
countdown in the Inspector Wager row; the countdown freezes while paused and
resumes when the Task resumes. If the app exits with an interval still open, that
interval is closed at exit/last-save time so a forgotten timer cannot inflate
Elapsed Time.

### Urgency
One axis of a Task's Eisenhower score: how time-sensitive the Task is. **Fully
computed — never a user input.** It is a function of the Task's Scheduled
Deadline, its Complexity, and the current time, recomputed on every view.
Complexity sets the *trigger*: more complex Tasks cross into "high" urgency with
more days of runway left (complexity 5 triggers at ~3 days out; complexity 1–2
only at ~1 day). Urgency ramps 1–5 — reaching the "high" threshold at its trigger
day and 5 at or past the Deadline — so it drifts upward as the Deadline nears
with no user action. Cost of delay is no longer asked. See ADR-0002 (superseded
by ADR-0009).

### Importance
One axis of a Task's Eisenhower score: how much the Task matters to its Goal.
Static (set once). A **single** 1–5 Likert input given at creation — the former
goal-alignment and impact sub-drivers are collapsed into this one question.

### Scheduled Deadline
The instant by which a Task should be finished. **Mandatory** — every Task has
one, set at creation. The user expresses it *relatively* ("due in N days", where
N is 0–7; 0 means today) and never types a calendar date; the app anchors it to
a concrete instant at creation so time-left counts down on its own. An optional
specific time may be given; absent one it snaps to the end of that day (23:59).
A Scheduled Deadline is always inside the Planning Horizon — it cannot be set
beyond 7 days, and there is no "no deadline" option.

After creation it may be **re-anchored at most once** (one revision per Task).
Setting it at creation is not a revision; the first later change is, and any
further change is refused. Post-creation edits happen only from the Inspector
Deadline row, only while the Task is To Do and has no Wager, and use an absolute
year-prefilled `DD-MM` template with optional `HH:MM` (defaulting to 23:59). The
resulting instant must still pass the hard 0-7 day Planning Horizon check and
must not be in the past. This keeps the deadline an honest commitment — the same
anti-gaming logic that freezes Points — so the On-Time Bonus cannot be dodged by
repeatedly pushing the deadline out.

Relative deadline entry remains creation-only.

_Avoid_: Due Date, No Date, Later.

### Due In / Time Left
The user-facing rendering of a Task's Scheduled Deadline: a live relative
countdown rather than a typed or displayed calendar date. The Refinement Run
standard form is `Dd HH:MM` when more than 24 hours remain, `HH:MM` inside the
final day, and `+...` once overdue, where the overdue value counts up and remains
missed-deadline red.

Due In is a presentation of the Scheduled Deadline and derives its colour from
the same computed Urgency signal as the Urg column: green below the tolerance
band, yellow as urgency rises, orange from the Complexity trigger-day hardline,
and red once overdue. Nil deadlines can render as `no deadline` only for legacy
defensive data; users cannot create new Tasks without a Scheduled Deadline.

On Matrix legend surfaces (global Matrix and Analytics matrix), Due In uses a
compact whole-hour countdown (for example `87h`, `+2h`) rather than the standard
`Dd HH:MM` / `HH:MM` form, keeping its urgency-derived colour. It is left-bound
at a fixed legend column so countdowns align across rows. Legend rows are always
single-line: embedded line breaks collapse to a space, and overlong titles elide
with an ellipsis so the legend cannot wrap. The Create Open Tasks table, Create
chat preview, and Overview/Inspector Due In values keep the standard `TimeLeft`
form.

### Planning Horizon
A rolling 7-day execution window, **hard-enforced**. A Task is work committed
inside this window; work beyond the window cannot be created as a Task at all.
Because every Scheduled Deadline falls within 0–7 days, there are no "Later" or
"No date" groupings — those buckets are removed.

_Avoid_: Backlog, Later, No Date.

### Daily Load
The number of Tasks within one Goal that share the same Scheduled-Deadline day.
A **soft** guard: at more than 7, the app *warns* that the day is overloaded for
that Goal but still allows the Task. Distinct from the Planning Horizon, which is
a hard boundary; Daily Load only nudges against stacking a single day.

### Daily Quota
A user-set, **global** daily target — one quota for the whole app, not per Goal.
The user chooses exactly one quota **mode** for a given day:
- **Points mode** — earn enough Task payout (Base Points + On-Time Bonus) today, or
- **Task-count mode** — finish enough Tasks today.

Progress toward the quota is tracked app-wide and shown as a progress bar on Goals
home. Distinct from **Daily Load**, which is a per-Goal soft warning about
deadline stacking.

**Progress credit rules:**
- **Points mode** — each Done Task adds its gross payout (Base Points + On-Time
  Bonus credited on finish) toward the target.
- **Task-count mode** — each Task moved to **Done** today increments the count
  (on-time or late; Abandoned Tasks never count).

**Quota met — post-quota multiplier:** once today's quota is first satisfied, every
subsequent Task finished **that same day** earns **2× Base Points** on top of the
normal payout (Base is doubled; On-Time Bonus is unchanged and still computed
normally). Tasks finished before the quota is met receive no multiplier
(retroactive boost does not apply). The extra Base from the multiplier credits
**Points Earned** and **Available** the same as normal Base (On-Time Bonus remains
a separate credit on top).

**Quota missed — penalty:** the user sets a fixed penalty amount in settings (`0`
means none). If the quota is not met by the end of a calendar day, the penalty
debits **Available** once on the first app interaction after that day rolls over
(lazy evaluation — no background midnight job). The debit is capped at current
Available (floor 0); Escrowed and Points Earned are untouched. The user sees an
**immediate transient notice** on Goals home when a penalty fires, and **Weekly
Review** lists a per-day hit/miss ledger for each calendar day in the trailing
seven-day window. Persisted quota-day records render as met or missed, with any
debited penalty shown; days without a persisted quota record render as `--`
(for example, the still-open current day or days before quota was configured).

**Calendar day:** quota progress, multiplier eligibility, and penalty windows use
the **local system timezone** (midnight to midnight). Each new day **hard-resets**
quota progress to zero; the user's target settings (mode, amount, penalty) persist,
but yesterday's partial progress does not carry over.

**Display:**
- **Points Earned** (lifetime gross) renders **gold, top-right on every screen**.
- The status bar keeps **Points Balance** (Available / Escrowed) for the Wager
  economy — distinct from Points Earned.
- On **Goals home**, the right pane (ADR-0020 logo slot) is the **quota hub**:
  daily progress bar always visible; an in-place accordion menu replaces the pane
  content for Set Quota / Penalty / Reset (no modal, no separate window). The
  decorative logo stays off while this pane is quota chrome.

**Activation:** Daily Quota is **opt-in**. Until the user sets a target, quota
logic is off — no progress bar fill, no post-quota multiplier, no miss penalty.
The quota hub shows a minimal configure prompt instead. Once configured, target
settings persist across days; only daily progress hard-resets each calendar day.
The user can **Disable Quota** from the settings menu to return to the off state.
Quota target must be **≥ 1**; penalty must be **≥ 0** (both integers).

**Mid-day edits:** changing the target or mode **keeps today's progress** but
**re-evaluates whether the quota is met** — raising the target can revoke a met
state until progress catches up; lowering it can newly satisfy the quota. Penalty
amount changes apply only at the **next day's rollover**, not immediately.

**Goals home navigation:** the split mirrors other two-pane surfaces. **`←`/`h`**
and **`→`/`l`** move focus between the **Goal list** (left) and the **Quota hub**
(right), in addition to **`m`** toggling the settings menu when the hub is focused.
Inside an open menu, **`↑`/`↓`** move accordion sections; **`Enter`** expands or
commits; **`Esc`** collapses a section then closes the menu. On Goals home root
only, **`h`/`l`/`←`/`→` are reserved for pane focus** — top-level tab switching
uses **`Tab`/`Shift+Tab`** and **`1`/`2`/`3`** (Matrix/Review are not reached via
`h`/`l` while the Goal list is showing). At cramped widths where the right pane
is hidden (ADR-0020 list-primary fallback), the quota hub **stacks below** the Goal
table at full width instead of disappearing.

### Weekly Review
An optional, on-demand summary screen (not an interruption or a reset). Reports
the trailing 7 days: Tasks finished, Weekly Gain, Daily Quota ledger, and Wagers
settled. A ritual, not a calendar engine.

Two **Review modes** share the tab header (Weekly Review dates + Weekly Gain) but
use different body layouts:

- **Lists** — the shipped default: three scroll panes (Completed · Daily Quota ·
  Wagers settled) over the same trailing-seven-day window.
- **Trends** — a read-only **four-frame dashboard** of **earning rhythm**
  (ADR-0028, supersedes the chart half of ADR-0026). Left column: two always-on
  line charts of gross Task payout — a **Daily** curve (today's intra-day
  cumulative) and a **Weekly** curve (this ISO week's cumulative trajectory). Each
  timeframe band pairs its line chart (left, ~60% width, over a timestamp/point
  reference grid) with a **separate** completion-count **bar chart** (right, ~40%
  width: six 4-hour bars for Daily, seven day bars for Weekly); the line
  optionally carries a **Momentum simulation** and **Prediction overlay**. Right
  column: a **Toggle
  Menu** (`↑`/`↓`) whose highlight selects one aux widget into the **Alternating
  Display** below — **Project-mix Stacked Bar** (with a project legend),
  **Progress Bars**, or the **Rolling Log** earning feed. `s` opens a Trends
  settings sub-panel. Review
  always opens on Lists; the Toggle-Menu selection is not persisted, but the three
  display preferences (Momentum, Prediction, Weekly shape) are.

_Avoid_: candlesticks, pan, zoom, and bucket inspection (all removed in the
Trends Overhaul); treating any chart as changing Weekly Gain (the header stays on
the trailing-seven-day lens).

### Earned time series
A read-only, global aggregation of gross Task payouts (Base Points + On-Time Bonus)
and finish counts, the domain source for **Trends**. It exposes several read-only
lenses over the same finish population: **intra-day cumulative** earning across
today, **week-to-date cumulative** earning across this ISO week (Mon–Sun), and
per-calendar-day / per-ISO-week totals used by the aux widgets. The UI name
**Trends** does not appear in domain types (`Earned*`). Same finish population as
the Completed list (Done + `FinishedAt`; Abandoned and open Tasks excluded).
Distinct from **Weekly Gain** (trailing-seven-day header total) and **Points
Earned** (lifetime monotonic tally). The OHLC candle model (ADR-0026) is
**removed** in the Trends Overhaul (ADR-0028).

### Momentum simulation
A **cosmetic** "market graph" texture on the Trends line charts (default on,
toggleable). During idle stretches it draws a slight, deterministic deviation
between real data points instead of a flat segment. It is a **rendering flourish
only** — it never alters an earned-points value and the line always returns
exactly to each real anchor — so it does not violate the honest-scoring principle
(ADR-0001). Amplitude scales with recent earning volatility, capped small.
Distinct from the **Prediction overlay**, which forecasts rather than decorates.

### Prediction overlay
An optional, clearly-labeled **forecast** line on a Trends line chart, extending
from now to the close of the active timeframe (end of today, or end of this ISO
week). It is honest by construction: rendered visually distinct from earned points
(dashed/faint, non-gold, labeled "prediction") so it never reads as points already
earned. Only the current, still-running timeframe has a prediction.

### Work Time Frame
A user-set daily guardrail (parked — grilled and shipped separately from the
Trends Overhaul)
that either grants **extra points** for completing Tasks inside a chosen window, or
**bars completion entirely** outside it for a larger reward. It is a **scoring /
lifecycle** concept (touching Points, Task Lifecycle, and Daily Quota), not a
charting one; Trends only *consumes* it (momentum idle space, prediction runway)
when it exists.

### Weekly Gain
The total Task payout — **Base Points + On-Time Bonus** — earned from Tasks
finished **inside the Weekly Review window** (trailing 7 days). It is
**window-scoped** and deliberately distinct from the lifetime, monotonic **Points
Earned** total shown top-right on every screen: Weekly Gain answers "what did I
earn *this week*", Points Earned answers "what have I earned *ever*". Like Points
Earned, it counts Task payouts only — Wager wins/losses are **not** folded in
(they are reallocations within the spendable pool, not earning; see Points). It is
displayed in the Weekly Review header, in line with the "Weekly Review" heading.

### Eisenhower Matrix
A *view*, not a stored entity. Plots Tasks into four quadrants from their
Urgency × Importance score (do / schedule / delegate / drop). Answers "what do
I do right now".

The matrix is canonically **global** (all Tasks, across all Goals) — "right now"
is a whole-life question. It may also be **scoped to a single Goal** as a
*per-goal overlay*: the identical axes, thresholds, and classification, just
filtered to that Goal's Tasks, answering "within this Goal, what's the priority
order". The overlay is a filtered presentation of the same view — it does not
change how quadrants are computed.

The global Matrix and per-goal Analytics matrix share the same **legend contract
(v3)** and framed graph layout (margin, border, quadrant labels, axis titles,
and marker cluster rules): a leading `█` **quadrant flag**, the plot marker, the
Task title, and a Due In value. The row background is **neutral** — quadrant
identity (Do, Schedule, Delegate, Drop) lives in the one-cell flag, not a
full-row tint. Due In is **left-bound at a fixed column** so countdowns align
vertically across rows; titles are truncated before that column. A compact
flag-led quadrant key (`█ Do · █ Schedule · █ Delegate · █ Drop`) is pinned
directly under the `Legend:` header, above the task rows, so it stays visible
when row overflow is capped. The key sits at a two-space indent; task rows plus
empty and overflow messages sit one level deeper at four spaces. When terminal
width allows, the graph renders side-by-side with a locked legend; cramped
widths fall back without changing the plotted Tasks or quadrant semantics.

The **Create mini-matrix** uses the same graph frame, marker cluster rules, and
quadrant palette, but **does not render a separate legend pane**. Instead, each
open Task's matrix identity is carried in the companion **Create Open Tasks**
table: one leading `█` quadrant flag, Status chip, colour-coded Name, standard
Due In, and plot index `(n)` (or `(n+)` when grouped on the graph). The quadrant
key is embedded on the graph margin at the four corners (`█ Do`, `█ Schedule`,
`█ Delegate`, `█ Drop`) so quadrant meaning is not restated elsewhere. Create
Open Tasks scope follows the confirmed Project (Goal-wide until a Project is
chosen). Points are not shown in this table.

The quadrant palette is single-sourced in `internal/matrix` and shared by graph
markers, axis labels, legend flags, embedded corner keys, and Create Open Tasks
flags: Do red, Schedule blue, Delegate light grey, Drop dark grey (a scoped
semantic channel, see ADR-0015).

When multiple open Tasks share the exact same Matrix Coordinate, the graph
**force-splits** them: each Task keeps its own `(n)` marker, gathered in a
**tight cluster** around the canonical plot point within their shared quadrant.
The cluster is approximate — it conveys "these Tasks sit here" without precise
per-Task placement. Up to **five** individual markers are shown in a fixed
neighbor pattern; a sixth or more at the same coordinate falls back to `(n+)`.
Markers never cross quadrant boundaries or the center axes. If every individual
marker cannot fit without breaking that constraint, the graph falls back to a
compact grouped `(n+)` marker. Tasks at nearby but different coordinates may
still group when their labels would overlap — the split rule applies only to
identical coordinates.

The plot grid keeps its default character extent; a margin layer **outside** the
bordered plot carries padding, quadrant names, and axis titles. Quadrant labels
(Do, Schedule, Delegate, Drop) sit outside the plot frame at the four corners;
**Importance** is centred above the vertical axis and **Urgency** below the
horizontal axis. The total rendered footprint grows with the margin; coordinate
projection and marker placement are unchanged. The plot is enclosed in a
single-line box (`┌─┐│└┘`) with one blank cell of padding between the border
and the axes/markers.

### Matrix Coordinate
A display-only 1-100 position on an Eisenhower Matrix axis. It is a visual
projection of a Task's canonical Urgency or Importance score, not a separate
score and not a persisted Task property.

### Questionnaire
A guided, fixed set of Likert questions answered when creating a Task. Each
answer is a verbal anchor *or* its number on a fixed 1–5 scale (e.g. none=1 …
critical=5) and maps deterministically to a driver score — no NLP/LLM. It now
asks just **two** questions — Importance and Complexity. Urgency is not asked; it
is computed from the Scheduled Deadline and Complexity. See ADR-0001.

### Complexity
A 1–5 estimate of how big a job a Task is — how much work/time it needs — set
once at creation via the Questionnaire (formerly called Effort). It does double
duty: it scales Base Points, and it sets the Task's urgency trigger (more complex
⇒ urgent with more days of runway left). Distinct from the *actual* time tracked
during the Task's lifecycle.

_Avoid_: Effort.

### Points
Task-level scoring and the user's global Points economy.

**Per-Task reward (frozen at creation, paid on Done):**
- **Base Points** — `Importance × Complexity`. Rewards strategic, substantial
  work. Independent of the Scheduled Deadline, so it cannot be farmed by picking
  tight deadlines.
- **On-Time Bonus** — an *additional* reward paid **on completion** when the
  Task is finished by its Scheduled Deadline, scaling with how *tight yet
  adequate* the chosen deadline was: it peaks when the deadline sits at the
  Complexity's trigger floor (the tightest realistic runway), tapers to 0 at a
  7-day deadline, and can reach +100% of Base Points. A missed deadline pays no
  bonus, so over-promising an impossible deadline is self-defeating rather than
  rewarded.

Base Points can additionally be staked via a Wager. See ADR-0004 (revised by
ADR-0010).

**Global economy (two tallies):**
- **Points Earned** — a lifetime, monotonic counter of gross Task payouts: Base
  Points plus On-Time Bonus credited on each Done. Wager stakes, releases, and
  forfeits are reallocations within the spendable pool, not new earning; quota
  penalties debit spendable balance only and do not reduce Points Earned.
- **Points Balance** — the spendable economy split into **Available** (can be
  staked or lost to penalties) and **Escrowed** (reserved against open Wagers).
  **Reset Points** zeroes Available only; it is blocked while any Wager is still
  open (Escrowed > 0).

In the Overview Pts column, open Tasks, late completions, and Abandoned Tasks
show Base Points only. A Done-on-time Task shows the earned composite
`total [base +bonus]` (for example `60 [50 +10]`): total and base use the economy
gold tone, and the bonus uses the success green tone. The potential bonus is not
shown before it is earned.

### Wager
A stake of Points placed on a Task's outcome — the opt-in "challenge yourself"
layer, distinct from the automatic, unstaked On-Time Bonus. A Wager rewards
beating your *own predicted* finish (earlier than required), with real downside.
Two kinds:
- **Time wager** — finish with actual elapsed time under or equal to a wagered
  duration.
- **Date wager** — finish before or exactly at a chosen date/time.

Payout is **even money (1:1)**: win → net +stake; lose → net −stake. The stake
is held in **escrow** (reserved from the available balance) when placed. A Date
wager carries a time-of-day, is entered with the same absolute date-template
pattern as deadline edits, and **auto-loses** if the target instant passes while
the Task is unfinished. A Time wager resolves on finish, wins at exactly equal
elapsed time, loses only on overrun, and can be paused/resumed from the
Inspector's Wager row with its remaining-budget countdown visible. At most **one
active Wager per Task**.

Single-active scope applies only to Time wagers: a second Task with an active
Time wager cannot enter In Progress while another Time-wagered Task is In
Progress or paused, but no-wager and Date-wagered Tasks can run concurrently.
See ADR-0005 and ADR-0018.

### Note
A timestamped free-text entry the user records against a single Goal: a running
**log** of thoughts, context, and observations about that Goal's work. Notes are
**append-only**: each entry is stamped with the moment it was written and shown
newest-first; past entries are not edited or deleted. A Note belongs to exactly
one Goal (there is no global notebook) and carries no scoring, lifecycle, or
economic meaning. Distinct from the Weekly Review, which is a *computed*
trailing-7-day summary, not user-authored text.

### Progress
A display-only completion figure computed for both a **Project** and a **Goal**:
the share of that scope's **lifetime** non-abandoned Tasks that are Done — `Done ÷ (Done + Open)`, where Open is To Do
plus In Progress. Abandoned Tasks are excluded from both the numerator and the
denominator, so giving up on work neither counts as progress nor permanently
drags the figure down. It is a render-time projection, not a stored Task or Goal
property, and is not points-weighted (Points reward strategic weight, not
completion).
