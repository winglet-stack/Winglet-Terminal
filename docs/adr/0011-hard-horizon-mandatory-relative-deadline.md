# 0011 — Hard 7-day horizon and mandatory relative deadline

Status: Accepted
Date: 2026-06-29

Revised by: [0017 - Inspector deadline edits use a prefilled absolute-date template](0017-inspector-deadline-edit-prefilled-date.md)

## Context

CONTEXT.md already described the Planning Horizon as a 7-day window and said a
Scheduled Deadline is "always inside" it — but the implementation drifted softer:
`DueDate` was an optional `*time.Time`, and `urgency.go` carried `HorizonLater`
(due > 7 days) and `HorizonNoDate` buckets. The Functionality Overhaul wants the
window enforced ("beyond that threshold a user cannot create any task") and wants
the user to express deadlines relatively ("no dates, just due 1–7 days from now,
with an option to give a specific time").

The new Urgency (ADR-0009) and On-Time Bonus (ADR-0010) both assume every Task
has a concrete, bounded, counting-down deadline — there is no sensible urgency or
bonus for a dateless or far-future Task.

## Decision

- **Every Task has a mandatory Scheduled Deadline**, set at creation. There is no
  "no deadline" option; `HorizonLater` and `HorizonNoDate` are removed.
- **The horizon is hard.** A deadline may only fall **0–7 days** out (0 = today).
  Creation beyond 7 days is rejected — such work is not yet a Task.
- **The user expresses the deadline relatively** ("due in N days") and never types
  a calendar date. The app **anchors it to an absolute instant at creation**
  (`now + N days`, snapped to the chosen or default time) so time-left counts
  down on its own; the UI only ever shows the relative form.
- **Optional time-of-day.** Absent a specific time, the deadline snaps to the end
  of that day (23:59).

The per-Goal, per-due-day limit of 7 Tasks (Daily Load) is deliberately **soft**
— a warning, not a block — and is intentionally *not* fixed by this ADR so it can
be tuned freely.

## Alternatives considered

- **Keep deadlines optional / unbounded (the soft status quo).** Most flexible,
  but leaves Tasks for which Urgency and the On-Time Bonus are undefined, and
  contradicts the overhaul's "execution window" framing. Rejected.
- **Store the literal day offset (the integer N).** Matches "no dates" naively,
  but never counts down on its own — it needs a nightly rollover job and goes
  stale if the app is closed for days, breaking urgency. Rejected in favour of
  anchoring to an absolute instant and displaying relatively.

## Consequences

- The data model changes: a nullable `DueDate` becomes a mandatory anchored
  deadline; the `Later`/`No date` buckets and their rendering disappear.
- Planning is bounded and deliberate: the user cannot defer work into a vague
  backlog. Anything beyond a week simply isn't a Task yet — there is no backlog
  surface at all (consistent with avoiding Backlog/Later/No-date language).
- Migration: any pre-existing dateless or far-future Tasks must be reassigned a
  0–7 day deadline (or dropped) when this lands.
- "No dates" is honoured as a *UX* property (the user never types a date), not a
  storage one (the deadline is a real instant internally).
