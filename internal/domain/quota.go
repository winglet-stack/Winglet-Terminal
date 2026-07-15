package domain

import (
	"errors"
	"fmt"
	"time"
)

const quotaDayLogCap = 60

// Quota validation errors are sentinels so callers can keep settings feedback
// specific without parsing strings.
var (
	ErrInvalidQuotaMode    = errors.New("quota mode must be points or taskCount")
	ErrInvalidQuotaTarget  = errors.New("quota target must be at least 1")
	ErrInvalidQuotaPenalty = errors.New("quota penalty must not be negative")
)

// QuotaMode controls how a finished Task advances today's global Daily Quota.
type QuotaMode string

const (
	QuotaModePoints    QuotaMode = "points"
	QuotaModeTaskCount QuotaMode = "taskCount"
)

// DailyQuotaConfig persists the opt-in quota settings across days.
type DailyQuotaConfig struct {
	Enabled bool      `json:"enabled"`
	Mode    QuotaMode `json:"mode"`
	Target  int       `json:"target"`
	Penalty int       `json:"penalty"`
}

// DailyQuotaDay is the rolling per-calendar-day quota state.
type DailyQuotaDay struct {
	Date     time.Time `json:"date"`
	Progress int       `json:"progress"`
	Met      bool      `json:"met"`
}

// QuotaDayRecord is the evaluated result for one past quota day. Penalty is the
// actual amount debited from Available, after capping at the current balance.
//
// Progress, Target, and Mode are snapshotted from the day's DailyQuotaDay and
// DailyQuotaConfig at evaluation time so the Weekly Review can render a mode-aware
// overshoot without recomputing (ADR-0025). They are additive: records written
// before the ADR-0025 schema bump lack these keys and load as Progress/Target 0
// and empty Mode. Because every post-bump record snapshots a validated config,
// Target is always >= 1; a zero Target (with empty Mode) therefore marks a
// pre-migration record that has no overshoot data.
type QuotaDayRecord struct {
	Date     time.Time `json:"date"`
	Met      bool      `json:"met"`
	Penalty  int       `json:"penalty"`
	Progress int       `json:"progress,omitempty"`
	Target   int       `json:"target,omitempty"`
	Mode     QuotaMode `json:"mode,omitempty"`
}

// ConfigureDailyQuota enables or updates the global quota. Today's numeric
// progress is preserved when editing settings mid-day, but Met is re-evaluated so
// a higher target can revoke the multiplier until progress catches up.
func (s *State) ConfigureDailyQuota(mode QuotaMode, target, penalty int, now time.Time) error {
	if !validQuotaMode(mode) {
		return fmt.Errorf("%w: %q", ErrInvalidQuotaMode, mode)
	}
	if target < 1 {
		return fmt.Errorf("%w: %d", ErrInvalidQuotaTarget, target)
	}
	if penalty < 0 {
		return fmt.Errorf("%w: %d", ErrInvalidQuotaPenalty, penalty)
	}

	if s.DailyQuotaConfig.Enabled {
		s.EnsureQuotaDay(now)
	} else {
		today := quotaDate(now)
		if s.DailyQuotaDay.Date.IsZero() || !sameQuotaDate(s.DailyQuotaDay.Date, today) {
			s.DailyQuotaDay = DailyQuotaDay{Date: today}
		}
	}

	s.DailyQuotaConfig = DailyQuotaConfig{
		Enabled: true,
		Mode:    mode,
		Target:  target,
		Penalty: penalty,
	}
	s.recomputeQuotaMet()
	return nil
}

// DisableDailyQuota turns quota logic off. Historical day records stay available
// for review, but the active settings and today's progress are cleared so a
// later re-enable starts from a fresh day state.
func (s *State) DisableDailyQuota() {
	s.DailyQuotaConfig = DailyQuotaConfig{}
	s.DailyQuotaDay = DailyQuotaDay{}
}

