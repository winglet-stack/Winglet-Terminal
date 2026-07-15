# Shipped Work

Winglet Terminal was built as a long series of small, strictly linear
implementation slices, each shipped and validated on its own before the next
began. This document is the record of that work: ~114 slices across ~22
cascades, in delivery order. It doubles as a feature history — each cascade
line says what that group of slices delivered.

Architectural rationale for most of these lives in [`docs/adr/`](adr/); the
ubiquitous language is in [`CONTEXT.md`](../CONTEXT.md).

---

## Core execution loop (001–010)

The first vertical slice: persistence, goals, scored tasks, live urgency, the
Eisenhower matrix, the lifecycle/points loop, wagers, and weekly review.

```
001 Foundation and persistence skeleton
002 Goals: create and list
003 Task-creation questionnaire + points
004 Due-date live urgency, bucketed list
005 Eisenhower matrix view
006 Lifecycle active-time + points award
007 Bubble Tea TUI shell
008 Points balance: available + escrow
009 Wagers
010 Weekly review
```

## Persistent TUI (011–017)

Reworked the app into a persistent, full-screen Bubble Tea shell with a render
layer extracted from I/O.

```
011 TUI shell skeleton + render extraction
012 Onboarding: goal create drill-in
013 Task-creation wizard
014 Task detail + lifecycle timer
015 Matrix overlay buckets + badges
016 Weekly review tab
017 Wager placement
```

## Matrix coordinate graph (018–021)

Turned the bucketed matrix into a true coordinate graph with collision handling
and a terminal fallback.

```
018 Global matrix coordinate graph
019 Per-goal matrix coordinate graph
020 Matrix marker collision grouping
021 Matrix terminal polish + fallback
```

## Functionality Overhaul (022–025)

Reshaped scoring and deadlines: two-question scoring, urgency computed from
deadline runway and complexity, an on-time delivery bonus, and a daily-load
warning.

```
022 Mandatory relative deadline + hard horizon
023 Two-question scoring core (Importance + Complexity)
024 On-time delivery bonus
025 Daily-load soft warning
```

## UI Overhaul — Console (026–031)

Restructured navigation into a goal-table home with per-goal workspace tabs and
a chat-style creation flow.

```
026 Nav restructure + Goal table home
027 Per-goal workspace Overview table
028 Create tab: chat-style task creation
029 Analytics tab: matrix + progress totals
030 Per-goal Notes append-only log
031 Task editor menu + deadline single-revision rule
```

## Menu Overhaul (032–037)

Introduced the mandatory Project layer (Goal → Project → Task) with normalized
data and a systematic colour system.

```
032 Mandatory Project layer + Task→Project normalization & migration
033 Colour primitives + Home redesign
034 Projects accordion Overview
035 Inline Project create + removal
036 Create tab: project-picker step
037 Matrix Goal-derivation + identity-hue colouring
```

## Refinement Run (038–044)

A QA pass polishing the Overview grid, deadline display, and colour across all
surfaces.

```
038 Counting-down HH:MM deadline + urgency colour band
039 Selection: white-on-dark full row
040 Drop average Importance and Complexity
041 Overview: unified Project/Task grid
042 Overview progress bar
043 Overview project header background
044 HH:MM due colour on all TUI surfaces
```

## Task Inspector Overhaul (045–053)

Replaced the full-screen task editor with an inline third-tier Task Inspector
for in-place editing of state, title, deadline, and wagers.

```
045 Task status chip shared column
046 Task inspector tier (read-only)
047 Inspector state editor
048 Inspector title editor
049 Inspector deadline editor (prefilled date)
050 Wager title styling
051 Inspector wager: set date/time + judging
052 Time wager: pause countdown, scoped single-active
053 Points composite on time
```

## Overview Locked Module Layout (054–056)

Locked metric columns during expansion/editing and gave expanded rows an inset
module-tile depth.

```
054 Lock Overview metric columns + soft-overflow editors
055 Overview module depth via left-stepped inset tiles
056 Overview non-destructive selection + tone retune
```

## Overview State Switch (057–058)

An inline flip-out state switch on the Overview status chip.

```
057 Overview Status chip carry-down
058 Overview inline flip-out state switch
```

