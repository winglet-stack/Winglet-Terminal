package tui

import tea "github.com/charmbracelet/bubbletea"

const timeWagerBlockedNotice = "Finish, abandon, or settle your running time wager first."

// startTask starts this Task, autosaves, and arms the live ticker. The former
// global auto-pause rule is now scoped to Time wagers: no-wager and Date-wagered
// Tasks can run concurrently, but a second Time-wagered Task cannot enter In
// Progress while another Time-wagered Task is already In Progress.
func (m model) startTask(goalID, taskID int) (model, tea.Cmd) {
	task, ok := m.state.TaskByID(taskID)
	if !ok {
		return m, nil
	}
	if taskHasActiveTimeWager(task) {
		if _, occupied := m.state.InProgressTimeWagerTask(taskID); occupied {
			m.notice = timeWagerBlockedNotice
			m.noticeGoalID = goalID
			return m, nil
		}
	}
	if err := m.state.StartTask(taskID, m.clock); err != nil {
		return m, nil
	}
	m.notice = ""
	m.noticeGoalID = 0
	m.saveErr = m.save()
	return m, m.armTicker()
}

func (m model) toggleTimeWagerTimer(goalID, taskID int) (model, tea.Cmd) {
	task, ok := m.state.TaskByID(taskID)
	if !ok || !taskCanToggleTimeWagerTimer(task) {
		return m, nil
	}
	if task.IsRunning() {
		if err := m.state.PauseTask(taskID, m.clock); err != nil {
			return m, nil
		}
		m.notice = ""
		m.noticeGoalID = 0
		m.saveErr = m.save()
		return m, nil
	}
	if _, occupied := m.state.InProgressTimeWagerTask(taskID); occupied {
		m.notice = timeWagerBlockedNotice
		m.noticeGoalID = goalID
		return m, nil
	}
	if err := m.state.ResumeTask(taskID, m.clock); err != nil {
		return m, nil
	}
	m.notice = ""
	m.noticeGoalID = 0
	m.saveErr = m.save()
	return m, m.armTicker()
}
