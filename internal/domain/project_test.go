package domain

import (
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestAddGoalCreatesGeneralProject(t *testing.T) {
	created := time.Date(2026, 6, 30, 9, 0, 0, 0, time.UTC)
	s := NewState()
	g, err := s.AddGoal("Get fit", NewFakeClock(created))
	if err != nil {
		t.Fatalf("AddGoal: %v", err)
	}

	projects := s.ListProjects(g.ID)
	if len(projects) != 1 {
		t.Fatalf("projects = %d, want 1", len(projects))
	}
	general := projects[0]
	if general.Name != GeneralProjectName || general.GoalID != g.ID {
		t.Fatalf("general project = %+v, want General under goal #%d", general, g.ID)
	}
	if !general.CreatedAt.Equal(created) {
		t.Fatalf("general CreatedAt = %v, want %v", general.CreatedAt, created)
	}
}

func TestAddProjectTrimsAndRejectsEmptyName(t *testing.T) {
	s := NewState()
	g, _ := s.AddGoal("Ship", RealClock{})

	if _, err := s.AddProject(g.ID, "   ", "", RealClock{}); !errors.Is(err, ErrEmptyProjectName) {
		t.Fatalf("blank project err = %v, want ErrEmptyProjectName", err)
	}
	project, err := s.AddProject(g.ID, "  Release  ", "  Career  ", RealClock{})
	if err != nil {
		t.Fatalf("AddProject: %v", err)
	}
	if project.Name != "Release" || project.Category != "Career" {
		t.Fatalf("project fields were not trimmed: %+v", project)
	}

	projects := s.ListProjects(g.ID)
	if len(projects) != 2 {
		t.Fatalf("projects = %d, want General + Release", len(projects))
	}
}

func TestRemoveProjectGuardsAndDeletesClosedTasks(t *testing.T) {
	clock := NewFakeClock(time.Date(2026, 6, 30, 9, 0, 0, 0, time.UTC))
	s := NewState()
	g, _ := s.AddGoal("Ship", clock)
	general, _ := s.GeneralProjectForGoal(g.ID)
	project, _ := s.AddProject(g.ID, "Release", "", clock)
	drivers := TaskDrivers{Importance: 3, Complexity: 3}

	if err := s.RemoveProject(general.ID); !errors.Is(err, ErrGeneralProject) {
		t.Fatalf("remove General err = %v, want ErrGeneralProject", err)
	}

	open, err := s.AddTask(project.ID, "Open", drivers, deadlineIn(clock, 2), clock)
	if err != nil {
		t.Fatalf("AddTask open: %v", err)
	}
	if err := s.RemoveProject(project.ID); !errors.Is(err, ErrProjectHasOpenTasks) {
		t.Fatalf("remove project with open task err = %v, want ErrProjectHasOpenTasks", err)
	}
	if err := s.StartTask(open.ID, clock); err != nil {
		t.Fatalf("StartTask: %v", err)
	}
	if err := s.FinishTask(open.ID, clock); err != nil {
		t.Fatalf("FinishTask: %v", err)
	}

	abandoned, err := s.AddTask(project.ID, "Abandoned", drivers, deadlineIn(clock, 2), clock)
	if err != nil {
		t.Fatalf("AddTask abandoned: %v", err)
	}
	if err := s.AbandonTask(abandoned.ID, clock); err != nil {
		t.Fatalf("AbandonTask: %v", err)
	}
	kept, err := s.AddTask(general.ID, "General task", drivers, deadlineIn(clock, 2), clock)
	if err != nil {
		t.Fatalf("AddTask general: %v", err)
	}

	if err := s.RemoveProject(project.ID); err != nil {
		t.Fatalf("RemoveProject closed project: %v", err)
	}
	if _, ok := s.ProjectByID(project.ID); ok {
		t.Fatal("removed project still exists")
	}
	tasks := s.ListTasks()
	if len(tasks) != 1 || tasks[0].ID != kept.ID {
		t.Fatalf("remaining tasks = %+v, want only General task #%d", tasks, kept.ID)
	}
}

func TestProjectAggregates(t *testing.T) {
	clock := NewFakeClock(time.Date(2026, 6, 30, 9, 0, 0, 0, time.UTC))
	s := NewState()
	g, _ := s.AddGoal("Ship", clock)
	project, _ := s.AddProject(g.ID, "Release", "Career", clock)

	if got := s.ProjectTopUrgencyDeadline(project.ID, clock.Now()); got != nil {
		t.Fatalf("empty top urgency deadline = %v, want nil", got)
	}
	if got := s.ProjectTotalPoints(project.ID); got != 0 {
		t.Fatalf("empty total points = %d, want 0", got)
	}
	if got := s.ProjectProgress(project.ID); got != 0 {
		t.Fatalf("empty progress = %d, want 0", got)
	}

	soon := deadlineIn(clock, 0)
	later := deadlineIn(clock, 5)
	high, err := s.AddTask(project.ID, "High urgency", TaskDrivers{Importance: 5, Complexity: 1}, soon, clock)
	if err != nil {
		t.Fatalf("AddTask high: %v", err)
	}
	if _, err := s.AddTask(project.ID, "Lower urgency", TaskDrivers{Importance: 1, Complexity: 5}, later, clock); err != nil {
		t.Fatalf("AddTask lower: %v", err)
	}
	done, err := s.AddTask(project.ID, "Done", TaskDrivers{Importance: 4, Complexity: 4}, later, clock)
	if err != nil {
		t.Fatalf("AddTask done: %v", err)
	}
	if err := s.StartTask(done.ID, clock); err != nil {
		t.Fatal(err)
	}
	if err := s.FinishTask(done.ID, clock); err != nil {
		t.Fatal(err)
	}
	abandoned, err := s.AddTask(project.ID, "Abandoned", TaskDrivers{Importance: 5, Complexity: 5}, later, clock)
	if err != nil {
		t.Fatalf("AddTask abandoned: %v", err)
	}
	if err := s.AbandonTask(abandoned.ID, clock); err != nil {
		t.Fatal(err)
	}

	if got := s.ProjectTopUrgencyDeadline(project.ID, clock.Now()); got == nil || !got.Equal(*high.DueDate) {
		t.Fatalf("top urgency deadline = %v, want %v", got, high.DueDate)
	}
	if got := s.ProjectTotalPoints(project.ID); got != 26 {
		t.Fatalf("total points = %d, want 26", got)
	}
	if got := s.ProjectProgress(project.ID); got != 33 {
		t.Fatalf("progress = %d, want 33", got)
	}
}

func TestProjectActiveWagerCount(t *testing.T) {
	clock := NewFakeClock(time.Date(2026, 6, 30, 9, 0, 0, 0, time.UTC))
	s := NewState()
	g, _ := s.AddGoal("Ship", clock)
	project, _ := s.AddProject(g.ID, "Release", "Career", clock)
	other, _ := s.AddProject(g.ID, "Other", "", clock)
	s.Balance = Balance{Available: 100}

	active, err := s.AddTask(project.ID, "Active", TaskDrivers{Importance: 3, Complexity: 2}, deadlineIn(clock, 2), clock)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.PlaceTimeWager(active.ID, 10, time.Hour, clock); err != nil {
		t.Fatal(err)
	}

	settled, err := s.AddTask(project.ID, "Settled", TaskDrivers{Importance: 3, Complexity: 2}, deadlineIn(clock, 2), clock)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.PlaceTimeWager(settled.ID, 10, time.Hour, clock); err != nil {
		t.Fatal(err)
	}
	for i := range s.Tasks {
		if s.Tasks[i].ID == settled.ID {
			s.Tasks[i].Wager.Outcome = WagerWon
		}
	}

	done, err := s.AddTask(project.ID, "Done", TaskDrivers{Importance: 3, Complexity: 2}, deadlineIn(clock, 2), clock)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.PlaceTimeWager(done.ID, 10, time.Hour, clock); err != nil {
		t.Fatal(err)
	}
	if err := s.StartTask(done.ID, clock); err != nil {
		t.Fatal(err)
	}
	if err := s.FinishTask(done.ID, clock); err != nil {
		t.Fatal(err)
	}

	otherTask, err := s.AddTask(other.ID, "Other project", TaskDrivers{Importance: 3, Complexity: 2}, deadlineIn(clock, 2), clock)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.PlaceTimeWager(otherTask.ID, 10, time.Hour, clock); err != nil {
		t.Fatal(err)
	}

	if got := s.ProjectActiveWagerCount(project.ID); got != 1 {
		t.Fatalf("active wager count = %d, want 1", got)
	}
}

func TestStateUnmarshalMigratesV2TasksIntoGeneralProjects(t *testing.T) {
	const legacy = `{
		"version": 2,
		"goals": [
			{"id": 1, "title": "Get fit"},
			{"id": 2, "title": "Ship"}
		],
		"nextGoalID": 3,
		"tasks": [
			{"id": 1, "goalID": 1, "title": "Run", "importance": 3, "complexity": 2, "points": 6},
			{"id": 2, "goalID": 2, "title": "Build", "importance": 5, "complexity": 4, "points": 20}
		],
		"nextTaskID": 3
	}`

	var s State
	if err := json.Unmarshal([]byte(legacy), &s); err != nil {
		t.Fatalf("unmarshal legacy: %v", err)
	}
	if s.Version != SchemaVersion {
		t.Fatalf("version = %d, want %d", s.Version, SchemaVersion)
	}
	if len(s.Projects) != 2 {
		t.Fatalf("projects = %+v, want one General per Goal", s.Projects)
	}
	for _, task := range s.Tasks {
		if task.ProjectID == 0 {
			t.Fatalf("task was not filed into a project: %+v", task)
		}
		goal, ok := s.GoalForTask(task)
		if !ok {
			t.Fatalf("task goal not derivable after migration: %+v", task)
		}
		if task.Title == "Run" && goal.ID != 1 {
			t.Fatalf("Run goal = %d, want 1", goal.ID)
		}
		if task.Title == "Build" && goal.ID != 2 {
			t.Fatalf("Build goal = %d, want 2", goal.ID)
		}
	}

	roundTrip, err := json.Marshal(&s)
	if err != nil {
		t.Fatalf("marshal migrated state: %v", err)
	}
	out := string(roundTrip)
	if !strings.Contains(out, `"version":`+strconv.Itoa(SchemaVersion)) {
		t.Fatalf("round-trip did not save as v%d: %s", SchemaVersion, out)
	}
	if !strings.Contains(out, `"projectID"`) {
		t.Fatalf("round-trip did not emit projectID: %s", out)
	}
	var decoded struct {
		Tasks []map[string]any `json:"tasks"`
	}
	if err := json.Unmarshal(roundTrip, &decoded); err != nil {
		t.Fatalf("decode round-trip tasks: %v", err)
	}
	for _, task := range decoded.Tasks {
		if _, ok := task["goalID"]; ok {
			t.Fatalf("round-trip re-emitted legacy task goalID: %s", out)
		}
	}
}
