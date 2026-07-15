// Command winglet-terminal is the portable console task-planner's entrypoint.
//
// Interactive terminal (no args, TTY stdin): launches the Bubble Tea TUI
// (internal/tui). Non-interactive or piped stdin: scriptable CLI subcommands.
//
// Examples:
//
//	winglet-terminal                       # TUI when interactive; goal list otherwise
//	winglet-terminal goal list             # list goals
//	winglet-terminal goal add <title>      # create a goal
//	winglet-terminal task list             # list tasks
//	winglet-terminal task add <goalID> <title>   # questionnaire → create task (General Project)
//
// Domain logic lives in internal/domain (UI-agnostic). Persistence is JSON beside
// the executable. See README.md and CONTEXT.md for navigation and vocabulary.
package main

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"time"

	"golang.org/x/term"

	"wingletterminal/internal/domain"
	"wingletterminal/internal/render"
	"wingletterminal/internal/storage"
	"wingletterminal/internal/tui"
)

// dueDateLayout is the fixed date format used for Due Date entry and display.
// The canonical layout now lives in internal/render (shared with the TUI); this
// alias keeps the CLI's parse/format call sites unchanged.
const dueDateLayout = render.DateLayout

func main() {
	if err := run(os.Args[1:], os.Stdin, os.Stdout, domain.RealClock{}); err != nil {
		fmt.Fprintln(os.Stderr, "winglet-terminal:", err)
		os.Exit(1)
	}
}

func run(args []string, in io.Reader, out io.Writer, clock domain.Clock) error {
	path, err := storage.DefaultPath()
	if err != nil {
		return err
	}
	store := storage.NewStore(path)

	state, err := store.Load()
	if err != nil {
		return err
	}

	// Bring any legacy Tasks into the hard Planning Horizon (ADR-0011) and settle
	// any date wagers whose deadline passed while the app was closed (ADR-0005
	// auto-loss), then persist when either changed anything so the repair is
	// durable. The Weekly Review is explicitly read-only — it renders the stored
	// state as-is and never writes the migration back.
	if !isWeeklyReviewCommand(args) {
		dirty := state.MigrateDeadlinesIntoHorizon(clock.Now()) > 0
		dirty = state.ResolveExpiredWagers(clock.Now()) > 0 || dirty
		if dirty {
			if err := commitState(store, state, clock); err != nil {
				return err
			}
		}
	}

	switch {
	case len(args) == 0:
		// No args on an interactive terminal launches the persistent TUI; a
		// piped/redirected stream keeps today's scriptable status output and
		// also keeps the buffer-backed CLI tests on the deterministic text path
		// (ADR-0006). The TUI quits through the same commitState save seam.
		if isInteractive(in, out) {
			return tui.Run(state, clock, func() error {
				return commitState(store, state, clock)
			})
		}
		return listGoals(out, state)

	case args[0] == "goal" && len(args) >= 2 && args[1] == "list":
		return listGoals(out, state)

	case args[0] == "goal" && len(args) >= 2 && args[1] == "add":
		title := strings.TrimSpace(strings.Join(args[2:], " "))
		g, err := state.AddGoal(title, clock)
		if err != nil {
			return err
		}
		if err := commitState(store, state, clock); err != nil {
			return err
		}
		fmt.Fprintf(out, "Created goal #%d: %s\n\n", g.ID, g.Title)
		return listGoals(out, state)

	case args[0] == "task" && len(args) >= 2 && args[1] == "list":
		return listTasks(out, state, clock)

	case args[0] == "task" && len(args) >= 2 && args[1] == "matrix":
		return showMatrix(out, state, clock)

	case isWeeklyReviewCommand(args):
		return showWeeklyReview(out, state, clock)

	case args[0] == "task" && len(args) >= 2 && args[1] == "add":
		return addTask(args[2:], in, out, store, state, clock)

	case args[0] == "task" && len(args) >= 2 && args[1] == "due":
		return setTaskDue(args[2:], out, store, state, clock)

	case args[0] == "task" && len(args) >= 2 && isLifecycleAction(args[1]):
		return runLifecycle(args[1], args[2:], out, store, state, clock)

	case args[0] == "task" && len(args) >= 2 && args[1] == "show":
		return showTask(args[2:], out, state, clock)

	case args[0] == "task" && len(args) >= 2 && args[1] == "points":
		fmt.Fprintf(out, "Points: %s\n", render.Balance(state.Balance))
		return nil

	case args[0] == "task" && len(args) >= 2 && args[1] == "wager":
		return placeWager(args[2:], out, store, state, clock)

	default:
		return fmt.Errorf("unknown command %q\nusage:\n  winglet-terminal goal list\n  winglet-terminal goal add <title>\n  winglet-terminal task list\n  winglet-terminal task matrix\n  winglet-terminal review\n  winglet-terminal task add <goalID> <title>\n  winglet-terminal task due <taskID> <daysFromNow 0-7> [HH:MM]\n  winglet-terminal task start|pause|resume|finish|abandon <taskID>\n  winglet-terminal task show <taskID>\n  winglet-terminal task points\n  winglet-terminal task wager time <taskID> <stake> <duration e.g. 30m>\n  winglet-terminal task wager date <taskID> <stake> <YYYY-MM-DD>",
			strings.Join(args, " "))
	}
}

