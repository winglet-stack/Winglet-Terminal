// Package domain holds Winglet Terminal's pure, UI-agnostic logic and types.
//
// It must not import the storage or TUI packages: the domain is the stable
// core that everything else depends on, never the other way around. Later
// slices add Goals, Tasks, scoring and points here; this foundation slice only
// establishes the persisted root State and the injectable Clock.
package domain

import (
	"encoding/json"
	"time"
)

// SchemaVersion identifies the on-disk data format. Bump it when the persisted
// shape of State changes in a way that needs migration.
//
// v2 (Issue 008): the single pointsTally number became a Balance (available +
// escrowed). Legacy v1 data still loads — see State.UnmarshalJSON.
//
// v5 (Issue 079): Task gained the In-Review board marker (Task.InReview,
// ADR-0023). No transform is needed — older files simply decode InReview as
// false (not in review); the bump only tracks the save format.
//
// v6 (Issue 083): QuotaDayRecord gained Progress/Target/Mode for Weekly Review
// overshoot (ADR-0025). The migration is additive — older records lack these
// keys and decode as zero Progress/Target and empty Mode, which the Review shows
// as `--`; no backfill is possible or attempted.
//
// v7 (Issue 092): State gained TrendsConfig for persisted Review Trends
// preferences. Older files default it through State.UnmarshalJSON.
const SchemaVersion = 7

// TrendsConfig persists user preferences for the Review Trends dashboard.
type TrendsConfig struct {
	MomentumNoise    bool `json:"momentumNoise"`
	Prediction       bool `json:"prediction"`
	WeeklyCumulative bool `json:"weeklyCumulative"`
}

// DefaultTrendsConfig returns the first-run and pre-v7 migration defaults.
func DefaultTrendsConfig() TrendsConfig {
	return TrendsConfig{MomentumNoise: true, Prediction: false, WeeklyCumulative: true}
}

// State is the root of everything Winglet Terminal persists. The whole data set
// is loaded and saved as one value (ADR-0003: a single JSON file). Later slices
// add more collections (Tasks, …) as fields here.
type State struct {
	Version int `json:"version"`

	// Goals are the user-created strategic outcomes, in insertion order.
	Goals []Goal `json:"goals"`
	// NextGoalID is the monotonic id counter that keeps Goal ids unique across
	// runs (and unreused once deletion exists). See State.AddGoal.
	NextGoalID int `json:"nextGoalID"`

	// Projects are the mandatory middle layer between Goals and Tasks, in insertion
	// order. Every Goal owns an undeletable General Project.
	Projects []Project `json:"projects"`
	// NextProjectID is the monotonic id counter for Projects.
	NextProjectID int `json:"nextProjectID"`

	// Tasks are the units of work, in insertion order. Each references a Project.
	Tasks []Task `json:"tasks"`
	// NextTaskID is the monotonic id counter for Tasks, mirroring NextGoalID.
	NextTaskID int `json:"nextTaskID"`

	// PointsEarned is the lifetime gross score from Task payouts: Base Points plus
	// On-Time Bonus credited when Tasks finish. Wagers and Balance resets do not
	// affect it.
	PointsEarned int `json:"pointsEarned"`

	// DailyQuotaConfig is the opt-in global daily rhythm target. It persists across
	// calendar days; only DailyQuotaDay rolls over.
	DailyQuotaConfig DailyQuotaConfig `json:"dailyQuotaConfig"`
	// TrendsConfig persists Review Trends display preferences.
	TrendsConfig TrendsConfig `json:"trendsConfig"`
	// DailyQuotaDay is today's rolling quota progress, reset on local calendar-day
	// change by EnsureQuotaDay.
	DailyQuotaDay DailyQuotaDay `json:"dailyQuotaDay"`
	// QuotaDayLog records evaluated quota days for Weekly Review.
	QuotaDayLog []QuotaDayRecord `json:"quotaDayLog,omitempty"`
	// LastPenaltyEvalDate is the last local calendar date whose quota miss penalty
	// has been evaluated, preventing duplicate lazy rollover debits.
	LastPenaltyEvalDate time.Time `json:"lastPenaltyEvalDate,omitempty"`

	// Balance is the user's Points economy: an available pool (spendable and
	// stakeable) plus an escrowed pool reserved against open Wagers (ADR-0005).
	// Finishing a Task credits available exactly once (ADR-0004); placing a Wager
	// reserves the stake into escrow. It replaces the pre-v2 single pointsTally,
	// which migrates in on load (UnmarshalJSON).
	Balance Balance `json:"balance"`
}

