package tui

import (
	"strings"

	"wingletterminal/internal/domain"
)

// wagerHint returns the legal keys for the placement form's current step. Esc
// cancels on the kind step and steps back on every later one.
func (m model) wagerHint() []string {
	switch m.wager.step {
	case wagerStepKind:
		return []string{"up/down: choose", "enter: next", "esc: cancel"}
	case wagerStepStake:
		return []string{"type a stake", "enter: next", "esc: back"}
	default: // wagerStepTarget
		if m.wager.kind == domain.WagerDate {
			return []string{"type DD-MM [HH:MM]", "enter: place", "esc: back"}
		}
		return []string{"type a target", "enter: place", "esc: back"}
	}
}

// renderHint shows only the currently-legal keys for the active screen (ADR-0006:
// the hint line reflects what works here, nothing more).
func (m model) renderHint(width int) string {
	var parts []string
	switch {
	case m.wager != nil:
		parts = m.wagerHint()
	case m.inputMode == inputProject:
		parts = []string{"type project", "tab: category", "enter: create", "esc: cancel"}
	case m.titleEditor != nil:
		parts = []string{"type title", "enter: save", "esc: cancel"}
	case m.deadlineEditor != nil:
		parts = []string{"type DD-MM [HH:MM]", "enter: save", "esc: cancel"}
	case m.inputMode == inputOnboard:
		parts = []string{"type a goal", "enter: create", "ctrl+c: quit"}
	case m.inputMode == inputNewGoal:
		parts = []string{"type a goal", "enter: create", "esc: cancel"}
	case m.inWorkspaceRoot():
		parts = m.workspaceHint(m.stack[len(m.stack)-1].goalID)
	case m.active == tabGoals:
		if m.goalHomeFocus == goalHomeFocusQuota {
			parts = []string{"left/h: goals", "m: configure", "1/2/3 or tab: switch", "q: quit"}
		} else {
			parts = []string{"up/down: move", "enter: open", "n: new goal", "right/l: quota", "1/2/3 or tab: switch", "q: quit"}
		}
	case m.active == tabReview:
		parts = m.reviewHint()
	default:
		parts = []string{"1/2/3 or tab: switch", "q: quit"}
	}
	return hintStyle.Width(width).Render(strings.Join(parts, mutedStyle.Render(" | ")))
}

// workspaceHint returns the legal keys for the active nested workspace tab.
func (m model) workspaceHint(goalID int) []string {
	switch m.wsTab {
	case wsOverview:
		return m.overviewHint(goalID)
	case wsCreate:
		return m.createHint()
	case wsBoard:
		return m.boardHint(goalID)
	default:
		return []string{"1/2/3/4 or tab: switch", "esc: back", "q: quit"}
	}
}

// boardHint advertises only the keys legal on the Board tab's current state
// (ADR-0006): plain cursor movement when disarmed, chip traversal/apply when a
// transition fly-out is armed, and a two-key answer while the reject confirm waits.
func (m model) boardHint(goalID int) []string {
	if m.boardRejectConfirm {
		return []string{"enter: confirm reset", "esc: cancel", "q: quit"}
	}
	if m.boardArmed {
		parts := []string{}
		if len(m.armedBoardChips(goalID)) > 1 {
			parts = append(parts, "left/right: choose")
		}
		return append(parts, "enter: apply", "up/down or esc: cancel", "q: quit")
	}
	parts := []string{"arrows: move"}
	if len(m.armedBoardChips(goalID)) > 0 {
		parts = append(parts, "enter: change")
	}
	return append(parts, "[/]: project", "1/2/3/4 or tab: switch", "esc: back", "q: quit")
}

// createHint lists the keys legal on the Create tab's current field. The typed flow
// owns the keyboard, so it advertises typing, Enter, Esc (step back), and Tab to
// leave, not the digit/letter tab shortcuts or `q`, which are field input here.
func (m model) createHint() []string {
	step := createProject
	if m.create != nil {
		step = m.create.step
	}
	switch step {
	case createProject:
		return []string{"up/down: project", "enter: select", "esc: overview", "tab: leave"}
	case createImportance, createComplexity:
		return []string{"1-5 or anchor", "enter: next", "esc: back", "tab: leave"}
	case createDeadline:
		return []string{"days 0-7 [HH:MM]", "enter: next", "esc: back", "tab: leave"}
	case createConfirm:
		return []string{"enter: create", "esc: back", "tab: leave"}
	default: // createTitle
		return []string{"type a title", "enter: next", "esc: project", "tab: leave"}
	}
}

// overviewHint offers Task navigation and the selected row's legal lifecycle
// transition(s) only when the Goal has Tasks, so an empty Overview does not
// advertise a move/open or an action it cannot do (ADR-0006).
func (m model) overviewHint(goalID int) []string {
	parts := []string{}
	rows := m.overviewRows(goalID, m.clock.Now())
	if len(rows) > 0 {
		parts = []string{"up/down: move"}
		if row, ok := selectedOverviewRow(rows, m.taskSel); ok {
			switch row.kind {
			case overviewProjectRow:
				if m.isProjectExpanded(row.project.ID) {
					parts = append(parts, "enter: collapse", "x: remove")
				} else {
					parts = append(parts, "enter: expand", "x: remove")
				}
			case overviewTaskRow:
				if m.isTaskInspectorExpanded(row.task.ID) {
					parts = append(parts, "enter: collapse")
				} else {
					parts = append(parts, "enter: inspect")
				}
			case overviewTaskInspectorRow:
				if row.inspectorField == taskInspectorState && len(taskStateTransitionOptions(row.task)) > 0 {
					if m.isTaskStateEditorExpanded(row.task.ID) {
						parts = append(parts, "left/right: choose", "enter: apply", "esc: cancel")
						break
					} else {
						parts = append(parts, "enter: edit state")
					}
				} else if row.inspectorField == taskInspectorDue {
					if reason := taskDeadlineLockReason(row.task); reason != "" {
						parts = append(parts, reason)
					} else {
						parts = append(parts, "enter: edit deadline")
					}
				} else if row.inspectorField == taskInspectorWager && taskCanToggleTimeWagerTimer(row.task) {
					if row.task.IsRunning() {
						parts = append(parts, "enter: pause")
					} else {
						parts = append(parts, "enter: resume")
					}
				} else if row.inspectorField == taskInspectorWager && taskCanSetWager(row.task) {
					parts = append(parts, "enter: set wager")
				}
				parts = append(parts, "esc: collapse")
			}
		}
	}
	return append(parts, "esc: back", "1/2/3/4 or tab: switch", "q: quit")
}
