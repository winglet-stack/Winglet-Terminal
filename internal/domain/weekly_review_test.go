package domain

import (
	"encoding/json"
	"testing"
	"time"
)

func TestWeeklyReviewTrailingSevenDayWindow(t *testing.T) {
	now := time.Date(2026, 6, 29, 12, 0, 0, 0, time.UTC)
	start := now.Add(-7 * 24 * time.Hour)
	clock := NewFakeClock(now)
	s := weeklyReviewState(t, clock)

	justInsideID := addDoneTaskAt(t, s, clock, "inside", start.Add(time.Nanosecond), 12)
	addDoneTaskAt(t, s, clock, "outside", start.Add(-time.Nanosecond), 15)
	boundaryID := addDoneTaskAt(t, s, clock, "boundary", start, 9)
	futureID := addDoneTaskAt(t, s, clock, "future", now.Add(time.Nanosecond), 30)

	review := s.WeeklyReviewSummary(clock.Now())
	gotIDs := reviewedTaskIDs(review.FinishedTasks)
	wantIDs := []int{justInsideID, boundaryID}
	if !sameInts(gotIDs, wantIDs) {
		t.Fatalf("finished task ids = %v, want %v (future id %d excluded)", gotIDs, wantIDs, futureID)
	}
	if !review.WindowStart.Equal(start) || !review.WindowEnd.Equal(now) {
		t.Fatalf("window = %v..%v, want %v..%v", review.WindowStart, review.WindowEnd, start, now)
	}
}

func TestWeeklyReviewReconcilesPointsAndWagers(t *testing.T) {
	now := time.Date(2026, 6, 29, 12, 0, 0, 0, time.UTC)
	clock := NewFakeClock(now)
	s := weeklyReviewState(t, clock)

	addDoneTaskAt(t, s, clock, "finished A", now.Add(-24*time.Hour), 10)
	addDoneTaskAt(t, s, clock, "finished B", now.Add(-2*24*time.Hour), 25)
	addDoneTaskAt(t, s, clock, "old finished", now.Add(-8*24*time.Hour), 100)

	addSettledWagerTask(t, s, clock, "won wager", now.Add(-time.Hour), WagerWon, 20)
	addSettledWagerTask(t, s, clock, "lost wager", now.Add(-2*time.Hour), WagerLost, 7)
	addSettledWagerTask(t, s, clock, "old wager", now.Add(-8*24*time.Hour), WagerWon, 99)

	review := s.WeeklyReviewSummary(clock.Now())
	if len(review.FinishedTasks) != 2 {
		t.Fatalf("finished count = %d, want 2", len(review.FinishedTasks))
	}
	if review.WeeklyGain != 35 {
		t.Fatalf("weekly gain = %d, want 35", review.WeeklyGain)
	}
	if len(review.WagersSettled) != 2 {
		t.Fatalf("wagers settled = %d, want 2", len(review.WagersSettled))
	}
	if review.WagersWon != 1 || review.WagersLost != 1 {
		t.Fatalf("wager won/lost = %d/%d, want 1/1", review.WagersWon, review.WagersLost)
	}
	if review.WagerNet != 13 {
		t.Fatalf("wager net = %d, want 13", review.WagerNet)
	}
}

func TestWeeklyReviewQuotaLedgerUsesTrailingSevenLocalDays(t *testing.T) {
	loc := time.FixedZone("review-local", 2*60*60)
	now := time.Date(2026, 6, 29, 12, 0, 0, 0, loc)
	clock := NewFakeClock(now)
	s := weeklyReviewState(t, clock)
	old := time.Date(2026, 6, 22, 0, 0, 0, 0, loc)
	met := time.Date(2026, 6, 23, 0, 0, 0, 0, loc)
	missed := time.Date(2026, 6, 24, 0, 0, 0, 0, loc)
	s.QuotaDayLog = []QuotaDayRecord{
		{Date: old, Met: false, Penalty: 99},
		{Date: met, Met: true},
		{Date: missed, Met: false, Penalty: 25},
	}

	review := s.WeeklyReviewSummary(clock.Now())

	if len(review.QuotaDays) != 7 {
		t.Fatalf("quota ledger days = %d, want 7", len(review.QuotaDays))
	}
	if got := review.QuotaDays[0].Date; !sameQuotaDate(got, met) {
		t.Fatalf("first quota day = %v, want %v", got, met)
	}
	if !review.QuotaDays[0].HasRecord || !review.QuotaDays[0].Met || review.QuotaDays[0].PenaltyDebited != 0 {
		t.Fatalf("met quota day = %+v, want recorded met with no penalty", review.QuotaDays[0])
	}
	if !review.QuotaDays[1].HasRecord || review.QuotaDays[1].Met || review.QuotaDays[1].PenaltyDebited != 25 {
		t.Fatalf("missed quota day = %+v, want recorded miss with penalty 25", review.QuotaDays[1])
	}
	if review.QuotaDays[2].HasRecord {
		t.Fatalf("missing quota day = %+v, want no record marker", review.QuotaDays[2])
	}
	if got := review.QuotaDays[6].Date; !sameQuotaDate(got, quotaDate(now)) {
		t.Fatalf("last quota day = %v, want today %v", got, quotaDate(now))
	}
}

