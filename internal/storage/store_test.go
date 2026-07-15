package storage

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"wingletterminal/internal/domain"
)

// storeDeadline anchors an in-horizon Scheduled Deadline days out from the clock,
// for tests that need a valid deadline for AddTask but do not assert on its value.
func storeDeadline(c domain.Clock, days int) time.Time {
	d, err := domain.AnchorDeadline(c.Now(), days, nil)
	if err != nil {
		t := time.Time{}
		return t
	}
	return d
}

// TestLegacyDeadlinesMigrateOnLoad proves pre-overhaul data — a Task with no
// deadline and one anchored beyond the hard horizon — loads without crashing and is
// brought into the 0–7 day window by MigrateDeadlinesIntoHorizon, the sweep the app
// runs at startup (ADR-0011).
func TestLegacyDeadlinesMigrateOnLoad(t *testing.T) {
	path := filepath.Join(t.TempDir(), DataFileName)
	now := time.Date(2026, 6, 29, 12, 0, 0, 0, time.UTC)

	// A legacy file: one task with no "dueDate" key at all, one due far in the future.
	legacy := `{
  "version": 2,
  "goals": [{"id": 1, "title": "Ship"}],
  "nextGoalID": 2,
  "tasks": [
    {"id": 1, "goalID": 1, "title": "dateless"},
    {"id": 2, "goalID": 1, "title": "far", "dueDate": "2026-12-31T23:59:00Z"}
  ],
  "nextTaskID": 3
}`
	if err := os.WriteFile(path, []byte(legacy), 0o644); err != nil {
		t.Fatalf("seed legacy file: %v", err)
	}

	state, err := NewStore(path).Load()
	if err != nil {
		t.Fatalf("Load legacy file: %v", err)
	}

	if changed := state.MigrateDeadlinesIntoHorizon(now); changed != 2 {
		t.Fatalf("migrated %d tasks, want 2", changed)
	}
	for _, task := range state.ListTasks() {
		if task.DueDate == nil {
			t.Fatalf("task %q still has no deadline after migration", task.Title)
		}
		if days := domain.DaysUntil(*task.DueDate, now); days < 0 || days > domain.MaxHorizonDays {
			t.Fatalf("task %q deadline %d days out, want within 0–%d", task.Title, days, domain.MaxHorizonDays)
		}
	}
}

