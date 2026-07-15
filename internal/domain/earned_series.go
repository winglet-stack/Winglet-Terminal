package domain

import (
	"sort"
	"time"
)

// EarnedAnchor is one honest sample the line renderer must pin exactly.
type EarnedAnchor struct {
	At         time.Time
	Cumulative int
}

// EarnedIntraday is today's local half-hour earning line source.
type EarnedIntraday struct {
	HasData    bool
	DayStart   time.Time
	Now        time.Time
	Anchors    []EarnedAnchor
	SlotCounts [48]int
	Volatility float64
	Target     int
}

// EarnedWeekStamps is this ISO week's earning line source, with either a
// week-relative cumulative Y value or a day-relative sawtooth Y value.
type EarnedWeekStamps struct {
	HasData    bool
	WeekStart  time.Time
	Now        time.Time
	Cumulative bool
	Anchors    []EarnedAnchor
	DayCounts  [7]int
	Volatility float64
}

// isoWeekStart returns local Monday 00:00 of t's ISO week, in t's location. It
// builds on quotaDate (midnight local) and steps (weekday+6)%7 days back to
// Monday, avoiding a dependency on ISOWeek() so the boundary math is explicit at
// month and year edges.
func isoWeekStart(t time.Time) time.Time {
	day := quotaDate(t)
	offset := (int(day.Weekday()) + 6) % 7 // days since Monday (Sun=6, Mon=0)
	return day.AddDate(0, 0, -offset)
}

type earnedFinish struct {
	at    time.Time
	gross int
}

// EarnedIntraday returns today's read-only gross earning curve. Anchors include
// local half-hour boundaries up to now, today's completion instants up to now,
// and a live now terminus.
func (s *State) EarnedIntraday(now time.Time) EarnedIntraday {
	loc := now.Location()
	now = now.In(loc)
	dayStart := quotaDate(now)
	dayEnd := dayStart.AddDate(0, 0, 1)

	res := EarnedIntraday{DayStart: dayStart, Now: now}
	if s.DailyQuotaConfig.Enabled && s.DailyQuotaConfig.Target > 0 {
		res.Target = s.DailyQuotaConfig.Target
	}

	finishes, hasData := s.earnedFinishesUntil(now)
	if !hasData {
		return res
	}
	res.HasData = true

	var today []earnedFinish
	for _, f := range finishes {
		at := f.at.In(loc)
		if at.Before(dayStart) || !at.Before(dayEnd) {
			continue
		}
		f.at = at
		today = append(today, f)

		slot := int(at.Sub(dayStart) / (30 * time.Minute))
		if slot >= 0 && slot < len(res.SlotCounts) {
			res.SlotCounts[slot]++
		}
	}
	sort.Slice(today, func(i, j int) bool { return today[i].at.Before(today[j].at) })

	res.Volatility = meanLastGross(today, 5)

	var anchorTimes []time.Time
	for slot := 0; slot < 48; slot++ {
		at := dayStart.Add(time.Duration(slot) * 30 * time.Minute)
		if at.After(now) {
			break
		}
		anchorTimes = append(anchorTimes, at)
	}
	for _, f := range today {
		anchorTimes = append(anchorTimes, f.at)
	}
	anchorTimes = append(anchorTimes, now)

	res.Anchors = earnedAnchors(anchorTimes, today, true)
	return res
}

