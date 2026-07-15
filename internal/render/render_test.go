package render

import (
	"strings"
	"testing"
	"time"

	"wingletterminal/internal/domain"
)

func TestStopwatch(t *testing.T) {
	cases := []struct {
		d    time.Duration
		want string
	}{
		{0, "00:00:00"},
		{65 * time.Second, "00:01:05"},
		{(2*3600 + 3*60 + 9) * time.Second, "02:03:09"},
		{-5 * time.Second, "00:00:00"}, // clock skew floors to zero, no sign
		{1500 * time.Millisecond, "00:00:01"},
	}
	for _, c := range cases {
		if got := Stopwatch(c.d); got != c.want {
			t.Errorf("Stopwatch(%v) = %q, want %q", c.d, got, c.want)
		}
	}
}

func TestTimeBudgetLeft(t *testing.T) {
	cases := []struct {
		d    time.Duration
		want string
	}{
		{40*time.Minute + 30*time.Second, "[40m 30s left]"},
		{2*time.Hour + time.Second, "[2h 0m 1s left]"},
		{0, "[0s left]"},
		{-time.Second, "[0s left]"},
	}
	for _, c := range cases {
		if got := TimeBudgetLeft(c.d); got != c.want {
			t.Fatalf("TimeBudgetLeft(%v) = %q, want %q", c.d, got, c.want)
		}
	}
}

func TestPointsCompositeOnlyShowsEarnedOnTimeBonus(t *testing.T) {
	cases := []struct {
		name string
		task domain.Task
		want string
	}{
		{
			name: "done on time",
			task: domain.Task{State: domain.LifecycleDone, Points: 50, OnTimeBonus: 10},
			want: "60 [50 +10]",
		},
		{
			name: "to do hides potential bonus",
			task: domain.Task{State: domain.LifecycleToDo, Points: 50, OnTimeBonus: 10},
			want: "50",
		},
		{
			name: "in progress hides potential bonus",
			task: domain.Task{State: domain.LifecycleInProgress, Points: 50, OnTimeBonus: 10},
			want: "50",
		},
		{
			name: "done late has no bonus",
			task: domain.Task{State: domain.LifecycleDone, Points: 50},
			want: "50",
		},
		{
			name: "abandoned hides bonus",
			task: domain.Task{State: domain.LifecycleAbandoned, Points: 50, OnTimeBonus: 10},
			want: "50",
		},
	}
	for _, c := range cases {
		if got := PlainPointsComposite(c.task); got != c.want {
			t.Fatalf("%s: PlainPointsComposite = %q, want %q", c.name, got, c.want)
		}
		if got := plainStyledSegments(PointsComposite(c.task)); got != c.want {
			t.Fatalf("%s: PointsComposite text = %q, want %q", c.name, got, c.want)
		}
	}
}

func TestPointsCompositeStylesTotalBaseAndBonus(t *testing.T) {
	segments := PointsComposite(domain.Task{State: domain.LifecycleDone, Points: 50, OnTimeBonus: 10})
	if len(segments) != 3 {
		t.Fatalf("PointsComposite segments = %d, want 3: %+v", len(segments), segments)
	}
	if segments[0].Text != "60 [50 " || segments[0].Style.Foreground != FieldTone(FieldTonePoints) {
		t.Fatalf("total/base segment = %+v, want points tone", segments[0])
	}
	if segments[1].Text != "+10" || segments[1].Style.Foreground != SignalTone(1) {
		t.Fatalf("bonus segment = %+v, want green tone", segments[1])
	}
	if segments[2].Text != "]" || segments[2].Style.Foreground != FieldTone(FieldTonePoints) {
		t.Fatalf("closing segment = %+v, want points tone", segments[2])
	}
}

func plainStyledSegments(segments []StyledTextSegment) string {
	var b strings.Builder
	for _, segment := range segments {
		b.WriteString(segment.Text)
	}
	return b.String()
}

func TestWagerBadge(t *testing.T) {
	if got := WagerBadge(nil); got != "" {
		t.Errorf("WagerBadge(nil) = %q, want empty", got)
	}
	pending := &domain.Wager{Outcome: domain.WagerPending}
	if got := WagerBadge(pending); got == "" {
		t.Error("an active wager should be badged, got empty")
	}
	for _, o := range []domain.WagerOutcome{domain.WagerWon, domain.WagerLost} {
		if got := WagerBadge(&domain.Wager{Outcome: o}); got != "" {
			t.Errorf("a settled (%s) wager should not be badged, got %q", o.Label(), got)
		}
	}
}

