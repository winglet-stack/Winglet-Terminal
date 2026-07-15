package domain

import (
	"errors"
	"fmt"
	"math"
	"strings"
	"time"
)

const GeneralProjectName = "General"

var (
	ErrEmptyProjectName    = errors.New("project name must not be empty")
	ErrProjectNotFound     = errors.New("project not found")
	ErrGeneralProject      = errors.New("General project cannot be removed")
	ErrProjectHasOpenTasks = errors.New("project has open tasks")
)

// Project is the mandatory middle layer in the planning hierarchy (Goal ->
// Project -> Task). Category is an optional cross-cutting tag.
type Project struct {
	ID        int       `json:"id"`
	GoalID    int       `json:"goalID"`
	Name      string    `json:"name"`
	Category  string    `json:"category,omitempty"`
	CreatedAt time.Time `json:"createdAt"`
}

// AddProject creates a Project under an existing Goal. The name is trimmed and
// must be non-empty; Category is optional and trimmed.
func (s *State) AddProject(goalID int, name, category string, clock Clock) (Project, error) {
	if !s.hasGoal(goalID) {
		return Project{}, fmt.Errorf("%w: #%d", ErrGoalNotFound, goalID)
	}
	name = strings.TrimSpace(name)
	if name == "" {
		return Project{}, ErrEmptyProjectName
	}
	return s.addProject(goalID, name, strings.TrimSpace(category), clock.Now()), nil
}

func (s *State) addProject(goalID int, name, category string, createdAt time.Time) Project {
	if s.NextProjectID < 1 {
		s.NextProjectID = 1
	}
	p := Project{
		ID:        s.NextProjectID,
		GoalID:    goalID,
		Name:      name,
		Category:  category,
		CreatedAt: createdAt,
	}
	s.NextProjectID++
	s.Projects = append(s.Projects, p)
	return p
}

// ListProjects returns one Goal's Projects in insertion order.
func (s *State) ListProjects(goalID int) []Project {
	var out []Project
	for _, p := range s.Projects {
		if p.GoalID == goalID {
			out = append(out, p)
		}
	}
	return out
}

// RemoveProject deletes a removable Project and its closed Tasks. General is
// never removable; Projects with any open Task are refused.
func (s *State) RemoveProject(id int) error {
	project, ok := s.ProjectByID(id)
	if !ok {
		return fmt.Errorf("%w: #%d", ErrProjectNotFound, id)
	}
	if project.Name == GeneralProjectName {
		return fmt.Errorf("%w: #%d", ErrGeneralProject, id)
	}
	for _, t := range s.Tasks {
		if t.ProjectID == id && isOpenLifecycle(t.State) {
			return fmt.Errorf("%w: #%d", ErrProjectHasOpenTasks, id)
		}
	}
	projects := s.Projects[:0]
	for _, p := range s.Projects {
		if p.ID != id {
			projects = append(projects, p)
		}
	}
	s.Projects = projects

	tasks := s.Tasks[:0]
	for _, t := range s.Tasks {
		if t.ProjectID != id {
			tasks = append(tasks, t)
		}
	}
	s.Tasks = tasks
	return nil
}

func isOpenLifecycle(l Lifecycle) bool {
	return l == LifecycleToDo || l == LifecycleInProgress
}

// ProjectByID returns a copy of a Project by id.
func (s *State) ProjectByID(id int) (Project, bool) {
	for _, p := range s.Projects {
		if p.ID == id {
			return p, true
		}
	}
	return Project{}, false
}

// GoalByID returns a copy of a Goal by id.
func (s *State) GoalByID(id int) (Goal, bool) {
	for _, g := range s.Goals {
		if g.ID == id {
			return g, true
		}
	}
	return Goal{}, false
}

// GoalForTask derives a Task's Goal through its Project.
func (s *State) GoalForTask(t Task) (Goal, bool) {
	project, ok := s.ProjectByID(t.ProjectID)
	if !ok {
		return Goal{}, false
	}
	return s.GoalByID(project.GoalID)
}

