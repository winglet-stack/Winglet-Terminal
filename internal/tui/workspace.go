package tui

import (
	"wingletterminal/internal/domain"
	"wingletterminal/internal/render"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

// updateWorkspace routes a key to the active nested tab's handler. Overview is
// interactive; Create owns its typed flow before this router, and Analytics is
// read-only, so it swallows non-navigation keys without acting.
func (m model) updateWorkspace(goalID int, msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch m.wsTab {
	case wsOverview:
		return m.updateOverview(goalID, msg)
	case wsBoard:
		return m.updateBoard(goalID, msg)
	}
	return m, nil
}

// updateOverview drives the Project/Task accordion: move over visible rows,
// expand/collapse Projects and Task Inspectors, and apply Inspector State
// transitions.
func (m model) updateOverview(goalID int, msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	rows := m.overviewRows(goalID, m.clock.Now())
	switch msg.String() {
	case "up", "k":
		m.collapseSelectedTaskStateEditor(goalID)
		if m.taskSel > 0 {
			m.taskSel--
		}
		return m, nil
	case "down", "j":
		m.collapseSelectedTaskStateEditor(goalID)
		if m.taskSel < len(rows)-1 {
			m.taskSel++
		}
		return m, nil
	case "left", "h":
		if m.moveSelectedTaskStateTransition(goalID, -1) {
			return m, nil
		}
	case "right", "l":
		if m.moveSelectedTaskStateTransition(goalID, 1) {
			return m, nil
		}
	case "n":
		m.notice = ""
		m.noticeGoalID = goalID
		m.projectInput = &projectCreateForm{goalID: goalID}
		m.inputMode = inputProject
		m.taskSel = m.overviewDraftIndex(goalID, m.clock.Now())
		return m, nil
	case "x", "delete":
		row, ok := selectedOverviewRow(rows, m.taskSel)
		if !ok || row.kind != overviewProjectRow {
			return m, nil
		}
		if err := m.state.RemoveProject(row.project.ID); err != nil {
			m.notice = err.Error()
			m.noticeGoalID = goalID
			return m, nil
		}
		m.notice = ""
		m.noticeGoalID = 0
		m.setProjectExpanded(row.project.ID, false)
		m.saveErr = m.save()
		rows = m.overviewRows(goalID, m.clock.Now())
		if m.taskSel >= len(rows) {
			m.taskSel = len(rows) - 1
		}
		if m.taskSel < 0 {
			m.taskSel = 0
		}
		return m, nil
	case "enter":
		row, ok := selectedOverviewRow(rows, m.taskSel)
		if !ok {
			return m, nil
		}
		switch row.kind {
		case overviewProjectRow:
			m.toggleProject(row.project.ID)
		case overviewTaskRow:
			m.toggleTaskInspector(row.task.ID)
		case overviewTaskInspectorRow:
			if row.inspectorField == taskInspectorState && len(taskStateTransitionOptions(row.task)) > 0 {
				if m.isTaskStateEditorExpanded(row.task.ID) {
					transition, ok := m.selectedTaskStateTransition(row.task)
					if !ok {
						return m, nil
					}
					return m.applyTaskStateTransition(goalID, row.task.ID, transition)
				}
				m.setTaskStateEditorExpanded(row.task.ID, true)
			} else if row.inspectorField == taskInspectorTitle {
				m.startTaskTitleEditor(goalID, row.task.ID, row.task.Title)
			} else if row.inspectorField == taskInspectorDue && taskDeadlineLockReason(row.task) == "" {
				m.startTaskDeadlineEditor(goalID, row.task.ID, m.clock.Now().Year())
			} else if row.inspectorField == taskInspectorWager && taskCanToggleTimeWagerTimer(row.task) {
				return m.toggleTimeWagerTimer(goalID, row.task.ID)
			} else if row.inspectorField == taskInspectorWager && taskCanSetWager(row.task) {
				m.startWagerPlacement(row.task.ID)
			}
		}
		return m, nil
	}
	return m, nil
}

type projectCreateField int

const (
	projectCreateName projectCreateField = iota
	projectCreateCategory
)

type projectCreateForm struct {
	goalID   int
	name     string
	category string
	field    projectCreateField
	err      string
}

func (m model) updateProjectInput(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if m.projectInput == nil {
		m.inputMode = inputNone
		return m, nil
	}
	f := m.projectInput
	switch msg.Type {
	case tea.KeyEnter:
		name := strings.TrimSpace(f.name)
		if name == "" {
			f.err = "Project name required."
			return m, nil
		}
		project, err := m.state.AddProject(f.goalID, name, f.category, m.clock)
		if err != nil {
			f.err = err.Error()
			return m, nil
		}
		m.saveErr = m.save()
		m.inputMode = inputNone
		m.projectInput = nil
		m.notice = ""
		m.noticeGoalID = 0
		m.taskSel = m.overviewProjectIndex(f.goalID, project.ID, m.clock.Now())
		return m, nil
	case tea.KeyEsc:
		m.inputMode = inputNone
		m.projectInput = nil
		rows := m.overviewRows(f.goalID, m.clock.Now())
		if m.taskSel >= len(rows) {
			m.taskSel = len(rows) - 1
		}
		if m.taskSel < 0 {
			m.taskSel = 0
		}
		return m, nil
	case tea.KeyTab:
		f.field = projectCreateCategory
		f.err = ""
		return m, nil
	case tea.KeyBackspace:
		f.err = ""
		if f.field == projectCreateCategory {
			f.category = trimLastRune(f.category)
		} else {
			f.name = trimLastRune(f.name)
		}
		return m, nil
	case tea.KeySpace:
		f.err = ""
		if f.field == projectCreateCategory {
			f.category += " "
		} else {
			f.name += " "
		}
		return m, nil
	case tea.KeyRunes:
		f.err = ""
		if f.field == projectCreateCategory {
			f.category += string(msg.Runes)
		} else {
			f.name += string(msg.Runes)
		}
		return m, nil
	}
	return m, nil
}

type taskTitleEditForm struct {
	goalID int
	taskID int
	value  string
	err    string
}

func (m *model) startTaskTitleEditor(goalID, taskID int, title string) {
	m.setTaskStateEditorExpanded(taskID, false)
	m.deadlineEditor = nil
	m.titleEditor = &taskTitleEditForm{
		goalID: goalID,
		taskID: taskID,
		value:  title,
	}
}

func (m model) updateTaskTitleEditor(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if m.titleEditor == nil {
		return m, nil
	}
	f := m.titleEditor
	switch msg.Type {
	case tea.KeyEnter:
		if strings.TrimSpace(f.value) == "" {
			f.err = "Task title required."
			return m, nil
		}
		if err := m.state.SetTaskTitle(f.taskID, f.value); err != nil {
			f.err = err.Error()
			return m, nil
		}
		m.saveErr = m.save()
		if idx, ok := m.overviewInspectorFieldIndex(f.goalID, f.taskID, taskInspectorTitle, m.clock.Now()); ok {
			m.taskSel = idx
		}
		m.titleEditor = nil
		return m, nil
	case tea.KeyEsc:
		m.titleEditor = nil
		return m, nil
	case tea.KeyBackspace:
		f.err = ""
		f.value = trimLastRune(f.value)
		return m, nil
	case tea.KeySpace:
		f.err = ""
		f.value += " "
		return m, nil
	case tea.KeyRunes:
		f.err = ""
		f.value += string(msg.Runes)
		return m, nil
	}
	return m, nil
}

type taskDeadlineEditForm struct {
	goalID int
	taskID int
	year   int
	value  string
	err    string
}

func (m *model) startTaskDeadlineEditor(goalID, taskID, year int) {
	m.setTaskStateEditorExpanded(taskID, false)
	m.titleEditor = nil
	m.deadlineEditor = &taskDeadlineEditForm{
		goalID: goalID,
		taskID: taskID,
		year:   year,
	}
}

func (m model) updateTaskDeadlineEditor(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if m.deadlineEditor == nil {
		return m, nil
	}
	f := m.deadlineEditor
	switch msg.Type {
	case tea.KeyEnter:
		task, ok := m.state.TaskByID(f.taskID)
		if !ok {
			f.err = "Task not found."
			return m, nil
		}
		if reason := taskDeadlineLockReason(task); reason != "" {
			f.err = reason
			return m, nil
		}
		due, err := render.ParsePrefilledDateDeadline(f.value, f.year, m.clock.Now())
		if err != nil {
			f.err = err.Error()
			return m, nil
		}
		if err := m.state.SetTaskDueDate(f.taskID, &due, m.clock); err != nil {
			f.err = err.Error()
			return m, nil
		}
		m.saveErr = m.save()
		if idx, ok := m.overviewInspectorFieldIndex(f.goalID, f.taskID, taskInspectorDue, m.clock.Now()); ok {
			m.taskSel = idx
		}
		m.deadlineEditor = nil
		return m, nil
	case tea.KeyEsc:
		m.deadlineEditor = nil
		return m, nil
	case tea.KeyBackspace:
		f.err = ""
		f.value = trimLastRune(f.value)
		return m, nil
	case tea.KeySpace:
		f.err = ""
		f.value += " "
		return m, nil
	case tea.KeyRunes:
		f.err = ""
		f.value += string(msg.Runes)
		return m, nil
	}
	return m, nil
}

func trimLastRune(s string) string {
	r := []rune(s)
	if len(r) == 0 {
		return s
	}
	return string(r[:len(r)-1])
}

// renderWorkspace draws the active nested tab inside a Goal's per-goal workspace
// (ADR-0012). Overview is the flat Task table; Create is the chat-style typed
// creation flow (Issue 028); Analytics is the read-only Goal analytics surface
// (Issue 029).
func (m model) renderWorkspace(goalID int) string {
	switch m.wsTab {
	case wsCreate:
		return m.renderCreate(goalID)
	case wsBoard:
		return m.renderBoard(goalID)
	case wsAnalytics:
		return m.renderAnalytics(goalID)
	default:
		return m.renderOverview(goalID)
	}
}

// renderWorkspaceHeader writes a Goal's title and id — the common header above
// every nested workspace surface — and reports whether the Goal was found.
func (m model) renderWorkspaceHeader(b *strings.Builder, goalID int) bool {
	goal, ok := m.findGoal(goalID)
	if !ok {
		b.WriteString(titleStyle.Render("Goal not found"))
		return false
	}
	b.WriteString(titleStyle.Render(goal.Title))
	b.WriteString("  ")
	b.WriteString(mutedStyle.Render("#" + strconv.Itoa(goal.ID)))
	b.WriteString("\n\n")
	return true
}

// renderWorkspacePlaceholder draws a navigable stand-in for a nested tab whose
// content lands in a later slice (Issue 027): the Goal header, the tab name, and a
// one-line note saying where the real surface arrives.
func (m model) renderWorkspacePlaceholder(goalID int, title, note string) string {
	var b strings.Builder
	if !m.renderWorkspaceHeader(&b, goalID) {
		return b.String()
	}
	b.WriteString(bucketStyle.Render(title))
	b.WriteString("\n\n")
	b.WriteString(mutedStyle.Render(note))
	return b.String()
}

// renderOverview is the Goal workspace's Overview surface: a Project accordion
// with General pinned first and expanded Task rows rendered inline.
func (m model) renderOverview(goalID int) string {
	var b strings.Builder
	if !m.renderWorkspaceHeader(&b, goalID) {
		return b.String()
	}
	if m.notice != "" && m.noticeGoalID == goalID {
		b.WriteString(errorStyle.Render(m.notice))
		b.WriteString("\n\n")
	}
	if m.projectInput != nil && m.projectInput.goalID == goalID && m.projectInput.err != "" {
		b.WriteString(errorStyle.Render(m.projectInput.err))
		b.WriteString("\n\n")
	}

	rows := m.overviewRows(goalID, m.clock.Now())
	if len(rows) == 0 {
		b.WriteString(mutedStyle.Render("No projects yet."))
		return b.String()
	}
	sel := m.taskSel
	if sel >= len(rows) {
		sel = len(rows) - 1
	}
	b.WriteString(m.renderOverviewTable(goalID, rows, sel))
	return strings.TrimRight(b.String(), "\n")
}

// renderOverviewTable draws Project aggregate rows and, for expanded Projects,
// indented Task rows using the final Overview task column set.
func (m model) renderOverviewTable(goalID int, rows []overviewRow, sel int) string {
	now := m.clock.Now()
	categoryHues := m.categoryHues()
	goalIndex := m.goalIndex(goalID)
	taskTintIndex := m.taskTintIndex(goalID, now)

	header := []string{
		mutedStyle.Render("Project / Task"),
		mutedStyle.Render("Category"),
		mutedStyle.Render("Imp"),
		mutedStyle.Render("Urg"),
		mutedStyle.Render("Cmp"),
		mutedStyle.Render("Due in"),
		mutedStyle.Render("Pts"),
		mutedStyle.Render("Wager"),
		mutedStyle.Render("Progress"),
	}

	renderedRows := make([][]string, 0, len(rows))
	plainRows := make([][]string, 0, len(rows))
	freeRows := make([]bool, 0, len(rows))
	closedRows := make([]bool, 0, len(rows))
	projectHeaderRows := make([]bool, 0, len(rows))
	taskModuleRows := make([]bool, 0, len(rows))
	widthRows := m.overviewMetricWidthRows(goalID, categoryHues, goalIndex, taskTintIndex, now)
	for _, row := range rows {
		switch row.kind {
		case overviewProjectRow:
			rendered := m.overviewProjectLine(row.project, categoryHues, now).cells()
			plain := m.overviewPlainProjectLine(row.project, now).cells()
			renderedRows = append(renderedRows, rendered)
			plainRows = append(plainRows, plain)
			freeRows = append(freeRows, false)
			closedRows = append(closedRows, false)
			projectHeaderRows = append(projectHeaderRows, true)
			taskModuleRows = append(taskModuleRows, false)
		case overviewProjectDraftRow:
			rendered := m.overviewProjectDraftLine().cells()
			plain := m.overviewPlainProjectDraftLine().cells()
			renderedRows = append(renderedRows, rendered)
			plainRows = append(plainRows, plain)
			freeRows = append(freeRows, false)
			closedRows = append(closedRows, false)
			projectHeaderRows = append(projectHeaderRows, true)
			taskModuleRows = append(taskModuleRows, false)
		case overviewTaskRow:
			rendered := m.overviewTaskCells(row.task, goalIndex, taskTintIndex[row.task.ID], now)
			plain := m.overviewPlainTaskCells(row.task, now)
			renderedRows = append(renderedRows, rendered)
			plainRows = append(plainRows, plain)
			freeRows = append(freeRows, false)
			closedRows = append(closedRows, isClosedTask(row.task))
			projectHeaderRows = append(projectHeaderRows, false)
			taskModuleRows = append(taskModuleRows, m.isTaskInspectorExpanded(row.task.ID))
		case overviewTaskInspectorRow:
			renderedRows = append(renderedRows, m.overviewTaskInspectorCells(row, now))
			plainRows = append(plainRows, m.overviewPlainTaskInspectorCells(row, now))
			freeRows = append(freeRows, true)
			closedRows = append(closedRows, isClosedTask(row.task))
			projectHeaderRows = append(projectHeaderRows, false)
			taskModuleRows = append(taskModuleRows, true)
		}
	}

	widths := overviewColumnWidths(header, widthRows, m.innerBodyWidth()-2)
	tableWidth := overviewGridWidth(widths)
	projectHeaderANSI := render.ProjectHeaderStyle()
	projectHeaderStyle := styleFromANSI(projectHeaderANSI)
	taskModuleANSI := render.TaskModuleStyle()
	taskModuleStyle := styleFromANSI(taskModuleANSI)

	var b strings.Builder
	b.WriteString("  ")
	b.WriteString(joinCells(header, widths))
	b.WriteString("\n")

	for i, cells := range renderedRows {
		line := overviewRowLine(cells, widths, freeRows[i])
		plainLine := overviewRowLine(plainRows[i], widths, freeRows[i])
		switch {
		case i == sel && (rows[i].kind == overviewProjectRow || rows[i].kind == overviewTaskRow):
			line = selectedOverviewRowLine(line, rows[i].kind, tableWidth)
			b.WriteString(line)
		case i == sel && rows[i].kind == overviewTaskInspectorRow && rows[i].inspectorField == taskInspectorState && m.isTaskStateEditorExpanded(rows[i].task.ID):
			b.WriteString(selectedOverviewArmedStateRowLine(line, tableWidth))
		case i == sel:
			b.WriteString(selectedStyle.Render("> " + padOverviewLine(plainLine, tableWidth)))
		case projectHeaderRows[i]:
			line = padOverviewLine(line, tableWidth)
			b.WriteString(renderOverviewInsetBackgroundLine(projectHeaderStyle, projectHeaderANSI.Background, "  "+line, 0, tableWidth+2))
		case taskModuleRows[i]:
			if closedRows[i] {
				line = mutedStyle.Render(line)
			}
			b.WriteString(renderOverviewInsetBackgroundLine(taskModuleStyle, taskModuleANSI.Background, "  "+line, overviewTaskIndentColumn, tableWidth+2))
		case closedRows[i]:
			b.WriteString("  " + mutedStyle.Render(line))
		default:
			b.WriteString("  " + line)
		}
		b.WriteString("\n")
	}
	return b.String()
}

func (m model) overviewMetricWidthRows(goalID int, categoryHues map[string]render.ANSI256, goalIndex int, taskTintIndex map[int]int, now time.Time) [][]string {
	projects := m.overviewProjects(goalID)
	widthRows := make([][]string, 0, len(projects)*2+len(m.state.TasksForGoal(goalID))*2+2)
	for i, project := range projects {
		widthRows = append(widthRows,
			m.overviewProjectLine(project, categoryHues, now).cells(),
			m.overviewPlainProjectLine(project, now).cells(),
		)
		for _, task := range m.projectTasks(project.ID, now) {
			widthRows = append(widthRows,
				m.overviewTaskWidthCells(task, goalIndex, taskTintIndex[task.ID], now),
				m.overviewPlainTaskWidthCells(task, now),
			)
		}
		if m.shouldInsertProjectDraftAfter(goalID, projects, i) {
			widthRows = append(widthRows,
				m.overviewProjectDraftLine().cells(),
				m.overviewPlainProjectDraftLine().cells(),
			)
		}
	}
	return widthRows
}

func overviewColumnWidths(headers []string, rows [][]string, targetWidth int) []int {
	widths := make([]int, len(headers))
	for j, h := range headers {
		widths[j] = lipgloss.Width(h)
	}
	naturalFirstWidth := 0
	if len(widths) > 0 {
		naturalFirstWidth = widths[0]
	}
	for _, r := range rows {
		for j, c := range r {
			if j == 0 {
				if w := lipgloss.Width(c); w > naturalFirstWidth {
					naturalFirstWidth = w
				}
				continue
			}
			if w := lipgloss.Width(c); w > widths[j] {
				widths[j] = w
			}
		}
	}
	if len(widths) == 0 {
		return widths
	}
	metricsWidth := 0
	for _, width := range widths[1:] {
		metricsWidth += width
	}
	gutters := 2 * (len(widths) - 1)
	firstWidth := targetWidth - metricsWidth - gutters
	const minRightBoundOverviewWidth = 90
	if targetWidth >= minRightBoundOverviewWidth && firstWidth > widths[0] {
		widths[0] = firstWidth
	} else if naturalFirstWidth > widths[0] {
		widths[0] = naturalFirstWidth
	}
	return widths
}

func overviewGridWidth(widths []int) int {
	if len(widths) == 0 {
		return 0
	}
	width := 0
	for _, column := range widths {
		width += column
	}
	return width + 2*(len(widths)-1)
}

func selectedOverviewRowLine(line string, kind overviewRowKind, tableWidth int) string {
	selectionANSI := render.SelectionStyle()
	backgroundStyle := lipgloss.NewStyle().Background(lipgloss.Color(selectionANSI.Background))
	caretStyle := lipgloss.NewStyle().Foreground(lipgloss.Color(selectionANSI.Foreground)).Bold(selectionANSI.Bold)
	fullLine := "  " + line
	startColumn := 0
	caretColumn := 0
	if kind == overviewTaskRow {
		startColumn = overviewTaskIndentColumn
		caretColumn = overviewTaskIndentColumn - 2
	}
	fullLine = overwriteDisplayColumn(fullLine, caretColumn, caretStyle.Render(">"))
	return renderOverviewInsetBackgroundLine(backgroundStyle, selectionANSI.Background, fullLine, startColumn, tableWidth+2)
}

func selectedOverviewArmedStateRowLine(line string, tableWidth int) string {
	selectionANSI := render.SelectionStyle()
	caretStyle := lipgloss.NewStyle().Foreground(lipgloss.Color(selectionANSI.Foreground)).Bold(selectionANSI.Bold)
	return caretStyle.Render(">") + " " + padOverviewLine(line, tableWidth)
}

func overwriteDisplayColumn(line string, column int, replacement string) string {
	if column < 0 {
		column = 0
	}
	prefix, rest := splitANSIAtDisplayColumn(line, column)
	_, suffix := splitANSIAtDisplayColumn(rest, 1)
	return prefix + replacement + suffix
}

func overviewRowLine(cells []string, widths []int, free bool) string {
	if !free {
		return joinOverviewGridCells(cells, widths)
	}
	return joinFreeOverviewCells(cells, widths)
}

func joinOverviewGridCells(cells []string, widths []int) string {
	parts := make([]string, len(cells))
	for j, c := range cells {
		if j == 0 {
			c = truncateANSI(c, widths[j])
		}
		pad := widths[j] - lipgloss.Width(c)
		if pad < 0 {
			pad = 0
		}
		parts[j] = c + strings.Repeat(" ", pad)
	}
	return strings.TrimRight(strings.Join(parts, "  "), " ")
}

func joinFreeOverviewCells(cells []string, widths []int) string {
	if len(cells) == 0 {
		return ""
	}
	label := cells[0]
	value := ""
	if len(cells) > 1 {
		value = cells[1]
	}
	if len(widths) == 0 {
		if value == "" {
			return strings.TrimRight(label, " ")
		}
		return strings.TrimRight(label+"  "+value, " ")
	}
	labelWidth := widths[0]
	const maxFreeOverviewLabelWidth = len("        Exact due date")
	const maxFreeOverviewWrappedLabelWidth = 60
	if labelWidth > maxFreeOverviewLabelWidth && labelWidth <= maxFreeOverviewWrappedLabelWidth {
		labelWidth = maxFreeOverviewLabelWidth
	}
	pad := labelWidth - lipgloss.Width(label)
	if pad < 0 {
		pad = 0
	}
	if value == "" {
		return strings.TrimRight(label, " ")
	}
	return strings.TrimRight(label+strings.Repeat(" ", pad)+"  "+value, " ")
}

func padOverviewLine(line string, width int) string {
	pad := width - lipgloss.Width(line)
	if pad <= 0 {
		return line
	}
	return line + strings.Repeat(" ", pad)
}

const overviewTaskIndentColumn = 6

func renderOverviewInsetBackgroundLine(style lipgloss.Style, background render.ANSI256, line string, startColumn, endColumn int) string {
	if startColumn < 0 {
		startColumn = 0
	}
	if endColumn <= startColumn {
		return line
	}
	line = padOverviewLine(line, endColumn)
	prefix, rest := splitANSIAtDisplayColumn(line, startColumn)
	segment, suffix := splitANSIAtDisplayColumn(rest, endColumn-startColumn)
	return prefix + renderOverviewBackgroundLine(style, background, segment) + suffix
}

func splitANSIAtDisplayColumn(s string, column int) (string, string) {
	if column <= 0 {
		return "", s
	}
	width := 0
	for i := 0; i < len(s); {
		if s[i] == '\x1b' {
			j := i + 1
			if j < len(s) && s[j] == '[' {
				j++
				for j < len(s) && s[j] != 'm' {
					j++
				}
				if j < len(s) {
					j++
				}
			}
			i = j
			continue
		}
		r, size := rune(s[i]), 1
		if r >= 0x80 {
			r, size = utf8.DecodeRuneInString(s[i:])
		}
		next := width + lipgloss.Width(string(r))
		if next > column {
			return s[:i], s[i:]
		}
		i += size
		width = next
		if width == column {
			return s[:i], s[i:]
		}
	}
	return s, ""
}

func truncateANSI(s string, width int) string {
	if width <= 0 {
		return ""
	}
	if lipgloss.Width(s) <= width {
		return s
	}
	target := width - 1
	if target <= 0 {
		return "…"
	}
	var b strings.Builder
	display := 0
	sawANSI := false
	for i := 0; i < len(s); {
		if s[i] == '\x1b' {
			j := i + 1
			if j < len(s) && s[j] == '[' {
				j++
				for j < len(s) && s[j] != 'm' {
					j++
				}
				if j < len(s) {
					j++
					b.WriteString(s[i:j])
					sawANSI = true
					i = j
					continue
				}
			}
		}
		r, size := rune(s[i]), 1
		if r >= 0x80 {
			r, size = utf8.DecodeRuneInString(s[i:])
		}
		runeWidth := lipgloss.Width(string(r))
		if display+runeWidth > target {
			break
		}
		b.WriteRune(r)
		display += runeWidth
		i += size
	}
	b.WriteString("…")
	if sawANSI {
		b.WriteString("\x1b[0m")
	}
	return b.String()
}

func renderOverviewBackgroundLine(style lipgloss.Style, background render.ANSI256, line string) string {
	if background == "" {
		return style.Render(line)
	}
	backgroundSeq := "\x1b[48;5;" + string(background) + "m"
	return style.Render(strings.ReplaceAll(line, "\x1b[0m", "\x1b[0m"+backgroundSeq))
}

// overviewRows is this Goal's visible accordion rows. Project rows always render;
// Task rows render only below expanded Projects, and read-only Task Inspector rows
// render below expanded Tasks.
type overviewRowKind int

const (
	overviewProjectRow overviewRowKind = iota
	overviewProjectDraftRow
	overviewTaskRow
	overviewTaskInspectorRow
)

type taskInspectorField int

const (
	taskInspectorState taskInspectorField = iota
	taskInspectorTitle
	taskInspectorDue
	taskInspectorWager
	taskInspectorElapsed
)

type overviewRow struct {
	kind           overviewRowKind
	project        domain.Project
	task           domain.Task
	inspectorField taskInspectorField
}

type taskStateTransition int

const (
	taskStateTransitionStart taskStateTransition = iota
	taskStateTransitionFinish
	taskStateTransitionAbandon
)

func (t taskStateTransition) Label() string {
	switch t {
	case taskStateTransitionStart:
		return "In Progress"
	case taskStateTransitionFinish:
		return "Done"
	default:
		return "Abandon"
	}
}

func selectedOverviewRow(rows []overviewRow, sel int) (overviewRow, bool) {
	if len(rows) == 0 {
		return overviewRow{}, false
	}
	if sel >= len(rows) {
		sel = len(rows) - 1
	}
	if sel < 0 {
		sel = 0
	}
	return rows[sel], true
}

func (m model) overviewRows(goalID int, now time.Time) []overviewRow {
	projects := m.overviewProjects(goalID)
	rows := make([]overviewRow, 0, len(projects))
	for i, project := range projects {
		rows = append(rows, overviewRow{kind: overviewProjectRow, project: project})
		if !m.isProjectExpanded(project.ID) {
			if m.shouldInsertProjectDraftAfter(goalID, projects, i) {
				rows = append(rows, overviewRow{kind: overviewProjectDraftRow})
			}
			continue
		}
		for _, task := range m.projectTasks(project.ID, now) {
			rows = append(rows, overviewRow{kind: overviewTaskRow, project: project, task: task})
			if m.isTaskInspectorExpanded(task.ID) {
				rows = append(rows, m.taskInspectorRows(project, task, now)...)
			}
		}
		if m.shouldInsertProjectDraftAfter(goalID, projects, i) {
			rows = append(rows, overviewRow{kind: overviewProjectDraftRow})
		}
	}
	return rows
}

func (m model) taskInspectorRows(project domain.Project, task domain.Task, now time.Time) []overviewRow {
	fields := []taskInspectorField{
		taskInspectorState,
		taskInspectorTitle,
		taskInspectorDue,
		taskInspectorWager,
	}
	if taskHasStarted(task) {
		fields = append(fields, taskInspectorElapsed)
	}
	rows := make([]overviewRow, 0, len(fields))
	for _, field := range fields {
		rows = append(rows, overviewRow{
			kind:           overviewTaskInspectorRow,
			project:        project,
			task:           task,
			inspectorField: field,
		})
	}
	return rows
}

func (m model) shouldInsertProjectDraftAfter(goalID int, projects []domain.Project, index int) bool {
	if m.projectInput == nil || m.projectInput.goalID != goalID {
		return false
	}
	if len(projects) == 0 {
		return false
	}
	return projects[index].Name == domain.GeneralProjectName
}

func (m model) overviewDraftIndex(goalID int, now time.Time) int {
	for i, row := range m.overviewRows(goalID, now) {
		if row.kind == overviewProjectDraftRow {
			return i
		}
	}
	return 0
}

func (m model) overviewProjectIndex(goalID, projectID int, now time.Time) int {
	for i, row := range m.overviewRows(goalID, now) {
		if row.kind == overviewProjectRow && row.project.ID == projectID {
			return i
		}
	}
	return 0
}

func (m model) overviewTaskIndex(goalID, taskID int, now time.Time) int {
	for i, row := range m.overviewRows(goalID, now) {
		if row.kind == overviewTaskRow && row.task.ID == taskID {
			return i
		}
	}
	return 0
}

func (m model) overviewProjects(goalID int) []domain.Project {
	projects := m.state.ListProjects(goalID)
	sort.SliceStable(projects, func(i, j int) bool {
		gi := projects[i].Name == domain.GeneralProjectName
		gj := projects[j].Name == domain.GeneralProjectName
		if gi != gj {
			return gi
		}
		return false
	})
	return projects
}

func (m *model) expandGeneralProject(goalID int) {
	if project, ok := m.state.GeneralProjectForGoal(goalID); ok {
		m.setProjectExpanded(project.ID, true)
	}
}

func (m model) isProjectExpanded(projectID int) bool {
	return m.overviewExpanded != nil && m.overviewExpanded[projectID]
}

func (m *model) setProjectExpanded(projectID int, expanded bool) {
	if m.overviewExpanded == nil {
		m.overviewExpanded = map[int]bool{}
	}
	if expanded {
		m.overviewExpanded[projectID] = true
		return
	}
	delete(m.overviewExpanded, projectID)
}

func (m *model) toggleProject(projectID int) {
	m.setProjectExpanded(projectID, !m.isProjectExpanded(projectID))
}

func (m model) isTaskInspectorExpanded(taskID int) bool {
	return m.taskInspectorsExpanded != nil && m.taskInspectorsExpanded[taskID]
}

func (m *model) setTaskInspectorExpanded(taskID int, expanded bool) {
	if m.taskInspectorsExpanded == nil {
		m.taskInspectorsExpanded = map[int]bool{}
	}
	if expanded {
		m.taskInspectorsExpanded[taskID] = true
		return
	}
	delete(m.taskInspectorsExpanded, taskID)
	m.setTaskStateEditorExpanded(taskID, false)
	if m.titleEditor != nil && m.titleEditor.taskID == taskID {
		m.titleEditor = nil
	}
	if m.deadlineEditor != nil && m.deadlineEditor.taskID == taskID {
		m.deadlineEditor = nil
	}
}

func (m *model) toggleTaskInspector(taskID int) {
	m.setTaskInspectorExpanded(taskID, !m.isTaskInspectorExpanded(taskID))
}

func (m *model) collapseSelectedTaskInspector(goalID int) bool {
	rows := m.overviewRows(goalID, m.clock.Now())
	row, ok := selectedOverviewRow(rows, m.taskSel)
	if !ok {
		return false
	}
	switch row.kind {
	case overviewTaskRow:
		if m.isTaskInspectorExpanded(row.task.ID) {
			m.setTaskInspectorExpanded(row.task.ID, false)
			return true
		}
	case overviewTaskInspectorRow:
		taskID := row.task.ID
		m.setTaskInspectorExpanded(taskID, false)
		m.taskSel = m.overviewTaskIndex(goalID, taskID, m.clock.Now())
		return true
	}
	return false
}

func (m model) isTaskStateEditorExpanded(taskID int) bool {
	return m.taskStateEditorsExpanded != nil && m.taskStateEditorsExpanded[taskID]
}

func (m *model) setTaskStateEditorExpanded(taskID int, expanded bool) {
	if m.taskStateEditorsExpanded == nil {
		m.taskStateEditorsExpanded = map[int]bool{}
	}
	if expanded {
		m.taskStateEditorsExpanded[taskID] = true
		if m.taskStateTransitionSelections == nil {
			m.taskStateTransitionSelections = map[int]int{}
		}
		m.taskStateTransitionSelections[taskID] = 0
		return
	}
	delete(m.taskStateEditorsExpanded, taskID)
	delete(m.taskStateTransitionSelections, taskID)
}

func (m *model) toggleTaskStateEditor(taskID int) {
	m.setTaskStateEditorExpanded(taskID, !m.isTaskStateEditorExpanded(taskID))
}

func (m *model) collapseSelectedTaskStateEditor(goalID int) bool {
	rows := m.overviewRows(goalID, m.clock.Now())
	row, ok := selectedOverviewRow(rows, m.taskSel)
	if !ok {
		return false
	}
	switch row.kind {
	case overviewTaskInspectorRow:
		if row.inspectorField == taskInspectorState && m.isTaskStateEditorExpanded(row.task.ID) {
			m.setTaskStateEditorExpanded(row.task.ID, false)
			return true
		}
	}
	return false
}

func (m model) selectedTaskStateRow(goalID int) (overviewRow, bool) {
	rows := m.overviewRows(goalID, m.clock.Now())
	row, ok := selectedOverviewRow(rows, m.taskSel)
	if !ok || row.kind != overviewTaskInspectorRow || row.inspectorField != taskInspectorState {
		return overviewRow{}, false
	}
	return row, true
}

func (m *model) moveSelectedTaskStateTransition(goalID, delta int) bool {
	row, ok := m.selectedTaskStateRow(goalID)
	if !ok || !m.isTaskStateEditorExpanded(row.task.ID) {
		return false
	}
	options := taskStateTransitionOptions(row.task)
	if len(options) == 0 {
		return false
	}
	if m.taskStateTransitionSelections == nil {
		m.taskStateTransitionSelections = map[int]int{}
	}
	current := m.taskStateTransitionSelections[row.task.ID]
	current = (current + delta) % len(options)
	if current < 0 {
		current += len(options)
	}
	m.taskStateTransitionSelections[row.task.ID] = current
	return true
}

func (m model) selectedTaskStateTransition(t domain.Task) (taskStateTransition, bool) {
	options := taskStateTransitionOptions(t)
	if len(options) == 0 || !m.isTaskStateEditorExpanded(t.ID) {
		return 0, false
	}
	idx := 0
	if m.taskStateTransitionSelections != nil {
		idx = m.taskStateTransitionSelections[t.ID]
	}
	if idx < 0 || idx >= len(options) {
		idx = 0
	}
	return options[idx], true
}

func (m model) overviewInspectorFieldIndex(goalID, taskID int, field taskInspectorField, now time.Time) (int, bool) {
	for i, row := range m.overviewRows(goalID, now) {
		if row.kind == overviewTaskInspectorRow && row.task.ID == taskID && row.inspectorField == field {
			return i, true
		}
	}
	return 0, false
}

type overviewProjectLine struct {
	name       string
	category   string
	importance string
	urgency    string
	complexity string
	due        string
	points     string
	wager      string
	progress   string
}

func (r overviewProjectLine) cells() []string {
	return []string{
		r.name,
		r.category,
		r.importance,
		r.urgency,
		r.complexity,
		r.due,
		r.points,
		r.wager,
		r.progress,
	}
}

func (m model) overviewProjectLine(project domain.Project, categoryHues map[string]render.ANSI256, now time.Time) overviewProjectLine {
	marker := "[+]"
	if m.isProjectExpanded(project.ID) {
		marker = "[-]"
	}
	name := colorStyle(render.DepthTone(render.DepthProject)).Bold(true).Render(marker + " " + project.Name)
	due := "-"
	if deadline, urgency, ok := m.projectMostUrgentDue(project.ID, now); ok {
		due = dueTime(deadline, urgency, now)
	}
	category := "-"
	if strings.TrimSpace(project.Category) != "" {
		category = m.renderCategoryChips([]string{project.Category}, categoryHues)
	}
	return overviewProjectLine{
		name:     name,
		category: category,
		due:      due,
		points:   colorStyle(render.FieldTone(render.FieldTonePoints)).Render(strconv.Itoa(m.state.ProjectTotalPoints(project.ID))),
		wager:    colorStyle(render.FieldTone(render.FieldToneWager)).Render(strconv.Itoa(m.state.ProjectActiveWagerCount(project.ID))),
		progress: overviewProgressBar(m.state.ProjectProgress(project.ID)),
	}
}

func (m model) overviewPlainProjectLine(project domain.Project, now time.Time) overviewProjectLine {
	marker := "[+]"
	if m.isProjectExpanded(project.ID) {
		marker = "[-]"
	}
	due := "-"
	if deadline, _, ok := m.projectMostUrgentDue(project.ID, now); ok {
		due = plainDueTime(deadline, now)
	}
	category := "-"
	if strings.TrimSpace(project.Category) != "" {
		category = renderPlainCategoryChips([]string{project.Category})
	}
	return overviewProjectLine{
		name:     marker + " " + project.Name,
		category: category,
		due:      due,
		points:   strconv.Itoa(m.state.ProjectTotalPoints(project.ID)),
		wager:    strconv.Itoa(m.state.ProjectActiveWagerCount(project.ID)),
		progress: render.ProgressBar(m.state.ProjectProgress(project.ID)),
	}
}

func (m model) overviewProjectDraftLine() overviewProjectLine {
	f := m.projectInput
	nameValue := ""
	categoryValue := ""
	nameFocused := true
	if f != nil {
		nameValue = f.name
		categoryValue = f.category
		nameFocused = f.field == projectCreateName
	}

	name := "[+] " + promptStyle.Render("Name: ")
	if nameFocused {
		name += inputStyle.Render(nameValue) + inputStyle.Render("â–Œ")
	} else if strings.TrimSpace(nameValue) == "" {
		name += mutedStyle.Render("required")
	} else {
		name += inputStyle.Render(nameValue)
	}
	name = colorStyle(render.DepthTone(render.DepthProject)).Bold(true).Render(name)

	category := promptStyle.Render("Category: ")
	if !nameFocused {
		category += inputStyle.Render(categoryValue) + inputStyle.Render("â–Œ")
	} else if strings.TrimSpace(categoryValue) != "" {
		category += inputStyle.Render(categoryValue)
	} else {
		category += mutedStyle.Render("optional")
	}

	return overviewProjectLine{
		name:     name,
		category: category,
		due:      mutedStyle.Render("-"),
		points:   mutedStyle.Render("0"),
		wager:    mutedStyle.Render("0"),
		progress: overviewProgressBar(0),
	}
}

func (m model) overviewPlainProjectDraftLine() overviewProjectLine {
	f := m.projectInput
	nameValue := ""
	categoryValue := ""
	nameFocused := true
	if f != nil {
		nameValue = f.name
		categoryValue = f.category
		nameFocused = f.field == projectCreateName
	}

	name := "[+] Name: "
	if nameFocused {
		name += nameValue + "Ã¢â€“Å’"
	} else if strings.TrimSpace(nameValue) == "" {
		name += "required"
	} else {
		name += nameValue
	}

	category := "Category: "
	if !nameFocused {
		category += categoryValue + "Ã¢â€“Å’"
	} else if strings.TrimSpace(categoryValue) != "" {
		category += categoryValue
	} else {
		category += "optional"
	}
	name, category = plainOverviewProjectDraftCells(nameValue, categoryValue, nameFocused)

	return overviewProjectLine{
		name:     name,
		category: category,
		due:      "-",
		points:   "0",
		wager:    "0",
		progress: render.ProgressBar(0),
	}
}

func overviewProgressBar(percent int) string {
	filled, track, suffix := render.ProgressBarSegments(percent)
	return colorStyle(render.ProgressBarFillTone()).Render(filled) +
		colorStyle(render.ProgressBarTrackTone()).Render(track) +
		colorStyle(render.FieldTone(render.FieldToneCount)).Render(suffix)
}

func plainOverviewProjectDraftCells(nameValue, categoryValue string, nameFocused bool) (string, string) {
	name := "[+] Name: "
	if nameFocused {
		name += nameValue + "|"
	} else if strings.TrimSpace(nameValue) == "" {
		name += "required"
	} else {
		name += nameValue
	}

	category := "Category: "
	if !nameFocused {
		category += categoryValue + "|"
	} else if strings.TrimSpace(categoryValue) != "" {
		category += categoryValue
	} else {
		category += "optional"
	}
	return name, category
}

func (m model) overviewTaskCells(t domain.Task, goalIndex, taskIndex int, now time.Time) []string {
	status := taskStatusChip(t.State)
	if m.isTaskInspectorExpanded(t.ID) {
		status = ""
	}
	return m.overviewTaskCellsWithStatus(t, goalIndex, taskIndex, now, status)
}

func (m model) overviewTaskWidthCells(t domain.Task, goalIndex, taskIndex int, now time.Time) []string {
	return m.overviewTaskCellsWithStatus(t, goalIndex, taskIndex, now, taskStatusChip(t.State))
}

func (m model) overviewTaskCellsWithStatus(t domain.Task, goalIndex, taskIndex int, now time.Time, status string) []string {
	wager := "-"
	if badge := strings.TrimSpace(render.WagerBadge(t.Wager)); badge != "" {
		wager = badge
	}
	title := "    " + m.taskInspectorMarker(t.ID) + " " + t.Title
	points := taskPointsComposite(t)
	urgency := int(t.EffectiveUrgency(now))
	if isClosedTask(t) {
		closed := styleFromANSI(render.ClosedTaskStyle())
		return []string{
			closed.Render(title),
			status,
			closed.Render(strconv.Itoa(t.Importance)),
			closed.Render(strconv.Itoa(urgency)),
			closed.Render(strconv.Itoa(t.Complexity)),
			closed.Render(plainDueTime(t.DueDate, now)),
			points,
			closed.Render(wager),
			"",
		}
	}
	title, titleStyle := render.WagerTaskTitle(title, t.Wager, render.TaskTint(goalIndex, taskIndex))
	return []string{
		styleFromANSI(titleStyle).Render(title),
		status,
		colorStyle(render.SignalTone(t.Importance)).Bold(true).Render(strconv.Itoa(t.Importance)),
		colorStyle(render.SignalTone(urgency)).Bold(true).Render(strconv.Itoa(urgency)),
		colorStyle(render.DepthTone(render.DepthTask)).Render(strconv.Itoa(t.Complexity)),
		taskDueTime(t, now),
		points,
		colorStyle(render.FieldTone(render.FieldToneWager)).Render(wager),
		"",
	}
}

func taskPointsComposite(t domain.Task) string {
	return renderPointsSegments(render.PointsComposite(t))
}

func (m model) taskInspectorMarker(taskID int) string {
	if m.isTaskInspectorExpanded(taskID) {
		return "[-]"
	}
	return "[+]"
}

func taskStatusChip(state domain.Lifecycle) string {
	chip, style := render.TaskStatusChip(state)
	return styleFromANSI(style).Render(chip)
}

func (m model) renderTaskStateSwitch(t domain.Task) string {
	value := taskStatusChip(t.State)
	if !m.isTaskStateEditorExpanded(t.ID) {
		return value
	}
	options := taskStateTransitionOptions(t)
	if len(options) == 0 {
		return value
	}
	chips := make([]string, 0, len(options))
	selected := m.taskStateTransitionSelection(t.ID, len(options))
	for i, transition := range options {
		chips = append(chips, taskStateTransitionChip(transition, i == selected))
	}
	return value + " " + mutedStyle.Render("-") + " " + strings.Join(chips, " ")
}

func (m model) plainTaskStateSwitch(t domain.Task) string {
	value := render.PlainTaskStatusChip(t.State)
	if !m.isTaskStateEditorExpanded(t.ID) {
		return value
	}
	options := taskStateTransitionOptions(t)
	if len(options) == 0 {
		return value
	}
	chips := make([]string, 0, len(options))
	for _, transition := range options {
		chips = append(chips, plainTaskStateTransitionChip(transition))
	}
	return value + " - " + strings.Join(chips, " ")
}

func (m model) taskStateTransitionSelection(taskID, optionCount int) int {
	if optionCount <= 0 {
		return 0
	}
	idx := 0
	if m.taskStateTransitionSelections != nil {
		idx = m.taskStateTransitionSelections[taskID]
	}
	if idx < 0 || idx >= optionCount {
		return 0
	}
	return idx
}

func taskStateTransitionChip(transition taskStateTransition, selected bool) string {
	style := styleFromANSI(taskStateTransitionStyle(transition))
	if selected {
		selection := render.SelectionStyle()
		style = style.Background(lipgloss.Color(selection.Background)).Bold(selection.Bold)
	}
	return style.Render(plainTaskStateTransitionChip(transition))
}

func plainTaskStateTransitionChip(transition taskStateTransition) string {
	return "[" + transition.Label() + "]"
}

func taskStateTransitionStyle(transition taskStateTransition) render.ANSIStyle {
	switch transition {
	case taskStateTransitionStart:
		return render.TaskStatusStyle(domain.LifecycleInProgress)
	case taskStateTransitionFinish:
		return render.TaskStatusStyle(domain.LifecycleDone)
	default:
		return render.ANSIStyle{Foreground: render.SignalTone(5), Bold: true}
	}
}

func (m model) overviewPlainTaskCells(t domain.Task, now time.Time) []string {
	status := render.PlainTaskStatusChip(t.State)
	if m.isTaskInspectorExpanded(t.ID) {
		status = ""
	}
	return m.overviewPlainTaskCellsWithStatus(t, now, status)
}

func (m model) overviewPlainTaskWidthCells(t domain.Task, now time.Time) []string {
	return m.overviewPlainTaskCellsWithStatus(t, now, render.PlainTaskStatusChip(t.State))
}

func (m model) overviewPlainTaskCellsWithStatus(t domain.Task, now time.Time, status string) []string {
	wager := "-"
	if badge := strings.TrimSpace(render.WagerBadge(t.Wager)); badge != "" {
		wager = badge
	}
	title := "    " + m.taskInspectorMarker(t.ID) + " " + t.Title
	if !isClosedTask(t) {
		title = render.PlainWagerTaskTitle(title, t.Wager)
	}
	return []string{
		title,
		status,
		strconv.Itoa(t.Importance),
		strconv.Itoa(int(t.EffectiveUrgency(now))),
		strconv.Itoa(t.Complexity),
		plainDueTime(t.DueDate, now),
		render.PlainPointsComposite(t),
		wager,
		"",
	}
}

func (m model) overviewTaskInspectorCells(row overviewRow, now time.Time) []string {
	label, value := taskInspectorPlainValue(row, now)
	if row.inspectorField == taskInspectorTitle && m.isTaskTitleEditorActive(row.task.ID) {
		value = m.renderTaskTitleEditor()
	} else if row.inspectorField == taskInspectorDue && m.isTaskDeadlineEditorActive(row.task.ID) {
		value = m.renderTaskDeadlineEditor()
	} else if row.inspectorField == taskInspectorState {
		value = m.renderTaskStateSwitch(row.task)
	} else if row.inspectorField == taskInspectorDue {
		if reason := taskDeadlineLockReason(row.task); reason != "" {
			value = goalStyle.Render(render.ExactDeadline(row.task.DueDate)) + " " + mutedStyle.Render(reason)
		} else {
			value = goalStyle.Render(value)
		}
	} else {
		value = goalStyle.Render(value)
	}
	return []string{
		mutedStyle.Render("        " + label),
		value,
		"",
		"",
		"",
		"",
		"",
		"",
		"",
	}
}

func (m model) overviewPlainTaskInspectorCells(row overviewRow, now time.Time) []string {
	label, value := taskInspectorPlainValue(row, now)
	if row.inspectorField == taskInspectorTitle && m.isTaskTitleEditorActive(row.task.ID) {
		value = m.plainTaskTitleEditor()
	} else if row.inspectorField == taskInspectorDue && m.isTaskDeadlineEditorActive(row.task.ID) {
		value = m.plainTaskDeadlineEditor()
	} else if row.inspectorField == taskInspectorState {
		value = m.plainTaskStateSwitch(row.task)
	} else if row.inspectorField == taskInspectorDue {
		if reason := taskDeadlineLockReason(row.task); reason != "" {
			value = render.ExactDeadline(row.task.DueDate) + " " + reason
		}
	}
	return []string{
		"        " + label,
		value,
		"",
		"",
		"",
		"",
		"",
		"",
		"",
	}
}

func (m model) isTaskTitleEditorActive(taskID int) bool {
	return m.titleEditor != nil && m.titleEditor.taskID == taskID
}

func (m model) renderTaskTitleEditor() string {
	if m.titleEditor == nil {
		return ""
	}
	value := inputFieldValue("", m.titleEditor.value)
	if m.titleEditor.err != "" {
		value += " " + errorStyle.Render(m.titleEditor.err)
	}
	return value
}

func (m model) plainTaskTitleEditor() string {
	if m.titleEditor == nil {
		return ""
	}
	value := m.titleEditor.value + "|"
	if m.titleEditor.err != "" {
		value += " " + m.titleEditor.err
	}
	return value
}

func (m model) isTaskDeadlineEditorActive(taskID int) bool {
	return m.deadlineEditor != nil && m.deadlineEditor.taskID == taskID
}

func (m model) renderTaskDeadlineEditor() string {
	if m.deadlineEditor == nil {
		return ""
	}
	prefix := strconv.Itoa(m.deadlineEditor.year) + " "
	value := promptStyle.Render(prefix) + inputStyle.Render(m.deadlineEditor.value) + inputStyle.Render("â–Œ")
	if m.deadlineEditor.err != "" {
		value += " " + errorStyle.Render(m.deadlineEditor.err)
	}
	return value
}

func (m model) plainTaskDeadlineEditor() string {
	if m.deadlineEditor == nil {
		return ""
	}
	value := strconv.Itoa(m.deadlineEditor.year) + " " + m.deadlineEditor.value + "|"
	if m.deadlineEditor.err != "" {
		value += " " + m.deadlineEditor.err
	}
	return value
}

func taskDeadlineLockReason(t domain.Task) string {
	if t.State != domain.LifecycleToDo {
		return "locked: task is " + t.State.Label()
	}
	if t.Wager != nil {
		return "locked: Wager placed"
	}
	if t.DeadlineRevised {
		return "locked: already revised"
	}
	return ""
}

func taskCanSetWager(t domain.Task) bool {
	if t.State == domain.LifecycleDone || t.State == domain.LifecycleAbandoned {
		return false
	}
	return t.Wager == nil || !t.Wager.IsActive()
}

func taskHasActiveTimeWager(t domain.Task) bool {
	return t.Wager != nil && t.Wager.IsActive() && t.Wager.Kind == domain.WagerTime
}

func taskCanToggleTimeWagerTimer(t domain.Task) bool {
	return t.State == domain.LifecycleInProgress && taskHasActiveTimeWager(t)
}

func taskInspectorPlainValue(row overviewRow, now time.Time) (string, string) {
	switch row.inspectorField {
	case taskInspectorState:
		return "State", row.task.State.Label()
	case taskInspectorTitle:
		return "Title", row.task.Title
	case taskInspectorDue:
		return "Exact due date", render.ExactDeadline(row.task.DueDate)
	case taskInspectorWager:
		if taskCanSetWager(row.task) && row.task.Wager == nil {
			return "Wager", "set wager"
		}
		value := render.Wager(row.task.Wager)
		if row.task.State == domain.LifecycleInProgress {
			if remaining, ok := row.task.Wager.TimeBudgetRemaining(row.task, now); ok {
				value += " " + render.TimeBudgetLeft(remaining)
			}
		}
		return "Wager", value
	default:
		return "Elapsed", render.Elapsed(row.task.Elapsed(now))
	}
}

func taskHasStarted(t domain.Task) bool {
	return t.State == domain.LifecycleInProgress || t.RunningSince != nil || len(t.WorkIntervals) > 0 || t.FinishedAt != nil
}

func taskStateTransitionOptions(t domain.Task) []taskStateTransition {
	switch t.State {
	case domain.LifecycleToDo:
		return []taskStateTransition{taskStateTransitionStart, taskStateTransitionAbandon}
	case domain.LifecycleInProgress:
		return []taskStateTransition{taskStateTransitionFinish, taskStateTransitionAbandon}
	default:
		return nil
	}
}

func (m model) applyTaskStateTransition(goalID, taskID int, transition taskStateTransition) (tea.Model, tea.Cmd) {
	m.setTaskStateEditorExpanded(taskID, false)
	var cmd tea.Cmd
	completed := false
	switch transition {
	case taskStateTransitionStart:
		m, cmd = m.startTask(goalID, taskID)
	case taskStateTransitionFinish:
		if err := m.state.FinishTask(taskID, m.clock); err == nil {
			m.saveErr = m.save()
			completed = true
		}
	case taskStateTransitionAbandon:
		if err := m.state.AbandonTask(taskID, m.clock); err == nil {
			m.saveErr = m.save()
		}
	}
	if completed {
		m.setTaskInspectorExpanded(taskID, false)
		m.taskSel = m.overviewTaskIndex(goalID, taskID, m.clock.Now())
		return m, cmd
	}
	if idx, ok := m.overviewInspectorFieldIndex(goalID, taskID, taskInspectorState, m.clock.Now()); ok {
		m.taskSel = idx
	}
	return m, cmd
}

func (m model) goalIndex(goalID int) int {
	for i, goal := range m.state.ListGoals() {
		if goal.ID == goalID {
			return i
		}
	}
	return 0
}

func (m model) taskTintIndex(goalID int, now time.Time) map[int]int {
	indexes := map[int]int{}
	for i, task := range m.overviewTasks(goalID, now) {
		indexes[task.ID] = i
	}
	return indexes
}

// overviewTasks is this Goal's Tasks in urgent-first order for compact sidebars
// and stable task tint assignment.
func (m model) overviewTasks(goalID int, now time.Time) []domain.Task {
	tasks := m.state.TasksForGoal(goalID)
	sortOverviewTasks(tasks, now)
	return tasks
}

func (m model) projectTasks(projectID int, now time.Time) []domain.Task {
	var tasks []domain.Task
	for _, t := range m.state.ListTasks() {
		if t.ProjectID == projectID {
			tasks = append(tasks, t)
		}
	}
	sortOverviewTasks(tasks, now)
	return tasks
}

func sortOverviewTasks(tasks []domain.Task, now time.Time) {
	sort.SliceStable(tasks, func(a, b int) bool {
		ca, cb := isClosedTask(tasks[a]), isClosedTask(tasks[b])
		if ca != cb {
			return !ca // open Tasks ahead of closed ones
		}
		qa, qb := domain.QuadrantOf(tasks[a], now), domain.QuadrantOf(tasks[b], now)
		if qa != qb {
			return qa < qb // QuadrantDo(0) … QuadrantDrop(3)
		}
		return tasks[a].EffectiveUrgency(now) > tasks[b].EffectiveUrgency(now)
	})
}

// isClosedTask reports whether a Task is terminal (Done or Abandoned) — closed
// work that sorts below open Tasks in the Overview and is dimmed.
func isClosedTask(t domain.Task) bool {
	return t.State == domain.LifecycleDone || t.State == domain.LifecycleAbandoned
}

// openTasksForGoal is this Goal's open Tasks (To Do + In Progress) in the Overview's
// urgent-first order, for the Create tab's right-pane list (Issue 028). It filters
// overviewTasks to the open ones, preserving that ordering.
func (m model) openTasksForGoal(goalID int, now time.Time) []domain.Task {
	var out []domain.Task
	for _, t := range m.overviewTasks(goalID, now) {
		if !isClosedTask(t) {
			out = append(out, t)
		}
	}
	return out
}
