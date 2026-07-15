package domain

import (
	"encoding/json"
	"errors"
	"testing"
	"time"
)

func addQuotaTask(t *testing.T, s *State, clock Clock, drivers TaskDrivers, runwayDays int) int {
	t.Helper()
	project := s.Projects[0]
	deadline, err := AnchorDeadline(clock.Now(), runwayDays, nil)
	if err != nil {
		t.Fatalf("AnchorDeadline: %v", err)
	}
	task, err := s.AddTask(project.ID, "Quota task", drivers, deadline, clock)
	if err != nil {
		t.Fatalf("AddTask: %v", err)
	}
	return task.ID
}

func finishQuotaTask(t *testing.T, s *State, id int, clock *FakeClock) {
	t.Helper()
	if err := s.StartTask(id, clock); err != nil {
		t.Fatalf("StartTask: %v", err)
	}
	clock.Advance(15 * time.Minute)
	if err := s.FinishTask(id, clock); err != nil {
		t.Fatalf("FinishTask: %v", err)
	}
}

func TestDailyQuotaProgressModes(t *testing.T) {
	t.Run("points mode credits base plus bonus", func(t *testing.T) {
		clock := NewFakeClock(now)
		s, id := newTaskStateWith(t, clock, TaskDrivers{Importance: 5, Complexity: 5}, 3)
		if err := s.ConfigureDailyQuota(QuotaModePoints, 100, 0, clock.Now()); err != nil {
			t.Fatalf("ConfigureDailyQuota: %v", err)
		}

		finishQuotaTask(t, s, id, clock)

		if s.DailyQuotaDay.Progress != 50 {
			t.Fatalf("quota progress = %d, want base+bonus 50", s.DailyQuotaDay.Progress)
		}
		if s.DailyQuotaDay.Met {
			t.Fatal("quota met = true, want false below target")
		}
	})

	t.Run("task-count mode credits one per finished task", func(t *testing.T) {
		clock := NewFakeClock(now)
		s, id := newTaskStateWith(t, clock, TaskDrivers{Importance: 5, Complexity: 5}, 3)
		if err := s.ConfigureDailyQuota(QuotaModeTaskCount, 2, 0, clock.Now()); err != nil {
			t.Fatalf("ConfigureDailyQuota: %v", err)
		}

		finishQuotaTask(t, s, id, clock)

		if s.DailyQuotaDay.Progress != 1 {
			t.Fatalf("quota progress = %d, want 1 task", s.DailyQuotaDay.Progress)
		}
		if s.DailyQuotaDay.Met {
			t.Fatal("quota met = true, want false after one of two tasks")
		}
	})
}

func TestQuotaMultiplierStartsAfterQuotaIsAlreadyMet(t *testing.T) {
	clock := NewFakeClock(now)
	s, firstID := newTaskStateWith(t, clock, TaskDrivers{Importance: 5, Complexity: 5}, 3)
	if err := s.ConfigureDailyQuota(QuotaModePoints, 50, 0, clock.Now()); err != nil {
		t.Fatalf("ConfigureDailyQuota: %v", err)
	}

	finishQuotaTask(t, s, firstID, clock)

	if !s.DailyQuotaDay.Met {
		t.Fatal("quota met = false, want first task to reach target")
	}
	if s.Balance.Available != 50 || s.PointsEarned != 50 {
		t.Fatalf("first finish balance/earned = %d/%d, want 50/50 without multiplier", s.Balance.Available, s.PointsEarned)
	}

	secondID := addQuotaTask(t, s, clock, TaskDrivers{Importance: 5, Complexity: 5}, 7)
	finishQuotaTask(t, s, secondID, clock)

	if s.DailyQuotaDay.Progress != 75 {
		t.Fatalf("quota progress = %d, want 75 excluding multiplier extra", s.DailyQuotaDay.Progress)
	}
	if s.Balance.Available != 100 || s.PointsEarned != 100 {
		t.Fatalf("after post-quota finish balance/earned = %d/%d, want 100/100", s.Balance.Available, s.PointsEarned)
	}
	task, _ := s.TaskByID(secondID)
	if task.OnTimeBonus != 0 {
		t.Fatalf("second task bonus = %d, want 0 for seven-day runway", task.OnTimeBonus)
	}
}

