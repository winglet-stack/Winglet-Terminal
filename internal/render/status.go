package render

import (
	"strings"

	"wingletterminal/internal/domain"
)

// PlainWagerTaskTitle renders the Task title text before styling. An active Time
// wager gets the economy challenge marker; Date and unstaked Tasks keep the title
// text unchanged.
func PlainWagerTaskTitle(title string, w *domain.Wager) string {
	if w == nil || !w.IsActive() || w.Kind != domain.WagerTime {
		return title
	}
	trimmed := strings.TrimLeft(title, " ")
	indent := len(title) - len(trimmed)
	if indent >= 3 {
		return strings.Repeat(" ", indent-3) + "★ " + trimmed
	}
	return "★ " + title
}

// WagerTaskTitle returns the title text and style for an open Task in compact
// lists. Active wagers use economy tones; unstaked or settled Tasks keep their
// identity tint. Closed Tasks should use ClosedTaskStyle instead.
func WagerTaskTitle(title string, w *domain.Wager, identity ANSI256) (string, ANSIStyle) {
	style := ANSIStyle{Foreground: identity}
	if w == nil || !w.IsActive() {
		return title, style
	}
	switch w.Kind {
	case domain.WagerTime:
		return PlainWagerTaskTitle(title, w), ANSIStyle{Foreground: FieldTone(FieldToneWager), Bold: true}
	case domain.WagerDate:
		return title, ANSIStyle{Foreground: FieldTone(FieldTonePoints), Bold: true}
	default:
		return title, style
	}
}

// PlainTaskStatusChip renders a Task lifecycle state as a colour-free chip for
// width calculation, tests, and non-colour front-ends.
func PlainTaskStatusChip(state domain.Lifecycle) string {
	return "[" + state.Label() + "]"
}

// TaskStatusChip returns the lifecycle chip text and its portable ANSI style.
func TaskStatusChip(state domain.Lifecycle) (string, ANSIStyle) {
	return PlainTaskStatusChip(state), TaskStatusStyle(state)
}

// BoardColumnTone returns the Task Board's column colour (ADR-0024). It is the
// single source for the board's four-column palette — To-Do blue, In-Progress
// orange, In-Review yellow, Done green — consumed by column headers, separators,
// and card title tints. It is deliberately a *separate* palette from the
// Status-chip tones in TaskStatusStyle: on the board In-Progress reads orange,
// while off the board an In Progress Status chip stays yellow everywhere else.
// The two never unify (ADR-0024); do not route board columns through
// TaskStatusStyle. Abandoned Tasks are off the board (BoardNone) and have no tone.
func BoardColumnTone(col domain.BoardColumn) ANSI256 {
	switch col {
	case domain.BoardToDo:
		return "39" // blue
	case domain.BoardInProgress:
		return "208" // orange
	case domain.BoardInReview:
		return "220" // yellow
	case domain.BoardDone:
		return "34" // green
	default:
		return "245"
	}
}

// TaskStatusStyle maps Task lifecycle states to their Overview status tones.
func TaskStatusStyle(state domain.Lifecycle) ANSIStyle {
	switch state {
	case domain.LifecycleToDo:
		return ANSIStyle{Foreground: "39"}
	case domain.LifecycleInProgress:
		return ANSIStyle{Foreground: "220"}
	case domain.LifecycleDone:
		return ANSIStyle{Foreground: "34"}
	case domain.LifecycleAbandoned:
		return ANSIStyle{Foreground: "244", Faint: true}
	default:
		return ANSIStyle{Foreground: "244", Faint: true}
	}
}