func TestRoundTripEmptyState(t *testing.T) {
	path := filepath.Join(t.TempDir(), DataFileName)
	store := NewStore(path)

	want := domain.NewState()
	if err := store.Save(want); err != nil {
		t.Fatalf("Save: %v", err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("expected data file at %q after Save: %v", path, err)
	}

	got, err := store.Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if got.Version != want.Version {
		t.Fatalf("round-trip Version = %d, want %d", got.Version, want.Version)
	}
	if got.TrendsConfig != domain.DefaultTrendsConfig() {
		t.Fatalf("round-trip TrendsConfig = %+v, want default %+v", got.TrendsConfig, domain.DefaultTrendsConfig())
	}
}

func TestRoundTripTrendsConfig(t *testing.T) {
	path := filepath.Join(t.TempDir(), DataFileName)
	store := NewStore(path)

	want := domain.NewState()
	want.TrendsConfig = domain.TrendsConfig{
		MomentumNoise:    false,
		Prediction:       true,
		WeeklyCumulative: false,
	}
	if err := store.Save(want); err != nil {
		t.Fatalf("Save: %v", err)
	}

	got, err := store.Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if got.TrendsConfig != want.TrendsConfig {
		t.Fatalf("round-trip TrendsConfig = %+v, want %+v", got.TrendsConfig, want.TrendsConfig)
	}
}

func TestLoadMissingFileReturnsEmptyState(t *testing.T) {
	path := filepath.Join(t.TempDir(), DataFileName)
	store := NewStore(path)

	got, err := store.Load()
	if err != nil {
		t.Fatalf("Load on missing file should not error, got: %v", err)
	}
	if got.Version != domain.SchemaVersion {
		t.Fatalf("Version = %d, want fresh state %d", got.Version, domain.SchemaVersion)
	}
}

func TestLoadEmptyFileReturnsEmptyState(t *testing.T) {
	path := filepath.Join(t.TempDir(), DataFileName)
	if err := os.WriteFile(path, []byte("   \n"), 0o644); err != nil {
		t.Fatalf("seed empty file: %v", err)
	}
	store := NewStore(path)

	got, err := store.Load()
	if err != nil {
		t.Fatalf("Load on empty file should not error, got: %v", err)
	}
	if got.Version != domain.SchemaVersion {
		t.Fatalf("Version = %d, want fresh state %d", got.Version, domain.SchemaVersion)
	}
}

func TestLoadCorruptFileErrorsClearly(t *testing.T) {
	path := filepath.Join(t.TempDir(), DataFileName)
	if err := os.WriteFile(path, []byte("{not json"), 0o644); err != nil {
		t.Fatalf("seed corrupt file: %v", err)
	}
	store := NewStore(path)

	if _, err := store.Load(); err == nil {
		t.Fatal("expected an error loading a corrupt file, got nil")
	}
}

// Persisting across runs: a second Store opened on the same path sees what the
// first wrote. This mirrors the binary being launched twice against its data
// file beside the executable.
func TestPersistsAcrossRuns(t *testing.T) {
	path := filepath.Join(t.TempDir(), DataFileName)

	first := NewStore(path)
	if err := first.Save(domain.NewState()); err != nil {
		t.Fatalf("first run Save: %v", err)
	}

	second := NewStore(path)
	got, err := second.Load()
	if err != nil {
		t.Fatalf("second run Load: %v", err)
	}
	if got.Version != domain.SchemaVersion {
		t.Fatalf("Version = %d, want %d", got.Version, domain.SchemaVersion)
	}
}

// Goals survive a restart: a Goal created and saved by one Store is listed by a
// second Store opened on the same path. This is the create → restart → list
// acceptance criterion for Issue 002.
func TestGoalsPersistAcrossRuns(t *testing.T) {
	path := filepath.Join(t.TempDir(), DataFileName)

	first := NewStore(path)
	state, err := first.Load()
	if err != nil {
		t.Fatalf("first run Load: %v", err)
	}
	created, err := state.AddGoal("Get fit", domain.RealClock{})
	if err != nil {
		t.Fatalf("AddGoal: %v", err)
	}
	if err := first.Save(state); err != nil {
		t.Fatalf("first run Save: %v", err)
	}

	second := NewStore(path)
	reloaded, err := second.Load()
	if err != nil {
		t.Fatalf("second run Load: %v", err)
	}
	goals := reloaded.ListGoals()
	if len(goals) != 1 {
		t.Fatalf("after restart listed %d goals, want 1", len(goals))
	}
	if goals[0].ID != created.ID || goals[0].Title != created.Title {
		t.Fatalf("reloaded goal = %+v, want %+v", goals[0], created)
	}
}

func TestLegacyGoalsWithoutNotesLoadWithEmptyNotes(t *testing.T) {
	path := filepath.Join(t.TempDir(), DataFileName)
	legacy := `{
  "version": 2,
  "goals": [{"id": 1, "title": "Get fit"}],
  "nextGoalID": 2,
  "tasks": [],
  "nextTaskID": 1
}`
	if err := os.WriteFile(path, []byte(legacy), 0o644); err != nil {
		t.Fatalf("seed legacy file: %v", err)
	}

	state, err := NewStore(path).Load()
	if err != nil {
		t.Fatalf("Load legacy goals: %v", err)
	}
	goals := state.ListGoals()
	if len(goals) != 1 {
		t.Fatalf("loaded %d goals, want 1", len(goals))
	}
	if len(goals[0].Notes) != 0 {
		t.Fatalf("legacy goal Notes = %+v, want empty", goals[0].Notes)
	}
}

// Tasks survive a restart with their frozen points intact: a Task created and
// saved by one Store is listed by a second Store opened on the same path. This
// is the "tasks persist across runs" acceptance criterion for Issue 003.
func TestTasksPersistAcrossRuns(t *testing.T) {
	path := filepath.Join(t.TempDir(), DataFileName)

	first := NewStore(path)
	state, err := first.Load()
	if err != nil {
		t.Fatalf("first run Load: %v", err)
	}
	goal, err := state.AddGoal("Get fit", domain.RealClock{})
	if err != nil {
		t.Fatalf("AddGoal: %v", err)
	}
	created, err := state.AddTask(goal.ID, "Buy running shoes",
		domain.TaskDrivers{Importance: 5, Complexity: 3},
		storeDeadline(domain.RealClock{}, 3), domain.RealClock{})
	if err != nil {
		t.Fatalf("AddTask: %v", err)
	}
	if err := first.Save(state); err != nil {
		t.Fatalf("first run Save: %v", err)
	}

	second := NewStore(path)
	reloaded, err := second.Load()
	if err != nil {
		t.Fatalf("second run Load: %v", err)
	}
	tasks := reloaded.ListTasks()
	if len(tasks) != 1 {
		t.Fatalf("after restart listed %d tasks, want 1", len(tasks))
	}
	if tasks[0].ID != created.ID || tasks[0].Title != created.Title {
		t.Fatalf("reloaded task = %+v, want %+v", tasks[0], created)
	}
	if tasks[0].Points != created.Points {
		t.Fatalf("reloaded points = %d, want frozen %d", tasks[0].Points, created.Points)
	}
}

// Lifecycle state, work intervals, and the points tally survive a restart: a
// Task started, worked, and finished by one Store is reloaded Done with its
// banked Elapsed Time and the tally credited by a second Store on the same path.
// This is Issue 006's "lifecycle state, intervals, and tally persist across runs"
// criterion. It also checks the crash-safety rule: nothing open is persisted.
func TestLifecycleAndTallyPersistAcrossRuns(t *testing.T) {
	path := filepath.Join(t.TempDir(), DataFileName)
	clock := domain.NewFakeClock(time.Date(2026, 6, 29, 9, 0, 0, 0, time.UTC))

	first := NewStore(path)
	state, err := first.Load()
	if err != nil {
		t.Fatalf("first run Load: %v", err)
	}
	goal, err := state.AddGoal("Get fit", domain.RealClock{})
	if err != nil {
		t.Fatalf("AddGoal: %v", err)
	}
	created, err := state.AddTask(goal.ID, "Run 5k",
		domain.TaskDrivers{Importance: 5, Complexity: 3}, storeDeadline(clock, 7), clock)
	if err != nil {
		t.Fatalf("AddTask: %v", err)
	}
	if err := state.StartTask(created.ID, clock); err != nil {
		t.Fatalf("StartTask: %v", err)
	}
	clock.Advance(25 * time.Minute)
	if err := state.FinishTask(created.ID, clock); err != nil {
		t.Fatalf("FinishTask: %v", err)
	}
	// Mirror the CLI's commit path: cap open intervals before saving.
	state.CapOpenIntervals(clock.Now())
	if err := first.Save(state); err != nil {
		t.Fatalf("first run Save: %v", err)
	}

	second := NewStore(path)
	reloaded, err := second.Load()
	if err != nil {
		t.Fatalf("second run Load: %v", err)
	}
	task, ok := reloaded.TaskByID(created.ID)
	if !ok {
		t.Fatalf("reloaded state missing task #%d", created.ID)
	}
	if task.State != domain.LifecycleDone {
		t.Fatalf("reloaded state = %s, want Done", task.State.Label())
	}
	if task.RunningSince != nil {
		t.Fatal("an open-ended interval was persisted; want none")
	}
	if got := task.Elapsed(clock.Now()); got != 25*time.Minute {
		t.Fatalf("reloaded Elapsed = %v, want 25m", got)
	}
	if reloaded.Balance.Available != created.Points || reloaded.Balance.Escrowed != 0 {
		t.Fatalf("reloaded balance = %+v, want available %d / escrowed 0", reloaded.Balance, created.Points)
	}
}

// The available/escrowed split persists across runs, and a pre-v2 single-number
// tally migrates cleanly on load (available = old total, escrowed = 0). This is
// Issue 008's persistence + migration criterion.
func TestBalancePersistsAndLegacyTallyMigrates(t *testing.T) {
	t.Run("split persists across runs", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), DataFileName)

		first := NewStore(path)
		state := domain.NewState()
		reserved, err := state.Balance.Credit(100)
		if err != nil {
			t.Fatalf("Credit: %v", err)
		}
		reserved, err = reserved.Reserve(30)
		if err != nil {
			t.Fatalf("Reserve: %v", err)
		}
		state.Balance = reserved // 70 available, 30 escrowed
		if err := first.Save(state); err != nil {
			t.Fatalf("Save: %v", err)
		}

		reloaded, err := NewStore(path).Load()
		if err != nil {
			t.Fatalf("Load: %v", err)
		}
		if reloaded.Balance.Available != 70 || reloaded.Balance.Escrowed != 30 {
			t.Fatalf("reloaded balance = %+v, want available 70 / escrowed 30", reloaded.Balance)
		}
		if reloaded.Balance.Total() != 100 {
			t.Fatalf("reloaded total = %d, want 100", reloaded.Balance.Total())
		}
	})

	t.Run("legacy single tally migrates", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), DataFileName)
		// A pre-v2 file: one "pointsTally" number, no "balance" object.
		legacy := `{"version":1,"goals":[],"nextGoalID":1,"tasks":[],"nextTaskID":1,"pointsTally":42}`
		if err := os.WriteFile(path, []byte(legacy), 0o644); err != nil {
			t.Fatalf("seed legacy file: %v", err)
		}

		reloaded, err := NewStore(path).Load()
		if err != nil {
			t.Fatalf("Load legacy: %v", err)
		}
		if reloaded.Balance.Available != 42 || reloaded.Balance.Escrowed != 0 {
			t.Fatalf("migrated balance = %+v, want available 42 / escrowed 0", reloaded.Balance)
		}
	})
}

