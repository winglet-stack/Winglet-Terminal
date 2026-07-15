package tui

import (
	"fmt"
	"wingletterminal/internal/domain"
	"wingletterminal/internal/matrix"
	"wingletterminal/internal/render"
	"strconv"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

// createStep is one field of the in-goal chat-style Create flow. The Goal is the
// workspace's Goal, implied; creation first chooses one of that Goal's Projects
// and then asks the unchanged Task questionnaire.
type createStep int

const (
	createProject    createStep = iota // pick the Project within the workspace Goal
	createTitle                        // title text
	createImportance                   // Importance, typed as 1-5 or a verbal anchor
	createComplexity                   // Complexity, typed as 1-5 or a verbal anchor
	createDeadline                     // mandatory relative Scheduled Deadline
	createConfirm                      // review the filled form, then create
)

const (
	createColumnGutterWidth = 2
	createChatMinWidth      = 28
	createChatMaxWidth      = 36
	createOpenTasksWidth    = 38
)

// createForm is the live in-goal Create flow (Issue 028): a small typed-input
// state machine bound to one Goal. It validates each field on submit through the
// shipped parsers (ParseLikert / render.ParseRelativeDeadline) — an invalid value
// re-prompts inline and does not advance — and a transcript plus the accepted raw
// answers feed both the chat history and the live form panel. Confirm hands the
// collected fields to AddTask, which freezes Base Points = Importance × Complexity
// (the TUI never re-derives the score). It is nil until the Create tab is opened.
type createForm struct {
	goalID     int
	projectID  int // chosen Project; 0 until the picker is confirmed
	projectCur int // cursor in the Goal's Project picker
	step       createStep
	input      string // the current field's typed buffer

	// accepted raw answers — echoed in the form panel and restored on Esc-back.
	titleRaw string
	impRaw   string
	cmpRaw   string
	dueRaw   string

	importance int // parsed Importance score (0 until accepted)
	complexity int // parsed Complexity score (0 until accepted)

	transcript []string // accepted "Field: answer" lines, oldest first
	err        string   // inline validation error for the current field, "" when clear
	notice     string   // transient post-create confirmation / Daily Load warning
}

// newCreateForm builds a fresh Create flow for a Goal, starting on Project
// selection with General preselected by the sorted project order.
func newCreateForm(goalID int) *createForm {
	return &createForm{goalID: goalID, step: createProject}
}

// appendTranscript records one accepted answer in the chat history.
func (f *createForm) appendTranscript(label, value string) {
	f.transcript = append(f.transcript, label+": "+value)
}

// popTranscript drops the most recent transcript line, used when Esc steps back a
// field so the chat history matches the (now earlier) position in the flow.
func (f *createForm) popTranscript() {
	if len(f.transcript) > 0 {
		f.transcript = f.transcript[:len(f.transcript)-1]
	}
}

// updateCreate drives the in-goal chat-style Create flow (Issue 028). Tab and
// Shift+Tab still cycle the nested strip (they never appear as field input), so a
// user can leave mid-flow; every other key is typed into the current field. Enter
// validates and advances (or, on confirm, creates the Task); Esc steps back a field
// and, on the first field, returns to the Overview tab.
func (m model) updateCreate(goalID int, msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if m.create == nil || m.create.goalID != goalID {
		m.create = newCreateForm(goalID)
	}
	f := m.create

	switch msg.String() {
	case "tab":
		m.cycleWorkspaceTab(1, goalID) // leave Create; the partial flow is kept
		return m, nil
	case "shift+tab":
		m.cycleWorkspaceTab(-1, goalID)
		return m, nil
	}

	if f.step == createProject {
		return m.updateCreateProjectPicker(goalID, msg)
	}

	switch msg.Type {
	case tea.KeyEnter:
		return m.submitCreateField(goalID)
	case tea.KeyEsc:
		return m.createBack(), nil
	case tea.KeyBackspace:
		if r := []rune(f.input); len(r) > 0 {
			f.input = string(r[:len(r)-1])
		}
	case tea.KeySpace:
		f.input += " "
		f.notice = ""
	case tea.KeyRunes:
		f.input += string(msg.Runes)
		f.notice = "" // typing dismisses the post-create confirmation
	}
	return m, nil
}

func (m model) updateCreateProjectPicker(goalID int, msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	f := m.create
	projects := m.overviewProjects(goalID)
	switch msg.String() {
	case "up", "k":
		if f.projectCur > 0 {
			f.projectCur--
		}
	case "down", "j":
		if f.projectCur < len(projects)-1 {
			f.projectCur++
		}
	case "enter":
		return m.submitCreateField(goalID)
	case "esc":
		return m.createBack(), nil
	}
	return m, nil
}

// submitCreateField validates and accepts the current field, advancing the flow —
// or, on the confirm step, creating the Task. Importance and Complexity map through
// ParseLikert (1–5 or a verbal anchor); the deadline parses through
// render.ParseRelativeDeadline within the hard 0–7 horizon. An invalid value sets an
// inline error and does not advance, so the flow re-prompts the same field.
func (m model) submitCreateField(goalID int) (tea.Model, tea.Cmd) {
	f := m.create
	switch f.step {
	case createProject:
		projects := m.overviewProjects(goalID)
		if len(projects) == 0 {
			f.err = "no projects available"
			return m, nil
		}
		if f.projectCur >= len(projects) {
			f.projectCur = len(projects) - 1
		}
		if f.projectCur < 0 {
			f.projectCur = 0
		}
		f.projectID = projects[f.projectCur].ID
		f.err, f.input, f.step = "", "", createTitle
	case createTitle:
		title := strings.TrimSpace(f.input)
		if title == "" {
			f.err = "title must not be empty"
			return m, nil
		}
		f.titleRaw = title
		f.appendTranscript("Title", title)
		f.err, f.input, f.step = "", "", createImportance
	case createImportance:
		score, err := domain.ParseLikert(f.input)
		if err != nil {
			f.err = err.Error()
			return m, nil
		}
		f.importance = score
		f.impRaw = strings.TrimSpace(f.input)
		f.appendTranscript("Importance", f.impRaw)
		f.err, f.input, f.step = "", "", createComplexity
	case createComplexity:
		score, err := domain.ParseLikert(f.input)
		if err != nil {
			f.err = err.Error()
			return m, nil
		}
		f.complexity = score
		f.cmpRaw = strings.TrimSpace(f.input)
		f.appendTranscript("Complexity", f.cmpRaw)
		f.err, f.input, f.step = "", "", createDeadline
	case createDeadline:
		if _, err := render.ParseRelativeDeadline(f.input, m.clock.Now()); err != nil {
			f.err = err.Error()
			return m, nil
		}
		f.dueRaw = strings.TrimSpace(f.input)
		f.appendTranscript("Due", f.dueRaw)
		f.err, f.input, f.step = "", "", createConfirm
	case createConfirm:
		return m.submitCreate(goalID)
	}
	return m, nil
}

// submitCreate freezes the Task through the shipped domain path: it anchors the
// relative deadline and hands the collected fields to AddTask, which freezes Base
// Points = Importance × Complexity (the TUI never re-derives the score) and stores
// the anchored deadline, then autosaves (ADR-0006). The Daily Load soft warning is
// computed first and surfaced as a notice when the due-day is overloaded. On success
// the flow resets to a fresh form on the same Goal so another Task can be added, and
// the new Task shows immediately in the Overview and the open-task list (both read
// live State). A domain rejection (e.g. an out-of-horizon deadline) shows inline and
// creates nothing.
func (m model) submitCreate(goalID int) (tea.Model, tea.Cmd) {
	f := m.create
	deadline, err := render.ParseRelativeDeadline(f.dueRaw, m.clock.Now())
	if err != nil {
		f.err, f.input, f.step = err.Error(), f.dueRaw, createDeadline
		return m, nil
	}
	drivers := domain.TaskDrivers{Importance: f.importance, Complexity: f.complexity}
	warning := m.dailyLoadWarningMessage(goalID, deadline)
	projectID := f.projectID
	if projectID == 0 {
		f.err, f.step = "choose a Project first", createProject
		return m, nil
	}
	if _, ok := m.state.ProjectByID(projectID); !ok {
		f.err = fmt.Sprintf("%v: #%d", domain.ErrProjectNotFound, projectID)
		return m, nil
	}
	if _, err := m.state.AddTask(projectID, f.titleRaw, drivers, deadline, m.clock); err != nil {
		f.err = err.Error()
		return m, nil
	}
	m.setProjectExpanded(projectID, true)
	m.saveErr = m.save()

	notice := "Created: " + f.titleRaw
	if warning != "" {
		notice = warning
	}
	m.create = newCreateForm(goalID)
	m.create.notice = notice
	return m, nil
}

// createBack steps the Create flow back one field, restoring that field's typed
// value and trimming the transcript to match. Esc on the Project picker leaves the
// chat for the Overview tab (the workspace itself stays open).
func (m model) createBack() model {
	f := m.create
	f.err = ""
	switch f.step {
	case createProject:
		m.setWorkspaceTab(wsOverview, f.goalID)
	case createTitle:
		f.step, f.input, f.projectID = createProject, "", 0
	case createImportance:
		f.step, f.input = createTitle, f.titleRaw
		f.popTranscript()
	case createComplexity:
		f.step, f.input = createImportance, f.impRaw
		f.popTranscript()
	case createDeadline:
		f.step, f.input = createComplexity, f.cmpRaw
		f.popTranscript()
	case createConfirm:
		f.step, f.input = createDeadline, f.dueRaw
		f.popTranscript()
	}
	return m
}

// renderCreate draws the Create tab: the Project-aware chat-style typed flow, a
// fixed open-task table, and a right-hand matrix pane. The Goal is implied by the
// workspace.
func (m model) renderCreate(goalID int) string {
	var header strings.Builder
	if !m.renderWorkspaceHeader(&header, goalID) {
		return header.String()
	}
	// Use the live form if present, else a fresh display copy so the panel renders
	// before the first keystroke (updateCreate arms the real one on first key).
	f := m.create
	if f == nil || f.goalID != goalID {
		f = newCreateForm(goalID)
	}

	chatW, openTasksW, matrixW := createColumnWidths(m.innerBodyWidth())
	paneHeight := m.innerBodyHeight() - lipgloss.Height(header.String())
	if paneHeight < matrix.MinHeight {
		paneHeight = matrix.MinHeight
	}

	chat := lipgloss.NewStyle().Width(chatW).Render(m.renderCreateChat(f))
	openTasks := lipgloss.NewStyle().Width(openTasksW).Render(m.renderCreateOpenTasksPane(goalID, openTasksW, paneHeight))
	matrixRenderW := matrixW
	minMatrixFrameW := matrix.FrameWidth(matrix.Size{Width: matrix.MinWidth, Height: matrix.MinHeight})
	if matrixRenderW < minMatrixFrameW {
		matrixRenderW = minMatrixFrameW
	}
	matrixPane := lipgloss.NewStyle().Width(matrixRenderW).Render(m.renderCreateMatrixPane(goalID, matrixW, paneHeight))

	var b strings.Builder
	b.WriteString(header.String())
	b.WriteString(lipgloss.JoinHorizontal(
		lipgloss.Top,
		chat,
		strings.Repeat(" ", createColumnGutterWidth),
		openTasks,
		strings.Repeat(" ", createColumnGutterWidth),
		matrixPane,
	))
	return b.String()
}

func createColumnWidths(innerW int) (chatW, openTasksW, matrixW int) {
	if innerW < 1 {
		innerW = 76
	}
	openTasksW = createOpenTasksWidth
	available := innerW - openTasksW - 2*createColumnGutterWidth
	chatW = createChatMaxWidth
	if chatW < createChatMinWidth {
		chatW = createChatMinWidth
	}
	matrixW = available - chatW
	if matrixW < 1 {
		matrixW = 1
	}
	return chatW, openTasksW, matrixW
}

// createPrompt is the one-line question shown for the current field, with the
// Importance/Complexity wording drawn from the canonical Questionnaire (ADR-0001).
func createPrompt(step createStep) string {
	switch step {
	case createProject:
		return "Choose a Project"
	case createImportance:
		return domain.Questionnaire()[0].Prompt
	case createComplexity:
		return domain.Questionnaire()[1].Prompt
	case createDeadline:
		return "Deadline — due in how many days? (0–7, optionally a HH:MM time)"
	case createConfirm:
		return "Review and create"
	default: // createTitle
		return "Title — what is the task?"
	}
}

// createLegalHint names the legal values for the current field so typing is not a
// guessing game (Issue 028).
func createLegalHint(step createStep) string {
	switch step {
	case createImportance, createComplexity:
		return "1-5 or none / low / some / high / critical"
	case createDeadline:
		return "0-7 days, optionally a HH:MM time"
	default:
		return ""
	}
}

// renderCreateChat draws the left pane: a live form panel (Title / Importance /
// Complexity / Due filling in), the transcript of accepted answers, and the current
// prompt with its typed field (or the confirm cue), plus any inline error or the
// post-create notice (Issue 028).
func (m model) renderCreateChat(f *createForm) string {
	now := m.clock.Now()
	pending := mutedStyle.Render("…")
	val := func(s string) string {
		if s == "" {
			return pending
		}
		return goalStyle.Render(s)
	}
	dueDisplay := pending
	if f.dueRaw != "" {
		dueDisplay = goalStyle.Render(f.dueRaw)
		if d, err := render.ParseRelativeDeadline(f.dueRaw, now); err == nil {
			task := domain.Task{Complexity: f.complexity, DueDate: &d}
			dueDisplay = dueTime(&d, task.EffectiveUrgency(now), now)
		}
	}
	impVal, cmpVal := pending, pending
	if f.importance > 0 {
		impVal = goalStyle.Render(strconv.Itoa(f.importance))
	}
	if f.complexity > 0 {
		cmpVal = goalStyle.Render(strconv.Itoa(f.complexity))
	}

	var b strings.Builder
	b.WriteString(m.renderCreateProjectHeader(f))
	b.WriteString("\n")
	if f.step == createProject {
		b.WriteString("\n")
		b.WriteString(m.renderCreateProjectPicker(f))
		if f.err != "" {
			b.WriteString("\n\n")
			b.WriteString(errorStyle.Render("! " + f.err))
		}
		if f.notice != "" {
			b.WriteString("\n\n")
			b.WriteString(errorStyle.Render(f.notice))
		}
		return b.String()
	}
	panel := []string{
		mutedStyle.Render("Title       ") + val(f.titleRaw),
		mutedStyle.Render("Importance  ") + impVal,
		mutedStyle.Render("Complexity  ") + cmpVal,
		mutedStyle.Render("Due         ") + dueDisplay,
	}
	b.WriteString(strings.Join(panel, "\n"))
	b.WriteString("\n\n")

	for _, line := range f.transcript {
		b.WriteString(mutedStyle.Render("▸ " + line))
		b.WriteString("\n")
	}

	b.WriteString(promptStyle.Render(createPrompt(f.step)))
	b.WriteString("\n")
	if f.step == createConfirm {
		b.WriteString(goalStyle.Render("Press enter to create, or esc to step back."))
	} else {
		if hint := createLegalHint(f.step); hint != "" {
			b.WriteString(mutedStyle.Render(hint))
			b.WriteString("\n")
		}
		b.WriteString(inputFieldValue("> ", f.input))
	}

	if f.err != "" {
		b.WriteString("\n\n")
		b.WriteString(errorStyle.Render("! " + f.err))
	}
	if f.notice != "" {
		b.WriteString("\n\n")
		b.WriteString(errorStyle.Render(f.notice))
	}
	return b.String()
}

func (m model) renderCreateProjectHeader(f *createForm) string {
	if f.projectID == 0 {
		return bucketStyle.Render("Choose Project")
	}
	project, ok := m.state.ProjectByID(f.projectID)
	if !ok {
		return bucketStyle.Render("Project not found")
	}
	header := colorStyle(render.DepthTone(render.DepthProject)).Bold(true).Render("Project: " + project.Name)
	if strings.TrimSpace(project.Category) != "" {
		header += " " + m.renderCategoryChips([]string{project.Category}, m.categoryHues())
	}
	return header
}

func (m model) renderCreateProjectPicker(f *createForm) string {
	projects := m.overviewProjects(f.goalID)
	if len(projects) == 0 {
		return mutedStyle.Render("(no projects)")
	}
	categoryHues := m.categoryHues()
	cur := f.projectCur
	if cur >= len(projects) {
		cur = len(projects) - 1
	}
	if cur < 0 {
		cur = 0
	}
	var b strings.Builder
	b.WriteString(promptStyle.Render(createPrompt(createProject)))
	b.WriteString("\n")
	for i, project := range projects {
		line := colorStyle(render.DepthTone(render.DepthProject)).Bold(true).Render(project.Name)
		if strings.TrimSpace(project.Category) != "" {
			line += " " + m.renderCategoryChips([]string{project.Category}, categoryHues)
		}
		if i == cur {
			b.WriteString(selectedStyle.Render("> " + line))
		} else {
			b.WriteString("  " + line)
		}
		b.WriteString("\n")
	}
	return strings.TrimRight(b.String(), "\n")
}

// renderCreateOpenTasksPane draws the Create tab's scoped open Tasks in the
// fixed center column. Scope follows the confirmed Project only: while the picker
// is still active, projectID is zero and the pane remains Goal-wide.
func (m model) renderCreateOpenTasksPane(goalID, width, height int) string {
	now := m.clock.Now()
	var b strings.Builder
	b.WriteString(bucketStyle.Render("Open tasks"))
	b.WriteString("\n")

	projectID := m.createScopeProjectID(goalID)
	open := m.createOpenTasks(goalID, projectID, now)
	if len(open) == 0 {
		b.WriteString(mutedStyle.Render("(none open)"))
	} else {
		headers := []string{"", "Status", "Name", "Due In", "Mk"}
		rows := make([][]string, len(open))
		points := m.matrixPoints(quadrantBucketsForTasks(open, now), now)
		labels := m.createMatrixMarkerLabels(points, height)
		pointByTaskID := make(map[int]matrixPoint, len(points))
		for _, p := range points {
			pointByTaskID[p.Task.ID] = p
		}
		nameWidth := createOpenTaskNameWidth(open, width, labels, now)
		for i, t := range open {
			p := pointByTaskID[t.ID]
			rows[i] = []string{
				matrixLegendFlagFor(p.Quadrant),
				taskStatusChip(t.State),
				m.createOpenTaskName(t, projectID == 0, nameWidth),
				taskDueTime(t, now),
				colorStyle(p.Hue).Render(labels[p.Index]),
			}
		}
		widths := columnWidths(headers, rows)
		b.WriteString(mutedStyle.Render(joinCells(headers, widths)))
		b.WriteString("\n")
		rowLimit := createOpenTaskRowLimit(len(rows), height)
		for _, r := range rows[:rowLimit] {
			b.WriteString(joinCells(r, widths))
			b.WriteString("\n")
		}
		if hidden := len(rows) - rowLimit; hidden > 0 {
			b.WriteString(mutedStyle.Render(fmt.Sprintf("(+%d more)", hidden)))
			b.WriteString("\n")
		}
	}
	return b.String()
}

// renderCreateMatrixPane draws this Goal's open Tasks on the coordinate graph in
// the Create tab's right column, using the same confirmed Project scope as the
// center open-task table.
func (m model) renderCreateMatrixPane(goalID, width, height int) string {
	now := m.clock.Now()
	buckets := quadrantBucketsForTasks(m.createOpenTasks(goalID, m.createScopeProjectID(goalID), now), now)
	points := m.matrixPoints(buckets, now)
	size := createMatrixGraphSize(width, height)

	var b strings.Builder
	b.WriteString(bucketStyle.Render("Matrix"))
	b.WriteString("\n")
	b.WriteString(m.renderMatrixGraphOnly(points, size, matrix.RenderOptions{FlaggedCorners: true}))
	return b.String()
}

func createMatrixGraphSize(width, height int) matrix.Size {
	graphHeight := height - 2
	if graphHeight < matrix.MinHeight {
		graphHeight = matrix.MinHeight
	}
	return matrix.SizeFor(plotWidthForFrameWidth(width), plotHeightForFrameHeight(graphHeight))
}

func (m model) createMatrixMarkerLabels(points []matrixPoint, height int) map[int]string {
	_, _, matrixW := createColumnWidths(m.innerBodyWidth())
	return matrix.MarkerLabels(enginePoints(points), createMatrixGraphSize(matrixW, height))
}

func (m model) createScopeProjectID(goalID int) int {
	if m.create == nil || m.create.goalID != goalID {
		return 0
	}
	return m.create.projectID
}

func (m model) createOpenTasks(goalID, projectID int, now time.Time) []domain.Task {
	var tasks []domain.Task
	if projectID > 0 {
		if project, ok := m.state.ProjectByID(projectID); ok && project.GoalID == goalID {
			tasks = m.projectTasks(projectID, now)
		}
	} else {
		tasks = m.overviewTasks(goalID, now)
	}

	out := tasks[:0]
	for _, t := range tasks {
		if matrixTaskOpen(t) {
			out = append(out, t)
		}
	}
	sortOverviewTasks(out, now)
	return out
}

func (m model) createOpenTaskName(t domain.Task, goalWide bool, width int) string {
	if width < 1 {
		width = 1
	}
	title, titleStyle := render.WagerTaskTitle(t.Title, t.Wager, render.DepthTone(render.DepthProject))
	title = truncate(title, width)
	if !goalWide {
		return styleFromANSI(titleStyle).Render(title)
	}

	projectName := "Project"
	if project, ok := m.state.ProjectByID(t.ProjectID); ok {
		projectName = project.Name
	}
	prefix := "[" + projectName + "] "
	if width <= lipgloss.Width(prefix) {
		return colorStyle(render.DepthTone(render.DepthProject)).Bold(true).Render(truncate(strings.TrimSpace(prefix), width))
	}
	titleWidth := width - lipgloss.Width(prefix)
	title, titleStyle = render.WagerTaskTitle(t.Title, t.Wager, render.DepthTone(render.DepthProject))
	title = truncate(title, titleWidth)
	return colorStyle(render.DepthTone(render.DepthProject)).Bold(true).Render("["+projectName+"]") +
		" " +
		styleFromANSI(titleStyle).Render(title)
}

func createOpenTaskNameWidth(tasks []domain.Task, paneWidth int, markerLabels map[int]string, now time.Time) int {
	statusWidth := lipgloss.Width("Status")
	flagWidth := lipgloss.Width(matrixLegendFlag)
	dueWidth := lipgloss.Width("Due In")
	markerWidth := lipgloss.Width("Mk")
	for _, label := range markerLabels {
		if w := lipgloss.Width(label); w > markerWidth {
			markerWidth = w
		}
	}
	for _, t := range tasks {
		if w := lipgloss.Width(render.PlainTaskStatusChip(t.State)); w > statusWidth {
			statusWidth = w
		}
		if w := lipgloss.Width(render.TimeLeft(t.DueDate, now)); w > dueWidth {
			dueWidth = w
		}
	}
	nameWidth := paneWidth - flagWidth - statusWidth - dueWidth - markerWidth - 8
	if nameWidth < 8 {
		nameWidth = 8
	}
	return nameWidth
}

func createOpenTaskRowLimit(rowCount, paneHeight int) int {
	if rowCount <= 0 {
		return 0
	}
	slots := paneHeight - 2 // title + table header
	if slots < 1 {
		slots = 1
	}
	if rowCount <= slots {
		return rowCount
	}
	limit := slots - 1 // reserve one line for "(+N more)"
	if limit < 0 {
		limit = 0
	}
	return limit
}