// isInteractive reports whether the invocation is attached to a real terminal on
// both stdin and stdout. Only then is launching the full-screen Bubble Tea TUI
// safe; a piped or redirected stream (including the buffer-backed test harness)
// falls back to the scriptable status/usage output so headless invocations never
// hang trying to enter raw mode (ADR-0006).
func isInteractive(in io.Reader, out io.Writer) bool {
	inFile, ok := in.(*os.File)
	if !ok {
		return false
	}
	outFile, ok := out.(*os.File)
	if !ok {
		return false
	}
	return term.IsTerminal(int(inFile.Fd())) && term.IsTerminal(int(outFile.Fd()))
}

func isWeeklyReviewCommand(args []string) bool {
	if len(args) == 1 && (args[0] == "review" || args[0] == "weekly-review") {
		return true
	}
	return len(args) == 2 && args[0] == "task" && args[1] == "review"
}

// commitState caps any open work interval at the current time before saving, so
// the data file (written at exit) never holds an open-ended timer and a forgotten
// running Task cannot inflate Elapsed Time on the next run (Requirements §6).
func commitState(store *storage.Store, state *domain.State, clock domain.Clock) error {
	state.CapOpenIntervals(clock.Now())
	return store.Save(state)
}

// addTask attaches a Task to an existing Goal: it parses the goal id and title
// from args, runs the fixed questionnaire against in, then creates, persists,
// and lists. The goal must already exist (CONTEXT.md) — goals are not invented
// inline here.
func addTask(args []string, in io.Reader, out io.Writer, store *storage.Store, state *domain.State, clock domain.Clock) error {
	if len(args) < 2 {
		return fmt.Errorf("usage: winglet-terminal task add <goalID> <title>")
	}
	goalID, err := strconv.Atoi(args[0])
	if err != nil {
		return fmt.Errorf("goal id must be a number, got %q", args[0])
	}
	title := strings.TrimSpace(strings.Join(args[1:], " "))

	r := bufio.NewReader(in)
	drivers, err := askQuestionnaire(r, out)
	if err != nil {
		return err
	}
	deadline, err := askDeadline(r, out, clock)
	if err != nil {
		return err
	}

	warning := dailyLoadWarning(state, goalID, deadline)
	project, ok := state.GeneralProjectForGoal(goalID)
	if !ok {
		return fmt.Errorf("%w: General for goal #%d", domain.ErrProjectNotFound, goalID)
	}
	t, err := state.AddTask(project.ID, title, drivers, deadline, clock)
	if err != nil {
		return err
	}
	if err := commitState(store, state, clock); err != nil {
		return err
	}
	if warning != "" {
		fmt.Fprintf(out, "\n%s\n", warning)
	}
	fmt.Fprintf(out, "\nCreated task #%d: %s (%d points)\n\n", t.ID, t.Title, t.Points)
	return listTasks(out, state, clock)
}

