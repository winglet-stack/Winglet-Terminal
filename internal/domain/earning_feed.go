package domain

import (
	"sort"
	"strconv"
	"time"
)

// EarningEventKind identifies the source of one Rolling Log feed entry.
type EarningEventKind int

const (
	EventCompletion EarningEventKind = iota
	EventQuotaMet
	EventPenalty
)

// EarningEvent is one read-only earning feed entry for Review Trends.
type EarningEvent struct {
	At      time.Time
	Kind    EarningEventKind
	Title   string
	Points  int
	Project string
	Hue     string
}

type earningFeedFinish struct {
	at         time.Time
	gross      int
	task       Task
	project    Project
	hasProject bool
}

// EarningFeed returns the newest earning events, ordered oldest to newest. The
// quota-met event is reconstructed from finishes and quota targets; it is not a
// persisted timestamp.
func (s *State) EarningFeed(now time.Time, limit int) []EarningEvent {
	if limit <= 0 {
		return nil
	}

	loc := now.Location()
	now = now.In(loc)
	finishes := s.earningFeedFinishes(now)
	projectHues := s.earningProjectHues()

	var events []EarningEvent
	for _, finish := range finishes {
		event := EarningEvent{
			At:     finish.at,
			Kind:   EventCompletion,
			Title:  finish.task.Title,
			Points: finish.gross,
		}
		if finish.hasProject {
			event.Project = finish.project.Name
			event.Hue = projectHues[finish.project.ID]
		}
		events = append(events, event)
	}

	for _, record := range s.QuotaDayLog {
		if record.Penalty <= 0 {
			continue
		}
		day := quotaDateIn(record.Date, loc)
		at := time.Date(day.Year(), day.Month(), day.Day(), 23, 59, 0, 0, loc)
		if at.After(now) {
			continue
		}
		events = append(events, EarningEvent{
			At:     at,
			Kind:   EventPenalty,
			Points: record.Penalty,
		})
	}

	for _, event := range s.earningQuotaMetEvents(now, finishes) {
		events = append(events, event)
	}

	sort.SliceStable(events, func(i, j int) bool {
		if events[i].At.Equal(events[j].At) {
			return events[i].Kind < events[j].Kind
		}
		return events[i].At.Before(events[j].At)
	})
	if len(events) > limit {
		events = events[len(events)-limit:]
	}
	return events
}

func (s *State) earningFeedFinishes(now time.Time) []earningFeedFinish {
	loc := now.Location()
	projects := make(map[int]Project, len(s.Projects))
	for _, project := range s.Projects {
		projects[project.ID] = project
	}

	var finishes []earningFeedFinish
	for _, task := range s.Tasks {
		if task.FinishedAt == nil {
			continue
		}
		at := task.FinishedAt.In(loc)
		if at.After(now) {
			continue
		}
		project, ok := projects[task.ProjectID]
		finishes = append(finishes, earningFeedFinish{
			at:         at,
			gross:      task.Points + task.OnTimeBonus,
			task:       task,
			project:    project,
			hasProject: ok,
		})
	}
	sort.SliceStable(finishes, func(i, j int) bool { return finishes[i].at.Before(finishes[j].at) })
	return finishes
}

func (s *State) earningQuotaMetEvents(now time.Time, finishes []earningFeedFinish) []EarningEvent {
	loc := now.Location()
	today := quotaDate(now)
	seen := make(map[int64]bool)

	var events []EarningEvent
	for _, record := range s.QuotaDayLog {
		if !record.Met || record.Target < 1 || !validQuotaMode(record.Mode) {
			continue
		}
		day := quotaDateIn(record.Date, loc)
		if day.After(today) {
			continue
		}
		seen[day.Unix()] = true
		if at, ok := earningQuotaMetAt(finishesForQuotaDay(finishes, day), record.Target, record.Mode); ok && !at.After(now) {
			events = append(events, EarningEvent{At: at, Kind: EventQuotaMet})
		}
	}

	if s.DailyQuotaConfig.Enabled &&
		s.DailyQuotaConfig.Target >= 1 &&
		validQuotaMode(s.DailyQuotaConfig.Mode) &&
		s.DailyQuotaDay.Met &&
		!s.DailyQuotaDay.Date.IsZero() &&
		sameQuotaDate(s.DailyQuotaDay.Date, today) &&
		!seen[today.Unix()] {
		if at, ok := earningQuotaMetAt(finishesForQuotaDay(finishes, today), s.DailyQuotaConfig.Target, s.DailyQuotaConfig.Mode); ok {
			events = append(events, EarningEvent{At: at, Kind: EventQuotaMet})
		}
	}

	return events
}

func finishesForQuotaDay(finishes []earningFeedFinish, day time.Time) []earningFeedFinish {
	dayEnd := day.AddDate(0, 0, 1)
	var out []earningFeedFinish
	for _, finish := range finishes {
		at := finish.at.In(day.Location())
		if !at.Before(day) && at.Before(dayEnd) {
			finish.at = at
			out = append(out, finish)
		}
	}
	return out
}

func earningQuotaMetAt(finishes []earningFeedFinish, target int, mode QuotaMode) (time.Time, bool) {
	if target < 1 {
		return time.Time{}, false
	}
	running := 0
	for i, finish := range finishes {
		switch mode {
		case QuotaModePoints:
			running += finish.gross
			if running >= target {
				return finish.at, true
			}
		case QuotaModeTaskCount:
			if i+1 >= target {
				return finish.at, true
			}
		default:
			return time.Time{}, false
		}
	}
	return time.Time{}, false
}

func (s *State) earningProjectHues() map[int]string {
	hues := make(map[int]string, len(s.Projects))
	categoryIndex := map[string]int{}
	for _, project := range s.Projects {
		key := project.Category
		if key == "" {
			key = "project:" + strconv.Itoa(project.ID)
		}
		index, ok := categoryIndex[key]
		if !ok {
			index = len(categoryIndex)
			categoryIndex[key] = index
		}
		hues[project.ID] = trendsIdentityHue(index)
	}
	return hues
}