// A wager persists across runs, and a date wager whose deadline passed while the
// app was closed auto-loses on the next launch (the run() launch-time sweep is
// simulated here by ResolveExpiredWagers after reload). This is Issue 009's
// "wager state persists; an expired date wager resolves on next launch" criterion.
func TestWagerPersistsAndExpiresOnNextLaunch(t *testing.T) {
	path := filepath.Join(t.TempDir(), DataFileName)
	clock := domain.NewFakeClock(time.Date(2026, 6, 29, 9, 0, 0, 0, time.UTC))

	// First run: seed points, create a task, place a date wager, save.
	first := NewStore(path)
	state, err := first.Load()
	if err != nil {
		t.Fatalf("first Load: %v", err)
	}
	goal, err := state.AddGoal("Ship it", domain.RealClock{})
	if err != nil {
		t.Fatalf("AddGoal: %v", err)
	}
	task, err := state.AddTask(goal.ID, "Write the report",
		domain.TaskDrivers{Importance: 4, Complexity: 2}, storeDeadline(clock, 3), clock)
	if err != nil {
		t.Fatalf("AddTask: %v", err)
	}
	credited, err := state.Balance.Credit(100)
	if err != nil {
		t.Fatalf("Credit: %v", err)
	}
	state.Balance = credited
	deadline := clock.Now().Add(24 * time.Hour)
	if _, err := state.PlaceDateWager(task.ID, 40, deadline, clock); err != nil {
		t.Fatalf("PlaceDateWager: %v", err)
	}
	state.CapOpenIntervals(clock.Now())
	if err := first.Save(state); err != nil {
		t.Fatalf("first Save: %v", err)
	}

	// Second run, still before the deadline: the wager reloads intact and active,
	// with the stake still escrowed.
	clock.Advance(12 * time.Hour)
	reloaded, err := NewStore(path).Load()
	if err != nil {
		t.Fatalf("second Load: %v", err)
	}
	if n := reloaded.ResolveExpiredWagers(clock.Now()); n != 0 {
		t.Fatalf("resolved %d wagers before deadline, want 0", n)
	}
	rt, _ := reloaded.TaskByID(task.ID)
	if rt.Wager == nil || rt.Wager.Outcome != domain.WagerPending {
		t.Fatalf("reloaded wager = %+v, want an active (pending) wager", rt.Wager)
	}
	if reloaded.Balance.Escrowed != 40 {
		t.Fatalf("reloaded escrow = %d, want 40 still held", reloaded.Balance.Escrowed)
	}

	// Third run, past the deadline and still unfinished: the launch sweep auto-loses
	// the wager, and that resolution itself persists.
	clock.Advance(24 * time.Hour) // now well past the deadline
	third := NewStore(path)
	reloaded2, err := third.Load()
	if err != nil {
		t.Fatalf("third Load: %v", err)
	}
	if n := reloaded2.ResolveExpiredWagers(clock.Now()); n != 1 {
		t.Fatalf("launch sweep resolved %d, want 1", n)
	}
	if err := third.Save(reloaded2); err != nil {
		t.Fatalf("third Save: %v", err)
	}

	final, err := NewStore(path).Load()
	if err != nil {
		t.Fatalf("final Load: %v", err)
	}
	ft, _ := final.TaskByID(task.ID)
	if ft.Wager.Outcome != domain.WagerLost {
		t.Fatalf("final wager outcome = %s, want lost", ft.Wager.Outcome.Label())
	}
	if final.Balance.Total() != 60 || final.Balance.Escrowed != 0 {
		t.Fatalf("final balance = %+v, want total 60 / escrowed 0", final.Balance)
	}
}

