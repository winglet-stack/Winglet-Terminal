package tui

import (
	"time"

	"wingletterminal/internal/domain"
	"wingletterminal/internal/render"
)

func taskDueTime(t domain.Task, now time.Time) string {
	return dueTime(t.DueDate, t.EffectiveUrgency(now), now)
}

func dueTime(due *time.Time, urgency float64, now time.Time) string {
	return colorStyle(render.DueTone(urgency, isOverdue(due, now))).Render(render.TimeLeft(due, now))
}

func plainDueTime(due *time.Time, now time.Time) string {
	return render.TimeLeft(due, now)
}

func isOverdue(due *time.Time, now time.Time) bool {
	return due != nil && now.After(*due)
}

func (m model) projectMostUrgentDue(projectID int, now time.Time) (*time.Time, float64, bool) {
	var bestDue *time.Time
	var bestUrgency float64
	found := false
	for _, t := range m.state.ListTasks() {
		if t.ProjectID != projectID || isClosedTask(t) || t.DueDate == nil {
			continue
		}
		urgency := t.EffectiveUrgency(now)
		if !found || urgency > bestUrgency {
			due := *t.DueDate
			bestDue = &due
			bestUrgency = urgency
			found = true
		}
	}
	return bestDue, bestUrgency, found
}