// NewState returns an empty State stamped with the current schema version, as
// used on first run when no data file exists yet.
func NewState() *State {
	return &State{
		Version:       SchemaVersion,
		NextGoalID:    1,
		NextProjectID: 1,
		NextTaskID:    1,
		TrendsConfig:  DefaultTrendsConfig(),
	}
}

// stateJSON is the on-disk shape of State. UnmarshalJSON decodes into it (rather
// than into State directly) so the custom decoder does not recurse, and it
// carries the legacy pointsTally key so pre-v2 data can migrate.
type stateJSON struct {
	Version             int              `json:"version"`
	Goals               []Goal           `json:"goals"`
	NextGoalID          int              `json:"nextGoalID"`
	Projects            []Project        `json:"projects"`
	NextProjectID       int              `json:"nextProjectID"`
	Tasks               []Task           `json:"tasks"`
	NextTaskID          int              `json:"nextTaskID"`
	PointsEarned        int              `json:"pointsEarned"`
	DailyQuotaConfig    DailyQuotaConfig `json:"dailyQuotaConfig"`
	TrendsConfig        TrendsConfig     `json:"trendsConfig"`
	DailyQuotaDay       DailyQuotaDay    `json:"dailyQuotaDay"`
	QuotaDayLog         []QuotaDayRecord `json:"quotaDayLog"`
	LastPenaltyEvalDate time.Time        `json:"lastPenaltyEvalDate"`
	Balance             Balance          `json:"balance"`
	// LegacyTally is the pre-v2 single Points total (json "pointsTally"). It is a
	// pointer so its absence in v2 data is distinguishable from a genuine zero; it
	// appears only in legacy files and is never written back.
	LegacyTally *int `json:"pointsTally,omitempty"`
}

// UnmarshalJSON decodes State and migrates a pre-v2 single points tally: old data
// stored one "pointsTally" number, which loads as available = old total,
// escrowed = 0 (Issue 008). v2 data carries an explicit "balance" object and
// ignores the legacy key. State is the only domain type with a custom decoder
// because it is the persisted root that must absorb format changes; new saves use
// the default encoder and so never re-emit the legacy key.
func (s *State) UnmarshalJSON(data []byte) error {
	var raw stateJSON
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	s.Version = SchemaVersion
	s.Goals = raw.Goals
	s.NextGoalID = raw.NextGoalID
	s.Projects = raw.Projects
	s.NextProjectID = raw.NextProjectID
	s.Tasks = raw.Tasks
	s.NextTaskID = raw.NextTaskID
	s.PointsEarned = raw.PointsEarned
	s.DailyQuotaConfig = raw.DailyQuotaConfig
	s.TrendsConfig = raw.TrendsConfig
	s.DailyQuotaDay = raw.DailyQuotaDay
	s.QuotaDayLog = raw.QuotaDayLog
	s.LastPenaltyEvalDate = raw.LastPenaltyEvalDate
	s.Balance = raw.Balance
	// Migrate only when the balance was never written (legacy file): a v2 file
	// always carries an explicit balance, so its real zero is never overwritten.
	if raw.LegacyTally != nil && s.Balance.IsZero() {
		s.Balance = Balance{Available: *raw.LegacyTally}
	}
	s.migrateProjects()
	if raw.Version < 4 {
		s.PointsEarned = pointsEarnedFromDoneTasks(s.Tasks)
	}
	if raw.Version < 7 {
		s.TrendsConfig = DefaultTrendsConfig()
	}
	return nil
}

func pointsEarnedFromDoneTasks(tasks []Task) int {
	total := 0
	for _, task := range tasks {
		if task.State == LifecycleDone {
			total += task.Points + task.OnTimeBonus
		}
	}
	return total
}
