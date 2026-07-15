# 0003 — Stack: Go + Bubble Tea + JSON, single portable binary

Status: Accepted
Date: 2026-06-28

## Context

Winglet Terminal must be **completely portable and self-contained**: runnable
from a USB stick, offline, no installer, with all data travelling alongside the
app. It is a console application with a live Eisenhower-matrix view, a guided
questionnaire, and game-like points/wager logic. Primary dev/target OS is
Windows, but cross-platform is desirable.

## Decision

- **Language: Go.** `go build` yields a single static binary with no runtime or
  installer; cross-compilation to Windows/macOS/Linux is trivial. This is the
  cleanest answer to "runs from a USB, self-contained, offline."
- **Console UI: Bubble Tea + Lipgloss + Bubbles.** Elm-style TUI framework for
  the screens (questionnaire, sorted lists, matrix); Lipgloss for styling/layout
  of the four-quadrant grid; Bubbles for prebuilt inputs/lists/tables. A plain
  line-based REPL is an acceptable bootstrap; the domain layer is UI-agnostic.
- **Persistence: a single JSON file beside the executable.** Stored at a path
  *relative to the binary* so data travels on the USB. Human-readable, zero
  native dependencies.
- **Clock injected behind an interface** (not raw `time.Now()`), required for
  the computed-urgency model (ADR-0002) and to keep scoring testable.

## Alternatives considered

- **Rust + ratatui** — equally portable single binary, excellent UI, stronger
  guarantees; steeper build/ramp for this scope. Rejected for velocity.
- **Python + Textual/Rich** — fastest to write, but "self-contained" requires
  PyInstaller bundling → large, OS-specific, fragile artifacts. Rejected on the
  core portability constraint.
- **C#/.NET + Spectre.Console** — single-file self-contained publish works, but
  the artifact is larger and self-extracts at runtime. Rejected.
- **SQLite for persistence** — viable single-file store; pure-Go driver
  (`modernc.org/sqlite`) keeps one binary. Deferred: JSON is sufficient for
  personal weekly-task volumes; SQLite is the documented upgrade path if
  querying/scale demand it.

## Consequences

- One artifact, zero install, offline by construction; data is portable with the
  app via a relative path.
- Domain logic (scoring, points, wagers) is pure Go, highly testable.
- JSON means the whole dataset is loaded/saved in memory — fine at personal
  scale; revisit (SQLite) only if data grows large or needs rich queries.
- The data-file location strategy must handle "run from read-only media" and
  "current working directory differs from binary location" carefully.