func TestWeeklyReviewQuotaOvershootExposure(t *testing.T) {
	loc := time.FixedZone("review-local", 2*60*60)
	now := time.Date(2026, 6, 29, 12, 0, 0, 0, loc)
	clock := NewFakeClock(now)
	s := weeklyReviewState(t, clock)
	met := time.Date(2026, 6, 24, 0, 0, 0, 0, loc)
	missed := time.Date(2026, 6, 25, 0, 0, 0, 0, loc)
	preMigration := time.Date(2026, 6, 26, 0, 0, 0, 0, loc)
	s.QuotaDayLog = []QuotaDayRecord{
		{Date: met, Met: true, Progress: 130, Target: 100, Mode: QuotaModePoints},
		{Date: missed, Met: false, Penalty: 5, Progress: 3, Target: 5, Mode: QuotaModeTaskCount},
		// A record written before the ADR-0025 bump: no stored progress/target/mode.
		{Date: preMigration, Met: true, Progress: 0, Target: 0, Mode: ""},
	}

	review := s.WeeklyReviewSummary(clock.Now())
	byDate := make(map[string]ReviewedQuotaDay)
	for _, day := range review.QuotaDays {
		byDate[day.Date.Format("2006-01-02")] = day
	}

	metDay := byDate["2026-06-24"]
	if !metDay.HasRecord || metDay.Target != 100 || metDay.Progress != 130 || metDay.Mode != QuotaModePoints {
		t.Fatalf("met day = %+v, want progress 130 target 100 points", metDay)
	}
	if metDay.Progress-metDay.Target != 30 {
		t.Fatalf("met day overshoot = %d, want +30", metDay.Progress-metDay.Target)
	}

	missedDay := byDate["2026-06-25"]
	if !missedDay.HasRecord || missedDay.Met || missedDay.Target != 5 || missedDay.Mode != QuotaModeTaskCount {
		t.Fatalf("missed day = %+v, want unmet target 5 taskCount", missedDay)
	}

	preDay := byDate["2026-06-26"]
	if !preDay.HasRecord || preDay.Target != 0 || preDay.Mode != "" {
		t.Fatalf("pre-migration day = %+v, want record with zero target and empty mode", preDay)
	}

	noRecord := byDate["2026-06-27"]
	if noRecord.HasRecord {
		t.Fatalf("no-record day = %+v, want HasRecord false", noRecord)
	}
}

func TestWeeklyReviewDoesNotMutateState(t *testing.T) {
	now := time.Date(2026, 6, 29, 12, 0, 0, 0, time.UTC)
	clock := NewFakeClock(now)
	s := weeklyReviewState(t, clock)
	addDoneTaskAt(t, s, clock, "done", now.Add(-time.Hour), 10)
	addOpenTask(t, s, clock, "open", LifecycleInProgress, dueOn(2026, 6, 28))
	addSettledWagerTask(t, s, clock, "wager", now.Add(-2*time.Hour), WagerLost, 11)

	before, err := json.Marshal(s)
	if err != nil {
		t.Fatalf("marshal before: %v", err)
	}
	_ = s.WeeklyReviewSummary(clock.Now())
	after, err := json.Marshal(s)
	if err != nil {
		t.Fatalf("marshal after: %v", err)
	}
	if string(after) != string(before) {
		t.Fatalf("WeeklyReviewSummary mutated state\nbefore: %s\nafter:  %s", before, after)
	}
}

func weeklyReviewState(t *testing.T, clock Clock) *State {
	t.Helper()
	s := NewState()
	if _, err := s.AddGoal("Ship", RealClock{}); err != nil {
		t.Fatalf("AddGoal: %v", err)
	}
	return s
}

func addDoneTaskAt(t *testing.T, s *State, clock Clock, title string, finishedAt time.Time, points int) int {
	t.Helper()
	task, err := s.AddTask(1, title, TaskDrivers{Importance: 3, Complexity: 3}, deadlineIn(clock, 3), clock)
	if err != nil {
		t.Fatalf("AddTask(%q): %v", title, err)
	}
	for i := range s.Tasks {
		if s.Tasks[i].ID == task.ID {
			s.Tasks[i].State = LifecycleDone
			s.Tasks[i].FinishedAt = &finishedAt
			s.Tasks[i].Points = points
			return task.ID
		}
	}
	t.Fatalf("task %d not found", task.ID)
	return 0
}

func addOpenTask(t *testing.T, s *State, clock Clock, title string, state Lifecycle, due *time.Time) int {
	t.Helper()
	task, err := s.AddTask(1, title, TaskDrivers{Importance: 3, Complexity: 3}, deadlineIn(clock, 3), clock)
	if err != nil {
		t.Fatalf("AddTask(%q): %v", title, err)
	}
	for i := range s.Tasks {
		if s.Tasks[i].ID == task.ID {
			s.Tasks[i].State = state
			if due != nil {
				d := *due
				s.Tasks[i].DueDate = &d
			}
			return task.ID
		}
	}
	t.Fatalf("task %d not found", task.ID)
	return 0
}

func addSettledWagerTask(t *testing.T, s *State, clock Clock, title string, resolvedAt time.Time, outcome WagerOutcome, stake int) int {
	t.Helper()
	task, err := s.AddTask(1, title, TaskDrivers{Importance: 3, Complexity: 3}, deadlineIn(clock, 3), clock)
	if err != nil {
		t.Fatalf("AddTask(%q): %v", title, err)
	}
	for i := range s.Tasks {
		if s.Tasks[i].ID == task.ID {
			s.Tasks[i].Wager = &Wager{
				Kind:       WagerTime,
				Stake:      stake,
				Duration:   time.Hour,
				Outcome:    outcome,
				PlacedAt:   resolvedAt.Add(-time.Hour),
				ResolvedAt: &resolvedAt,
			}
			return task.ID
		}
	}
	t.Fatalf("task %d not found", task.ID)
	return 0
}

func reviewedTaskIDs(tasks []ReviewedTask) []int {
	ids := make([]int, len(tasks))
	for i, task := range tasks {
		ids[i] = task.ID
	}
	return ids
}

func sameInts(a, b []int) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