func TestConfigureDailyQuotaTargetRaiseRevokesMetUntilCaughtUp(t *testing.T) {
	clock := NewFakeClock(now)
	s := NewState()
	if _, err := s.AddGoal("Ship", clock); err != nil {
		t.Fatalf("AddGoal: %v", err)
	}
	if err := s.ConfigureDailyQuota(QuotaModeTaskCount, 1, 0, clock.Now()); err != nil {
		t.Fatalf("ConfigureDailyQuota: %v", err)
	}
	firstID := addQuotaTask(t, s, clock, TaskDrivers{Importance: 2, Complexity: 2}, 7)
	finishQuotaTask(t, s, firstID, clock)
	if !s.DailyQuotaDay.Met {
		t.Fatal("quota met = false, want met after one task")
	}

	if err := s.ConfigureDailyQuota(QuotaModeTaskCount, 2, 0, clock.Now()); err != nil {
		t.Fatalf("raise target: %v", err)
	}
	if s.DailyQuotaDay.Met {
		t.Fatal("quota met stayed true after target raise, want revoked")
	}

	secondID := addQuotaTask(t, s, clock, TaskDrivers{Importance: 2, Complexity: 2}, 7)
	finishQuotaTask(t, s, secondID, clock)
	if !s.DailyQuotaDay.Met {
		t.Fatal("quota met = false, want met after catching up")
	}
}

func TestQuotaPenaltyCappedAtAvailableAndEarnedUntouched(t *testing.T) {
	clock := NewFakeClock(now)
	s := NewState()
	s.Balance.Available = 12
	s.PointsEarned = 100
	if err := s.ConfigureDailyQuota(QuotaModeTaskCount, 1, 25, clock.Now()); err != nil {
		t.Fatalf("ConfigureDailyQuota: %v", err)
	}

	clock.Advance(24 * time.Hour)
	records := s.EnsureQuotaDay(clock.Now())

	if len(records) != 1 {
		t.Fatalf("records = %d, want 1", len(records))
	}
	if records[0].Met || records[0].Penalty != 12 {
		t.Fatalf("record = %+v, want missed with capped penalty 12", records[0])
	}
	if s.Balance.Available != 0 {
		t.Fatalf("available = %d, want capped to 0", s.Balance.Available)
	}
	if s.PointsEarned != 100 {
		t.Fatalf("PointsEarned = %d, want unchanged 100", s.PointsEarned)
	}

	again := s.EnsureQuotaDay(clock.Now())
	if len(again) != 0 || len(s.QuotaDayLog) != 1 {
		t.Fatalf("second ensure records/log = %d/%d, want no duplicate", len(again), len(s.QuotaDayLog))
	}
}

func TestEnsureQuotaDayAppliesSequentialCatchUpPenalties(t *testing.T) {
	clock := NewFakeClock(now)
	s := NewState()
	s.Balance.Available = 25
	if err := s.ConfigureDailyQuota(QuotaModeTaskCount, 1, 10, clock.Now()); err != nil {
		t.Fatalf("ConfigureDailyQuota: %v", err)
	}

	clock.Advance(72 * time.Hour)
	records := s.EnsureQuotaDay(clock.Now())

	if len(records) != 3 {
		t.Fatalf("records = %d, want 3 missed days", len(records))
	}
	if s.Balance.Available != 0 {
		t.Fatalf("available = %d, want three sequential capped penalties to drain 25", s.Balance.Available)
	}
	wantPenalties := []int{10, 10, 5}
	for i, want := range wantPenalties {
		if records[i].Met || records[i].Penalty != want {
			t.Fatalf("record %d = %+v, want missed penalty %d", i, records[i], want)
		}
	}
	if s.DailyQuotaDay.Progress != 0 || s.DailyQuotaDay.Met {
		t.Fatalf("today = %+v, want reset progress 0 and unmet", s.DailyQuotaDay)
	}
}