## Main Tab Overhaul (059–062)

Reworked the global home: logo, shared matrix legend contract, and a
matrix-first Analytics layout.

```
059 Goals logo replacement
060 Shared Matrix legend contract
061 Global Matrix side-by-side layout
062 Analytics matrix-first layout
```

## Matrix polish — QA 5 (063–065, 073)

Iterated the matrix legend to a readable, quadrant-keyed, indented contract.

```
063 Matrix legend contract v2
064 Analytics completion strip
065 Matrix legend v3 (readability + quadrant palette)
073 Matrix legend indent hierarchy
```

## Create Window Overhaul (066–067)

A three-column Create layout with a shared-scope Open-tasks pane.

```
066 Three-column Create layout shell
067 Open-tasks pane contract + shared Project scope
```

## Goal Tab Layout Overhaul (068–069)

A horizontal split for the Goals home with a square logo viewport.

```
068 Goals home horizontal split shell
069 Goals home square logo pane
```

## Matrix Facelift (070–071)

A framed matrix layout with force-split clusters.

```
070 Matrix framed layout shell
071 Matrix force-split clusters
```

## Create Tab Finetune (072)

Fused the quadrant legend into the Create surface (ADR-0021).

```
072 Create tab legend fusion
```

## Points and Daily Quota (074–078)

A lifetime Points-Earned tally and a global opt-in Daily Quota economy with
post-quota multiplier, miss penalties, a Goals-home hub, and a review ledger.

```
074 Points Earned tally
075 Daily Quota domain engine
076 Goals home quota hub shell
077 Quota settings menu
078 Weekly Review quota ledger
```

## Task Board — Kanban (079–082)

A per-goal, project-scoped Task Board (To-Do / In-Progress / In-Review / Done)
with a 2D cursor and inline state transitions.

```
079 In-Review domain model (ADR-0023)
080 Board tab read-only render (ADR-0024)
081 Board 2D cursor + per-column scroll
082 Board flip-out transitions
```

## Weekly Review Overhaul (083–085)

Rebuilt Weekly Review as three scrollable panes (Completed · Daily Quota ·
Wagers) with a window-scoped Weekly Gain figure.

```
083 Weekly Review domain rework (ADR-0025)
084 Weekly Review three-pane shell
085 Weekly Review pane formatting
```

## Review Trends Board (086–091) — later superseded

A first earned-time-series board (candlesticks, pan/zoom, bucket inspection).
Superseded by the Trends Overhaul below (ADR-0028); kept here as the historical
record.

```
086 Earned time-series domain
087 Chart render primitives
088 Review Trends board shell
089 Trends interaction (pan/zoom/inspect)
090 Trends live reveal + fallback
091 Trends documentation
```

## Trends Overhaul (092–107)

Replaced the single candle chart with a four-frame earning-rhythm dashboard,
rendered via termui as a headless widget renderer spliced into Bubble Tea
(ADR-0027, ADR-0028).

```
092 Persistence: TrendsConfig + schema v7
093 termui seam + Buffer→ANSI adapter
094 Domain: line-chart reads
095 Domain: aux reads
096 Domain: earning feed
097 Render: line charts (bars + braille line)
098 Render: momentum noise
099 Render: prediction overlay
100 Render: custom aux (deviation + stacked bar)
101 Render: termui aux (gauges + rolling log)
102 TUI: teardown + two full-width charts
103 TUI: four-frame 2×2 grid + right column
104 TUI: toggle-menu cycling + live display
105 TUI: settings sub-panel (s) + persist
106 TUI: R1 responsiveness + empty fallbacks
107 Docs: reconcile + close the cascade
```

## Trends Overhaul V2 — chart QA corrections (108–114)

Corrected the four-frame dashboard: side-by-side line/bar bands, a project-mix
stacked bar with legend, and the removal of the quota-deviation widget
(ADR-0029), without changing schema.

```
108 Render: standalone completion-bar panel
109 Render: line reference grid + strip bars
110 TUI: side-by-side band layout
111 Remove quota-deviation widget end-to-end
112 Rename aux gauge label to Progress Bars
113 Stacked-bar legend + Last/This labels
114 Docs: reconcile + close the cascade
```
