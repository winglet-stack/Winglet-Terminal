package domain

import (
	"reflect"
	"testing"
	"time"
)

func TestProjectMixUsesFixedTopFiveSlotsWithOtherAndHues(t *testing.T) {
	loc := time.FixedZone("UTC+2", 2*3600)
	now := time.Date(2026, 7, 8, 12, 0, 0, 0, loc) // Wednesday.
	lastWeek := time.Date(2026, 6, 30, 10, 0, 0, 0, loc)
	thisWeek := time.Date(2026, 7, 7, 10, 0, 0, 0, loc)

	s := &State{
		Projects: []Project{
			{ID: 1, Name: "Alpha", Category: "Health"},
			{ID: 2, Name: "Beta", Category: "Health"},
			{ID: 3, Name: "Gamma", Category: "Career"},
			{ID: 4, Name: "Delta", Category: "Home"},
			{ID: 5, Name: "Epsilon", Category: "Study"},
			{ID: 6, Name: "Zeta", Category: "Finance"},
			{ID: 7, Name: "Eta", Category: "Writing"},
		},
	}
	addFinished := func(projectID int, at time.Time) {
		s.Tasks = append(s.Tasks, Task{ID: len(s.Tasks) + 1, ProjectID: projectID, State: LifecycleDone, FinishedAt: &at})
	}
	for i := 0; i < 3; i++ {
		addFinished(1, lastWeek)
	}
	addFinished(1, thisWeek)
	addFinished(2, lastWeek)
	addFinished(2, thisWeek)
	addFinished(2, thisWeek)
	addFinished(3, lastWeek)
	addFinished(3, lastWeek)
	addFinished(4, thisWeek)
	addFinished(4, thisWeek)
	addFinished(5, thisWeek)
	addFinished(6, lastWeek)
	addFinished(7, thisWeek)

	mix := s.ProjectMix(now)
	if !mix.HasData {
		t.Fatal("ProjectMix HasData = false, want true")
	}
	var names []string
	var hues []string
	var other []bool
	for _, slot := range mix.Slots {
		names = append(names, slot.Name)
		hues = append(hues, slot.Hue)
		other = append(other, slot.IsOther)
	}
	if want := []string{"Alpha", "Beta", "Gamma", "Delta", "Epsilon", "Other"}; !reflect.DeepEqual(names, want) {
		t.Fatalf("slots = %#v, want %#v", names, want)
	}
	if want := []int{3, 1, 2, 0, 0, 1}; !reflect.DeepEqual(mix.LastWeek, want) {
		t.Errorf("LastWeek = %#v, want %#v", mix.LastWeek, want)
	}
	if want := []int{1, 2, 0, 2, 1, 1}; !reflect.DeepEqual(mix.ThisWeek, want) {
		t.Errorf("ThisWeek = %#v, want %#v", mix.ThisWeek, want)
	}
	if want := []string{"63", "69", "99", "39", "135", "245"}; !reflect.DeepEqual(hues, want) {
		t.Errorf("hues = %#v, want %#v", hues, want)
	}
	if want := []bool{false, false, false, false, false, true}; !reflect.DeepEqual(other, want) {
		t.Errorf("IsOther = %#v, want %#v", other, want)
	}
}

func TestGoalProgressReturnsTopFourByNonAbandonedCount(t *testing.T) {
	s := &State{
		Goals: []Goal{
			{ID: 1, Title: "First"},
			{ID: 2, Title: "Second"},
			{ID: 3, Title: "Third"},
			{ID: 4, Title: "Fourth"},
			{ID: 5, Title: "Fifth"},
		},
		Projects: []Project{
			{ID: 1, GoalID: 1, Name: "General"},
			{ID: 2, GoalID: 2, Name: "General"},
			{ID: 3, GoalID: 3, Name: "General"},
			{ID: 4, GoalID: 4, Name: "General"},
			{ID: 5, GoalID: 5, Name: "General"},
		},
	}
	addTask := func(projectID int, state Lifecycle) {
		s.Tasks = append(s.Tasks, Task{ID: len(s.Tasks) + 1, ProjectID: projectID, State: state})
	}
	for i := 0; i < 2; i++ {
		addTask(1, LifecycleDone)
	}
	for i := 0; i < 3; i++ {
		addTask(1, LifecycleToDo)
	}
	for i := 0; i < 4; i++ {
		addTask(2, LifecycleDone)
	}
	for i := 0; i < 2; i++ {
		addTask(3, LifecycleDone)
		addTask(3, LifecycleInProgress)
	}
	addTask(4, LifecycleToDo)
	for i := 0; i < 3; i++ {
		addTask(5, LifecycleInProgress)
	}
	addTask(1, LifecycleAbandoned)

	progress := s.GoalProgress(time.Date(2026, 7, 8, 12, 0, 0, 0, time.UTC))
	if !progress.HasData {
		t.Fatal("GoalProgress HasData = false, want true")
	}
	if want := []GoalGauge{
		{Title: "First", Percent: 40, Hue: "63"},
		{Title: "Second", Percent: 100, Hue: "99"},
		{Title: "Third", Percent: 50, Hue: "39"},
		{Title: "Fifth", Percent: 0, Hue: "27"},
	}; !reflect.DeepEqual(progress.Goals, want) {
		t.Fatalf("Goals = %#v, want %#v", progress.Goals, want)
	}
}

func TestTrendsAuxReadsEmptyInputsHaveNoData(t *testing.T) {
	now := time.Date(2026, 7, 8, 12, 0, 0, 0, time.UTC)
	s := NewState()

	if got := s.ProjectMix(now); got.HasData {
		t.Errorf("ProjectMix HasData = true, want false")
	}
	if got := s.GoalProgress(now); got.HasData {
		t.Errorf("GoalProgress HasData = true, want false")
	}
}
