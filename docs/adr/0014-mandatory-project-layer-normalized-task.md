# 0014 — Mandatory Project layer and normalized Task → Project

Status: Accepted
Date: 2026-06-30

## Context

`CONTEXT.md` originally described **Project** as an *optional* body of work — a
Task attached directly to a Goal and *might* additionally belong to a Project —
and the domain never implemented it at all: `Task` carried only `GoalID`, and the
planning hierarchy was effectively flat (Goal → Task).

The Menu Overhaul (`Reference/Menu Overhaul/Winglet Terminal Review.md`) reshapes
the Goal tab around Projects: every Goal owns a default **"General"** Project,
the Goal's Overview lists Projects (each expandable to its Tasks), and Project
rows show aggregate metrics. This only works if a Task *always* has a Project —
an optional middle layer leaves the Overview with two kinds of Task (filed vs
loose) and no clean place to put the loose ones.

The question this ADR settles is *how the Project layer enters the model* and
*how a Task references its place in the hierarchy* — and how existing data, which
predates Projects entirely, migrates.

## Decision

- **Project is mandatory.** The hierarchy is Goal → Project → Task. Creating a
  Goal auto-creates that Goal's **"General"** Project; General is the default home
  for any Task not filed under a more specific Project and is **never removable**.
  A Project is otherwise removable only when it holds no open Tasks, and removal
  deletes the Project together with its closed Tasks.
- **Projects are a flat top-level collection.** `State.Projects []Project` with a
  monotonic `NextProjectID`, mirroring the existing `Goals`/`Tasks` pattern rather
  than nesting Projects inside Goals — so cross-Goal queries (e.g. Category
  roll-ups, the global Matrix) stay simple slice scans.
- **`Task` is normalized to reference only its Project.** `Task.GoalID` is
  **removed**; a Task carries `ProjectID`, and its Goal is *derived* by hopping
  `Task → Project → Goal`. New `State` helpers (`ProjectByID`, `GoalByID`,
  `GoalForTask`, project-aware `tasksForGoal`) centralize the hop so a future
  `id → Project` index can be dropped in behind them without touching callers.
- **Migration v2 → v3 reuses the legacy-field pattern.** `State.UnmarshalJSON`
  decodes the old `goalID` on each Task (the same way it already decodes the
  pre-v2 `pointsTally` via `LegacyTally`), creates a General Project per Goal,
  sets each Task's `ProjectID` to its Goal's General, and never re-emits `goalID`.

## Alternatives considered

- **Keep `Task.GoalID` denormalized alongside `ProjectID`.** Lowest-churn (the
  many existing `GoalID` readers keep working) and the `GoalID == Project.GoalID`
  invariant is cheap to hold because a Task never changes Goal. Rejected: the
  redundant field is justified *only* by that immutability, which is exactly the
  case where normalization is free of risk — and carrying the denormalization
  forward through a large overhaul is the wrong long-term shape. The one real cost
  (rewriting `GoalID` readers to hop through the Project) is mechanical.
- **Project as an optional layer (the old glossary).** Matches the least-effort
  reading, but leaves the Overview with loose vs filed Tasks and no clean default
  home. Rejected — the overhaul is explicitly Project-centric.
- **Nest `Projects` inside each `Goal`.** Mirrors the hierarchy literally but
  breaks the flat-collection pattern and complicates cross-Goal Category and
  Matrix queries. Rejected.

## Consequences

- The data model changes: `State` gains `Projects` + `NextProjectID`; `Task`
  trades `GoalID` for `ProjectID`. Schema bumps to **v3**; v2 (and migrated v1)
  data loads through the legacy-`goalID` path.
- Every former `GoalID` reader (`goalDoneOpen`, `GoalProgress`, `GoalTaskCount`,
  `tasksForGoal`, `DailyLoad`, the global Matrix, TUI call sites, and their tests)
  is rewritten to derive the Goal via the Project helpers.
- The load-bearing assumption is **a Task never changes Goal** (project
  reassignment, if added, stays within a Goal). If cross-Goal moves ever become a
  feature, the derivation still holds — only the Project's `GoalID` would need to
  be the thing that moves.
- Task creation collapses to a single flow: the in-goal **Create** tab selects a
  Project, then runs the questionnaire. The global `t` quick-add wizard and
  `wizard.go` are removed.
