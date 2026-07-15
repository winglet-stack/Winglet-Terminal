// Package render holds Winglet Terminal's I/O-free presentation helpers: pure
// functions that turn domain values into display strings. It is the shared
// formatting layer for both front-ends — the bootstrap CLI (package main) and
// the Bubble Tea TUI (internal/tui) — so neither re-implements how a Balance,
// an elapsed duration, or a Wager reads on screen (ADR-0006).
//
// It may import domain; it must not import storage or tui. The dependency arrow
// stays one-way: domain ← render ← {main, tui} (ADR-0003).
package render

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"wingletterminal/internal/domain"
)

// DateLayout is the fixed calendar-date format used for wager-deadline display
// (and parsing, in the CLI). One layout, one source of truth.
const DateLayout = "2006-01-02"

// ParseRelativeDeadline turns a user-entered relative deadline into the absolute
// instant it denotes, anchored to now (ADR-0011). The input is "N" — due in N days
// (0–7, 0 == today) — optionally followed by a "HH:MM" time of day; without a time
// it snaps to the end of that day (23:59). The user never types a calendar date.
// Shared by both front-ends (CLI + TUI) so deadline entry validates identically.
func ParseRelativeDeadline(s string, now time.Time) (time.Time, error) {
	fields := strings.Fields(s)
	if len(fields) == 0 {
		return time.Time{}, fmt.Errorf("enter how many days from now (0–7), optionally a HH:MM time")
	}
	days, err := strconv.Atoi(fields[0])
	if err != nil {
		return time.Time{}, fmt.Errorf("days must be a whole number 0–7, got %q", fields[0])
	}
	var tod *domain.TimeOfDay
	if len(fields) >= 2 {
		t, err := parseHHMM(fields[1])
		if err != nil {
			return time.Time{}, err
		}
		tod = &t
	}
	return domain.AnchorDeadline(now, days, tod)
}

// ParsePrefilledDateDeadline parses the Inspector deadline-edit template. The UI
// owns the uneditable year prefix; the user supplies "DD-MM", optionally followed
// by "HH:MM". Missing time defaults to 23:59. The resulting instant must be in
// the future and inside the hard 0-7 day Planning Horizon.
func ParsePrefilledDateDeadline(s string, year int, now time.Time) (time.Time, error) {
	return ParsePrefilledDateDeadlineWithDefaultTime(s, year, now, domain.TimeOfDay{Hour: 23, Minute: 59})
}

// ParsePrefilledDateDeadlineWithDefaultTime is the same Inspector date template
// as ParsePrefilledDateDeadline, but callers may choose the time applied when
// the user supplies only DD-MM.
func ParsePrefilledDateDeadlineWithDefaultTime(s string, year int, now time.Time, defaultTime domain.TimeOfDay) (time.Time, error) {
	fields := strings.Fields(s)
	if len(fields) == 0 {
		return time.Time{}, fmt.Errorf("enter DD-MM, optionally a HH:MM time")
	}
	if len(fields) > 2 {
		return time.Time{}, fmt.Errorf("deadline must be DD-MM, optionally followed by HH:MM")
	}
	dayText, monthText, ok := strings.Cut(fields[0], "-")
	if !ok {
		return time.Time{}, fmt.Errorf("date must be DD-MM, got %q", fields[0])
	}
	day, dayErr := strconv.Atoi(dayText)
	month, monthErr := strconv.Atoi(monthText)
	if dayErr != nil || monthErr != nil {
		return time.Time{}, fmt.Errorf("date must be DD-MM, got %q", fields[0])
	}

	hour, minute := defaultTime.Hour, defaultTime.Minute
	if len(fields) == 2 {
		tod, err := parseHHMM(fields[1])
		if err != nil {
			return time.Time{}, err
		}
		hour, minute = tod.Hour, tod.Minute
	}

	loc := now.Location()
	due := time.Date(year, time.Month(month), day, hour, minute, 0, 0, loc)
	if due.Year() != year || int(due.Month()) != month || due.Day() != day {
		return time.Time{}, fmt.Errorf("date must be a real DD-MM date, got %q", fields[0])
	}
	if due.Before(now) {
		return time.Time{}, fmt.Errorf("deadline must not be in the past")
	}
	runway := domain.DaysUntil(due, now)
	if runway < 0 || runway > domain.MaxHorizonDays {
		return time.Time{}, fmt.Errorf("%w: anchored %d days out", domain.ErrDeadlineOutOfHorizon, runway)
	}
	return due, nil
}

