# 0013 - Deadline single revision

Status: Accepted (amends ADR-0011)
Date: 2026-06-29

## Context

ADR-0011 made every Task's Scheduled Deadline mandatory, relative at entry, and
anchored to a concrete instant inside the hard 0-7 day Planning Horizon. ADR-0010
then made the On-Time Bonus pay only when a Task is finished by its Scheduled
Deadline.

That scoring model needs the deadline to remain an honest commitment. If a user
can repeatedly push the deadline out after seeing that a Task is at risk, the
bonus becomes easy to protect without actually delivering on the original plan.

## Decision

A Task's Scheduled Deadline may be re-anchored at most once after creation.

Creation does not consume the revision. The first later deadline change succeeds
if the new anchored deadline is still inside the 0-7 day Planning Horizon, then
records that the Task's deadline has been revised. Any later deadline change is
refused and leaves the Task unchanged.

The rule is stored on the Task as `DeadlineRevised`. Legacy Tasks that do not
carry the field load as unrevised.

## Alternatives considered

- **Unlimited deadline edits.** Flexible, but it lets the user keep moving the
  target to preserve the On-Time Bonus. That undermines the anti-gaming logic
  behind both ADR-0011's bounded deadline and ADR-0010's frozen scoring model.
  Rejected.

## Consequences

- A mistaken deadline can be corrected once without abandoning the Task.
- Repeated re-anchoring is blocked in the domain, so all UI and CLI paths share
  the same rule.
- Importance, Complexity, and Base Points remain frozen; fixing a wrong score
  still means abandoning and recreating the Task.