// The In-Review board marker survives a save→load round-trip (schema v5, Issue
// 079): a Task parked in In-Review reloads still In Progress with InReview set and
// paused, and an older file without the key decodes as not-in-review.
func TestInReviewMarkerRoundTrips(t *testing.T) {
	t.Run("v5 marker survives save then load", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), DataFileName)
		clock := domain.NewFakeClock(time.Date(2026, 6, 29, 9, 0, 0, 0, time.UTC))

		first := NewStore(path)
		state, err := first.Load()
		if err != nil {
			t.Fatalf("first Load: %v", err)
		}
		goal, err := state.AddGoal("Ship it", domain.RealClock{})
		if err != nil {
			t.Fatalf("AddGoal: %v", err)
		}
		task, err := state.AddTask(goal.ID, "Review the draft",
			domain.TaskDrivers{Importance: 4, Complexity: 2}, storeDeadline(clock, 3), clock)
		if err != nil {
			t.Fatalf("AddTask: %v", err)
		}
		if err := state.StartTask(task.ID, clock); err != nil {
			t.Fatalf("StartTask: %v", err)
		}
		clock.Advance(15 * time.Minute)
		if err := state.EnterReview(task.ID, clock); err != nil {
			t.Fatalf("EnterReview: %v", err)
		}
		if err := first.Save(state); err != nil {
			t.Fatalf("Save: %v", err)
		}
		if state.Version != domain.SchemaVersion {
			t.Fatalf("saved Version = %d, want %d", state.Version, domain.SchemaVersion)
		}

		reloaded, err := NewStore(path).Load()
		if err != nil {
			t.Fatalf("Load: %v", err)
		}
		rt, ok := reloaded.TaskByID(task.ID)
		if !ok {
			t.Fatalf("reloaded state missing task #%d", task.ID)
		}
		if !rt.InReview {
			t.Fatal("reloaded Task lost its InReview marker")
		}
		if rt.State != domain.LifecycleInProgress {
			t.Fatalf("reloaded state = %s, want In Progress", rt.State.Label())
		}
		if rt.RunningSince != nil {
			t.Fatal("reloaded In-Review Task is running; want paused")
		}
		if got := rt.Elapsed(clock.Now()); got != 15*time.Minute {
			t.Fatalf("reloaded Elapsed = %v, want banked 15m", got)
		}
	})

	t.Run("legacy file without the key decodes not-in-review", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), DataFileName)
		legacy := `{
  "version": 4,
  "goals": [{"id": 1, "title": "Ship"}],
  "nextGoalID": 2,
  "tasks": [
    {"id": 1, "projectID": 1, "title": "old", "state": 1, "dueDate": "2026-07-01T23:59:00Z"}
  ],
  "nextTaskID": 2
}`
		if err := os.WriteFile(path, []byte(legacy), 0o644); err != nil {
			t.Fatalf("seed legacy file: %v", err)
		}
		reloaded, err := NewStore(path).Load()
		if err != nil {
			t.Fatalf("Load legacy: %v", err)
		}
		rt, ok := reloaded.TaskByID(1)
		if !ok {
			t.Fatal("legacy state missing task #1")
		}
		if rt.InReview {
			t.Fatal("legacy Task decoded as In-Review; want false")
		}
	})
}

