package domain

import (
	"math"
	"testing"
	"time"
)

func TestEarnedIntradayAnchorsCountsVolatilityAndTarget(t *testing.T) {
	loc := time.FixedZone("UTC+2", 2*3600)
	now := time.Date(2026, time.January, 31, 11, 45, 0, 0, loc)
	first := time.Date(2026, time.January, 31, 0, 15, 0, 0, loc)
	second := time.Date(2026, time.January, 31, 10, 45, 0, 0, loc)
	yesterday := time.Date(2026, time.January, 30, 23, 30, 0, 0, loc)
	future := time.Date(2026, time.January, 31, 12, 0, 0, 0, loc)

	state := State{
		DailyQuotaConfig: DailyQuotaConfig{Enabled: true, Mode: QuotaModePoints, Target: 50},
		Tasks: []Task{
			finishedTask(1, yesterday, 100, 0),
			finishedTask(2, first, 5, 3),
			finishedTask(3, second, 4, 1),
			finishedTask(4, future, 99, 0),
		},
	}

	got := state.EarnedIntraday(now)
	if !got.HasData {
		t.Fatal("HasData = false, want true")
	}
	if !got.DayStart.Equal(time.Date(2026, time.January, 31, 0, 0, 0, 0, loc)) {
		t.Fatalf("DayStart = %v", got.DayStart)
	}
	if got.Target != 50 {
		t.Fatalf("Target = %d, want 50", got.Target)
	}
	if len(got.Anchors) != 27 {
		t.Fatalf("anchor count = %d, want 27", len(got.Anchors))
	}
	assertAnchor(t, got.Anchors, time.Date(2026, time.January, 31, 0, 0, 0, 0, loc), 0)
	assertAnchor(t, got.Anchors, first, 8)
	assertAnchor(t, got.Anchors, time.Date(2026, time.January, 31, 10, 30, 0, 0, loc), 8)
	assertAnchor(t, got.Anchors, second, 13)
	last := got.Anchors[len(got.Anchors)-1]
	if !last.At.Equal(now) || last.Cumulative != 13 {
		t.Fatalf("last anchor = (%v, %d), want live now cumulative 13", last.At, last.Cumulative)
	}
	if got.SlotCounts[0] != 1 || got.SlotCounts[21] != 1 {
		t.Fatalf("SlotCounts[0], [21] = %d, %d; want 1, 1", got.SlotCounts[0], got.SlotCounts[21])
	}
	if got.SlotCounts[22] != 0 {
		t.Fatalf("future slot count = %d, want 0", got.SlotCounts[22])
	}
	assertFloat(t, got.Volatility, 6.5)
}

func TestEarnedWeekStampsCumulativeAndSawtoothAtYearEdge(t *testing.T) {
	loc := time.FixedZone("UTC+2", 2*3600)
	now := time.Date(2026, time.January, 1, 13, 30, 0, 0, loc)
	monMorning := time.Date(2025, time.December, 29, 9, 0, 0, 0, loc)
	monAfternoon := time.Date(2025, time.December, 29, 13, 0, 0, 0, loc)
	tueNight := time.Date(2025, time.December, 30, 23, 30, 0, 0, loc)
	thuMorning := time.Date(2026, time.January, 1, 11, 0, 0, 0, loc)
	future := time.Date(2026, time.January, 1, 14, 0, 0, 0, loc)

	state := State{Tasks: []Task{
		finishedTask(1, monMorning, 5, 0),
		finishedTask(2, monAfternoon, 7, 0),
		finishedTask(3, tueNight, 4, 0),
		finishedTask(4, thuMorning, 6, 0),
		finishedTask(5, future, 99, 0),
	}}

	cum := state.EarnedWeekStamps(now, true)
	if !cum.HasData {
		t.Fatal("cumulative HasData = false, want true")
	}
	weekStart := time.Date(2025, time.December, 29, 0, 0, 0, 0, loc)
	if !cum.WeekStart.Equal(weekStart) {
		t.Fatalf("WeekStart = %v, want %v", cum.WeekStart, weekStart)
	}
	if !cum.Cumulative {
		t.Fatal("Cumulative = false, want true")
	}
	if len(cum.Anchors) != 12 {
		t.Fatalf("cumulative anchor count = %d, want 12", len(cum.Anchors))
	}
	assertAnchor(t, cum.Anchors, time.Date(2025, time.December, 29, 12, 0, 0, 0, loc), 5)
	assertAnchor(t, cum.Anchors, time.Date(2025, time.December, 30, 0, 0, 0, 0, loc), 12)
	assertAnchor(t, cum.Anchors, tueNight, 16)
	assertAnchor(t, cum.Anchors, time.Date(2026, time.January, 1, 12, 0, 0, 0, loc), 22)
	assertAnchor(t, cum.Anchors, now, 22)
	if cum.DayCounts != [7]int{2, 1, 0, 1, 0, 0, 0} {
		t.Fatalf("DayCounts = %#v", cum.DayCounts)
	}
	assertFloat(t, cum.Volatility, 22.0/3.0)

	saw := state.EarnedWeekStamps(now, false)
	if saw.Cumulative {
		t.Fatal("sawtooth Cumulative = true, want false")
	}
	assertAnchor(t, saw.Anchors, time.Date(2025, time.December, 30, 0, 0, 0, 0, loc), 0)
	assertAnchor(t, saw.Anchors, tueNight, 4)
	assertAnchor(t, saw.Anchors, time.Date(2025, time.December, 31, 0, 0, 0, 0, loc), 0)
	assertAnchor(t, saw.Anchors, thuMorning, 6)
	assertAnchor(t, saw.Anchors, now, 6)
}

