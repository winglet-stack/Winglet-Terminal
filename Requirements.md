# Winglet Terminal — Requirements

A console-based, fully portable task-management and planning tool grounded in
strategic-planning principles. Single-user, offline, runs from a USB stick.

> Companion docs:
> - `CONTEXT.md` — the glossary / ubiquitous language (source of truth for terms).
> - `docs/adr/` — the load-bearing decisions and why they were made.
> This file is the build spec; it does not re-argue decisions already in the ADRs.

---

## 1. Vision

Most task apps reward firefighting. Winglet Terminal rewards **strategic
progress**: every Task ladders up to a user-defined Goal, is scored on the
Eisenhower axes, and pays Points weighted toward what matters — not just what's
loud. A live Eisenhower matrix shows what to do *now*; a points-and-wager game
layer makes follow-through motivating.

## 2. Domain model (see CONTEXT.md for definitions)

```
Goal (user-created strategic outcome)
  └─ Project (mandatory layer; every Goal has a "General" Project)
       └─ Task (references exactly one Project; Goal derived from it)
```

A **Task** belongs to exactly one **Project** within a Goal. The Goal is not
stored on the Task record — it is derived from the Project's `goalID`
(ADR-0014, schema v3). **Category** is an optional tag on a Project only.

### Task fields
- `title`
- `projectID` (required; must reference an existing Project in the Goal)
- Value inputs (set via Questionnaire at creation, 1–5 each):
  - `importance` (single Likert; the former `goalAlignment` + `impact`,
    collapsed into one question — ADR-0009)
  - `complexity` (formerly `effort`; scales Base Points **and** sets the urgency
    trigger — ADR-0009)
- `scheduledDeadline` (**mandatory**; an absolute instant anchored at creation
  within **0–7 days**, entered relatively as "due in N days" — ADR-0011)
- lifecycle `state`: `ToDo | InProgress | Done | Abandoned`
- `workIntervals` (list of start/stop pairs → Elapsed Time)
- `points` (frozen Base Points = `importance × complexity`, computed at creation;
  an On-Time Bonus is added on completion — ADR-0010)
- `wager` (optional, ≤ 1 active per task)
- timestamps (`createdAt`, `finishedAt`, …)
- there is **no** `costOfDelay` driver (urgency is fully computed) and **no**
  optional/absent due date

## 3. Scoring algorithm (tunable — ADR-0009 supersedes ADR-0002)

Inputs are integers **1–5**. Both axes range 1.0–5.0.

- **Importance** = the single `importance` input — static, set once.
- **Urgency** = **fully computed** from `(scheduledDeadline, complexity, now)`,
  recomputed on every view; it is *not* a user input. Complexity sets the
  *trigger* — the days of runway at which a Task crosses into "high" urgency.
  More complex ⇒ triggers earlier.

**Urgency trigger** (days-of-runway at which urgency reaches "high" = 3.0):

| Complexity | Triggers "high" at |
|---|---|
| 1–2 | ≤ 1 day left |
| 3–4 | ≤ 2 days left |
| 5 | ≤ 3 days left |

Urgency is a graded `1–5` ramp pivoting on the trigger day: it reaches `3.0` at
the trigger, climbs to `5` at or past the deadline, and floors toward `1` near
the 7-day end (piecewise-linear; table and ramp constants tunable). Because every
Task has a deadline within 0–7 days, urgency always drifts upward as the deadline
nears, with no user action.

**Eisenhower quadrant**: an axis is "high" when its value is **≥ 3.0**.
- High Urgency + High Importance → **Do**
- Low Urgency + High Importance → **Schedule**
- High Urgency + Low Importance → **Delegate**
- Low Urgency + Low Importance → **Drop**

## 4. Questionnaire (offline, deterministic — ADR-0001)

Fixed Likert questions asked at Task creation. Each answer is a verbal anchor
*or* its number on a 1–5 scale (e.g. `none=1, low=2, some=3, high=4,
critical=5`), mapped deterministically. No NLP/LLM. It asks just **two**
questions — `importance` and `complexity`. Urgency is **not** asked; it is
computed from the Scheduled Deadline and complexity (§3). The deadline itself is
chosen via a relative "due in N days" picker (§8), not a Likert question.

## 5. Points (ADR-0010 revises ADR-0004)

Two parts:

- **Base Points** — computed **once at creation** and **frozen**:

  ```
  basePoints = round( importance × complexity )
  ```

  Independent of the deadline, so it cannot be farmed by picking tight deadlines.