// parseHHMM parses a "HH:MM" 24-hour time of day, rejecting anything else.
func parseHHMM(s string) (domain.TimeOfDay, error) {
	h, m, ok := strings.Cut(s, ":")
	hour, herr := strconv.Atoi(h)
	minute, merr := strconv.Atoi(m)
	if !ok || herr != nil || merr != nil {
		return domain.TimeOfDay{}, fmt.Errorf("time must be HH:MM (24-hour), got %q", s)
	}
	if hour < 0 || hour > 23 || minute < 0 || minute > 59 {
		return domain.TimeOfDay{}, fmt.Errorf("time of day must be 00:00–23:59, got %02d:%02d", hour, minute)
	}
	return domain.TimeOfDay{Hour: hour, Minute: minute}, nil
}

// RelativeDeadline renders a Scheduled Deadline in the relative, counting-down form
// the UI always shows (ADR-0011) — "due today", "due tomorrow", "due in N days", or
// "overdue by N days" — computed from the same day math the urgency model uses. A
// nil deadline (only legacy data before migration) reads as "no deadline".
func RelativeDeadline(due *time.Time, now time.Time) string {
	if due == nil {
		return "no deadline"
	}
	switch d := domain.DaysUntil(*due, now); {
	case d < 0:
		return fmt.Sprintf("overdue by %d day%s", -d, plural(-d))
	case d == 0:
		return "due today"
	case d == 1:
		return "due tomorrow"
	default:
		return fmt.Sprintf("due in %d days", d)
	}
}

// TimeLeft renders a Scheduled Deadline as a compact countdown clock. It keeps
// the day component aligned with domain.DaysUntil's calendar-day behaviour while
// using the absolute instant for the HH:MM remainder.
func TimeLeft(due *time.Time, now time.Time) string {
	if due == nil {
		return "no deadline"
	}
	diff := due.Sub(now)
	if diff < 0 {
		return "+" + timeLeftParts(now, *due)
	}
	return timeLeftParts(*due, now)
}

// ExactDeadline renders a Scheduled Deadline as an absolute, single-line instant
// for read-only inspection. Nil deadlines only occur in legacy defensive data.
func ExactDeadline(due *time.Time) string {
	if due == nil {
		return "no deadline"
	}
	return due.Format("Mon 02-01-2006 15:04")
}

func timeLeftParts(later, earlier time.Time) string {
	diff := later.Sub(earlier)
	if diff < 24*time.Hour {
		return hhmm(diff)
	}

	days := domain.DaysUntil(later, earlier)
	for days > 0 && earlier.AddDate(0, 0, days).After(later) {
		days--
	}
	remainder := later.Sub(earlier.AddDate(0, 0, days))
	return fmt.Sprintf("%dd %s", days, hhmm(remainder))
}

func hhmm(d time.Duration) string {
	if d < 0 {
		d = -d
	}
	totalMinutes := int(d / time.Minute)
	return fmt.Sprintf("%02d:%02d", totalMinutes/60, totalMinutes%60)
}

func plural(n int) string {
	if n == 1 {
		return ""
	}
	return "s"
}

// Balance renders the Points economy as available / escrowed / total, the shape
// surfaced wherever a tally used to be a single number. Escrowed points are
// reserved against open Wagers (ADR-0005).
func Balance(b domain.Balance) string {
	return fmt.Sprintf("%d available, %d escrowed (%d total)", b.Available, b.Escrowed, b.Total())
}

// Elapsed renders an active-time duration to whole seconds, the precision the
// console surfaces (e.g. "0s", "1m30s").
func Elapsed(d time.Duration) string {
	return d.Round(time.Second).String()
}