func dailyLoadWarning(state *domain.State, goalID int, deadline time.Time) string {
	load := state.DailyLoad(goalID, deadline)
	if load < domain.DailyLoadSoftLimit {
		return ""
	}
	goal := fmt.Sprintf("#%d", goalID)
	for _, g := range state.ListGoals() {
		if g.ID == goalID {
			goal = g.Title
			break
		}
	}
	return fmt.Sprintf("Warning: Daily Load for %s under Goal %q is overloaded (%d open tasks already).",
		deadline.Format(render.DateLayout), goal, load)
}

// setTaskDue re-anchors an existing Task's Scheduled Deadline (CONTEXT.md: the
// deadline is editable). The arguments are "N" — due in N days (0–7) — optionally
// followed by a HH:MM time; the deadline stays inside the hard Planning Horizon.
// Effective urgency recomputes from the new deadline on the next read; the frozen
// points are untouched.
func setTaskDue(args []string, out io.Writer, store *storage.Store, state *domain.State, clock domain.Clock) error {
	if len(args) < 2 {
		return fmt.Errorf("usage: winglet-terminal task due <taskID> <daysFromNow 0-7> [HH:MM]")
	}
	id, err := strconv.Atoi(args[0])
	if err != nil {
		return fmt.Errorf("task id must be a number, got %q", args[0])
	}
	deadline, err := render.ParseRelativeDeadline(strings.Join(args[1:], " "), clock.Now())
	if err != nil {
		return err
	}
	if err := state.SetTaskDueDate(id, &deadline, clock); err != nil {
		return err
	}
	if err := commitState(store, state, clock); err != nil {
		return err
	}
	return listTasks(out, state, clock)
}

// placeWager stakes points on a Task's outcome (ADR-0005):
//
//	task wager time <taskID> <stake> <duration>   # win if Elapsed < duration
//	task wager date <taskID> <stake> <YYYY-MM-DD>  # win if finished before date
//
// The stake is reserved from available into escrow; placement is rejected (with a
// clear error and no points moved) for a closed Task, an already-active wager,
// insufficient available points, or an invalid stake/target. On success it reports
// the wager and the resulting available/escrowed balances.
func placeWager(args []string, out io.Writer, store *storage.Store, state *domain.State, clock domain.Clock) error {
	const usage = "usage:\n  winglet-terminal task wager time <taskID> <stake> <duration e.g. 30m>\n  winglet-terminal task wager date <taskID> <stake> <YYYY-MM-DD>"
	if len(args) < 4 {
		return fmt.Errorf(usage)
	}
	kind := args[0]
	id, err := strconv.Atoi(args[1])
	if err != nil {
		return fmt.Errorf("task id must be a number, got %q", args[1])
	}
	stake, err := strconv.Atoi(args[2])
	if err != nil {
		return fmt.Errorf("stake must be a number, got %q", args[2])
	}

	var w domain.Wager
	switch kind {
	case "time":
		dur, err := time.ParseDuration(args[3])
		if err != nil {
			return fmt.Errorf("duration must be like 30m or 2h, got %q", args[3])
		}
		w, err = state.PlaceTimeWager(id, stake, dur, clock)
		if err != nil {
			return err
		}
	case "date":
		deadline, err := time.Parse(dueDateLayout, args[3])
		if err != nil {
			return fmt.Errorf("deadline must be YYYY-MM-DD, got %q", args[3])
		}
		w, err = state.PlaceDateWager(id, stake, deadline, clock)
		if err != nil {
			return err
		}
	default:
		return fmt.Errorf("unknown wager kind %q\n%s", kind, usage)
	}

	if err := commitState(store, state, clock); err != nil {
		return err
	}
	fmt.Fprintf(out, "Placed %s wager of %d points on task #%d (%s).\n", w.Kind.Label(), w.Stake, id, render.WagerTarget(w))
	fmt.Fprintf(out, "Points: %s\n", render.Balance(state.Balance))
	return nil
}