- **On-Time Bonus** — added when the Task is finished **on or before** its
  Scheduled Deadline, scaling with how *tight yet adequate* the chosen runway
  was:

  ```
  floor     = trigger days for the complexity (§3: 1–2→1, 3–4→2, 5→3)
  tightness = clamp( (7 − chosenRunwayDays) / (7 − floor), 0..1 )   // 1 at floor, 0 at day 7
  bonus     = round( importance × complexity × tightness )          // ≤ +100% of Base; 0 if late
  ```

Base Points are awarded when the Task moves to **Done**; the On-Time Bonus is
awarded on top only when finished by the deadline (a missed deadline pays no
bonus). The drifting effective-Urgency drives only the matrix, never the reward.

## 6. Task lifecycle & time tracking

States: `ToDo → InProgress → Done`, plus `Abandoned`.
- Start / pause / resume while `InProgress`.
- **Elapsed Time** = sum of active work intervals (not wall-clock).
- If the app exits with an interval open, it is closed at exit/last-save time so
  a forgotten timer cannot inflate Elapsed Time.
- Finishing → `Done` (awards Base Points; adds the On-Time Bonus if finished by
  the Scheduled Deadline (§5); settles any wager).
- Abandoning → `Abandoned` (forfeits any open wager; no bonus).

## 7. Wagers (ADR-0005)

Even-money (1:1) stake of Points on a Task outcome; ≤ 1 active per Task.
- Stake reserved in **escrow** when placed (balance splits into available vs
  escrowed).
- **Time wager**: win if Elapsed Time < wagered duration at finish.
- **Date wager**: win if finished before the date; **auto-loses** when the date
  passes unfinished.
- Abandon/delete with an open wager → loss.

## 8. Planning cadence

No resets, no recurring tasks (post-MVP).
- **Planning Horizon**: a **hard** rolling 7-day window (ADR-0011). Every Task's
  Scheduled Deadline is within 0–7 days; work beyond the window cannot be created
  as a Task. The list buckets only by in-horizon proximity (e.g. Overdue / due
  today / upcoming) — there are **no** "Later" or "No date" buckets.
- **Daily Load**: a **soft** guard — when more than 7 Tasks within one Goal share
  the same due-day, warn that the day is overloaded but still allow creation.
- **Weekly Review**: optional on-demand screen summarizing the trailing 7 days
  (finished, points earned including On-Time Bonuses, wagers settled, carry-over).

## 9. Views / screens (shipped TUI — ADR-0006, ADR-0012)

- **Onboarding**: define initial Goals on first run (each gets a General Project).
- **Goals home**: Goal table with aggregate columns; drill-in to per-goal workspace.
- **Per-goal Overview**: Projects accordion + unified Project/Task grid.
- **Per-goal Create**: project picker → Questionnaire → relative deadline picker.
- **Per-goal Analytics**: per-goal matrix overlay, progress totals, append-only Notes.
- **Global Matrix**: whole-life Eisenhower view (coordinate graph + quadrant buckets).
- **Global Review**: trailing-7-day Weekly Review (scrollable viewport).
- **Task detail**: menu editor, lifecycle timer, one-time deadline revision, wagers.
- **CLI fallback**: scriptable subcommands when not attached to a TTY.

## 10. Persistence & portability (ADR-0003)

- Single Go static binary; no installer; offline.
- All data in one JSON file at a path **relative to the executable** so it
  travels on the USB. Handle read-only media and CWD ≠ binary-dir.
- Clock injected behind an interface (drives live urgency + wager expiry).

## 11. Tech stack (ADR-0003)

- **Go** (single static binary).
- **Bubble Tea + Lipgloss + Bubbles** for the TUI (a line-based REPL is an
  acceptable bootstrap; domain layer is UI-agnostic).
- **JSON** file persistence (SQLite is the documented upgrade path).
- Go `testing` for the pure domain logic.

## 12. Scope status

All MVP, fast-follow, Functionality Overhaul, UI Overhaul, Menu Overhaul, and
Refinement Run cascades (issues 001–044) are **shipped**. See `docs/SHIPPED.md`
for the current feature list.

**Next (not coded):** Analytic Layer — requires pre-implementation grilling
before new issues are created.

**Later / out of scope:** recurring tasks, richer scoring, SQLite (if needed),
risk-scaled wager payouts, Project tombstone, cross-project Task moves.

## 13. Out of scope (for now)

Multi-user, sync/cloud, mobile, recurring tasks, NLP input, network features.
