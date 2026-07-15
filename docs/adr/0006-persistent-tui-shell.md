# 0006 — Persistent TUI shell: full-screen, autosaving, CLI-as-fallback

Status: Accepted
Date: 2026-06-29

## Context

Through Issues 001–010 the domain shipped complete, but the executable is still a
one-command-at-a-time CLI: a process runs, prints or briefly prompts, then exits.
The next major slice turns this into an always-open, keyboard-driven console app
(Bubble Tea). An early design sketch sets the target and includes the
line *"should look like a real terminal, shouldn't redraw after input"* — which is
in tension with two other requirements: a **live stopwatch** for the active Task
(must repaint on a timer with no input) and a **multi-column goal layout** (needs
full-screen cursor positioning). The standing portability constraint also says
"save on quit", but the app runs from removable media that can be physically
yanked mid-session.

## Decision

- **Full-screen TUI with stable panes — not append-only scrollback.** The
  "terminal feel" comes from *aesthetics* (monospace alignment, box-drawing, a
  persistent status bar, muted colors), not from giving up the alternate screen.
  "Shouldn't redraw after input" is honored as *"panes hold position and don't
  tear or reflow jarringly"*, not *"never repaint"*. This is the only model that
  supports a live timer and the (later) colored goal columns.
- **Autosave after every mutation, plus a capped save on quit.** Every real state
  change (create, lifecycle transition, due-date edit, wager) funnels through the
  existing `commitState` seam (which caps open work intervals) and persists
  immediately. The once-a-second timer tick is **not** a mutation and does not
  save (see ADR-0007), so removable media is not hammered. Worst-case loss on a
  yanked stick is the current open interval's few seconds — the same exposure the
  CLI already had.
- **The TUI becomes the no-args default; the existing CLI is frozen as a
  fallback.** `winglet-terminal` with no args **and an interactive TTY** launches
  the TUI; no args with a piped/non-TTY stdout prints status + usage (today's
  behavior). Every existing subcommand keeps working unchanged. The CLI is the
  stable, scriptable "API"; the TUI is the daily driver. No new CLI verbs are
  added for TUI-era features.
- **Pure formatters move to `internal/render`.** The CLI's I/O-free string
  helpers (balance, elapsed, wager, etc.) are extracted into a presentation
  package imported by both `main` (CLI) and `internal/tui`. It imports `domain`;
  `domain` imports no UI package (ADR-0003's dependency arrow is preserved).

## Alternatives considered

- **Append-only REPL.** Genuinely "terminal-like" and simplest, but it kills the
  live timer and the goal-column layout — the heart of the new vision. Rejected.
- **Save on quit only.** Simplest persistence, but a pulled stick or crash loses
  the whole session and makes a "saved" indicator meaningless. Rejected for
  removable media.
- **TUI replaces the CLI entirely.** Cleaner mental model, but loses scriptability
  and any fallback when the terminal can't enter raw mode. Rejected.

## Consequences

- One Bubble Tea program owns the session; views are projections over the same
  in-memory `State`, saved through one seam.
- The save indicator is meaningful: `saved ✓` means the last action is durable.
- Two front-ends share `internal/render`; the domain stays UI-agnostic.
- A TTY guard is required so redirected/headless invocations don't hang.