// isLifecycleAction reports whether sub is one of the lifecycle verbs handled by
// runLifecycle.
func isLifecycleAction(sub string) bool {
	switch sub {
	case "start", "pause", "resume", "finish", "abandon":
		return true
	default:
		return false
	}
}

// runLifecycle drives a single Task lifecycle transition (start/pause/resume/
// finish/abandon) from the CLI: it parses the task id, applies the domain
// transition, persists (capping open intervals), then reports the Task's new
// state, Elapsed Time, and — on finish — the points awarded and running tally.
//
// Note (bootstrap CLI): because each command is its own process and the data
// file is saved at exit, an open timer is capped immediately, so cross-command
// Elapsed Time is ~0. The live stopwatch is a job for the long-running TUI
// (Issue 007); the domain timing model itself is exercised by the unit tests.
func runLifecycle(action string, args []string, out io.Writer, store *storage.Store, state *domain.State, clock domain.Clock) error {
	if len(args) < 1 {
		return fmt.Errorf("usage: winglet-terminal task %s <taskID>", action)
	}
	id, err := strconv.Atoi(args[0])
	if err != nil {
		return fmt.Errorf("task id must be a number, got %q", args[0])
	}

	switch action {
	case "start":
		err = state.StartTask(id, clock)
	case "pause":
		err = state.PauseTask(id, clock)
	case "resume":
		err = state.ResumeTask(id, clock)
	case "finish":
		err = state.FinishTask(id, clock)
	case "abandon":
		err = state.AbandonTask(id, clock)
	}
	if err != nil {
		return err
	}
	if err := commitState(store, state, clock); err != nil {
		return err
	}

	t, ok := state.TaskByID(id)
	if !ok {
		return fmt.Errorf("%w: #%d", domain.ErrTaskNotFound, id)
	}
	fmt.Fprintf(out, "Task #%d: %s — %s (elapsed %s)\n",
		t.ID, t.Title, t.State.Label(), render.Elapsed(t.Elapsed(clock.Now())))
	if action == "finish" {
		if t.OnTimeBonus > 0 {
			fmt.Fprintf(out, "Awarded %d points (%d base + %d on-time bonus). %s\n",
				t.Points+t.OnTimeBonus, t.Points, t.OnTimeBonus, render.Balance(state.Balance))
		} else {
			fmt.Fprintf(out, "Awarded %d points. %s\n", t.Points, render.Balance(state.Balance))
		}
	}
	return nil
}

// showTask prints a single Task's lifecycle detail: state, Elapsed Time, frozen
// points, live urgency/importance, and due date (Requirements §9 task detail).
func showTask(args []string, out io.Writer, state *domain.State, clock domain.Clock) error {
	if len(args) < 1 {
		return fmt.Errorf("usage: winglet-terminal task show <taskID>")
	}
	id, err := strconv.Atoi(args[0])
	if err != nil {
		return fmt.Errorf("task id must be a number, got %q", args[0])
	}
	t, ok := state.TaskByID(id)
	if !ok {
		return fmt.Errorf("%w: #%d", domain.ErrTaskNotFound, id)
	}
	now := clock.Now()
	due := render.RelativeDeadline(t.DueDate, now)
	fmt.Fprintf(out, "Task #%d: %s  [%s]\n", t.ID, t.Title, taskGoalLabel(state, t))
	fmt.Fprintf(out, "  State:     %s\n", t.State.Label())
	fmt.Fprintf(out, "  Elapsed:   %s\n", render.Elapsed(t.Elapsed(now)))
	fmt.Fprintf(out, "  Points:    %d (frozen)\n", t.Points)
	fmt.Fprintf(out, "  Bonus:     +%d on-time\n", t.OnTimeBonus)
	fmt.Fprintf(out, "  Urgency:   %.1f (live)   Importance: %d   Complexity: %d\n", t.EffectiveUrgency(now), t.Importance, t.Complexity)
	fmt.Fprintf(out, "  Due:       %s\n", due)
	fmt.Fprintf(out, "  Wager:     %s\n", render.Wager(t.Wager))
	fmt.Fprintf(out, "  Points:    %s\n", render.Balance(state.Balance))
	return nil
}