func TestParseRelativeDeadlineAnchors(t *testing.T) {
	now := time.Date(2026, 6, 29, 9, 15, 0, 0, time.UTC)

	// Bare days default to the end of that day (23:59).
	got, err := ParseRelativeDeadline("3", now)
	if err != nil {
		t.Fatalf("ParseRelativeDeadline(3): %v", err)
	}
	if want := time.Date(2026, 7, 2, 23, 59, 0, 0, time.UTC); !got.Equal(want) {
		t.Fatalf("'3' = %v, want end-of-day %v", got, want)
	}

	// An explicit HH:MM is honoured.
	got, err = ParseRelativeDeadline("2 14:30", now)
	if err != nil {
		t.Fatalf("ParseRelativeDeadline(2 14:30): %v", err)
	}
	if want := time.Date(2026, 7, 1, 14, 30, 0, 0, time.UTC); !got.Equal(want) {
		t.Fatalf("'2 14:30' = %v, want %v", got, want)
	}
}

func TestParseRelativeDeadlineRejects(t *testing.T) {
	now := time.Date(2026, 6, 29, 9, 0, 0, 0, time.UTC)
	for _, in := range []string{"", "nope", "8", "-1", "3 25:00", "3 noon"} {
		if _, err := ParseRelativeDeadline(in, now); err == nil {
			t.Errorf("ParseRelativeDeadline(%q) accepted, want an error", in)
		}
	}
}

func TestParsePrefilledDateDeadlineAnchors(t *testing.T) {
	now := time.Date(2026, 7, 1, 10, 0, 0, 0, time.UTC)
	got, err := ParsePrefilledDateDeadline("02-07", 2026, now)
	if err != nil {
		t.Fatalf("ParsePrefilledDateDeadline default time: %v", err)
	}
	if want := time.Date(2026, 7, 2, 23, 59, 0, 0, time.UTC); !got.Equal(want) {
		t.Fatalf("default time = %v, want %v", got, want)
	}

	got, err = ParsePrefilledDateDeadline("03-07 08:30", 2026, now)
	if err != nil {
		t.Fatalf("ParsePrefilledDateDeadline explicit time: %v", err)
	}
	if want := time.Date(2026, 7, 3, 8, 30, 0, 0, time.UTC); !got.Equal(want) {
		t.Fatalf("explicit time = %v, want %v", got, want)
	}
}

func TestParsePrefilledDateDeadlineWithDefaultTime(t *testing.T) {
	now := time.Date(2026, 7, 1, 10, 0, 0, 0, time.UTC)
	got, err := ParsePrefilledDateDeadlineWithDefaultTime("02-07", 2026, now, domain.TimeOfDay{Hour: 18, Minute: 45})
	if err != nil {
		t.Fatalf("ParsePrefilledDateDeadlineWithDefaultTime default time: %v", err)
	}
	if want := time.Date(2026, 7, 2, 18, 45, 0, 0, time.UTC); !got.Equal(want) {
		t.Fatalf("default time = %v, want %v", got, want)
	}

	got, err = ParsePrefilledDateDeadlineWithDefaultTime("02-07 07:30", 2026, now, domain.TimeOfDay{Hour: 18, Minute: 45})
	if err != nil {
		t.Fatalf("ParsePrefilledDateDeadlineWithDefaultTime explicit time: %v", err)
	}
	if want := time.Date(2026, 7, 2, 7, 30, 0, 0, time.UTC); !got.Equal(want) {
		t.Fatalf("explicit time = %v, want %v", got, want)
	}
}

func TestParsePrefilledDateDeadlineRejects(t *testing.T) {
	now := time.Date(2026, 7, 1, 10, 0, 0, 0, time.UTC)
	for _, in := range []string{"", "01-07 09:59", "09-07", "31-02", "02-07 25:00", "02/07"} {
		if _, err := ParsePrefilledDateDeadline(in, 2026, now); err == nil {
			t.Errorf("ParsePrefilledDateDeadline(%q) accepted, want an error", in)
		}
	}
}