// DefaultPath must be stable so the binary reuses one data file across runs,
// and must resolve next to the executable rather than the working directory.
func TestDefaultPathIsStableAndBesideExecutable(t *testing.T) {
	p1, err := DefaultPath()
	if err != nil {
		t.Fatalf("DefaultPath: %v", err)
	}
	p2, err := DefaultPath()
	if err != nil {
		t.Fatalf("DefaultPath (second call): %v", err)
	}
	if p1 != p2 {
		t.Fatalf("DefaultPath not stable: %q vs %q", p1, p2)
	}

	exe, err := os.Executable()
	if err != nil {
		t.Fatalf("os.Executable: %v", err)
	}
	if got, want := filepath.Dir(p1), filepath.Dir(exe); got != want {
		t.Fatalf("data dir = %q, want executable dir %q", got, want)
	}
	if got, want := filepath.Base(p1), DataFileName; got != want {
		t.Fatalf("data file name = %q, want %q", got, want)
	}
}

// On read-only / non-writable media, Save returns a clear error and does not
// panic. We simulate "cannot write here" by pointing the data path inside a
// regular file, so the parent of the data file is not a directory.
func TestSaveOnUnwritableLocationErrorsClearly(t *testing.T) {
	dir := t.TempDir()
	notADir := filepath.Join(dir, "blocker")
	if err := os.WriteFile(notADir, []byte("x"), 0o644); err != nil {
		t.Fatalf("seed blocker file: %v", err)
	}
	// Parent "directory" is actually a file: writing under it must fail.
	store := NewStore(filepath.Join(notADir, DataFileName))

	err := store.Save(domain.NewState())
	if err == nil {
		t.Fatal("expected Save to error on an unwritable location, got nil")
	}
	if !strings.Contains(err.Error(), "not writable") &&
		!errors.Is(err, fs.ErrNotExist) &&
		!errors.Is(err, fs.ErrPermission) {
		t.Fatalf("expected a clear write-failure error, got: %v", err)
	}
}
