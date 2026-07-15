package domain

import (
	"errors"
	"fmt"
	"math"
	"strings"
	"time"
)

// ErrEmptyGoalTitle is returned when a Goal is created without a meaningful
// title. A Goal is the top of the hierarchy and *is* the category (CONTEXT.md),
// so a blank one is rejected rather than silently stored.
var ErrEmptyGoalTitle = errors.New("goal title must not be empty")

// ErrEmptyNote is returned when a Note is submitted without meaningful text.
var ErrEmptyNote = errors.New("note text must not be empty")

// GoalNote is a timestamped, append-only free-text log entry attached to one Goal
// (CONTEXT.md). Notes have no scoring, lifecycle, or economic effect.
type GoalNote struct {
	At   time.Time `json:"at"`
	Text string    `json:"text"`
}

// Goal is a user-created strategic outcome and the category Tasks are grouped
// by (CONTEXT.md). It carries its stable identity, title, and the moment it was
// created; Tasks attach to it (task.go).
type Goal struct {
	ID    int    `json:"id"`
	Title string `json:"title"`

	// CreatedAt is when the Goal was created, stamped from the injected Clock at
	// AddGoal. The Main Screen renders it as the Date Created column. Goals
	// persisted before this field existed decode to the zero time and render "-"
	// (render.GoalDate); they still load without error.
	CreatedAt time.Time `json:"createdAt"`

	// Notes is this Goal's append-only user-authored log. Legacy Goals decode this
	// missing field as nil, which callers treat the same as an empty slice.
	Notes []GoalNote `json:"notes,omitempty"`
}

// AddGoal creates a Goal with the given title, assigns it the next unique id,
// stamps its creation time from the injected clock, appends it to the State, and
// returns it. The title is trimmed; an empty (or whitespace-only) title is
// rejected with ErrEmptyGoalTitle and nothing is stored.
//
// IDs come from a persisted monotonic counter, so they stay unique across runs
// and are never reused even once deletion exists. Appending preserves insertion
// order, which is the stable order ListGoals returns.
func (s *State) AddGoal(title string, clock Clock) (Goal, error) {
	title = strings.TrimSpace(title)
	if title == "" {
		return Goal{}, ErrEmptyGoalTitle
	}
	// Legacy state loaded before this field existed decodes NextGoalID as 0;
	// treat that as "start at 1" so the first id is never the zero value.
	if s.NextGoalID < 1 {
		s.NextGoalID = 1
	}
	g := Goal{ID: s.NextGoalID, Title: title, CreatedAt: clock.Now()}
	s.NextGoalID++
	s.Goals = append(s.Goals, g)
	s.addProject(g.ID, GeneralProjectName, "", g.CreatedAt)
	return g, nil
}

// ListGoals returns the Goals in their stable insertion order. It returns a
// copy so callers cannot mutate the State's slice through the result.
func (s *State) ListGoals() []Goal {
	out := make([]Goal, len(s.Goals))
	copy(out, s.Goals)
	return out
}

// AddNote appends a timestamped Note to one Goal. The text is trimmed and blank
// input is rejected without mutating State. Notes are append-only: there is no
// domain edit or delete path.
func (s *State) AddNote(goalID int, text string, clock Clock) (GoalNote, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return GoalNote{}, ErrEmptyNote
	}
	for i := range s.Goals {
		if s.Goals[i].ID == goalID {
			note := GoalNote{At: clock.Now(), Text: text}
			s.Goals[i].Notes = append(s.Goals[i].Notes, note)
			return note, nil
		}
	}
	return GoalNote{}, fmt.Errorf("%w: #%d", ErrGoalNotFound, goalID)
}

// GoalNotesNewestFirst returns one Goal's Notes newest-first. The returned slice
// is a copy, so callers cannot mutate persisted Notes through the result.
func (s *State) GoalNotesNewestFirst(goalID int) []GoalNote {
	for _, g := range s.Goals {
		if g.ID != goalID {
			continue
		}
		out := make([]GoalNote, len(g.Notes))
		for i := range g.Notes {
			out[i] = g.Notes[len(g.Notes)-1-i]
		}
		return out
	}
	return nil
}

// GoalTaskCount is a Goal's lifetime Task Count projection (CONTEXT.md, Progress):
// the number of its non-abandoned Tasks — Done plus Open (To Do + In Progress).
// Abandoned Tasks are excluded, so giving up on work never inflates the count. It
// is a render-time projection, not a stored Goal property.
func (s *State) GoalTaskCount(goalID int) int {
	done, open := s.goalDoneOpen(goalID)
	return done + open
}

// GoalCompletionPercent is a Goal's display-only completion percentage
// (CONTEXT.md): the share of its lifetime non-abandoned Tasks that are Done,
// round(Done / (Done + Open) * 100). Abandoned Tasks are excluded from both
// numerator and denominator; a Goal with no non-abandoned Tasks reads 0%. Like
// GoalTaskCount it is a render-time projection, not points-weighted and not
// stored.
func (s *State) GoalCompletionPercent(goalID int) int {
	done, open := s.goalDoneOpen(goalID)
	total := done + open
	if total == 0 {
		return 0
	}
	return int(math.Round(float64(done) / float64(total) * 100))
}

// goalDoneOpen counts a Goal's Done and Open (To Do + In Progress) Tasks,
// excluding Abandoned — the shared basis for both Progress projections.
func (s *State) goalDoneOpen(goalID int) (done, open int) {
	for _, t := range s.tasksForGoal(goalID) {
		switch t.State {
		case LifecycleDone:
			done++
		case LifecycleToDo, LifecycleInProgress:
			open++
		}
	}
	return done, open
}