// askDeadline prompts for the mandatory Scheduled Deadline, re-prompting until it
// parses (or input ends). The answer is "N" days from now (0–7), optionally with a
// HH:MM time; there is no "no deadline" option (ADR-0011). It is anchored to the
// injected clock so time-left counts down on its own.
func askDeadline(r *bufio.Reader, out io.Writer, clock domain.Clock) (time.Time, error) {
	for {
		fmt.Fprint(out, "Due in how many days? (0–7, optionally a HH:MM time)\n> ")
		line, readErr := r.ReadString('\n')

		deadline, parseErr := render.ParseRelativeDeadline(line, clock.Now())
		if parseErr == nil {
			return deadline, nil
		}
		fmt.Fprintf(out, "  %v — try again.\n", parseErr)
		if readErr != nil {
			return time.Time{}, parseErr
		}
	}
}

// askQuestionnaire runs the fixed Likert questions against in, re-prompting on an
// invalid answer until a valid one is given (or input ends). Each answer accepts
// a verbal anchor or its 1–5 number (ADR-0001).
func askQuestionnaire(r *bufio.Reader, out io.Writer) (domain.TaskDrivers, error) {
	var d domain.TaskDrivers

	fmt.Fprintln(out, "Answer each with none/low/some/high/critical or 1–5:")
	for _, q := range domain.Questionnaire() {
		score, err := askDriver(r, out, q)
		if err != nil {
			return domain.TaskDrivers{}, err
		}
		switch q.Driver {
		case domain.DriverImportance:
			d.Importance = score
		case domain.DriverComplexity:
			d.Complexity = score
		}
	}
	return d, nil
}

// askDriver prints one prompt and reads answers until one parses, surfacing each
// parse error so the user can correct it. If input ends before a valid answer,
// it returns the last parse error (or the read error).
func askDriver(r *bufio.Reader, out io.Writer, q domain.Question) (int, error) {
	for {
		fmt.Fprintf(out, "%s\n> ", q.Prompt)
		line, readErr := r.ReadString('\n')

		score, parseErr := domain.ParseLikert(line)
		if parseErr == nil {
			return score, nil
		}
		fmt.Fprintf(out, "  %v — try again.\n", parseErr)
		if readErr != nil {
			// No more input to retry with: report why the answer was invalid.
			return 0, parseErr
		}
	}
}

// listGoals prints the current Goals (or a friendly note when there are none),
// in their stable insertion order.
func listGoals(out io.Writer, state *domain.State) error {
	goals := state.ListGoals()
	if len(goals) == 0 {
		fmt.Fprintln(out, "No goals yet. Create one with: winglet-terminal goal add <title>")
		return nil
	}
	fmt.Fprintln(out, "Goals:")
	for _, g := range goals {
		fmt.Fprintf(out, "  #%d  %s\n", g.ID, g.Title)
	}
	return nil
}

// listTasks prints the current Tasks grouped into Planning-Horizon buckets
// (Overdue / This week — the hard horizon leaves no Later/No-date) and, within each,
// ordered by effective urgency then importance — the default time-aware list view
// (Requirements §8).
// Effective urgency and the buckets are recomputed from the injected clock on
// every call (ADR-0002); the frozen points are shown unchanged.
func listTasks(out io.Writer, state *domain.State, clock domain.Clock) error {
	now := clock.Now()
	buckets := state.PlanningHorizon(now)

	total := 0
	for _, b := range buckets {
		total += len(b.Tasks)
	}
	if total == 0 {
		fmt.Fprintln(out, "No tasks yet. Create one with: winglet-terminal task add <goalID> <title>")
		return nil
	}

	for _, b := range buckets {
		if len(b.Tasks) == 0 {
			continue
		}
		fmt.Fprintf(out, "%s:\n", b.Horizon.Label())
		for _, t := range b.Tasks {
			due := render.RelativeDeadline(t.DueDate, now)
			fmt.Fprintf(out, "  #%d  [%s]  %s  (%s, %d points, urgency %.1f, %s)\n",
				t.ID, taskGoalLabel(state, t), t.Title, t.State.Label(), t.Points, t.EffectiveUrgency(now), due)
		}
	}
	return nil
}