// GeneralProjectForGoal returns the Goal's default Project.
func (s *State) GeneralProjectForGoal(goalID int) (Project, bool) {
	for _, p := range s.Projects {
		if p.GoalID == goalID && p.Name == GeneralProjectName {
			return p, true
		}
	}
	return Project{}, false
}

// TasksForGoal returns copies of all Tasks whose Project belongs to the Goal.
func (s *State) TasksForGoal(goalID int) []Task {
	return s.tasksForGoal(goalID)
}

func (s *State) tasksForGoal(goalID int) []Task {
	var out []Task
	for _, t := range s.Tasks {
		project, ok := s.ProjectByID(t.ProjectID)
		if ok && project.GoalID == goalID {
			out = append(out, t)
		}
	}
	return out
}

func (s *State) tasksForProject(projectID int) []Task {
	var out []Task
	for _, t := range s.Tasks {
		if t.ProjectID == projectID {
			out = append(out, t)
		}
	}
	return out
}

// ProjectTopUrgencyDeadline returns the Scheduled Deadline of the open Task with
// the highest live EffectiveUrgency. It returns nil when the Project has no open
// Tasks with a deadline.
func (s *State) ProjectTopUrgencyDeadline(projectID int, now time.Time) *time.Time {
	var best *time.Time
	bestUrgency := math.Inf(-1)
	for _, t := range s.tasksForProject(projectID) {
		if !isOpenLifecycle(t.State) || t.DueDate == nil {
			continue
		}
		urgency := t.EffectiveUrgency(now)
		if best == nil || urgency > bestUrgency {
			d := *t.DueDate
			best = &d
			bestUrgency = urgency
		}
	}
	return best
}

// ProjectTotalPoints sums frozen Base Points for all non-abandoned Tasks.
func (s *State) ProjectTotalPoints(projectID int) int {
	total := 0
	for _, t := range s.tasksForProject(projectID) {
		if t.State != LifecycleAbandoned {
			total += t.Points
		}
	}
	return total
}

// ProjectActiveWagerCount counts open Tasks carrying a live, unsettled Wager.
func (s *State) ProjectActiveWagerCount(projectID int) int {
	total := 0
	for _, t := range s.tasksForProject(projectID) {
		if !isOpenLifecycle(t.State) || t.Wager == nil || !t.Wager.IsActive() {
			continue
		}
		total++
	}
	return total
}

// ProjectProgress is Done / (Done + Open), with Abandoned excluded.
func (s *State) ProjectProgress(projectID int) int {
	done, open := s.projectDoneOpen(projectID)
	total := done + open
	if total == 0 {
		return 0
	}
	return int(math.Round(float64(done) / float64(total) * 100))
}

func (s *State) projectDoneOpen(projectID int) (done, open int) {
	for _, t := range s.tasksForProject(projectID) {
		switch t.State {
		case LifecycleDone:
			done++
		case LifecycleToDo, LifecycleInProgress:
			open++
		}
	}
	return done, open
}

func (s *State) migrateProjects() {
	if s.NextProjectID < 1 {
		s.NextProjectID = 1
	}
	for _, p := range s.Projects {
		if p.ID >= s.NextProjectID {
			s.NextProjectID = p.ID + 1
		}
	}

	generalByGoal := map[int]int{}
	for _, p := range s.Projects {
		if p.Name == GeneralProjectName {
			generalByGoal[p.GoalID] = p.ID
		}
	}
	for _, g := range s.Goals {
		if _, ok := generalByGoal[g.ID]; ok {
			continue
		}
		p := s.addProject(g.ID, GeneralProjectName, "", g.CreatedAt)
		generalByGoal[g.ID] = p.ID
	}

	for i := range s.Tasks {
		if s.Tasks[i].ProjectID != 0 {
			continue
		}
		if id, ok := generalByGoal[s.Tasks[i].legacyGoalID]; ok {
			s.Tasks[i].ProjectID = id
		}
	}
}
