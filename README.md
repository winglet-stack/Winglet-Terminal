# Winglet Terminal

**A portable, offline terminal task planner — strategic goals, computed urgency, a points economy, and self-wagers, in a single Go binary.**

Winglet Terminal is a keyboard-driven planning app that runs entirely in your
terminal. There is no account, no server, and no network: it is one executable
that keeps its state in a single JSON file beside itself, so the whole app fits
on a USB stick and travels with you. It treats planning less like a to-do list
and more like a game with rules — every task is scored, urgency is computed for
you, finishing on time pays a bonus, and you can wager your own points against
your own predictions.

<!-- Replace with a real screenshot of the running app (see docs/assets/). -->
![Winglet Terminal — Goals home](docs/assets/goals-home.png)

---

## Why it's different

Most task apps store a flat list and leave prioritisation to you. Winglet
Terminal has opinions, encoded as mechanics:

- **A real hierarchy.** Work lives under `Goal → Project → Task`. Goals are the
  categories *you* create; every Goal owns at least a default "General" Project;
  every Task belongs to exactly one Project.
- **Urgency is computed, not typed.** You never rate how urgent something is —
  that's gameable. You answer two questions at creation (**Importance** and
  **Complexity**), set a deadline inside a hard **7-day planning horizon**, and
  the app derives urgency from the deadline runway and complexity on a live
  green→red ramp.
- **A points economy.** Every Task is worth **Base Points** (Importance ×
  Complexity, frozen at creation). Finishing **by the deadline** pays an
  **On-Time Bonus** that scales with how tight the deadline was — miss it and the
  bonus is zero. Points aren't cosmetic: they're the stake for wagers and the
  fuel for your Daily Quota.
- **Self-wagers.** Opt in to stake points on beating your own predicted finish —
  an even-money "challenge yourself" layer, separate from the automatic bonus.
- **A Daily Quota.** An optional daily points target with a post-quota
  multiplier and miss penalties, so momentum compounds.
- **A live Eisenhower matrix.** Open Tasks plot on an Importance × Urgency
  coordinate graph (Do · Schedule · Delegate · Drop) that updates as deadlines
  tick down.

Everything is time-aware using **active intervals** (pause/resume), not
wall-clock — the timer only counts while you're actually working.

## Features

- **Goals home** — a global Goal table, the shared matrix, weekly review, and a
  Daily Quota hub.
- **Per-goal workspace** with four tabs:
  - **Overview** — a unified Project/Task grid with an inline Task Inspector for
    editing state, title, deadline, and wagers in place.
  - **Create** — a chat-style creation flow with a project picker, a live
    Open-tasks pane, and a mini-matrix.
  - **Board** — a project-scoped Kanban (To-Do · In-Progress · In-Review · Done)
    with a 2D cursor and inline state transitions.
  - **Analytics** — a matrix-first view with progress and completion totals.
- **Weekly Review** — a trailing-seven-day report across three scrollable panes
  (Completed · Daily Quota · Wagers) plus a **Trends** dashboard: a four-frame
  earning-rhythm view of your Daily and Weekly payout and completion rhythm.
- **Scriptable CLI** — when stdin is piped or non-interactive, the same binary
  exposes subcommands for goals and tasks, so you can automate from scripts.

See [`docs/SHIPPED.md`](docs/SHIPPED.md) for the full delivery history (~114
slices across ~22 cascades).

<!-- Replace with real screenshots (see docs/assets/). -->
![The live Eisenhower matrix](docs/assets/matrix.png)
![The Trends dashboard](docs/assets/trends.png)

## Setup

### Prerequisites

