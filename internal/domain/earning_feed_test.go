package domain

import (
	"reflect"
	"testing"
	"time"
)

func TestEarningFeedMergesCompletionsPenaltiesAndDerivedQuotaMet(t *testing.T) {
	loc := time.FixedZone("UTC+2", 2*3600)
	day := func(d, h, m int) time.Time {
		return time.Date(2026, 7, d, h, m, 0, 0, loc)
	}
	s := &State{
		Projects: []Project{
			{ID: 1, Name: "Alpha", Category: "Health"},
			{ID: 2, Name: "Beta", Category: "Health"},
			{ID: 3, Name: "Gamma", Category: "Career"},
		},
		QuotaDayLog: []QuotaDayRecord{
			{Date: day(3, 0, 0), Met: false, Penalty: 2, Progress: 1, Target: 8, Mode: QuotaModePoints},
			{Date: day(4, 0, 0), Met: true, Progress: 8, Target: 8, Mode: QuotaModePoints},
		},
	}
	s.Tasks = []Task{
		feedDoneTask(1, 1, "First", 4, 1, day(4, 10, 0)),
		feedDoneTask(2, 2, "Second", 3, 0, day(4, 11, 0)),
		feedDoneTask(3, 3, "Third", 2, 0, day(5, 9, 0)),
	}

	events := s.EarningFeed(day(5, 12, 0), 20)
	if got, want := eventKinds(events), []EarningEventKind{EventPenalty, EventCompletion, EventCompletion, EventQuotaMet, EventCompletion}; !reflect.DeepEqual(got, want) {
		t.Fatalf("event kinds = %#v, want %#v", got, want)
	}
	if got, want := eventTimes(events), []time.Time{day(3, 23, 59), day(4, 10, 0), day(4, 11, 0), day(4, 11, 0), day(5, 9, 0)}; !reflect.DeepEqual(got, want) {
		t.Fatalf("event times = %#v, want %#v", got, want)
	}

	first := events[1]
	if first.Title != "First" || first.Points != 5 || first.Project != "Alpha" || first.Hue != "63" {
		t.Fatalf("first completion = %#v, want title First, 5 points, project Alpha, hue 63", first)
	}
	second := events[2]
	if second.Title != "Second" || second.Points != 3 || second.Project != "Beta" || second.Hue != "63" {
		t.Fatalf("second completion = %#v, want shared category hue 63", second)
	}
	third := events[4]
	if third.Title != "Third" || third.Hue != "99" {
		t.Fatalf("third completion = %#v, want next category hue 99", third)
	}
}

func TestEarningFeedQuotaMetCrossingTaskCountMode(t *testing.T) {
	loc := time.UTC
	at := func(h int) time.Time {
		return time.Date(2026, 7, 4, h, 0, 0, 0, loc)
	}
	s := &State{
		Projects: []Project{{ID: 1, Name: "General"}},
		QuotaDayLog: []QuotaDayRecord{
			{Date: at(0), Met: true, Progress: 3, Target: 3, Mode: QuotaModeTaskCount},
		},
		Tasks: []Task{
			feedDoneTask(1, 1, "One", 100, 0, at(9)),
			feedDoneTask(2, 1, "Two", 1, 0, at(10)),
			feedDoneTask(3, 1, "Three", 1, 0, at(11)),
		},
	}

	events := s.EarningFeed(at(12), 20)
	quotaMet := onlyQuotaMetEvents(events)
	if len(quotaMet) != 1 {
		t.Fatalf("quota-met events = %#v, want 1", quotaMet)
	}
	if !quotaMet[0].At.Equal(at(11)) {
		t.Fatalf("quota-met At = %v, want %v", quotaMet[0].At, at(11))
	}
}

func TestEarningFeedSkipsPreV6QuotaAndUsesFinalSnapshotTarget(t *testing.T) {
	loc := time.UTC
	at := func(d, h int) time.Time {
		return time.Date(2026, 7, d, h, 0, 0, 0, loc)
	}
	s := &State{
		Projects: []Project{{ID: 1, Name: "General"}},
		QuotaDayLog: []QuotaDayRecord{
			{Date: at(3, 0), Met: true, Progress: 9, Target: 0, Mode: QuotaModePoints},
			{Date: at(4, 0), Met: true, Progress: 11, Target: 10, Mode: QuotaModePoints},
		},
		Tasks: []Task{
			feedDoneTask(1, 1, "Legacy day", 9, 0, at(3, 10)),
			feedDoneTask(2, 1, "Before edit", 6, 0, at(4, 9)),
			feedDoneTask(3, 1, "After edit", 5, 0, at(4, 16)),
		},
	}

	quotaMet := onlyQuotaMetEvents(s.EarningFeed(at(5, 12), 20))
	if len(quotaMet) != 1 {
		t.Fatalf("quota-met events = %#v, want only the post-v6 day", quotaMet)
	}
	if !quotaMet[0].At.Equal(at(4, 16)) {
		t.Fatalf("quota-met At = %v, want final-target crossing at %v", quotaMet[0].At, at(4, 16))
	}
}

