package domain

import (
	"math"
	"sort"
	"strconv"
	"time"
)

const trendsOtherHue = "245"

var trendsIdentityFamilies = [][]string{
	{"63", "69", "75", "111"},
	{"99", "105", "141", "147"},
	{"39", "45", "81", "87"},
	{"135", "171", "177", "183"},
	{"27", "33", "75", "111"},
	{"129", "165", "201", "207"},
	{"60", "66", "102", "109"},
	{"24", "30", "37", "44"},
}

// ProjectSlot is one fixed project segment in the Review Trends project-mix bars.
type ProjectSlot struct {
	Name    string
	Hue     string
	IsOther bool
}

// ProjectMix compares last ISO week's and this ISO week's completion counts by
// Project, using one shared slot vector so a renderer can color both bars by slot.
type ProjectMix struct {
	HasData  bool
	Slots    []ProjectSlot
	LastWeek []int
	ThisWeek []int
}

// GoalGauge is one Goal completion gauge for Review Trends.
type GoalGauge struct {
	Title   string
	Percent int
	Hue     string
}

// GoalProgress is the top Goal completion set for Review Trends.
type GoalProgress struct {
	HasData bool
	Goals   []GoalGauge
}

// ProjectMix returns completion counts for the previous ISO week and the current
// ISO week to now. Slot ties keep State.Projects insertion order.
func (s *State) ProjectMix(now time.Time) ProjectMix {
	thisStart := isoWeekStart(now)
	lastStart := thisStart.AddDate(0, 0, -7)

	type projectCount struct {
		project  Project
		lastWeek int
		thisWeek int
	}
	counts := make([]projectCount, 0, len(s.Projects))
	indexByProjectID := make(map[int]int, len(s.Projects))
	for _, project := range s.Projects {
		indexByProjectID[project.ID] = len(counts)
		counts = append(counts, projectCount{project: project})
	}

	for _, task := range s.Tasks {
		if task.FinishedAt == nil || task.FinishedAt.After(now) {
			continue
		}
		i, ok := indexByProjectID[task.ProjectID]
		if !ok {
			continue
		}
		finished := task.FinishedAt.In(now.Location())
		switch {
		case !finished.Before(lastStart) && finished.Before(thisStart):
			counts[i].lastWeek++
		case !finished.Before(thisStart) && !finished.After(now):
			counts[i].thisWeek++
		}
	}

	active := counts[:0]
	for _, count := range counts {
		if count.lastWeek+count.thisWeek > 0 {
			active = append(active, count)
		}
	}
	if len(active) == 0 {
		return ProjectMix{}
	}

	sort.SliceStable(active, func(i, j int) bool {
		return active[i].lastWeek+active[i].thisWeek > active[j].lastWeek+active[j].thisWeek
	})

	hues := s.projectMixHues()
	limit := len(active)
	if limit > 5 {
		limit = 5
	}
	mix := ProjectMix{
		HasData:  true,
		Slots:    make([]ProjectSlot, 0, limit+1),
		LastWeek: make([]int, 0, limit+1),
		ThisWeek: make([]int, 0, limit+1),
	}
	for _, count := range active[:limit] {
		mix.Slots = append(mix.Slots, ProjectSlot{
			Name: count.project.Name,
			Hue:  hues[count.project.ID],
		})
		mix.LastWeek = append(mix.LastWeek, count.lastWeek)
		mix.ThisWeek = append(mix.ThisWeek, count.thisWeek)
	}
	if len(active) > limit {
		otherLast, otherThis := 0, 0
		for _, count := range active[limit:] {
			otherLast += count.lastWeek
			otherThis += count.thisWeek
		}
		mix.Slots = append(mix.Slots, ProjectSlot{Name: "Other", Hue: trendsOtherHue, IsOther: true})
		mix.LastWeek = append(mix.LastWeek, otherLast)
		mix.ThisWeek = append(mix.ThisWeek, otherThis)
	}
	return mix
}

// GoalProgress returns the top four Goals by non-abandoned Task count. Ties keep
// State.Goals insertion order.
func (s *State) GoalProgress(now time.Time) GoalProgress {
	_ = now

	type goalCount struct {
		goal    Goal
		index   int
		done    int
		open    int
		percent int
	}
	counts := make([]goalCount, 0, len(s.Goals))
	for i, goal := range s.Goals {
		done, open := s.goalDoneOpen(goal.ID)
		total := done + open
		if total == 0 {
			continue
		}
		counts = append(counts, goalCount{
			goal:    goal,
			index:   i,
			done:    done,
			open:    open,
			percent: int(math.Round(float64(done) / float64(total) * 100)),
		})
	}
	if len(counts) == 0 {
		return GoalProgress{}
	}
	sort.SliceStable(counts, func(i, j int) bool {
		return counts[i].done+counts[i].open > counts[j].done+counts[j].open
	})
	limit := len(counts)
	if limit > 4 {
		limit = 4
	}
	out := GoalProgress{HasData: true, Goals: make([]GoalGauge, 0, limit)}
	for _, count := range counts[:limit] {
		out.Goals = append(out.Goals, GoalGauge{
			Title:   count.goal.Title,
			Percent: count.percent,
			Hue:     trendsIdentityHue(count.index),
		})
	}
	return out
}

func (s *State) projectMixHues() map[int]string {
	hues := make(map[int]string, len(s.Projects))
	categoryIndex := map[string]int{}
	categoryUse := map[string]int{}
	for _, project := range s.Projects {
		key := project.Category
		if key == "" {
			key = "project:" + strconv.Itoa(project.ID)
		}
		index, ok := categoryIndex[key]
		if !ok {
			index = len(categoryIndex)
			categoryIndex[key] = index
		}
		use := categoryUse[key]
		if use == 0 {
			hues[project.ID] = trendsIdentityHue(index)
		} else {
			hues[project.ID] = trendsTaskTint(index, use-1)
		}
		categoryUse[key] = use + 1
	}
	return hues
}

func trendsIdentityHue(index int) string {
	if index < 0 {
		index = 0
	}
	return trendsIdentityFamilies[index%len(trendsIdentityFamilies)][0]
}

func trendsTaskTint(identityIndex, taskIndex int) string {
	if identityIndex < 0 {
		identityIndex = 0
	}
	if taskIndex < 0 {
		taskIndex = 0
	}
	family := trendsIdentityFamilies[identityIndex%len(trendsIdentityFamilies)]
	if len(family) == 1 {
		return family[0]
	}
	return family[1+(taskIndex%(len(family)-1))]
}
