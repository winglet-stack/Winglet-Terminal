# 0027 — termui as a headless widget renderer for Trends

Status: Accepted
Date: 2026-07-05
Feature: Trends Overhaul (PRD `Reference/Trends-Overhaul/Trends-Overhaul-PRD.md`)
Related: ADR-0028 (four-frame dashboard layout, removed chart features, schema v7)

## Context

The Trends Overhaul (2026-07-05 grilling) rebuilds the Review→Trends body as a
four-frame dashboard modeled on the **blessed-contrib** widget set (line chart,
sparkline, stacked bar, progress gauges, log). blessed-contrib is a **Node.js**
library; Winglet Terminal is **Go + Bubble Tea**, shipped as a **single portable,
offline binary** (ADR-0003). A Node library cannot be imported into the Go binary,
and rewriting the frontend in Node would break the single-binary / USB / offline
promise.

`github.com/gizak/termui/v3` is a **pure-Go** library that offers the same widget
inventory (`Plot`, `BarChart`, `StackedBarChart`, `Sparkline`, `PieChart`,
`Gauge`, `List`). But termui is a *complete competing TUI framework* built on
`termbox-go`: it owns the terminal (raw mode, alt-screen, input loop) via
`ui.Init()` / `ui.Render()`. Two frameworks cannot both own the terminal in one
process, and Bubble Tea's model is "render to a **string** each frame."

## Decision

Adopt termui as a **headless widget renderer**, never as a framework.

- termui widgets implement `Draw(*Buffer)`, which is **backend-independent**
  (verified in `render.go`: termbox coupling lives only in `ui.Render`/`ui.Init`).
- Trends renders each widget into an off-screen `ui.NewBuffer(image.Rect(...))`,
  then translates `Buffer.CellMap` cells (`Style{Fg,Bg,Modifier}`) into the
  existing ANSI-256 escapes (`internal/render` `ansiWrap`), assembling a string
  spliced into Bubble Tea's `View()`.
- **`ui.Init()` and `ui.Render()` are never called.** termbox is compiled in but
  never executed — no runtime terminal ownership, no Windows backend risk to the
  portable promise.
- Color map: termui `Color n` → `38;5;n`; `ColorClear` (−1) → default; termui
  `Modifier` bold/underline mapped to our `ANSIStyle`.

Widgets that termui **cannot** express are hand-rolled on the existing
`internal/render` grid primitives:

- **Diverging quota Sparkline** — termui's `Sparkline` is unipolar (bars up only);
  the design needs blue-up / red-down around a midline.
- **Per-segment Stacked Bar** — termui's `StackedBarChart` colors by *stack level*,
  not per-project segment (to be re-verified in implementation grilling; custom if
  confirmed).

## Alternatives considered

- **Rewrite Trends (or the TUI) in Node/blessed-contrib.** Rejected: breaks the
  single-Go-binary, offline, portable promise; forces a Node runtime onto the USB
  stick; splits the app across two languages.
- **Run termui as the framework for Trends.** Rejected: termui and Bubble Tea
  cannot both own the terminal; `termbox-go` is effectively unmaintained.
- **`NimbleMarkets/ntcharts` (Bubble-Tea-native).** Rejected as sole engine: covers
  only line/sparkline/bar/scatter — no gauge/pie/log, and no stacked bar — so we
  would hand-roll most aux widgets anyway with less widget reuse than termui.
- **Reproduce every widget on our own grid (no termui).** Viable but more code;
  termui's `Plot`/`Gauge`/`List` draw code is worth reusing headlessly.

## Consequences

- `termbox-go` becomes a compiled-in, never-executed dependency (accepted dead
  weight). Its unmaintained status is irrelevant while `Init` is never called.
- We own a small, tested `Buffer→ANSI` adapter + color/modifier map in
  `internal/render`.
- blessed-contrib / termui remain a **visual reference**; `package.json` +
  `node_modules/` are throwaway scaffolding and are **gitignored**, never shipped.
- This extends ADR-0003's rendering stance for the Trends tab only; the rest of
  the TUI stays pure Bubble Tea string rendering.