func taskGoalLabel(state *domain.State, t domain.Task) string {
	if g, ok := state.GoalForTask(t); ok {
		return fmt.Sprintf("goal #%d", g.ID)
	}
	return "goal ?"
}

// showMatrix renders the live Eisenhower matrix: each Task placed in exactly one
// quadrant from its effective Urgency × Importance, recomputed from the injected
// clock (Requirements §3, §9; ADR-0002). The quadrant is always derived, never
// stored, so Tasks migrate cells as their Due Dates approach. Plain text for this
// slice; Lipgloss styling arrives with the TUI (Issue 007). The classification
// and ordering live in the domain (State.Matrix); this is rendering only.
func showMatrix(out io.Writer, state *domain.State, clock domain.Clock) error {
	now := clock.Now()
	buckets := state.Matrix(now)

	total := 0
	for _, b := range buckets {
		total += len(b.Tasks)
	}
	if total == 0 {
		fmt.Fprintln(out, "No tasks yet. Create one with: winglet-terminal task add <goalID> <title>")
		return nil
	}

	fmt.Fprintf(out, "Eisenhower matrix (high axis = score ≥ %.1f, recomputed live):\n", 3.0)
	for _, b := range buckets {
		fmt.Fprintf(out, "\n%s:\n", b.Quadrant.Label())
		if len(b.Tasks) == 0 {
			fmt.Fprintln(out, "  (none)")
			continue
		}
		for _, t := range b.Tasks {
			due := render.RelativeDeadline(t.DueDate, now)
			fmt.Fprintf(out, "  #%d  [%s]  %s  (urgency %.1f, importance %d, %d points, %s)\n",
				t.ID, taskGoalLabel(state, t), t.Title, t.EffectiveUrgency(now), t.Importance, t.Points, due)
		}
	}
	return nil
}

// showWeeklyReview renders the on-demand trailing-seven-day review. The summary
// is computed in the domain; this function only formats it for the console/TUI
// shell path and never persists or mutates state.
func showWeeklyReview(out io.Writer, state *domain.State, clock domain.Clock) error {
	review := state.WeeklyReviewSummary(clock.Now())

	fmt.Fprintf(out, "Weekly Review (%s to %s)\n",
		formatReviewTime(review.WindowStart), formatReviewTime(review.WindowEnd))

	fmt.Fprintf(out, "\nFinished tasks: %d\n", len(review.FinishedTasks))
	if len(review.FinishedTasks) == 0 {
		fmt.Fprintln(out, "  (none)")
	} else {
		for _, task := range review.FinishedTasks {
			fmt.Fprintf(out, "  #%d  %s  (%d base + %d bonus, finished %s)\n",
				task.ID, task.Title, task.Points, task.Bonus, formatReviewTime(task.FinishedAt))
		}
	}
	fmt.Fprintf(out, "Weekly Gain: %d\n", review.WeeklyGain)

	fmt.Fprintf(out, "\nWagers settled: %d (won %d, lost %d, net %+d points)\n",
		len(review.WagersSettled), review.WagersWon, review.WagersLost, review.WagerNet)
	if len(review.WagersSettled) == 0 {
		fmt.Fprintln(out, "  (none)")
	} else {
		for _, wager := range review.WagersSettled {
			fmt.Fprintf(out, "  #%d  %s  %s stake %d, net %+d (settled %s)\n",
				wager.TaskID, wager.TaskTitle, wager.Outcome.Label(), wager.Stake,
				wager.NetPoints, formatReviewTime(wager.ResolvedAt))
		}
	}
	return nil
}

func formatReviewTime(t time.Time) string {
	return t.Format("2006-01-02 15:04")
}