func TestDisabledDailyQuotaSkipsAllLogic(t *testing.T) {
	clock := NewFakeClock(now)
	s, id := newTaskStateWith(t, clock, TaskDrivers{Importance: 5, Complexity: 5}, 3)
	s.DailyQuotaConfig = DailyQuotaConfig{Enabled: false, Mode: QuotaModePoints, Target: 1, Penalty: 50}
	s.DailyQuotaDay = DailyQuotaDay{Date: quotaDate(clock.Now().Add(-24 * time.Hour)), Progress: 99, Met: true}
	s.Balance.Available = 10

	clock.Advance(24 * time.Hour)
	if records := s.EnsureQuotaDay(clock.Now()); len(records) != 0 {
		t.Fatalf("disabled EnsureQuotaDay records = %d, want 0", len(records))
	}
	finishQuotaTask(t, s, id, clock)

	if s.DailyQuotaDay.Progress != 99 || !s.DailyQuotaDay.Met {
		t.Fatalf("disabled quota day mutated to %+v, want unchanged", s.DailyQuotaDay)
	}
	if s.Balance.Available != 60 || s.PointsEarned != 50 {
		t.Fatalf("balance/earned = %d/%d, want normal payout only from starting 10 plus 50", s.Balance.Available, s.PointsEarned)
	}
	if len(s.QuotaDayLog) != 0 {
		t.Fatalf("quota log length = %d, want 0 while disabled", len(s.QuotaDayLog))
	}
}

func TestConfigureDailyQuotaValidationAndDisable(t *testing.T) {
	clock := NewFakeClock(now)
	s := NewState()

	if err := s.ConfigureDailyQuota(QuotaMode("hours"), 1, 0, clock.Now()); !errors.Is(err, ErrInvalidQuotaMode) {
		t.Fatalf("bad mode error = %v, want ErrInvalidQuotaMode", err)
	}
	if err := s.ConfigureDailyQuota(QuotaModePoints, 0, 0, clock.Now()); !errors.Is(err, ErrInvalidQuotaTarget) {
		t.Fatalf("bad target error = %v, want ErrInvalidQuotaTarget", err)
	}
	if err := s.ConfigureDailyQuota(QuotaModePoints, 1, -1, clock.Now()); !errors.Is(err, ErrInvalidQuotaPenalty) {
		t.Fatalf("bad penalty error = %v, want ErrInvalidQuotaPenalty", err)
	}

	if err := s.ConfigureDailyQuota(QuotaModePoints, 10, 5, clock.Now()); err != nil {
		t.Fatalf("ConfigureDailyQuota: %v", err)
	}
	s.DisableDailyQuota()
	if s.DailyQuotaConfig.Enabled {
		t.Fatal("DisableDailyQuota left quota enabled")
	}
}

func TestDailyQuotaPersistsInV4JSON(t *testing.T) {
	day := quotaDate(now)
	s := NewState()
	s.DailyQuotaConfig = DailyQuotaConfig{Enabled: true, Mode: QuotaModePoints, Target: 50, Penalty: 7}
	s.DailyQuotaDay = DailyQuotaDay{Date: day, Progress: 25, Met: false}
	s.QuotaDayLog = []QuotaDayRecord{{Date: day.AddDate(0, 0, -1), Met: false, Penalty: 7}}
	s.LastPenaltyEvalDate = day.AddDate(0, 0, -1)

	data, err := json.Marshal(s)
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}

	var got State
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}
	if got.Version != SchemaVersion {
		t.Fatalf("version = %d, want %d", got.Version, SchemaVersion)
	}
	if got.DailyQuotaConfig != s.DailyQuotaConfig {
		t.Fatalf("config = %+v, want %+v", got.DailyQuotaConfig, s.DailyQuotaConfig)
	}
	if !sameQuotaDate(got.DailyQuotaDay.Date, day) || got.DailyQuotaDay.Progress != 25 || got.DailyQuotaDay.Met {
		t.Fatalf("day = %+v, want date/progress/met preserved", got.DailyQuotaDay)
	}
	if len(got.QuotaDayLog) != 1 || got.QuotaDayLog[0].Penalty != 7 || got.QuotaDayLog[0].Met {
		t.Fatalf("log = %+v, want one missed penalty record", got.QuotaDayLog)
	}
	if !sameQuotaDate(got.LastPenaltyEvalDate, s.LastPenaltyEvalDate) {
		t.Fatalf("last eval = %v, want %v", got.LastPenaltyEvalDate, s.LastPenaltyEvalDate)
	}
}