func TestRelativeDeadlineForms(t *testing.T) {
	now := time.Date(2026, 6, 29, 12, 0, 0, 0, time.UTC)
	at := func(days int) *time.Time {
		d := now.AddDate(0, 0, days)
		return &d
	}
	cases := []struct {
		due  *time.Time
		want string
	}{
		{nil, "no deadline"},
		{at(0), "due today"},
		{at(1), "due tomorrow"},
		{at(3), "due in 3 days"},
		{at(-1), "overdue by 1 day"},
		{at(-2), "overdue by 2 days"},
	}
	for _, c := range cases {
		if got := RelativeDeadline(c.due, now); got != c.want {
			t.Errorf("RelativeDeadline = %q, want %q", got, c.want)
		}
	}
}

func TestTimeLeftForms(t *testing.T) {
	now := time.Date(2026, 6, 29, 12, 0, 0, 0, time.UTC)
	at := func(d time.Duration) *time.Time {
		due := now.Add(d)
		return &due
	}
	cases := []struct {
		name string
		due  *time.Time
		want string
	}{
		{"nil", nil, "no deadline"},
		{"six days plus", at(6*24*time.Hour + 23*time.Hour + 42*time.Minute), "6d 23:42"},
		{"one day plus", at(25*time.Hour + 5*time.Minute), "1d 01:05"},
		{"under final day", at(23*time.Hour + 59*time.Minute), "23:59"},
		{"under one hour", at(47 * time.Minute), "00:47"},
		{"exactly zero", at(0), "00:00"},
		{"overdue under day", at(-(3*time.Hour + 47*time.Minute)), "+03:47"},
		{"overdue over day", at(-(25*time.Hour + 5*time.Minute)), "+1d 01:05"},
	}
	for _, c := range cases {
		if got := TimeLeft(c.due, now); got != c.want {
			t.Errorf("%s: TimeLeft = %q, want %q", c.name, got, c.want)
		}
	}
}

func TestTimeLeftDropsDayInsideFinalTwentyFourHoursAcrossCalendarBoundary(t *testing.T) {
	now := time.Date(2026, 6, 29, 23, 30, 0, 0, time.UTC)
	due := time.Date(2026, 6, 30, 1, 15, 0, 0, time.UTC)
	if got, want := TimeLeft(&due, now), "01:45"; got != want {
		t.Fatalf("TimeLeft across calendar boundary = %q, want %q", got, want)
	}
}

func TestExactDeadline(t *testing.T) {
	due := time.Date(2026, 7, 2, 23, 59, 0, 0, time.UTC)
	if got, want := ExactDeadline(&due), "Thu 02-07-2026 23:59"; got != want {
		t.Fatalf("ExactDeadline = %q, want %q", got, want)
	}
	if got := ExactDeadline(nil); got != "no deadline" {
		t.Fatalf("ExactDeadline(nil) = %q, want no deadline", got)
	}
}

func TestWagerTargetDateUsesExactInstant(t *testing.T) {
	deadline := time.Date(2026, 7, 2, 23, 59, 0, 0, time.UTC)
	w := domain.Wager{Kind: domain.WagerDate, Deadline: &deadline}
	if got, want := WagerTarget(w), "finish by Thu 02-07-2026 23:59"; got != want {
		t.Fatalf("WagerTarget(date) = %q, want %q", got, want)
	}
}

func TestProgressBar(t *testing.T) {
	cases := []struct {
		percent int
		filled  int
		track   int
		suffix  string
	}{
		{0, 0, 10, "   0%"},
		{42, 4, 6, "  42%"},
		{100, 10, 0, " 100%"},
	}
	for _, c := range cases {
		got := ProgressBar(c.percent)
		if filled := strings.Count(got, "█"); filled != c.filled {
			t.Fatalf("ProgressBar(%d) filled cells = %d, want %d in %q", c.percent, filled, c.filled, got)
		}
		if track := strings.Count(got, "░"); track != c.track {
			t.Fatalf("ProgressBar(%d) track cells = %d, want %d in %q", c.percent, track, c.track, got)
		}
		if !strings.HasSuffix(got, c.suffix) {
			t.Fatalf("ProgressBar(%d) suffix = %q, want suffix %q", c.percent, got, c.suffix)
		}
	}
}