// TimeBudgetLeft renders a Time wager's remaining elapsed-time budget for the
// Inspector Wager row. Negative remaining time is floored at zero: the wager is
// already over budget, but settlement still happens on finish.
func TimeBudgetLeft(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	total := int(d.Round(time.Second) / time.Second)
	hours := total / 3600
	minutes := (total % 3600) / 60
	seconds := total % 60

	parts := make([]string, 0, 3)
	if hours > 0 {
		parts = append(parts, fmt.Sprintf("%dh", hours))
	}
	if hours > 0 || minutes > 0 {
		parts = append(parts, fmt.Sprintf("%dm", minutes))
	}
	parts = append(parts, fmt.Sprintf("%ds", seconds))
	return "[" + strings.Join(parts, " ") + " left]"
}

// Stopwatch renders an active-time duration as a fixed-width HH:MM:SS clock for
// the TUI's live status-bar timer (ADR-0007), distinct from the compact Elapsed
// form. A negative span (clock skew) renders as 00:00:00 rather than a sign.
func Stopwatch(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	total := int(d / time.Second)
	return fmt.Sprintf("%02d:%02d:%02d", total/3600, (total%3600)/60, total%60)
}

// WagerTarget renders a wager's win condition for display.
func WagerTarget(w domain.Wager) string {
	switch w.Kind {
	case domain.WagerDate:
		if w.Deadline != nil {
			return "finish by " + ExactDeadline(w.Deadline)
		}
		return "finish by deadline"
	default:
		return "finish within " + Elapsed(w.Duration)
	}
}

// Wager renders a Task's wager (kind, stake, win condition, outcome) for the
// detail view, or "none" when no wager has been placed.
func Wager(w *domain.Wager) string {
	if w == nil {
		return "none"
	}
	return fmt.Sprintf("%d points, %s wager — %s [%s]",
		w.Stake, w.Kind.Label(), WagerTarget(*w), w.Outcome.Label())
}

// GoalDateLayout is the European DD.MM.YYYY order the Main Screen mockup uses for
// the Goal table's Date Created column. It is a presentation choice, distinct from
// the ISO DateLayout used for wager dates.
const GoalDateLayout = "02.01.2006"

// GoalDate renders a Goal's creation time for the Main Screen's Date Created
// column in DD.MM.YYYY order. A zero time — a legacy Goal persisted before the
// timestamp existed — renders "-" rather than a bogus year-1 date.
func GoalDate(t time.Time) string {
	if t.IsZero() {
		return "-"
	}
	return t.Format(GoalDateLayout)
}

// Percent renders a whole-number percentage (e.g. the Goal table's Progress
// column) as "N%".
func Percent(n int) string {
	return strconv.Itoa(n) + "%"
}

const (
	progressBarCellCount = 10
	progressBarFill      = "█"
	progressBarTrack     = "░"
)

// ProgressBar renders a fixed 10-cell progress bar with a right-aligned
// percentage suffix. It is intentionally hue-free; callers apply the neutral
// brightness tones from ProgressBarFillTone and ProgressBarTrackTone.
func ProgressBar(percent int) string {
	filled, track, suffix := ProgressBarSegments(percent)
	return filled + track + suffix
}

// ProgressBarSegments splits the bar so UI adapters can style filled and track
// cells independently while sharing the exact same geometry as ProgressBar.
func ProgressBarSegments(percent int) (filled, track, suffix string) {
	percent = clampPercent(percent)
	filledCells := (percent*progressBarCellCount + 50) / 100
	if filledCells > progressBarCellCount {
		filledCells = progressBarCellCount
	}
	return strings.Repeat(progressBarFill, filledCells),
		strings.Repeat(progressBarTrack, progressBarCellCount-filledCells),
		fmt.Sprintf(" %3d%%", percent)
}

func clampPercent(percent int) int {
	if percent < 0 {
		return 0
	}
	if percent > 100 {
		return 100
	}
	return percent
}

// WagerBadge renders a compact marker flagging a Task that carries an *active*
// (still-pending) Wager, for list views (Issue 015). An absent or already-settled
// Wager yields "" so only live stakes are badged. The leading space lets callers
// append it directly after a title.
func WagerBadge(w *domain.Wager) string {
	if w == nil || !w.IsActive() {
		return ""
	}
	return " ⚑"
}