- [Go **1.26**](https://go.dev/dl/) or newer.
- A terminal that supports ANSI colour (Windows Terminal, iTerm2, most modern
  terminals). Truecolor is used when available and degrades gracefully.

### Build from source

```sh
git clone https://github.com/winglet-stack/Winglet-Terminal.git
cd Winglet-Terminal
go build -o winglet-terminal .
```

On Windows:

```powershell
go build -o winglet-terminal.exe .
```

This produces a single self-contained executable. Move it wherever you like —
it has no external runtime dependencies.

### Run

```sh
./winglet-terminal            # full-screen TUI when stdin is a terminal
./winglet-terminal goal list  # scriptable CLI when piped / non-interactive
```

On first run the app onboards you by creating your first Goal. State is written
to `winglet-terminal-data.json` in the **same directory as the executable**, so
put the binary in its own folder (or on a USB stick) and the data travels with
it.

## Usage

### Interactive TUI

Launch with no arguments in a real terminal. Navigation is entirely
keyboard-driven; the footer always shows the keys that work in the current
context.

Common keys:

| Key | Action |
|-----|--------|
| `1` `2` `3` / `Tab` | Switch top-level views (Goals · Matrix · Review) |
| `↑` `↓` | Move the cursor |
| `Enter` | Open / expand / confirm |
| `n` | New goal (from Goals home) |
| Inside a Goal: `1`–`4` / `Tab` | Overview · Create · Board · Analytics |
| `Esc` | Back / cancel |
| `q` | Quit |

Task creation asks just two questions — **Importance** and **Complexity**
(1–5) — then a relative deadline (`in N days`, 0–7, optional `HH:MM`). Urgency,
Base Points, and the On-Time Bonus potential are computed for you.

### Scriptable CLI

When stdin is not a terminal (piped, redirected, or in CI), the same binary is a
scriptable CLI:

```sh
winglet-terminal goal list
winglet-terminal goal add "Get fit"
winglet-terminal task list
winglet-terminal task add <goalID> "Draft the plan"
winglet-terminal task due <taskID> <daysFromNow 0-7> [HH:MM]
winglet-terminal task start|pause|resume|finish|abandon <taskID>
winglet-terminal task show <taskID>
winglet-terminal task matrix
winglet-terminal review
winglet-terminal task wager time <taskID> <stake> <duration e.g. 30m>
winglet-terminal task wager date <taskID> <stake> <YYYY-MM-DD>
```

## Data & portability

- All state lives in **one JSON file**, `winglet-terminal-data.json`, next to the
  executable.
- Writes are atomic (write-to-temp-then-rename), so a crash mid-save won't
  corrupt your data.
- The schema is versioned and migrated forward automatically on load.
- Back it up by copying the file. Move the app by moving the binary and the JSON
  together.

## Architecture

Winglet Terminal is a small, layered Go program with a UI-agnostic core:

- `internal/domain` — pure, I/O-free domain logic and types (the rules).
- `internal/storage` — JSON persistence beside the executable.
- `internal/render` — pure, I/O-free presentation helpers (charts, tables,
  colour).
- `internal/matrix` — the Eisenhower coordinate/quadrant model, single-sourced.
- `internal/tui` — the persistent Bubble Tea front-end.
- `main.go` — the entrypoint that routes between the TUI and the scriptable CLI.

The design decisions behind all of this are recorded as ADRs:

- [`CONTEXT.md`](CONTEXT.md) — the ubiquitous language / glossary.
- [`Requirements.md`](Requirements.md) — the build spec.
- [`docs/adr/`](docs/adr/) — 29 architecture decision records.
- [`docs/SHIPPED.md`](docs/SHIPPED.md) — the full delivery history.

## Tech stack

Go 1.26 · [Bubble Tea](https://github.com/charmbracelet/bubbletea) ·
[Lipgloss](https://github.com/charmbracelet/lipgloss) ·
[Bubbles](https://github.com/charmbracelet/bubbles) ·
[termui](https://github.com/gizak/termui) (headless widget rendering for Trends)
· JSON persistence · `golang.org/x/term`.

## License

[MIT](LICENSE) © 2026 Florian Ulrich Pecher
