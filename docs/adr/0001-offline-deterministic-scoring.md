# 0001 — Offline, deterministic Likert scoring (no NLP/LLM)

Status: Accepted
Date: 2026-06-28

## Context

Tasks are scored on two Eisenhower axes (Urgency, Importance). The Requirements
say the user answers "in written english or in numbers." That phrasing could
imply free-form natural-language input that the app interprets into scores.

A hard product constraint is that Winglet Terminal must be **completely portable
and self-contained** — runnable from a USB stick, offline, with no external
services.

## Decision

The Questionnaire is a **fixed set of Likert questions**. Each answer is a
verbal anchor *or* its integer on a fixed 1–5 scale (e.g. `none=1, low=2,
some=3, high=4, critical=5`). Answers map to driver scores **deterministically**
via a static lookup. No NLP, no embedded ML model, no network calls.

## Alternatives considered

- **Free-form NL interpreted by an LLM/NLP engine.** Most expressive, but
  requires either a bundled model (large, heavy, breaks "runs from a USB") or a
  network API (breaks offline/self-contained). Rejected.
- **Direct numeric entry only.** Trivial to build but discards the guided,
  principled value-elicitation that is core to the product's strategic framing.
  Rejected as the primary path (numbers are still accepted as anchor shorthand).

## Consequences

- Scoring is reproducible, explainable, and testable with no infrastructure.
- The app stays a single self-contained artifact with zero runtime dependencies
  on models or services.
- Expressiveness is bounded by the fixed question set; richer elicitation means
  editing the question set, not adding intelligence.
- "Written english" is honored as typing the anchor word, not free prose.