// EarnedWeekStamps returns this ISO week's read-only gross earning curve.
// Anchors include local noon and next-midnight stamps, completion instants up to
// now, and a live now terminus.
func (s *State) EarnedWeekStamps(now time.Time, cumulative bool) EarnedWeekStamps {
	loc := now.Location()
	now = now.In(loc)
	weekStart := isoWeekStart(now)
	weekEnd := weekStart.AddDate(0, 0, 7)

	res := EarnedWeekStamps{
		WeekStart:  weekStart,
		Now:        now,
		Cumulative: cumulative,
	}

	finishes, hasData := s.earnedFinishesUntil(now)
	if !hasData {
		return res
	}
	res.HasData = true

	var week []earnedFinish
	var dailyTotals [7]int
	for _, f := range finishes {
		at := f.at.In(loc)
		if at.Before(weekStart) || !at.Before(weekEnd) {
			continue
		}
		f.at = at
		week = append(week, f)

		dayIdx := int(quotaDate(at).Sub(weekStart) / (24 * time.Hour))
		if dayIdx >= 0 && dayIdx < 7 {
			res.DayCounts[dayIdx]++
			dailyTotals[dayIdx] += f.gross
		}
	}
	sort.Slice(week, func(i, j int) bool { return week[i].at.Before(week[j].at) })

	res.Volatility = meanLastDailyTotals(dailyTotals, res.DayCounts, 5)

	var anchorTimes []time.Time
	for day := 0; day < 7; day++ {
		dayStart := weekStart.AddDate(0, 0, day)
		noon := dayStart.Add(12 * time.Hour)
		if !noon.After(now) {
			anchorTimes = append(anchorTimes, noon)
		}
		nextMidnight := dayStart.AddDate(0, 0, 1)
		if !nextMidnight.After(now) {
			anchorTimes = append(anchorTimes, nextMidnight)
		}
	}
	for _, f := range week {
		anchorTimes = append(anchorTimes, f.at)
	}
	anchorTimes = append(anchorTimes, now)

	res.Anchors = earnedAnchors(anchorTimes, week, cumulative)
	return res
}

func (s *State) earnedFinishesUntil(now time.Time) ([]earnedFinish, bool) {
	var finishes []earnedFinish
	for _, task := range s.Tasks {
		if task.FinishedAt == nil || task.FinishedAt.After(now) {
			continue
		}
		finishes = append(finishes, earnedFinish{
			at:    *task.FinishedAt,
			gross: task.Points + task.OnTimeBonus,
		})
	}
	if len(finishes) == 0 {
		return nil, false
	}
	sort.Slice(finishes, func(i, j int) bool { return finishes[i].at.Before(finishes[j].at) })
	return finishes, true
}

func earnedAnchors(times []time.Time, finishes []earnedFinish, cumulative bool) []EarnedAnchor {
	if len(times) == 0 {
		return nil
	}
	sort.Slice(times, func(i, j int) bool { return times[i].Before(times[j]) })

	unique := make([]time.Time, 0, len(times))
	for _, at := range times {
		if len(unique) == 0 || !at.Equal(unique[len(unique)-1]) {
			unique = append(unique, at)
		}
	}

	anchors := make([]EarnedAnchor, 0, len(unique))
	for _, at := range unique {
		anchors = append(anchors, EarnedAnchor{
			At:         at,
			Cumulative: earnedCumulativeAt(finishes, at, cumulative),
		})
	}
	return anchors
}

func earnedCumulativeAt(finishes []earnedFinish, at time.Time, cumulative bool) int {
	total := 0
	dayStart := quotaDate(at)
	for _, f := range finishes {
		if f.at.After(at) {
			break
		}
		if cumulative || sameQuotaDate(f.at, dayStart) {
			total += f.gross
		}
	}
	return total
}

func meanLastGross(finishes []earnedFinish, limit int) float64 {
	if len(finishes) == 0 || limit < 1 {
		return 0
	}
	start := len(finishes) - limit
	if start < 0 {
		start = 0
	}
	total := 0
	for _, f := range finishes[start:] {
		total += f.gross
	}
	return float64(total) / float64(len(finishes)-start)
}

func meanLastDailyTotals(totals [7]int, counts [7]int, limit int) float64 {
	if limit < 1 {
		return 0
	}
	var recent []int
	for i, count := range counts {
		if count > 0 {
			recent = append(recent, totals[i])
		}
	}
	if len(recent) == 0 {
		return 0
	}
	start := len(recent) - limit
	if start < 0 {
		start = 0
	}
	total := 0
	for _, points := range recent[start:] {
		total += points
	}
	return float64(total) / float64(len(recent)-start)
}