// EnsureQuotaDay lazily rolls the quota engine to now's local calendar day. It
// evaluates each unobserved past day once, debits capped penalties for misses,
// records the day result, then starts today with zero progress.
func (s *State) EnsureQuotaDay(now time.Time) []QuotaDayRecord {
	if !s.DailyQuotaConfig.Enabled {
		return nil
	}

	today := quotaDate(now)
	if s.DailyQuotaDay.Date.IsZero() {
		s.DailyQuotaDay = DailyQuotaDay{Date: today}
		return nil
	}

	storedDay := quotaDateIn(s.DailyQuotaDay.Date, today.Location())
	if storedDay.After(today) {
		s.DailyQuotaDay = DailyQuotaDay{Date: today}
		return nil
	}
	if sameQuotaDate(storedDay, today) {
		s.recomputeQuotaMet()
		return nil
	}

	var records []QuotaDayRecord
	for day, first := storedDay, true; day.Before(today); day = day.AddDate(0, 0, 1) {
		met := false
		progress := 0
		if first {
			met = s.DailyQuotaDay.Met
			progress = s.DailyQuotaDay.Progress
			first = false
		}
		if !s.quotaDateAlreadyEvaluated(day) {
			record := s.evaluateQuotaDay(day, met, progress)
			s.appendQuotaDayRecord(record)
			s.LastPenaltyEvalDate = day
			records = append(records, record)
		}
	}

	s.DailyQuotaDay = DailyQuotaDay{Date: today}
	return records
}

func (s *State) quotaMetBeforeFinish(now time.Time) bool {
	if !s.DailyQuotaConfig.Enabled {
		return false
	}
	s.EnsureQuotaDay(now)
	return s.DailyQuotaDay.Met
}

func (s *State) applyQuotaFinish(grossEarned int) {
	if !s.DailyQuotaConfig.Enabled {
		return
	}
	switch s.DailyQuotaConfig.Mode {
	case QuotaModePoints:
		s.DailyQuotaDay.Progress += grossEarned
	case QuotaModeTaskCount:
		s.DailyQuotaDay.Progress++
	default:
		return
	}
	s.recomputeQuotaMet()
}

func (s *State) recomputeQuotaMet() {
	if !s.DailyQuotaConfig.Enabled || s.DailyQuotaConfig.Target < 1 {
		s.DailyQuotaDay.Met = false
		return
	}
	s.DailyQuotaDay.Met = s.DailyQuotaDay.Progress >= s.DailyQuotaConfig.Target
}

func (s *State) evaluateQuotaDay(day time.Time, met bool, progress int) QuotaDayRecord {
	record := QuotaDayRecord{
		Date:     day,
		Met:      met,
		Progress: progress,
		Target:   s.DailyQuotaConfig.Target,
		Mode:     s.DailyQuotaConfig.Mode,
	}
	if !met && s.DailyQuotaConfig.Penalty > 0 {
		debit := s.DailyQuotaConfig.Penalty
		if debit > s.Balance.Available {
			debit = s.Balance.Available
		}
		s.Balance.Available -= debit
		record.Penalty = debit
	}
	return record
}

func (s *State) appendQuotaDayRecord(record QuotaDayRecord) {
	s.QuotaDayLog = append(s.QuotaDayLog, record)
	if len(s.QuotaDayLog) > quotaDayLogCap {
		s.QuotaDayLog = s.QuotaDayLog[len(s.QuotaDayLog)-quotaDayLogCap:]
	}
}

func (s *State) quotaDateAlreadyEvaluated(day time.Time) bool {
	if s.LastPenaltyEvalDate.IsZero() {
		return false
	}
	last := quotaDateIn(s.LastPenaltyEvalDate, day.Location())
	return !day.After(last)
}

func validQuotaMode(mode QuotaMode) bool {
	return mode == QuotaModePoints || mode == QuotaModeTaskCount
}

func quotaDate(t time.Time) time.Time {
	return quotaDateIn(t, t.Location())
}

func quotaDateIn(t time.Time, loc *time.Location) time.Time {
	inLoc := t.In(loc)
	return time.Date(inLoc.Year(), inLoc.Month(), inLoc.Day(), 0, 0, 0, 0, loc)
}

func sameQuotaDate(a, b time.Time) bool {
	a = a.In(b.Location())
	return a.Year() == b.Year() && a.Month() == b.Month() && a.Day() == b.Day()
}
