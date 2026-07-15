package domain

// BoardColumn is a Task's position on the Task Board (ADR-0023). It is derived
// from the Task's Lifecycle state plus the In-Review marker — it is not itself
// persisted. The board is a presentation of existing Task state (CONTEXT.md:
// Task Board), so column identity lives here in the domain rather than being
// re-derived in the TUI.
type BoardColumn int

const (
	BoardToDo       BoardColumn = iota // LifecycleToDo.
	BoardInProgress                    // In Progress and not parked in review.
	BoardInReview                      // In Progress and parked in review (InReview).
	BoardDone                          // LifecycleDone.
	BoardNone                          // Abandoned — appears in no column.
)

// BoardColumn classifies a Task into its Task Board column (ADR-0023). In-Review
// is a marker layered on In Progress, so a Task with State == LifecycleInProgress
// splits by InReview; an Abandoned Task belongs to no column (BoardNone). Pure
// function of the Task's (State, InReview) — the TUI must not re-derive columns
// from those raw fields.
func (t Task) BoardColumn() BoardColumn {
	switch t.State {
	case LifecycleToDo:
		return BoardToDo
	case LifecycleInProgress:
		if t.InReview {
			return BoardInReview
		}
		return BoardInProgress
	case LifecycleDone:
		return BoardDone
	default: // LifecycleAbandoned
		return BoardNone
	}
}