func TestEnsureQuotaDaySnapshotsProgressTargetMode(t *testing.T) {
	clock := NewFakeClock(now)
	s := NewState()
	if err := s.ConfigureDailyQuota(QuotaModePoints, 50, 0, clock.Now()); err != nil {
		t.Fatalf("ConfigureDailyQuota: %v", err)
	}
	// Seed today's in-flight progress as if a Task overshot the target, then roll
	// the day so the evaluated record snapshots progress/target/mode.
	s.DailyQuotaDay.Progress = 80
	s.recomputeQuotaMet()
	if !s.DailyQuotaDay.Met {
		t.Fatal("seeded day not met, want met above target")
	}

	clock.Advance(24 * time.Hour)
	records := s.EnsureQuotaDay(clock.Now())
	if len(records) != 1 {
		t.Fatalf("records = %d, want 1", len(records))
	}
	rec := records[0]
	if !rec.Met || rec.Progress != 80 || rec.Target != 50 || rec.Mode != QuotaModePoints {
		t.Fatalf("record = %+v, want met progress 80 target 50 points", rec)
	}
	if logged := s.QuotaDayLog[len(s.QuotaDayLog)-1]; logged != rec {
		t.Fatalf("appended record = %+v, want %+v", logged, rec)
	}
}

func TestQuotaDayRecordRoundTripsProgressFields(t *testing.T) {
	day := quotaDate(now)
	s := NewState()
	s.QuotaDayLog = []QuotaDayRecord{
		{Date: day, Met: true, Progress: 130, Target: 100, Mode: QuotaModePoints},
	}

	data, err := json.Marshal(s)
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}
	var got State
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}
	if len(got.QuotaDayLog) != 1 {
		t.Fatalf("log length = %d, want 1", len(got.QuotaDayLog))
	}
	rec := got.QuotaDayLog[0]
	if !rec.Met || rec.Progress != 130 || rec.Target != 100 || rec.Mode != QuotaModePoints {
		t.Fatalf("record = %+v, want met progress 130 target 100 points", rec)
	}
}

func TestQuotaDayRecordMigratesPreBumpSave(t *testing.T) {
	// A v5 save predates ADR-0025: its quota-day records carry no progress/target/
	// mode keys, so they must load as zero/empty without error.
	raw := `{"version":5,"quotaDayLog":[{"date":"2026-01-01T00:00:00Z","met":true,"penalty":0}]}`

	var got State
	if err := json.Unmarshal([]byte(raw), &got); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}
	if got.Version != SchemaVersion {
		t.Fatalf("version = %d, want %d", got.Version, SchemaVersion)
	}
	if len(got.QuotaDayLog) != 1 {
		t.Fatalf("log length = %d, want 1", len(got.QuotaDayLog))
	}
	rec := got.QuotaDayLog[0]
	if !rec.Met {
		t.Fatalf("record met = false, want preserved met")
	}
	if rec.Progress != 0 || rec.Target != 0 || rec.Mode != "" {
		t.Fatalf("record new fields = %+v, want zero progress/target and empty mode", rec)
	}
}