func TestEarningFeedTodayUsesLiveQuotaConfig(t *testing.T) {
	loc := time.FixedZone("UTC+2", 2*3600)
	at := func(h int) time.Time {
		return time.Date(2026, 7, 4, h, 0, 0, 0, loc)
	}
	s := &State{
		Projects:         []Project{{ID: 1, Name: "General"}},
		DailyQuotaConfig: DailyQuotaConfig{Enabled: true, Mode: QuotaModePoints, Target: 7},
		DailyQuotaDay:    DailyQuotaDay{Date: quotaDate(at(12)), Progress: 7, Met: true},
		Tasks: []Task{
			feedDoneTask(1, 1, "Morning", 4, 0, at(9)),
			feedDoneTask(2, 1, "Noon", 3, 0, at(10)),
		},
	}

	quotaMet := onlyQuotaMetEvents(s.EarningFeed(at(12), 20))
	if len(quotaMet) != 1 {
		t.Fatalf("quota-met events = %#v, want 1", quotaMet)
	}
	if !quotaMet[0].At.Equal(at(10)) {
		t.Fatalf("quota-met At = %v, want live crossing at %v", quotaMet[0].At, at(10))
	}
}

func TestEarningFeedLimitAndEmptyHistory(t *testing.T) {
	now := time.Date(2026, 7, 4, 12, 0, 0, 0, time.UTC)
	if got := NewState().EarningFeed(now, 20); len(got) != 0 {
		t.Fatalf("empty EarningFeed len = %d, want 0", len(got))
	}

	s := &State{
		Projects: []Project{{ID: 1, Name: "General"}},
		Tasks: []Task{
			feedDoneTask(1, 1, "One", 1, 0, now.Add(-3*time.Hour)),
			feedDoneTask(2, 1, "Two", 1, 0, now.Add(-2*time.Hour)),
			feedDoneTask(3, 1, "Three", 1, 0, now.Add(-time.Hour)),
		},
	}
	events := s.EarningFeed(now, 2)
	if got, want := completionTitles(events), []string{"Two", "Three"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("limited titles = %#v, want %#v", got, want)
	}
	if got := s.EarningFeed(now, 0); len(got) != 0 {
		t.Fatalf("zero-limit EarningFeed len = %d, want 0", len(got))
	}
}

func TestEarningFeedUsesLocalBoundariesForUTCAndFixedZone(t *testing.T) {
	t.Run("UTC penalty stamp", func(t *testing.T) {
		day := time.Date(2026, 12, 31, 0, 0, 0, 0, time.UTC)
		s := &State{QuotaDayLog: []QuotaDayRecord{{Date: day, Penalty: 4}}}
		events := s.EarningFeed(time.Date(2027, 1, 1, 0, 30, 0, 0, time.UTC), 20)
		if len(events) != 1 {
			t.Fatalf("events = %#v, want one penalty", events)
		}
		want := time.Date(2026, 12, 31, 23, 59, 0, 0, time.UTC)
		if !events[0].At.Equal(want) {
			t.Fatalf("penalty At = %v, want %v", events[0].At, want)
		}
	})

	t.Run("fixed-zone finish crosses local day from UTC stamp", func(t *testing.T) {
		loc := time.FixedZone("UTC+2", 2*3600)
		localDay := time.Date(2026, 7, 4, 0, 0, 0, 0, loc)
		finishedUTC := time.Date(2026, 7, 3, 22, 30, 0, 0, time.UTC)
		s := &State{
			Projects:    []Project{{ID: 1, Name: "General"}},
			QuotaDayLog: []QuotaDayRecord{{Date: localDay, Met: true, Progress: 5, Target: 5, Mode: QuotaModePoints}},
			Tasks:       []Task{feedDoneTask(1, 1, "Late UTC", 5, 0, finishedUTC)},
		}

		quotaMet := onlyQuotaMetEvents(s.EarningFeed(time.Date(2026, 7, 4, 12, 0, 0, 0, loc), 20))
		if len(quotaMet) != 1 {
			t.Fatalf("quota-met events = %#v, want 1", quotaMet)
		}
		want := time.Date(2026, 7, 4, 0, 30, 0, 0, loc)
		if !quotaMet[0].At.Equal(want) {
			t.Fatalf("quota-met At = %v, want %v", quotaMet[0].At, want)
		}
	})
}

func feedDoneTask(id, projectID int, title string, points, bonus int, finishedAt time.Time) Task {
	return Task{
		ID:          id,
		ProjectID:   projectID,
		Title:       title,
		State:       LifecycleDone,
		Points:      points,
		OnTimeBonus: bonus,
		FinishedAt:  &finishedAt,
	}
}

func eventKinds(events []EarningEvent) []EarningEventKind {
	out := make([]EarningEventKind, 0, len(events))
	for _, event := range events {
		out = append(out, event.Kind)
	}
	return out
}

func eventTimes(events []EarningEvent) []time.Time {
	out := make([]time.Time, 0, len(events))
	for _, event := range events {
		out = append(out, event.At)
	}
	return out
}

func completionTitles(events []EarningEvent) []string {
	var out []string
	for _, event := range events {
		if event.Kind == EventCompletion {
			out = append(out, event.Title)
		}
	}
	return out
}

func onlyQuotaMetEvents(events []EarningEvent) []EarningEvent {
	var out []EarningEvent
	for _, event := range events {
		if event.Kind == EventQuotaMet {
			out = append(out, event)
		}
	}
	return out
}
