# 0010 — Points = frozen base + on-time tightness bonus

Status: Accepted (revises ADR-0004)
Date: 2026-06-29

## Context

ADR-0004 set `points = (Importance×2 + Urgency) × Effort`, locked at creation,
and deliberately leaned on Importance to avoid rewarding firefighting. Two things
changed:

1. Urgency is now derived from the *user-chosen* Deadline (ADR-0009). Keeping it
   in the Points formula would let a user farm points by always picking "due
   today" — reintroducing exactly the firefighting incentive ADR-0004 fought.
2. The product's primary goal is now **gamification**, and the user explicitly
   wants to *reward picking tight, adequate deadlines* — but only when they are
   actually met. Rewarding the deadline *promise* at creation is hollow and
   farmable; rewarding *on-time delivery* of a tight deadline is not.

## Decision

Points have two parts:

- **Base Points = `Importance × Complexity`**, assigned and **frozen at
  creation**. No Urgency term, so the reward cannot be farmed via the Deadline.
  (Effort is renamed Complexity; the lean-on-strategic-value intent of ADR-0004
  is preserved.)
- **On-Time Bonus**, paid **on completion** only when the Task is finished by its
  Scheduled Deadline. It scales with how *tight yet adequate* the chosen deadline
  was: tightness peaks when the deadline sits at the Complexity's trigger floor
  (the tightest realistic runway from ADR-0009), tapers to 0 at a 7-day deadline,
  and can reach **+100%** of Base Points. A missed deadline pays **no** bonus.

Reference instantiation (coefficients tunable):
`tightness = clamp((7 − chosenDays) / (7 − floor), 0..1)`,
`bonus = round(Importance × Complexity × tightness)` if finished on time, else 0.

The opt-in, *staked* Wager (ADR-0005) is retained unchanged as the higher-stakes
"challenge yourself" layer that rewards beating your own predicted finish; the
On-Time Bonus is the always-on, unstaked baseline.

## Alternatives considered

- **Keep Urgency in Points.** Simple continuity, but farmable by tight deadlines
  — reintroduces firefighting. Rejected.
- **Fixed neutral urgency constant in Points.** Removes the gaming channel but
  rewards nothing about deadline discipline — misses the gamification goal.
  Rejected.
- **Bake a deadline "fit" factor into frozen creation Points.** Rewards the
  promise, not delivery; partly farmable. Rejected in favour of a
  completion-gated bonus.

## Consequences

- Deadline discipline becomes the marquee scoring lever, but only delivered
  discipline pays — over-promising an impossible deadline forfeits the bonus and
  is self-defeating (the adequacy guard is automatic).
- **Accepted risk:** bonus-chasing can push users toward floor-tight deadlines,
  birthing many Tasks at "high" urgency and flooding the matrix's "Do" quadrant.
  Counterweights (missed-deadline forfeiture, the soft Daily Load warning) make
  it self-correcting; we accept it for now and will revisit if "Do" floods in
  practice rather than adding a guard pre-emptively.
- Completion logic must compare finish time to the Deadline and compute the bonus
  from creation-time Complexity and the originally chosen runway.
- The bonus ceiling and tightness curve are tunable constants, not fixed here.