func TestEarnedLineReadsEmptyHistory(t *testing.T) {
	now := time.Date(2026, time.March, 1, 9, 0, 0, 0, time.UTC)
	state := State{}

	daily := state.EarnedIntraday(now)
	if daily.HasData || len(daily.Anchors) != 0 {
		t.Fatalf("daily empty = HasData %v anchors %d", daily.HasData, len(daily.Anchors))
	}

	weekly := state.EarnedWeekStamps(now, true)
	if weekly.HasData || len(weekly.Anchors) != 0 {
		t.Fatalf("weekly empty = HasData %v anchors %d", weekly.HasData, len(weekly.Anchors))
	}
}

func TestEarnedIntradayUsesUTCBoundariesAtMonthEdge(t *testing.T) {
	now := time.Date(2026, time.March, 1, 0, 45, 0, 0, time.UTC)
	yesterday := time.Date(2026, time.February, 28, 23, 45, 0, 0, time.UTC)
	today := time.Date(2026, time.March, 1, 0, 30, 0, 0, time.UTC)
	state := State{Tasks: []Task{
		finishedTask(1, yesterday, 10, 0),
		finishedTask(2, today, 2, 1),
	}}

	got := state.EarnedIntraday(now)
	if !got.DayStart.Equal(time.Date(2026, time.March, 1, 0, 0, 0, 0, time.UTC)) {
		t.Fatalf("DayStart = %v", got.DayStart)
	}
	assertAnchor(t, got.Anchors, time.Date(2026, time.March, 1, 0, 0, 0, 0, time.UTC), 0)
	assertAnchor(t, got.Anchors, today, 3)
	assertAnchor(t, got.Anchors, now, 3)
	if got.SlotCounts[1] != 1 {
		t.Fatalf("SlotCounts[1] = %d, want 1", got.SlotCounts[1])
	}
}

func finishedTask(id int, at time.Time, points, bonus int) Task {
	return Task{
		ID:          id,
		Title:       "task",
		Points:      points,
		OnTimeBonus: bonus,
		FinishedAt:  &at,
	}
}

func assertAnchor(t *testing.T, anchors []EarnedAnchor, at time.Time, cumulative int) {
	t.Helper()
	for _, anchor := range anchors {
		if anchor.At.Equal(at) {
			if anchor.Cumulative != cumulative {
				t.Fatalf("anchor %v cumulative = %d, want %d", at, anchor.Cumulative, cumulative)
			}
			return
		}
	}
	t.Fatalf("missing anchor at %v", at)
}

func assertFloat(t *testing.T, got, want float64) {
	t.Helper()
	if math.Abs(got-want) > 0.000001 {
		t.Fatalf("float = %v, want %v", got, want)
	}
}
