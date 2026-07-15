package domain

import "time"

// WeeklyReview summarizes the trailing seven days without mutating State. It is
// a read-only ritual view: no resets, no rollover, no recurring task mechanics.
type WeeklyReview struct {
	WindowStart time.Time
	WindowEnd   time.Time

	FinishedTasks []ReviewedTask
	// WeeklyGain is the window-scoped earning figure: the sum of Base Points plus
	// On-Time Bonus for Tasks finished inside the trailing-seven-day window. It is
	// distinct from the lifetime PointsEarned counter and never folds Wager net in.
	WeeklyGain int
	QuotaDays  []ReviewedQuotaDay

	WagersSettled []ReviewedWager
	WagersWon     int
	WagersLost    int
	WagerNet      int
}

// ReviewedTask is a Task completed inside the review window. Points is the frozen
// Base Points; Bonus is the On-Time Bonus paid on top (0 when the deadline was
// missed). Both flow into the window's WeeklyGain (ADR-0010).
type ReviewedTask struct {
	ID         int
	Title      string
	Points     int
	Bonus      int
	FinishedAt time.Time
}

// ReviewedQuotaDay is one local calendar day in the Review's trailing-seven-day
// quota ledger. HasRecord is false when no persisted quota-day result exists for
// that day, such as before quota was configured or for the still-open current day.
//
// Progress, Target, and Mode are carried through from the day's QuotaDayRecord so
// a renderer can show a mode-aware overshoot (Progress-Target as `+N pts` /
// `+N tasks`) without recomputing. Two kinds of day cannot show overshoot and a
// renderer must distinguish them to pick `--`: a day with no record (HasRecord
// false), and a pre-ADR-0025 record that predates overshoot storage. The latter
// is marked by Target == 0 (with empty Mode), since every post-bump record
// snapshots a validated Target >= 1. Overshoot is meaningful only when Met.
type ReviewedQuotaDay struct {
	Date           time.Time
	HasRecord      bool
	Met            bool
	PenaltyDebited int
	Progress       int
	Target         int
	Mode           QuotaMode
}

// ReviewedWager is a Wager settled inside the review window.
type ReviewedWager struct {
	TaskID     int
	TaskTitle  string
	Outcome    WagerOutcome
	Stake      int
	NetPoints  int
	ResolvedAt time.Time
}

// WeeklyReviewSummary computes the on-demand Weekly Review from stored data and
// the injected now. The trailing-seven-day window is inclusive at both ends:
// items at exactly now-7d and exactly now are included; future timestamps are not.
func (s *State) WeeklyReviewSummary(now time.Time) WeeklyReview {
	start := now.Add(-7 * 24 * time.Hour)
	r := WeeklyReview{WindowStart: start, WindowEnd: now}
	r.QuotaDays = s.weeklyReviewQuotaDays(now)

	for _, task := range s.Tasks {
		if task.FinishedAt != nil && inReviewWindow(*task.FinishedAt, start, now) {
			r.FinishedTasks = append(r.FinishedTasks, ReviewedTask{
				ID:         task.ID,
				Title:      task.Title,
				Points:     task.Points,
				Bonus:      task.OnTimeBonus,
				FinishedAt: *task.FinishedAt,
			})
			r.WeeklyGain += task.Points + task.OnTimeBonus
		}

		if task.Wager != nil && task.Wager.ResolvedAt != nil && inReviewWindow(*task.Wager.ResolvedAt, start, now) {
			net := -task.Wager.Stake
			if task.Wager.Outcome == WagerWon {
				net = task.Wager.Stake
				r.WagersWon++
			} else if task.Wager.Outcome == WagerLost {
				r.WagersLost++
			}
			r.WagersSettled = append(r.WagersSettled, ReviewedWager{
				TaskID:     task.ID,
				TaskTitle:  task.Title,
				Outcome:    task.Wager.Outcome,
				Stake:      task.Wager.Stake,
				NetPoints:  net,
				ResolvedAt: *task.Wager.ResolvedAt,
			})
			r.WagerNet += net
		}
	}

	return r
}

func (s *State) weeklyReviewQuotaDays(now time.Time) []ReviewedQuotaDay {
	endDay := quotaDate(now)
	startDay := endDay.AddDate(0, 0, -6)

	recordsByDay := make(map[time.Time]QuotaDayRecord)
	for _, record := range s.QuotaDayLog {
		day := quotaDateIn(record.Date, endDay.Location())
		if day.Before(startDay) || day.After(endDay) {
			continue
		}
		recordsByDay[day] = record
	}

	days := make([]ReviewedQuotaDay, 0, 7)
	for day := startDay; !day.After(endDay); day = day.AddDate(0, 0, 1) {
		entry := ReviewedQuotaDay{Date: day}
		if record, ok := recordsByDay[day]; ok {
			entry.HasRecord = true
			entry.Met = record.Met
			entry.PenaltyDebited = record.Penalty
			entry.Progress = record.Progress
			entry.Target = record.Target
			entry.Mode = record.Mode
		}
		days = append(days, entry)
	}
	return days
}

func inReviewWindow(t, start, end time.Time) bool {
	return !t.Before(start) && !t.After(end)
}
